package ops

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var systemdUnitRE = regexp.MustCompile(`^[A-Za-z0-9_.@:-]+$`)

func validSystemdUnit(service string) bool {
	return service != "" && len(service) <= 255 && systemdUnitRE.MatchString(service)
}
func validManagedPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n\t")
}

func Journal(service string, lines int) (string, error) {
	if !validSystemdUnit(service) {
		return "", errors.New("invalid service name")
	}
	if lines < 1 {
		lines = 200
	}
	if lines > 2000 {
		lines = 2000
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var out journalTail
	cmd := exec.CommandContext(ctx, "journalctl", "-u", service, "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso")
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("journalctl %s: %w: %s", service, err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}

func RestartService(service string) error {
	if !validSystemdUnit(service) {
		return errors.New("invalid service name")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "restart", service).CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("restart %s: %w: %s", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func ScheduleRestart(service string, delay time.Duration) error {
	if !validSystemdUnit(service) {
		return errors.New("invalid service name")
	}
	if delay < time.Second {
		delay = time.Second
	}
	unit := "xport-panel-restart-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemd-run", "--quiet", "--unit", unit, "--on-active="+delay.String(), "/bin/systemctl", "restart", service).CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("schedule restart %s: %w: %s", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func verifiedBinaryRestartScript() string {
	return `service="$1"; bin="$2"; bak="$3"; status_path="$4"; operation="$5"; candidate="$6"; probe="${7:-}"; recovery="${8:-}";
report() {
  [ -n "$status_path" ] || return 0
  tmp=$(mktemp -- "${status_path}.XXXXXX") || return 1
  if printf '%s\n%s\n' "$operation" "$1" > "$tmp" && mv -fT -- "$tmp" "$status_path"; then
    return 0
  fi
  rm -f -- "$tmp"
  echo "Could not record X-port update outcome" >&2
  return 1
}
restart_healthy() {
  systemctl restart "$service" || return 1
  i=0
  while [ "$i" -lt 10 ]; do
    sleep 1
    systemctl is-active --quiet "$service" || return 1
    i=$((i+1))
  done
  [ -n "$probe" ] || return 0
  # The probe is to the already configured local listener, not a public
  # proxy or a request-supplied URL. TLS is allowed to be self-signed.
  expected=$(timeout 3 "$bin" version) || return 1
  i=0
  while [ "$i" -lt 5 ]; do
    if body=$(curl --fail --silent --noproxy '*' --insecure --max-time 2 --max-filesize 16384 -- "$probe") &&
       printf '%s' "$body" | grep -Fq -- '"version":"'"$expected"'"'; then
      return 0
    fi
    systemctl is-active --quiet "$service" || return 1
    sleep 1; i=$((i+1))
  done
  return 1
}
install_recovery() {
  [ -n "$recovery" ] || return 0
  mkdir -p -- "/etc/systemd/system/$service.d" || return 1
  for item in boot-script boot-unit boot-dropin; do
    case "$item" in
      boot-script) dest="$bin.update-recovery" ;;
      boot-unit) dest="/etc/systemd/system/$recovery" ;;
      boot-dropin) dest="/etc/systemd/system/$service.d/90-xport-upgrade-recovery.conf" ;;
    esac
    if ! cmp -s -- "$dir/$item" "$dest"; then
      tmp=$(mktemp -- "$dest.XXXXXX") || return 1
      if ! install -m 0644 -- "$dir/$item" "$tmp" || ! mv -fT -- "$tmp" "$dest" || ! sync -f -- "$dest"; then
        rm -f -- "$tmp"
        return 1
      fi
    fi
  done
  # Re-read even when files already match; a prior run could have been killed
  # between persisting the files and notifying systemd.
  systemctl daemon-reload &&
    systemctl show "$service" --property=Requires --value | tr ' ' '\n' | grep -Fxq -- "$recovery"
}

dir=${candidate%/*}
# Exit 3 denotes a finished failure, which systemd must not retry. A killed
# worker or an I/O error is retried with the same journal and original inode.
finish() {
  printf '%s\n' "$1" > "$dir/outcome.tmp" &&
    mv -fT -- "$dir/outcome.tmp" "$dir/outcome" && sync -f -- "$dir" || exit 1
  publish_outcome
}
publish_outcome() {
  outcome=$(cat -- "$dir/outcome") || exit 1
  report "$outcome" || exit 1
  # Move the entire journal out of the active namespace before cleanup.
  mv -T -- "$dir" "$dir.finished" || exit 1
  rm -rf -- "$dir.finished"
  [ "$outcome" = rollback_failed ] && exit 3
  exit 0
}
restore_previous() {
  echo "X-port update did not finish; restoring the previous binary" >&2
  if [ ! -f "$dir/expected" ]; then finish rollback_failed; fi
  if [ ! "$bin" -ef "$dir/expected" ]; then
    rm -f -- "$dir/restore.tmp"
    ln -- "$dir/expected" "$dir/restore.tmp" &&
      mv -fT -- "$dir/restore.tmp" "$bin" && sync -f -- "$bin" || exit 1
  fi
  # A bad release may have consumed the start budget. Clear it only on a
  # rollback of the known previous executable, not on an ordinary update.
  if [ "$(systemctl show "$service" --property=Result --value)" = start-limit-hit ]; then
    systemctl reset-failed "$service" || { finish rollback_failed; }
  fi
  if restart_healthy; then finish rolled_back; fi
  if [ "$(systemctl show "$service" --property=Result --value)" = start-limit-hit ]; then
    if systemctl reset-failed "$service" && restart_healthy; then finish rolled_back; fi
  fi
  echo "Previous X-port binary restored but its service could not recover" >&2
  finish rollback_failed
}
# Hold the shared lock across journal checks, activation, health and recovery.
(
  flock -x -w 30 9 || exit 1
  [ -d "$dir" ] || exit 0
  if [ -f "$dir/outcome" ]; then publish_outcome; fi
  if [ -f "$dir/activating" ]; then restore_previous; fi
  i=0
  while [ ! -f "$candidate.ready" ] && [ -f "$candidate" ] && [ "$i" -lt 12 ]; do
    sleep 1; i=$((i+1))
  done
  [ -d "$dir" ] || exit 0
  if [ ! -f "$candidate.ready" ] || [ ! "$bin" -ef "$dir/expected" ]; then
    finish rolled_back
  fi
  install_recovery || { echo "Could not enable boot recovery; leaving the current binary in place" >&2; finish rolled_back; }
  # A previous rollback can leave .previous already linked to the live
  # inode. GNU mv refuses a same-inode move; reuse the verified backup.
  if [ ! "$bak" -ef "$dir/expected" ]; then
    rm -f -- "$dir/previous.tmp"
    ln -- "$dir/expected" "$dir/previous.tmp" &&
      mv -fT -- "$dir/previous.tmp" "$bak" || exit 1
  fi
  sync -f -- "$bak" || exit 1
  if [ -n "$recovery" ]; then
    cat /proc/sys/kernel/random/boot_id > "$dir/boot-id" &&
      [ -s "$dir/boot-id" ] &&
      printf '%s' "$bin" > "$dir/target-path" &&
      printf '%s' "$status_path" > "$dir/result-path" &&
      printf '%s' "$operation" > "$dir/result-operation" || exit 1
    if [ ! "$candidate.ready" -ef "$dir/activated-binary" ]; then
      rm -f -- "$dir/activated-binary"
      ln -- "$candidate.ready" "$dir/activated-binary" || exit 1
    fi
  fi
  # Commit rollback intent before changing the live path. Keep expected until
  # a final result is published so re-entry can undo partially finished work.
  touch -- "$dir/activating" && sync -f -- "$dir" || exit 1
  if mv -fT -- "$candidate.ready" "$bin" && sync -f -- "$bin" && restart_healthy; then
    finish updated
  fi
  restore_previous
) 9>"$bin.update.lock"
exit $?`
}

// SchedulePanelActivation arranges an independent supervisor before the caller
// arms the prepared candidate. The service path is untouched by scheduling.
func SchedulePanelActivation(service, binary, candidate string, delay time.Duration, statusPath, operation, probe string) error {
	parent := filepath.Dir(candidate)
	if !validManagedPath(candidate) || filepath.Base(candidate) != "candidate" ||
		!strings.HasPrefix(filepath.Base(parent), ".xport-stage-") || filepath.Dir(parent) != filepath.Dir(binary) {
		return errors.New("invalid staged binary path")
	}
	backup := binary + ".previous"
	if statusPath != "" && (!validManagedPath(statusPath) || operation == "" || strings.ContainsAny(operation, "\r\n\x00")) {
		return errors.New("invalid update outcome destination")
	}
	if !validSystemdUnit(service) {
		return errors.New("invalid service name")
	}
	if !validManagedPath(binary) || !validManagedPath(backup) {
		return errors.New("invalid binary or backup path")
	}
	p, probeErr := url.Parse(probe)
	if probeErr != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Hostname() == "" || p.Port() == "" || p.Path != "/api/xport/version" || p.User != nil || p.RawQuery != "" || p.Fragment != "" || !strings.HasSuffix(service, ".service") || strings.HasPrefix(service, "-") {
		return errors.New("panel HTTP probe and a valid service unit are required")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		return fmt.Errorf("panel readiness requires curl: %w", err)
	}
	if err := stagePanelBootRecovery(service, binary, parent); err != nil {
		return fmt.Errorf("stage panel boot recovery: %w", err)
	}
	if delay < time.Second {
		delay = time.Second
	}
	unit := "xport-self-update-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// systemd serializes transient ExecStart on daemon-reload. Keep the
	// multiline shell and its quoted positional arguments in the durable stage;
	// the transient unit only carries the path of the worker.
	worker := filepath.Join(parent, "activate")
	if strings.ContainsRune(worker, '$') {
		return errors.New("update staging path must not contain dollar signs")
	}
	var script strings.Builder
	script.WriteString("set --")
	for _, arg := range []string{service, binary, backup, statusPath, operation, candidate, probe, panelRecoveryUnit(service)} {
		script.WriteString(" '" + strings.ReplaceAll(arg, "'", `'"'"'`) + "'")
	}
	script.WriteString("\n")
	script.WriteString(verifiedBinaryRestartScript())
	if err := os.WriteFile(worker, []byte(script.String()), 0600); err != nil {
		return fmt.Errorf("stage panel activation worker: %w", err)
	}
	args := []string{"--quiet", "--unit", unit, "--description=X-port verified update", "--on-active=" + delay.String(),
		"--timer-property=AccuracySec=1s", "--property=RuntimeMaxSec=2min",
		"--property=Restart=on-failure", "--property=RestartSec=2s",
		"--property=RestartPreventExitStatus=3", "--property=StartLimitIntervalSec=10min",
		"--property=StartLimitBurst=4", "/bin/sh", worker}
	out, err := exec.CommandContext(ctx, "systemd-run", args...).CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("schedule verified restart %s: %w: %s", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

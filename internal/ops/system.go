package ops

import (
	"context"
	"errors"
	"fmt"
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
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsRune(path, '\x00')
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
	out, err := exec.CommandContext(ctx, "journalctl", "-u", service, "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso").CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("journalctl %s: %w: %s", service, err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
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
	return `service="$1"; bin="$2"; bak="$3"; status_path="$4"; operation="$5"; candidate="$6";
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
  # A previous rollback can leave .previous already linked to the live
  # inode. GNU mv refuses a same-inode move; reuse the verified backup.
  if [ ! "$bak" -ef "$dir/expected" ]; then
    rm -f -- "$dir/previous.tmp"
    ln -- "$dir/expected" "$dir/previous.tmp" &&
      mv -fT -- "$dir/previous.tmp" "$bak" || exit 1
  fi
  sync -f -- "$bak" || exit 1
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
func SchedulePanelActivation(service, binary, candidate string, delay time.Duration, statusPath, operation string) error {
	parent := filepath.Dir(candidate)
	if !validManagedPath(candidate) || filepath.Base(candidate) != "candidate" ||
		!strings.HasPrefix(filepath.Base(parent), ".xport-stage-") || filepath.Dir(parent) != filepath.Dir(binary) {
		return errors.New("invalid staged binary path")
	}
	backup := binary + ".previous"
	if statusPath != "" && (!validManagedPath(statusPath) || operation == "") {
		return errors.New("invalid update outcome destination")
	}
	if !validSystemdUnit(service) {
		return errors.New("invalid service name")
	}
	if !validManagedPath(binary) || !validManagedPath(backup) {
		return errors.New("invalid binary or backup path")
	}
	if delay < time.Second {
		delay = time.Second
	}
	unit := "xport-self-update-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// The shell program is constant; service/binary/backup are positional arguments,
	// never interpolated into shell source, and are validated above.
	// With a transient unit, systemd expands dollar expressions before /bin/sh
	// sees them. Escape the entire argument vector, including positional paths.
	args := []string{"--quiet", "--unit", unit, "--description=X-port verified update", "--on-active=" + delay.String(), "--timer-property=AccuracySec=1s", "--property=RuntimeMaxSec=2min", "--property=Restart=on-failure", "--property=RestartSec=2s", "--property=RestartPreventExitStatus=3", "--property=StartLimitIntervalSec=10min", "--property=StartLimitBurst=4", "/bin/sh", "-c"}
	for _, arg := range []string{verifiedBinaryRestartScript(), "xport-self-update", service, binary, backup, statusPath, operation, candidate} {
		args = append(args, strings.ReplaceAll(arg, "$", "$$"))
	}
	out, err := exec.CommandContext(ctx, "systemd-run", args...).CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("schedule verified restart %s: %w: %s", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

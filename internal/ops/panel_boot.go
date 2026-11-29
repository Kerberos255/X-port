package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const recoveryDropIn = "90-xport-upgrade-recovery.conf"

func panelRecoveryUnit(service string) string {
	return strings.TrimSuffix(service, ".service") + "-upgrade-recovery.service"
}

// stagePanelBootRecovery leaves all host configuration untouched. The
// independent supervisor installs the two unit files before it can swap code.
func stagePanelBootRecovery(service, binary, dir string) error {
	script := binary + ".update-recovery"
	recovery := panelRecoveryUnit(service)
	// ExecStart passes the literal, normalized paths without shell expansion.
	quote := func(s string) string {
		s = strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%").Replace(s)
		return "\"" + s + "\""
	}
	unit := fmt.Sprintf("[Unit]\nDescription=Recover interrupted X-port binary activation\nBefore=%s\n[Service]\nType=oneshot\nExecStart=:/bin/sh %s %s\nTimeoutStartSec=40s\n", service, quote(script), quote(binary))
	dropin := fmt.Sprintf("[Unit]\nRequires=%s\nAfter=%s\n", recovery, recovery)
	for name, content := range map[string]string{"boot-script": panelBootRecoveryScript(), "boot-unit": unit, "boot-dropin": dropin} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			return err
		}
	}
	return nil
}

// The same-boot worker owns its stage and the update lock; a panel restart it
// requests must never wait for that same lock. On a later boot only the durable
// journal can decide which executable must be restored.
func panelBootRecoveryScript() string {
	return `#!/bin/sh
set -eu
bin="$1"
boot="$(cat /proc/sys/kernel/random/boot_id)"
[ -n "$boot" ]
for dir in "${bin%/*}"/.xport-stage-*; do
  case "$dir" in *.finished) continue ;; esac
  [ -d "$dir" ] && [ -f "$dir/activating" ] && [ -f "$dir/boot-id" ] && [ -f "$dir/target-path" ] || continue
  [ "$(cat -- "$dir/target-path")" = "$bin" ] || continue
  [ "$(cat -- "$dir/boot-id")" != "$boot" ] || continue
  (
    flock -x -w 30 9
    [ -d "$dir" ] || exit 0
    if [ -f "$dir/outcome" ]; then
      outcome=$(cat -- "$dir/outcome")
    else
      [ -f "$dir/expected" ] || exit 1
      if [ "$bin" -ef "$dir/activated-binary" ]; then
        rm -f -- "$dir/boot-restore.tmp"
        ln -- "$dir/expected" "$dir/boot-restore.tmp"
        mv -fT -- "$dir/boot-restore.tmp" "$bin"
        sync -f -- "$bin"
      elif [ ! "$bin" -ef "$dir/expected" ]; then
        # A separate, later installation replaced the binary. Never overwrite it.
        exit 0
      fi
      outcome=rolled_back
    fi
    if [ -s "$dir/result-path" ]; then
      status=$(cat -- "$dir/result-path")
      operation=$(cat -- "$dir/result-operation")
      # The executable is now safe. Keep the journal for another attempt, but
      # never make a UI status-file error a prerequisite for starting it.
      if ! (
        # Do not overwrite the outcome of a newer operation when replaying an
        # older journal whose status directory was unavailable.
        if [ -f "$status" ] && IFS= read -r current < "$status" &&
           [ -n "$current" ] && [ "$current" != "$operation" ]; then
          exit 0
        fi
        tmp=$(mktemp -- "$status.XXXXXX") || exit 1
        trap 'rm -f -- "$tmp"' 0
        printf '%s\n%s\n' "$operation" "$outcome" > "$tmp" &&
          mv -fT -- "$tmp" "$status" && sync -f -- "$status"
      ); then
        echo "X-port executable recovered; could not write update outcome" >&2
        exit 0
      fi
    fi
    mv -T -- "$dir" "$dir.finished"
    sync -f -- "${bin%/*}"
    rm -rf -- "$dir.finished"
  ) 9>"$bin.update.lock"
done
`
}

// PanelRecoveryFiles identifies only files created for the named panel unit.
func PanelRecoveryFiles(service, binary string) []string {
	return []string{
		filepath.Join("/etc/systemd/system", service+".d", recoveryDropIn),
		filepath.Join("/etc/systemd/system", panelRecoveryUnit(service)),
		binary + ".update-recovery",
		binary + ".update.lock",
	}
}

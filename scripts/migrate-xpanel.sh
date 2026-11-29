#!/usr/bin/env bash
set -Eeuo pipefail
[[ ${EUID:-$(id -u)} -eq 0 ]] || { echo "Run as root." >&2; exit 1; }

XPORT_BIN="${XPORT_BIN:-/usr/local/bin/xport}"
DATA_DIR="${XPORT_DATA_DIR:-/etc/x-port}"
SOURCE_DB="${1:-/etc/x-ui/x-ui.db}"
SOURCE_CONFIG="${XPORT_SOURCE_CONFIG:-/usr/local/x-ui/bin/config.json}"
XRAY_BIN="${XPORT_XRAY_BIN:-/usr/local/x-port/bin/xray}"
DEST_CONFIG="$DATA_DIR/xray/config.json"
OLD_SERVICE="${XPORT_OLD_SERVICE:-x-ui.service}"
STAMP="$(date +%Y%m%d-%H%M%S)"
BACKUP="$DATA_DIR/backups/xpanel-$STAMP"
UNIT_STATE_FILE="$BACKUP/old-unit-states.tsv"
XPORT_DB="$DATA_DIR/xport.db"
MIGRATE_GLOBAL_ARGS=()
[[ -f "$SOURCE_CONFIG" ]] && MIGRATE_GLOBAL_ARGS+=(--source-config "$SOURCE_CONFIG")

CUTOVER_OK=0
ROLLBACK_STARTED=0
DEST_STOP_ATTEMPTED=0
DEST_MUTATED=0
OLD_TOUCHED=0
XPORT_DB_EXISTED=0
XPORT_WAL_EXISTED=0
XPORT_CONFIG_EXISTED=0
XPORT_PANEL_WAS_ACTIVE=0
XPORT_XRAY_WAS_ACTIVE=0

[[ -x "$XPORT_BIN" ]] || { echo "Missing $XPORT_BIN. Run install.sh first." >&2; exit 1; }
[[ -x "$XRAY_BIN" ]] || { echo "Missing $XRAY_BIN. Run install.sh first." >&2; exit 1; }
[[ -f "$SOURCE_DB" ]] || { echo "Source database not found: $SOURCE_DB" >&2; exit 1; }
command -v systemctl >/dev/null || { echo "systemd is required for guarded migration." >&2; exit 1; }


unit_status() {
  local unit="$1" state
  state="$(systemctl show --property=LoadState --property=ActiveState "$unit")" || {
    echo "Cannot inspect systemd unit: $unit" >&2
    return 1
  }
  local load active
  load="$(sed -n 's/^LoadState=//p' <<<"$state")"
  active="$(sed -n 's/^ActiveState=//p' <<<"$state")"
  case "$load:$active" in
    not-found:inactive) printf '%s\n' absent ;;
    loaded:active|loaded:inactive|loaded:failed|masked:inactive|masked:failed) printf '%s\n' "$active" ;;
    *) echo "Unit is not in a recognized stable state: $unit ($load/$active)" >&2; return 1 ;;
  esac
}

stop_destination() {
  local unit state
  for unit in xport.service xport-xray.service; do
    state="$(unit_status "$unit")" || return 1
    if [[ "$state" != absent ]]; then
      systemctl stop "$unit" || { echo "Unable to stop $unit; destination files were not replaced." >&2; return 1; }
    fi
  done
  assert_destination_quiet
}

assert_destination_quiet() {
  local unit state
  for unit in xport.service xport-xray.service; do
    state="$(unit_status "$unit")" || return 1
    case "$state" in inactive|failed|absent) ;; *) echo "$unit is still active; refusing to replace destination files." >&2; return 1;; esac
  done
}

verify_active_unit() {
  local unit="$1" state
  for _ in {1..10}; do
    state="$(unit_status "$unit")" || return 1
    [[ "$state" == active ]] && return 0
    sleep 0.5
  done
  echo "Expected service did not become active: $unit" >&2
  return 1
}

restore_destination_units() {
  local rc=0
  if [[ $XPORT_XRAY_WAS_ACTIVE -eq 1 ]]; then
    systemctl start xport-xray.service && verify_active_unit xport-xray.service || rc=1
  fi
  if [[ $XPORT_PANEL_WAS_ACTIVE -eq 1 ]]; then
    systemctl start xport.service && verify_active_unit xport.service || rc=1
  fi
  return "$rc"
}

collect_old_units() {
  local units
  units="$(systemctl list-unit-files --type=service --all --no-legend --no-pager)" || return 1
  printf '%s\n' "$units"
  units="$(systemctl list-unit-files --type=timer --all --no-legend --no-pager)" || return 1
  printf '%s\n' "$units"
}

preflight_candidate() {
  local tmp candidate
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/xport-migration-preflight.XXXXXX")"
  candidate="$tmp/xray.json"
  echo "=== Candidate validation while old X-Panel stays online ==="
  if ! "$XPORT_BIN" migrate --data "$tmp" --from "$SOURCE_DB" "${MIGRATE_GLOBAL_ARGS[@]}" --apply >/dev/null; then
    rm -rf "$tmp"
    echo "Candidate migration preflight failed. Old X-Panel was not touched." >&2
    return 1
  fi
  if ! "$XPORT_BIN" render --data "$tmp" --output "$candidate"; then
    rm -rf "$tmp"
    echo "Candidate render preflight failed. Old X-Panel was not touched." >&2
    return 1
  fi
  if ! "$XRAY_BIN" run -test -config "$candidate"; then
    rm -rf "$tmp"
    echo "Candidate Xray validation failed. Old X-Panel was not touched." >&2
    return 1
  fi
  rm -rf "$tmp"
  echo "Candidate validation passed; old X-Panel is still online."
}

record_unit_states() {
  : > "$UNIT_STATE_FILE"
  local units unit enabled active old_status
  units="$(collect_old_units)" || return 1
  units="$(awk '{print $1}' <<<"$units" | grep -Evi '^xport(-xray)?\.(service|timer)$' \
    | grep -Ei '(^|[-_.])(x-ui|xui|x-panel|xpanel)([-_.]|$)' | sort -u || true)"
  old_status="$(unit_status "$OLD_SERVICE")" || return 1
  if ! grep -Fxq "$OLD_SERVICE" <<<"$units" && [[ "$old_status" != absent ]]; then
    units="${units}${units:+$'\n'}$OLD_SERVICE"
  fi
  while IFS= read -r unit; do
    [[ -n "$unit" ]] || continue
    enabled="$(systemctl is-enabled "$unit" 2>/dev/null || true)"
    active="$(unit_status "$unit")" || return 1
    printf '%s\t%s\t%s\n' "$unit" "${enabled:-unknown}" "${active:-unknown}" >> "$UNIT_STATE_FILE"
  done <<<"$units"
}

quiesce_old_stack() {
  local unit
  echo "Suppressing old X-Panel services/timers with reversible runtime masks..."
  while IFS=$'\t' read -r unit _ _; do
    [[ -n "$unit" ]] || continue
    systemctl mask --runtime "$unit" >/dev/null 2>&1 || {
      echo "Unable to runtime-mask old related unit: $unit" >&2
      return 1
    }
    systemctl stop "$unit" >/dev/null 2>&1 || {
      echo "Unable to stop old related unit: $unit" >&2
      return 1
    }
  done < "$UNIT_STATE_FILE"
}

assert_old_quiet() {
  local i unit state
  for i in 1 2 3; do
    while IFS=$'\t' read -r unit _ _; do
      [[ -n "$unit" ]] || continue
      state="$(unit_status "$unit")" || return 1
      if [[ "$state" == active ]]; then
        echo "Old service restarted while migration guard is active: $unit" >&2
        return 1
      fi
    done < "$UNIT_STATE_FILE"
    if pgrep -af '/usr/local/x-ui/(x-ui|bin/xray)' >/dev/null 2>&1; then
      echo "Detected a live X-Panel/Xray process after shutdown. A non-systemd watchdog may be restarting it:" >&2
      pgrep -af '/usr/local/x-ui/(x-ui|bin/xray)' >&2 || true
      return 1
    fi
    sleep 0.5
  done
}

restore_unit_states() {
  local unit enabled active rc=0
  [[ -f "$UNIT_STATE_FILE" ]] || return 1
  while IFS=$'\t' read -r unit enabled active; do
    [[ -n "$unit" ]] || continue
    systemctl unmask --runtime "$unit" >/dev/null || rc=1
    case "$enabled" in
      masked-runtime) systemctl mask --runtime "$unit" >/dev/null || rc=1 ;;
      enabled) systemctl enable "$unit" >/dev/null || rc=1 ;;
      enabled-runtime) systemctl enable --runtime "$unit" >/dev/null || rc=1 ;;
      disabled) systemctl disable "$unit" >/dev/null || rc=1 ;;
    esac
  done < "$UNIT_STATE_FILE"
  systemctl daemon-reload || rc=1
  while IFS=$'\t' read -r unit enabled active; do
    [[ "$active" == active ]] || continue
    systemctl start "$unit" && verify_active_unit "$unit" || rc=1
  done < "$UNIT_STATE_FILE"
  return "$rc"
}

finalize_old_units() {
  local unit enabled
  while IFS=$'\t' read -r unit enabled _; do
    case "$enabled" in
      enabled) systemctl disable "$unit" >/dev/null || return 1 ;;
      enabled-runtime) systemctl disable --runtime "$unit" >/dev/null || return 1 ;;
    esac
  done < "$UNIT_STATE_FILE"
}

restore_xport_snapshot() {
  [[ -f "$BACKUP/.destination-snapshot-complete" ]] || { echo "Destination snapshot is incomplete." >&2; return 1; }
  if [[ $XPORT_DB_EXISTED -eq 1 && ! -f "$BACKUP/xport-before.db" ]] ||
     [[ $XPORT_WAL_EXISTED -eq 1 && ! -f "$BACKUP/xport-before.db-wal" ]] ||
     [[ $XPORT_CONFIG_EXISTED -eq 1 && ! -f "$BACKUP/xport-config-before.json" ]]; then
    echo "Destination snapshot files are missing." >&2
    return 1
  fi
  stop_destination || return 1
  rm -f "$XPORT_DB" "$XPORT_DB-wal" "$XPORT_DB-shm" || return 1
  if [[ $XPORT_DB_EXISTED -eq 1 ]]; then
    cp -a "$BACKUP/xport-before.db" "$XPORT_DB" || return 1
    if [[ $XPORT_WAL_EXISTED -eq 1 ]]; then cp -a "$BACKUP/xport-before.db-wal" "$XPORT_DB-wal" || return 1; fi
  fi
  rm -f "$DEST_CONFIG" || return 1
  if [[ $XPORT_CONFIG_EXISTED -eq 1 ]]; then cp -a "$BACKUP/xport-config-before.json" "$DEST_CONFIG" || return 1; fi
}

rollback() {
  local rc="${1:-1}" restored=0
  [[ $ROLLBACK_STARTED -eq 0 ]] || exit "$rc"
  ROLLBACK_STARTED=1
  trap - ERR INT TERM
  echo "Migration failed; restoring pre-migration state..." >&2
  if [[ $DEST_MUTATED -eq 1 ]]; then restore_xport_snapshot || restored=1; fi
  # Do not start either stack over a failed file restore.
  if [[ $restored -eq 0 ]]; then
    if [[ $OLD_TOUCHED -eq 1 ]]; then restore_unit_states || restored=1; fi
    if [[ $DEST_STOP_ATTEMPTED -eq 1 ]]; then restore_destination_units || restored=1; fi
  fi
  if [[ $restored -eq 0 ]]; then echo "Rollback verified: original service state restored." >&2
  else echo "WARNING: automatic rollback needs manual attention. Backup: $BACKUP" >&2; fi
  exit "$rc"
}

rollback_on_error() { local rc=$?; [[ $CUTOVER_OK -eq 1 ]] || rollback "$rc"; exit "$rc"; }

echo "=== X-port migration dry-run ==="
"$XPORT_BIN" migrate --data "$DATA_DIR" --from "$SOURCE_DB" "${MIGRATE_GLOBAL_ARGS[@]}"
echo
preflight_candidate
echo
read -r -p "Continue with backup and guarded cutover? [y/N] " answer
[[ "$answer" =~ ^[Yy]$ ]] || { echo "Cancelled. Nothing changed."; exit 0; }

install -d -m 0750 "$DATA_DIR/backups" "$DATA_DIR/xray"
# Reject same-second collisions rather than using stale snapshot files.
mkdir -m 0700 "$BACKUP"
panel_status="$(unit_status xport.service)"
xray_status="$(unit_status xport-xray.service)"
[[ "$panel_status" == active ]] && XPORT_PANEL_WAS_ACTIVE=1 || true
[[ "$xray_status" == active ]] && XPORT_XRAY_WAS_ACTIVE=1 || true
record_unit_states

trap rollback_on_error ERR
trap 'rollback 130' INT TERM

DEST_STOP_ATTEMPTED=1
stop_destination
# With writers stopped, SQLite's main file and any WAL are one stable
# generation. SHM is a transient index and is rebuilt by SQLite.
if [[ -f "$XPORT_DB" ]]; then
  XPORT_DB_EXISTED=1
  cp -a "$XPORT_DB" "$BACKUP/xport-before.db"
  if [[ -f "$XPORT_DB-wal" ]]; then
    XPORT_WAL_EXISTED=1
    cp -a "$XPORT_DB-wal" "$BACKUP/xport-before.db-wal"
  fi
fi
if [[ -f "$DEST_CONFIG" ]]; then
  XPORT_CONFIG_EXISTED=1
  cp -a "$DEST_CONFIG" "$BACKUP/xport-config-before.json"
fi
touch "$BACKUP/.destination-snapshot-complete"
# Publish recovery before touching the old stack or replacing destination data.
{
  printf '%s\n' '#!/usr/bin/env bash' 'set -Eeuo pipefail'
  for name in BACKUP DEST_CONFIG XPORT_DB UNIT_STATE_FILE XPORT_DB_EXISTED XPORT_WAL_EXISTED XPORT_CONFIG_EXISTED XPORT_PANEL_WAS_ACTIVE XPORT_XRAY_WAS_ACTIVE; do
    printf '%s=%q\n' "$name" "${!name}"
  done
  declare -f unit_status assert_destination_quiet stop_destination verify_active_unit restore_destination_units restore_unit_states restore_xport_snapshot
  cat <<'ROLLBACK'
restore_xport_snapshot || { echo "Rollback stopped before service recovery; inspect the snapshot." >&2; exit 1; }
result=0
restore_unit_states || result=1
restore_destination_units || result=1
if [[ $result -ne 0 ]]; then echo "Snapshot restored, but service recovery needs manual attention." >&2; exit 1; fi
echo "Rollback verified: original service state restored."
ROLLBACK
} > "$BACKUP/.rollback.tmp"
chmod 0700 "$BACKUP/.rollback.tmp"
mv -fT "$BACKUP/.rollback.tmp" "$BACKUP/rollback.sh"
sync -f "$BACKUP"
printf 'Recovery script ready: %s\n' "$BACKUP/rollback.sh"
OLD_TOUCHED=1
quiesce_old_stack
assert_old_quiet

cp -a "$SOURCE_DB" "$BACKUP/"
[[ -f "$SOURCE_DB-wal" ]] && cp -a "$SOURCE_DB-wal" "$BACKUP/"
[[ -f "$SOURCE_DB-shm" ]] && cp -a "$SOURCE_DB-shm" "$BACKUP/"
[[ -f "$SOURCE_CONFIG" ]] && cp -a "$SOURCE_CONFIG" "$BACKUP/xray-config.json"

assert_destination_quiet
DEST_MUTATED=1
"$XPORT_BIN" migrate --data "$DATA_DIR" --from "$SOURCE_DB" "${MIGRATE_GLOBAL_ARGS[@]}" --apply
"$XPORT_BIN" render --data "$DATA_DIR" --output "$DEST_CONFIG"
"$XRAY_BIN" run -test -config "$DEST_CONFIG"
assert_old_quiet

systemctl restart xport-xray.service
sleep 0.5
systemctl is-active --quiet xport-xray.service
systemctl restart xport.service
systemctl is-active --quiet xport.service
finalize_old_units

CUTOVER_OK=1
trap - ERR INT TERM

echo "Migration complete. Backup: $BACKUP"
echo "Old X-Panel files were not deleted. Related old systemd units are disabled and runtime-masked until reboot."
echo "Snapshot rollback: $BACKUP/rollback.sh"

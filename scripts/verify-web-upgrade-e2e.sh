#!/usr/bin/env bash
set -Eeuo pipefail

# Ephemeral GitHub runner test: v0.2.8 tag -> test-built v0.2.9, followed by
# an invalid candidate and the real systemd external restart/rollback supervisor.
# The local httptest server replaces the GitHub release API only inside this test.
ROOT="$(pwd)"
TMP="$(mktemp -d -t xport-web-upgrade-ci.XXXXXXXX)"
UNIT="xport-ci-web-upgrade-$(date +%s)-$$"
cleanup() {
  rc=$?
  if [[ "$rc" != 0 ]]; then
    sudo systemctl list-units 'xport-self-update-*' --all --no-pager >&2 || true
    sudo journalctl --no-pager -n 100 -u 'xport-self-update-*.service' >&2 || true
  fi
  sudo systemctl stop "$UNIT.service" >/dev/null 2>&1 || true
  sudo systemctl reset-failed "$UNIT.service" >/dev/null 2>&1 || true
  sudo rm -f -- "/etc/systemd/system/$UNIT.service" "/etc/systemd/system/$UNIT-upgrade-recovery.service" "/etc/systemd/system/$UNIT.service.d/90-xport-upgrade-recovery.conf"
  sudo rmdir -- "/etc/systemd/system/$UNIT.service.d" 2>/dev/null || true
  sudo systemctl daemon-reload
  git worktree remove --force "$TMP/old-src" >/dev/null 2>&1 || true
  sudo rm -rf -- "$TMP"
}
trap cleanup EXIT

echo "[upgrade] Build actual X-port v0.2.8 tag in isolated worktree"
git worktree add --quiet --detach "$TMP/old-src" v0.2.8
mkdir -p "$TMP/live" "$TMP/data"
CGO_ENABLED=0 go -C "$TMP/old-src" build -trimpath -o "$TMP/live/xport" ./cmd/xport
[[ "$("$TMP/live/xport" version)" == 0.2.8 ]] || { echo "wrong old binary" >&2; exit 1; }
echo "[upgrade] Build candidate with version overlay (working tree unchanged)"
printf 'package buildinfo\nconst Current = "0.2.9"\n' > "$TMP/test-version.go"
python3 - "$ROOT/internal/buildinfo/version.go" "$TMP/test-version.go" "$TMP/overlay.json" <<'PY'
import json,sys,os
with open(sys.argv[3],"w",encoding="utf-8") as f:
    json.dump({"Replace":{os.path.abspath(sys.argv[1]):os.path.abspath(sys.argv[2])}},f)
PY
CGO_ENABLED=0 go build -overlay "$TMP/overlay.json" -trimpath -o "$TMP/candidate" ./cmd/xport
[[ "$("$TMP/candidate" version)" == 0.2.9 ]] || { echo "test overlay failed" >&2; exit 1; }
CGO_ENABLED=0 go build -trimpath -o "$TMP/upgrade-harness" ./scripts/testdata/upgrade_harness.go

PORT="$(python3 - <<'PY'
import socket
with socket.socket() as s:
    s.bind(("127.0.0.1",0))
    print(s.getsockname()[1])
PY
)"
export XPORT_UPGRADE_TEST_PASSWORD
XPORT_UPGRADE_TEST_PASSWORD="$(openssl rand -hex 20)"
printf '%s\n' "$XPORT_UPGRADE_TEST_PASSWORD" | sudo "$TMP/live/xport" init \
  --data "$TMP/data" --admin-user ci-admin --listen "127.0.0.1:$PORT"

echo "[upgrade] Start the old binary with old AF_NETLINK-restricted systemd sandbox"
# A real installation has a persistent main unit; a transient unit is
# garbage-collected when stopped and cannot test the subsequent cold start.
cat <<UNITFILE | sudo tee "/etc/systemd/system/$UNIT.service" >/dev/null
[Unit]
Description=X-port isolated upgrade acceptance test
[Service]
Type=exec
NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=$TMP/data
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
ExecStart=$TMP/live/xport serve --data $TMP/data --listen 127.0.0.1:$PORT
UNITFILE
sudo systemctl daemon-reload
sudo systemctl start "$UNIT.service"
health(){
  curl -fsS --max-time 3 "http://127.0.0.1:$PORT/" >/dev/null 2>&1
}
for _ in $(seq 1 80); do
  if health; then break; fi
  sleep .25
done
health || { echo "old Web service failed startup" >&2; sudo systemctl status "$UNIT.service" --no-pager >&2 || true; sudo journalctl -u "$UNIT.service" -n 40 --no-pager >&2 || true; exit 1; }
[[ "$(sudo systemctl show "$UNIT.service" -p RestrictAddressFamilies --value)" != *AF_NETLINK* ]] || exit 1

status="$TMP/update.result"
probe_url="http://127.0.0.1:$PORT/api/xport/version"
outcome() { sudo sed -n '2p' "$status" 2>/dev/null; }
wait_outcome() {
  local expected="$1"
  for _ in $(seq 1 100); do
    if [[ "$(outcome)" == "$expected" ]]; then return 0; fi
    sleep .5
  done
  echo "Expected $expected, got $(outcome)" >&2
  return 1
}
echo "[upgrade] Interrupt after supervisor scheduling, before the activation commit"
interrupted=0
sudo "$TMP/upgrade-harness" 0.2.8 0.2.9 "$TMP/live/xport" "$TMP/candidate" "$UNIT.service" "$status" interrupt "$probe_url" || interrupted=$?
[[ "$interrupted" == 42 ]]
wait_outcome rolled_back
[[ "$("$TMP/live/xport" version)" == 0.2.8 ]]
health
[[ ! -e "$TMP/live/xport.previous" ]]

echo "[upgrade] Stage verified candidate and schedule real external systemd restart"
sudo "$TMP/upgrade-harness" 0.2.8 0.2.9 "$TMP/live/xport" "$TMP/candidate" "$UNIT.service" "$status" arm "$probe_url"
updated=0
for _ in $(seq 1 80); do
  if [[ "$("$TMP/live/xport" version)" == 0.2.9 ]] && health && sudo systemctl is-active --quiet "$UNIT.service"; then
    updated=1
    break
  fi
  sleep .5
done
[[ "$updated" == 1 ]] || { echo "updated X-port did not become healthy" >&2; exit 1; }
# Do not confuse the binary swap with completed health validation.
wait_outcome updated
health
[[ "$("$TMP/live/xport" version)" == 0.2.9 ]]
[[ "$(sudo systemctl show "$UNIT.service" -p RestrictAddressFamilies --value)" != *AF_NETLINK* ]] || exit 1
payload="$(python3 - <<'PY'
import json,os
print(json.dumps({"username":"ci-admin","password":os.environ["XPORT_UPGRADE_TEST_PASSWORD"]}))
PY
)"
curl -fsS -c "$TMP/cookie" -H 'Content-Type: application/json' \
  --data "$payload" "http://127.0.0.1:$PORT/api/login" >/dev/null
curl -fsS -b "$TMP/cookie" \
  "http://127.0.0.1:$PORT/api/firewall" > "$TMP/after-upgrade.json"
python3 - "$TMP/after-upgrade.json" <<'PY'
import json,sys
with open(sys.argv[1],encoding="utf-8") as f: d=json.load(f)
assert "rules" in d and "writable" in d,d
print("Real old-unit binary upgrade: new firewall Web API operational")
PY

echo "[upgrade] Stage deliberately bad candidate to check external rollback"
cat > "$TMP/invalid-candidate" <<'SH'
#!/bin/sh
if [ "$1" = version ]; then echo 0.2.10; exit 0; fi
exit 13
SH
chmod 755 "$TMP/invalid-candidate"
sudo "$TMP/upgrade-harness" 0.2.9 0.2.10 "$TMP/live/xport" "$TMP/invalid-candidate" "$UNIT.service" "$status" arm "$probe_url"
wait_outcome rolled_back
rolled_back=0
for _ in $(seq 1 90); do
  if [[ "$("$TMP/live/xport" version)" == 0.2.9 ]] && health && sudo systemctl is-active --quiet "$UNIT.service"; then
    rolled_back=1
    break
  fi
  sleep .5
done
[[ "$rolled_back" == 1 ]] || { echo "bad candidate did not roll back to healthy binary" >&2; exit 1; }
echo "[upgrade] Bad release binary rolled back successfully; Web service and database remain usable"

echo "[upgrade] Interrupt the active supervisor, check systemd restarts it from its journal"
cat > "$TMP/interrupted-candidate" <<SH
#!/bin/sh
if [ "\$1" = version ]; then echo 0.2.11; exit 0; fi
exec "$TMP/candidate" "\$@"
SH
chmod 755 "$TMP/interrupted-candidate"
sudo "$TMP/upgrade-harness" 0.2.9 0.2.11 "$TMP/live/xport" "$TMP/interrupted-candidate" "$UNIT.service" "$status" arm "$probe_url"
supervisor=""
for _ in $(seq 1 50); do
  if [[ "$("$TMP/live/xport" version)" == 0.2.11 ]]; then
    while read -r unit _; do
      [[ "$unit" == xport-self-update-*.service ]] || continue
      command="$(sudo systemctl show "$unit" -p ExecStart --value)"
      if [[ "$command" == *"$TMP/live/.xport-stage-"* ]]; then
        supervisor="$unit"
        break
      fi
    done < <(sudo systemctl list-units 'xport-self-update-*.service' --type=service --state=running --no-legend --plain)
    [[ -z "$supervisor" ]] || break
  fi
  sleep .1
done
[[ -n "$supervisor" && "$(outcome)" == pending ]] || { echo "Could not locate active disposable supervisor" >&2; exit 1; }
sudo systemctl kill --signal=SIGKILL "$supervisor"
wait_outcome rolled_back
[[ "$("$TMP/live/xport" version)" == 0.2.9 ]]
health
echo "[upgrade] Interrupted supervisor re-entered and recovered the known previous binary"

echo "[upgrade] A running process with no HTTP service must fail readiness"
cat > "$TMP/no-http-candidate" <<'SH'
#!/bin/sh
if [ "$1" = version ]; then echo 0.2.12; exit 0; fi
exec sleep 120
SH
chmod 755 "$TMP/no-http-candidate"
sudo "$TMP/upgrade-harness" 0.2.9 0.2.12 "$TMP/live/xport" "$TMP/no-http-candidate" "$UNIT.service" "$status" arm "$probe_url"
wait_outcome rolled_back
[[ "$("$TMP/live/xport" version)" == 0.2.9 ]]
health
echo "[upgrade] A live PID without HTTP was rolled back"

echo "[upgrade] Replay a closed-over activation journal from an earlier boot"
sudo systemctl stop "$UNIT.service"
stage="$(sudo mktemp -d "$TMP/live/.xport-stage-XXXXXXXX")"
sudo ln "$TMP/live/xport" "$stage/expected"
sudo cp "$TMP/no-http-candidate" "$stage/activated-binary"
sudo ln "$stage/activated-binary" "$TMP/live/reboot-candidate"
sudo mv -fT "$TMP/live/reboot-candidate" "$TMP/live/xport"
printf '%s' old-boot | sudo tee "$stage/boot-id" >/dev/null
printf '%s' "$TMP/live/xport" | sudo tee "$stage/target-path" >/dev/null
printf '%s' "$status" | sudo tee "$stage/result-path" >/dev/null
printf '%s' test-boot-replay | sudo tee "$stage/result-operation" >/dev/null
printf 'test-boot-replay\npending\n' | sudo tee "$status" >/dev/null
sudo touch "$stage/activating"
sudo systemctl start "$UNIT.service"
[[ "$("$TMP/live/xport" version)" == 0.2.9 && "$(outcome)" == rolled_back ]]
[[ "$(sudo sed -n '1p' "$status")" == test-boot-replay ]]
[[ ! -e "$stage" ]]
for _ in $(seq 1 80); do
  if health; then break; fi
  sleep .25
done
health
echo "[upgrade] Real systemd starts the boot-recovered executable (simulated prior boot identifier)"

echo "[upgrade] Recover even if the UI result directory is unavailable at boot"
sudo systemctl stop "$UNIT.service"
stage="$(sudo mktemp -d "$TMP/live/.xport-stage-XXXXXXXX")"
sudo ln "$TMP/live/xport" "$stage/expected"
sudo cp "$TMP/no-http-candidate" "$stage/activated-binary"
sudo ln "$stage/activated-binary" "$TMP/live/reboot-candidate"
sudo mv -fT "$TMP/live/reboot-candidate" "$TMP/live/xport"
deferred="$TMP/unavailable-result-dir/update-result"
printf '%s' old-boot | sudo tee "$stage/boot-id" >/dev/null
printf '%s' "$TMP/live/xport" | sudo tee "$stage/target-path" >/dev/null
printf '%s' "$deferred" | sudo tee "$stage/result-path" >/dev/null
printf '%s' test-deferred-outcome | sudo tee "$stage/result-operation" >/dev/null
sudo touch "$stage/activating"
sudo systemctl start "$UNIT.service"
for _ in $(seq 1 80); do
  if health; then break; fi
  sleep .25
done
health
[[ "$("$TMP/live/xport" version)" == 0.2.9 && ! -e "$deferred" ]]
sudo test -d "$stage"
mkdir -p "$(dirname "$deferred")"
sudo systemctl restart "$UNIT.service"
[[ "$(sudo sed -n '1p' "$deferred")" == test-deferred-outcome ]]
[[ "$(sudo sed -n '2p' "$deferred")" == rolled_back ]]
sudo test ! -e "$stage"

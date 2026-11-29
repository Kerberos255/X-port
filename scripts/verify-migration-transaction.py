#!/usr/bin/env python3
"""Isolate paths and emulate systemctl; exercise the actual migration/rollback shell."""
import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile

SOURCE = Path(__file__).with_name("migrate-xpanel.sh").read_text()


def write_script(path, contents):
    path.write_text(contents)
    path.chmod(0o755)


def exercise(case):
    with tempfile.TemporaryDirectory(prefix="xport-migrate-test-") as tmp:
        root = Path(tmp)
        data = root / "destination ' quoted"
        config = data / "xray/config.json"
        config.parent.mkdir(parents=True)
        config.write_text("original config")
        db = data / "xport.db"
        old = root / "old.db"
        old.write_text("source stub")
        # Keep a committed WAL generation present, with the DB page alone stale.
        conn = sqlite3.connect(db)
        conn.execute("pragma journal_mode=wal")
        conn.execute("create table witness(value integer)")
        conn.execute("insert into witness values(17)")
        conn.commit()
        conn.execute("pragma wal_checkpoint(truncate)")
        conn.execute("update witness set value=41")
        conn.commit()
        original_db = db.read_bytes()
        wal = Path(str(db) + "-wal")
        original_wal = wal.read_bytes()
        conn.close()
        db.write_bytes(original_db)
        wal.write_bytes(original_wal)
        statuses = root / "state"
        statuses.mkdir()
        for unit in ("xport.service", "xport-xray.service", "x-ui.service"):
            (statuses / unit).write_text("active")
        guard = '[[ ${EUID:-$(id -u)} -eq 0 ]] || { echo "Run as root." >&2; exit 1; }'
        assert SOURCE.count(guard) == 1
        # Only bypass the root guard in a temp copy; everything runs under test paths.
        script = root / "migrate"
        write_script(script, SOURCE.replace(guard, ':'))
        fake = root / "bin"
        fake.mkdir()
        write_script(fake / "sleep", "#!/bin/sh\nexit 0\n")
        write_script(fake / "pgrep", "#!/bin/sh\nexit 1\n")
        write_script(fake / "xray", "#!/bin/sh\nexit 0\n")
        write_script(fake / "systemctl", """#!/usr/bin/env bash
set -eu
cmd="$1"; unit="${*: -1}"; file="$FAKE_STATE/$unit"
case "$cmd" in
  list-unit-files) echo 'x-ui.service enabled';;
  show)
    if [[ $FAKE_CASE == query-failure && $unit == xport.service ]]; then exit 1; fi
    printf 'LoadState=loaded\nActiveState=%s\n' "$(cat "$file")";;
  is-active)
    state="$(cat "$file")"; [[ "$2" == --quiet ]] || echo "$state"; [[ $state == active ]];;
  is-enabled) echo enabled;;
  stop)
    if [[ $unit == xport.service && ( $FAKE_CASE == stop-failure || ( $FAKE_CASE == rollback-stop-failure && -f "$FAKE_STATE/mutated" ) ) ]]; then exit 1; fi
    echo inactive >"$file";;
  start|restart)
    if [[ $FAKE_CASE == restart-failure && $cmd == start && $unit == xport-xray.service ]]; then exit 1; fi
    echo active >"$file";;
  cat|mask|unmask|enable|disable|daemon-reload) :;;
  *) echo "Unexpected systemctl $*" >&2; exit 1;;
esac
""")
        write_script(fake / "xport", """#!/usr/bin/env bash
set -eu
cmd="$1"; shift
[[ $1 == --data ]]; data="$2"
if [[ $cmd == render ]]; then
  [[ $3 == --output ]]
  printf 'new config' > "$4"
fi
if [[ $cmd == migrate && $data == "$XPORT_DATA_DIR" && "$*" == *--apply* ]]; then
  [[ "$(cat "$FAKE_STATE/xport.service")" == inactive ]]
  [[ "$(cat "$FAKE_STATE/xport-xray.service")" == inactive ]]
  touch "$FAKE_STATE/mutated"
  printf 'new database' > "$data/xport.db"
  if [[ $FAKE_CASE == hard-interrupt ]]; then kill -KILL "$PPID"; exit 9; fi
  rm -f "$data/xport.db-wal"
  if [[ $FAKE_CASE == restart-failure || $FAKE_CASE == rollback-stop-failure ]]; then exit 9; fi
fi
""")
        env = dict(os.environ, PATH=f"{fake}:{os.environ['PATH']}", XPORT_BIN=str(fake/"xport"),
                   XPORT_XRAY_BIN=str(fake/"xray"), XPORT_DATA_DIR=str(data),
                   XPORT_SOURCE_CONFIG=str(root/"no-source-config"), FAKE_STATE=str(statuses), FAKE_CASE=case)
        run = subprocess.run(["bash", str(script), str(old)], input="y\n", env=env,
                             text=True, capture_output=True, timeout=12)
        output = run.stdout + run.stderr
        snapshot, = (data / "backups").iterdir()
        if case == "hard-interrupt":
            assert run.returncode == -9 and db.read_bytes() == b"new database", output
            assert "Recovery script ready:" in output, output
            rollback = snapshot / "rollback.sh"
            assert rollback.is_file() and os.access(rollback, os.X_OK), output
            env["FAKE_CASE"] = "manual-ok"
            recovered = subprocess.run(["bash", str(rollback)], env=env, capture_output=True, text=True, timeout=10)
            assert recovered.returncode == 0 and "Rollback verified:" in recovered.stdout, recovered.stdout + recovered.stderr
            with sqlite3.connect(db) as restored:
                assert restored.execute("select value from witness").fetchone() == (41,)
            assert config.read_text() == "original config"
        elif case in ("stop-failure", "query-failure"):
            assert run.returncode != 0 and not (snapshot / "xport-before.db").exists(), output
            assert db.read_bytes() == original_db and wal.read_bytes() == original_wal, output
            assert config.read_text() == "original config", output
        elif case == "rollback-stop-failure":
            assert run.returncode != 0 and "manual attention" in output, output
            assert db.read_bytes() == b"new database", output
            assert (snapshot / "xport-before.db-wal").read_bytes() == original_wal
        elif case == "restart-failure":
            assert run.returncode != 0 and "manual attention" in output and "Rollback verified:" not in output, output
            assert db.read_bytes() == original_db and wal.read_bytes() == original_wal, output
            assert config.read_text() == "original config"
        else:
            assert run.returncode == 0 and "Migration complete." in output, output
            rollback = snapshot / "rollback.sh"
            env["FAKE_CASE"] = "stop-failure"
            refuse = subprocess.run(["bash", str(rollback)], env=env, capture_output=True, text=True, timeout=10)
            assert refuse.returncode != 0 and db.read_bytes() == b"new database" and config.read_text() == "new config"
            env["FAKE_CASE"] = "manual-ok"
            good = subprocess.run(["bash", str(rollback)], env=env, capture_output=True, text=True, timeout=10)
            assert good.returncode == 0 and "Rollback verified:" in good.stdout, good.stdout + good.stderr
            with sqlite3.connect(db) as restored:
                assert restored.execute("select value from witness").fetchone() == (41,)
            assert config.read_text() == "original config"
        print(f"migration case passed: {case}")


if __name__ == "__main__":
    for scenario in ("stop-failure", "query-failure", "rollback-stop-failure", "restart-failure", "hard-interrupt", "success"):
        exercise(scenario)

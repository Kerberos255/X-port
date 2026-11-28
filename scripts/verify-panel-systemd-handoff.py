#!/usr/bin/env python3
"""Real systemd handoff test. Run only on a disposable Linux CI runner."""
import hashlib
import http.cookiejar
import http.server
import json
import os
from pathlib import Path
import secrets
import shlex
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parent.parent
UNIT = "xport.service"  # matches the ordinary panel's installed unit name
USER = "ci-admin"
OLD = "0.3.1"
FIRST = "0.3.2"
SECOND = "0.3.3"
BAD = "0.3.4"
BASELINE = "de760d836d6ab4d589bb06ceef42c69a4a085e51"


def run(*args, **kw):
    return subprocess.run(args, check=True, text=True, **kw)


def output(*args):
    return run(*args, stdout=subprocess.PIPE).stdout.strip()


def wait_for(label, check, timeout=40):
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        try:
            result = check()
            if result:
                return result
        except (OSError, ConnectionError) as err:
            last = err
        time.sleep(0.15)
    raise AssertionError(f"{label} timed out; last transport error: {last!r}")


def build(src, fixture, dst, version, release_url):
    extra = src / "internal/server/extra.go"
    source = extra.read_text()
    needle = 'Repo: "Kerberos255/X-port"'
    assert source.count(needle) == 1
    fixture_extra = fixture / (version + "-extra.go")
    fixture_extra.write_text(source.replace(needle, f'ReleasesURL: "{release_url}", ' + needle))
    fixture_version = fixture / (version + "-version.go")
    fixture_version.write_text(f'package buildinfo\nconst Current = "{version}"\n')
    overlay = fixture / (version + "-overlay.json")
    overlay.write_text(json.dumps({"Replace": {
        str(extra): str(fixture_extra),
        str(src / "internal/buildinfo/version.go"): str(fixture_version),
    }}))
    run("go", "-C", str(src), "build", "-trimpath", "-overlay", str(overlay), "-o", str(dst), "./cmd/xport",
        env={**os.environ, "CGO_ENABLED": "0"})
    assert output(str(dst), "version") == version


def verify(root):
    fixture, live, data = (root / name for name in ("fixture", "live", "data"))
    for directory in fixture, live, data:
        directory.mkdir()
    binary = live / "xport"
    published = {}

    class Release(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            version, asset, digest = published["release"]
            if self.path == "/releases":
                body = json.dumps([{"tag_name": "v" + version, "draft": False, "prerelease": False,
                                    "assets": [{"name": "xport-linux-amd64", "size": len(asset),
                                                "url": f"http://127.0.0.1:{self.server.server_port}/asset",
                                                "digest": "sha256:" + digest}]}]).encode()
            elif self.path == "/asset":
                body = asset
            else:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, *_):
            pass

    old_src = root / "old-src"
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Release) as mock:
        threading.Thread(target=mock.serve_forever, daemon=True).start()
        releases = f"http://127.0.0.1:{mock.server_port}/releases"
        try:
            run("git", "worktree", "add", "--detach", str(old_src), BASELINE, cwd=ROOT)
            build(old_src, fixture, binary, OLD, releases)
            for version in FIRST, SECOND:
                build(ROOT, fixture, fixture / version, version, releases)
            bad = f'#!/bin/sh\nif [ "$1" = version ]; then echo {shlex.quote(BAD)}; exit 0; fi\nexit 13\n'
            (fixture / BAD).write_text(bad)

            def offer(version):
                asset = (fixture / version).read_bytes()
                published["release"] = (version, asset, hashlib.sha256(asset).hexdigest())

            password = secrets.token_hex(24)
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", 0))
                port = sock.getsockname()[1]
            base = f"http://127.0.0.1:{port}"
            run("sudo", str(binary), "init", "--data", str(data), "--admin-user", USER,
                "--listen", f"127.0.0.1:{port}", input=password + "\n")

            def client():
                return urllib.request.build_opener(urllib.request.ProxyHandler({}),
                    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

            def request(opener, path, payload=None):
                req = urllib.request.Request(base + "/api/" + path,
                    data=None if payload is None else json.dumps(payload).encode(),
                    headers={"Content-Type": "application/json", "Origin": base})
                try:
                    result = opener.open(req, timeout=5)
                except urllib.error.HTTPError as err:
                    result = err
                with result:
                    return result.code, json.load(result)

            probe = client()

            def version():
                status, result = request(probe, "xport/version")
                assert status == 200, (status, result)
                return result

            def login():
                auth = client()
                status, result = request(auth, "login", {"username": USER, "password": password})
                assert status == 200, (status, result)
                return auth

            def update(auth, target, operation=None):
                offer(target)
                status, result = request(auth, "xport/update", {"operationId": operation} if operation else {})
                assert status == 202 and result["scheduled"], (status, result)
                if operation:
                    assert result["operationId"] == operation, result

            def outcome(operation, expected):
                state = request(probe, f"xport/version?update={operation}")[1]
                return state.get("updateResult") == expected and state

            run("sudo", "systemd-run", "--quiet", "--unit=xport", "--property=Type=exec",
                "--property=NoNewPrivileges=yes", "--property=ProtectSystem=strict", "--property=PrivateTmp=yes",
                f"--property=ReadWritePaths={data} {live}",
                "--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6",
                str(binary), "serve", "--data", str(data), "--xray-service=", "--xray-binary", "/bin/false")
            start = wait_for("release startup", version)
            assert start["version"] == OLD
            initial_auth = login()
            status, metadata = request(initial_auth, "backups", {})
            assert status == 201 and metadata["name"], (status, metadata)
            update(initial_auth, FIRST)
            first = wait_for("released panel upgraded", lambda: (v := version())["version"] == FIRST and v)
            assert first["instance"] != start["instance"]
            # The released version does not expose an operation ID; wait for its
            # actual transient supervisor to finish before exercising our own.
            time.sleep(12)
            assert version() == first
            print("PASS: actual v0.3.1 service upgraded and stayed healthy", flush=True)

            op = secrets.token_hex(16)
            update(login(), SECOND, op)
            second = wait_for("new systemd process", lambda: (v := version())["version"] == SECOND and v)
            assert second["instance"] != first["instance"]
            auth = login()
            assert outcome(op, "pending"), "new process did not expose pending during verification"
            assert request(auth, "accounts")[0] == 200
            status, info = request(auth, "accounts", {})
            assert status == 409 and "pending" in info["error"], (status, info)
            wait_for("verified success", lambda: outcome(op, "updated"))
            status, info = request(auth, "backups", {})
            assert status == 201, (status, info)
            print("PASS: fresh process allowed reads, blocked writes until verified, and reopened mutations", flush=True)

            bad_op = secrets.token_hex(16)
            update(auth, BAD, bad_op)
            restored = wait_for("verified rollback", lambda: outcome(bad_op, "rolled_back"))
            assert restored["version"] == SECOND and restored["instance"] != second["instance"], restored
            assert output(str(binary), "version") == SECOND
            run("sudo", "systemctl", "is-active", "--quiet", UNIT)
            auth = login()
            assert request(auth, "accounts")[0] == 200
            status, existing = request(auth, "backups")
            assert status == 200 and metadata["name"] in json.dumps(existing), (status, existing)
            print("PASS: failed candidate rolled back; original database, login and backup list still work", flush=True)
        finally:
            mock.shutdown()
            subprocess.run(["sudo", "journalctl", "-u", UNIT, "-n", "35", "--no-pager"], check=False)
            subprocess.run(["sudo", "systemctl", "stop", UNIT], check=False)
            subprocess.run(["sudo", "systemctl", "reset-failed", UNIT], check=False, stderr=subprocess.DEVNULL)
            if old_src.exists():
                subprocess.run(["git", "worktree", "remove", "--force", str(old_src)], cwd=ROOT, check=False)
            # init and service legitimately create files as root on the disposable runner.
            subprocess.run(["sudo", "rm", "-rf", "--", str(data), str(live)], check=False)


if __name__ == "__main__":
    assert os.environ.get("GITHUB_ACTIONS") == "true", "disposable GitHub Actions runner required"
    assert subprocess.run(["sudo", "systemctl", "show", "-p", "LoadState", "--value", UNIT],
        text=True, capture_output=True).stdout.strip() == "not-found", "refusing to use an existing panel unit"
    with tempfile.TemporaryDirectory(prefix="panel-systemd-qa-", dir=os.environ["RUNNER_TEMP"]) as work:
        verify(Path(work))

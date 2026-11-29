#!/usr/bin/env python3
"""Verify real REALITY traffic reaches X-port's quota, monthly and lifetime counters."""
import contextlib
import gzip
import http.cookiejar
import json
import pathlib
import re
import socket
import sqlite3
import subprocess as sp
import sys
import tempfile
import time
import urllib.request

PANEL, XRAY = (str(pathlib.Path(p).resolve()) for p in sys.argv[1:3])
HOST = "127.0.0.1"
PASSWORD = "disposable-test-password"
PAYLOAD = b"X-port traffic test payload\n" * 40000


def ports(count):
    with contextlib.ExitStack() as stack:
        sockets = [stack.enter_context(socket.socket()) for _ in range(count)]
        for sock in sockets:
            sock.bind((HOST, 0))
        return [sock.getsockname()[1] for sock in sockets]


def until(fn, seconds=15):
    deadline = time.monotonic() + seconds
    while time.monotonic() < deadline:
        result = fn()
        if result:
            return result
        time.sleep(0.15)
    raise AssertionError("condition not reached before timeout")


def wait_port(port):
    def listening():
        try:
            with socket.create_connection((HOST, port), timeout=0.2):
                return True
        except OSError:
            return False
    until(listening)


def verify(root, stack):
    panel_port, target_port, origin_port, reality_port, api_port, next_api_port, socks_port = ports(7)
    data = root / "data"
    config = root / "server.json"
    cert, key = root / "cert.pem", root / "key.pem"
    (root / "payload").write_bytes(PAYLOAD)

    def start(name, *args):
        output = stack.enter_context((root / f"{name}.log").open("wb"))
        process = sp.Popen(args, stdout=output, stderr=sp.STDOUT)

        def stop():
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(6)
                except sp.TimeoutExpired:
                    process.kill()
                    process.wait()

        stack.callback(stop)
        return stop

    sp.run([PANEL, "init", "--data", str(data)], input=f"{PASSWORD}\n", text=True, check=True)
    # Permit only the disposable HTTP origin. The generated management-API
    # protection remains enabled and production defaults are not changed.
    base = {"outbounds": [{"protocol": "freedom", "tag": "direct", "settings": {
        "finalRules": [{"action": "allow", "network": "tcp", "ip": [HOST + "/32"], "port": str(origin_port)}]
    }}]}
    base["dns"] = {"servers": ["1.1.1.1"]}
    with contextlib.closing(sqlite3.connect(data / "xport.db")) as db, db:
        db.execute("INSERT INTO settings(key,value) VALUES(?,?)", ("xray_global_config", json.dumps(base)))
        db.execute("UPDATE settings SET value=? WHERE key='xray_api_port'", (str(api_port),))
    sp.run(["openssl", "req", "-x509", "-nodes", "-days", "1", "-newkey", "rsa:2048",
            "-subj", "/CN=localhost", "-keyout", str(key), "-out", str(cert)],
           stdout=sp.DEVNULL, stderr=sp.DEVNULL, check=True)
    start("target", "openssl", "s_server", "-tls1_3", "-accept", f"{HOST}:{target_port}",
          "-key", str(key), "-cert", str(cert), "-alpn", "h2,http/1.1", "-www")
    start("http", sys.executable, "-m", "http.server", str(origin_port), "--bind", HOST, "--directory", str(root))

    def start_panel():
        stop = start("panel", PANEL, "serve", "--data", str(data), "--listen", f"{HOST}:{panel_port}",
                     "--xray-binary", XRAY, "--xray-config", str(config),
                     "--xray-service=")
        wait_port(panel_port)
        return stop

    stop_panel = start_panel()
    browser = urllib.request.build_opener(urllib.request.ProxyHandler({}),
                                          urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def api(path, body=None, method=None):
        req = urllib.request.Request(f"http://{HOST}:{panel_port}/api/{path}",
                                    data=None if body is None else json.dumps(body).encode(),
                                    headers={"Content-Type": "application/json"}, method=method)
        with browser.open(req, timeout=5) as result:
            return json.load(result)

    def login():
        api("login", {"username": "admin", "password": PASSWORD})

    login()
    account = api("accounts", {"name": "real-reality", "enabled": True, "port": reality_port,
                  "protocol": "vless", "network": "tcp", "security": "reality",
                  "serverName": "localhost", "dest": f"{HOST}:{target_port}",
                  "quotaBytes": 100 * 1024**2, "monthlyReset": True})
    key_output = sp.check_output([XRAY, "x25519", "-i", account["privateKey"]], text=True)
    public_key = re.search(r"(?m)^(?:Password \(PublicKey\)|Password|PublicKey): (\S+)", key_output)[1]
    client = {"inbounds": [{"listen": HOST, "port": socks_port, "protocol": "socks",
                            "settings": {"auth": "noauth"}}],
              "outbounds": [{"protocol": "vless", "settings": {"vnext": [
                  {"address": HOST, "port": reality_port, "users": [
                      {"id": account["credential"], "flow": account["flow"], "encryption": "none"}]}]},
                  "streamSettings": {"network": "raw", "security": "reality", "realitySettings": {
                      "fingerprint": "chrome", "serverName": "localhost", "password": public_key,
                      "shortId": account["shortId"]
                  }}}]}
    client_file = root / "client.json"
    client_file.write_text(json.dumps(client))
    stop_core = start("xray", XRAY, "run", "-config", str(config))
    start("client", XRAY, "run", "-config", str(client_file))
    for port in (target_port, origin_port, reality_port, api_port, socks_port):
        wait_port(port)

    live_version = sp.check_output([XRAY, "version"], text=True).split()[1]
    overview = api("overview")["system"]
    assert overview["xrayActive"] and overview["xrayVersion"] == live_version, (
        "overview ignored the selected Xray binary or live stats port", overview
    )

    def transfer():
        saved = sp.check_output(["curl", "--noproxy", "", "--socks5-hostname", f"{HOST}:{socks_port}",
                             f"http://{HOST}:{origin_port}/payload", "--max-time", "12", "--fail", "-sS"])
        assert saved == PAYLOAD, "REALITY transfer did not deliver the exact payload"

    transfer()

    def sampled():
        row, = api("accounts")["accounts"]
        return row if row["monthDownBytes"] >= len(PAYLOAD) else False

    row = until(sampled, seconds=17)
    assert row["upBytes"] > 0 and row["monthUpBytes"] == row["upBytes"], row
    assert row["downBytes"] == row["monthDownBytes"], row
    assert row["allTimeBytes"] == row["upBytes"] + row["downBytes"], row
    path = f'accounts/{row["id"]}/traffic'
    history = api(path)
    assert len(history["months"]) == 12 and history["months"][0]["down"] == row["downBytes"], history
    # The core survives a panel-only restart. The panel samples immediately
    # on boot; the old cumulative values must not be recorded again.
    stop_panel()
    stop_panel = start_panel()
    login()
    time.sleep(1)
    same_core, = api("accounts")["accounts"]
    assert same_core["allTimeBytes"] == row["allTimeBytes"], same_core
    assert api(path) == history, "panel-only restart counted the same Xray counters twice"

    # Traffic accumulated since the last poll belongs to the usage before
    # reset; clearing the quota must not discard that history or re-add it.
    transfer()
    api(path + "/reset", {})
    after, = api("accounts")["accounts"]
    assert after["upBytes"] == after["downBytes"] == 0, after
    assert after["monthDownBytes"] >= row["monthDownBytes"] + len(PAYLOAD), after
    history = api(path)
    assert history["months"][0]["down"] == after["monthDownBytes"], history

    # Create a manual archive immediately after real traffic; it must collect
    # counters since the reset instead of relying on the background poll.
    transfer()
    backup = api("backups", {})
    assert backup["trafficFresh"] is True, backup
    with browser.open(f"http://{HOST}:{panel_port}/api/backups/{backup['name']}/download", timeout=5) as result:
        archived = json.loads(gzip.decompress(result.read()))["snapshot"]
    backed_up, = archived["accounts"]
    assert backed_up["allTimeBytes"] >= after["allTimeBytes"] + len(PAYLOAD), backed_up
    archived_month, = archived["monthlyTraffic"]
    assert archived_month["down"] >= after["monthDownBytes"] + len(PAYLOAD), archived_month
    # The global-config apply and the API port change must both settle bytes
    # while they can still query the old core's socket.
    transfer()
    revised_base = {**base, "dns": {"servers": ["9.9.9.9"]}}
    assert api("xray/config", {"config": revised_base}, "PUT")["config"]["dns"] == revised_base["dns"]

    pre_port_change, = api("accounts")["accounts"]
    assert pre_port_change["allTimeBytes"] >= backed_up["allTimeBytes"] + len(PAYLOAD), pre_port_change
    transfer()

    # Move StatsService to a second loopback port without restarting X-port.
    settings = api("settings")
    settings.pop("panelTLS", None)
    settings["xrayApiPort"] = next_api_port
    assert api("settings", settings, "PUT")["xrayApiApplied"]
    settled, = api("accounts")["accounts"]
    assert settled["allTimeBytes"] >= pre_port_change["allTimeBytes"] + len(PAYLOAD), settled
    stop_core()
    stop_core = start("xray-moved", XRAY, "run", "-config", str(config))
    wait_port(next_api_port)
    transfer()
    row = until(lambda: sampled() if api("accounts")["accounts"][0]["monthDownBytes"] > settled["monthDownBytes"] else False, seconds=17)
    assert row["upBytes"] > 0 and row["downBytes"] >= len(PAYLOAD), row
    assert row["monthDownBytes"] - settled["monthDownBytes"] == row["downBytes"] - settled["downBytes"], row
    history = api(path)

    # Both processes restart; nothing can come from the former core's memory.
    stop_panel()
    stop_core()
    stop_core = start("xray", XRAY, "run", "-config", str(config))
    wait_port(next_api_port)
    start_panel()
    login()
    assert api(path) == history, "monthly data did not survive restart"
    persisted, = api("accounts")["accounts"]
    assert persisted["allTimeBytes"] == row["allTimeBytes"], persisted
    # Restore both the old settings and traffic to the already-running panel.
    assert api("backups/" + backup["name"] + "/restore", {})["loginRequired"]
    login()
    restored, = api("accounts")["accounts"]
    assert restored["allTimeBytes"] == backed_up["allTimeBytes"], restored
    assert api("settings")["xrayApiPort"] == api_port
    rendered = json.loads(config.read_text())
    stats_inbound, = (entry for entry in rendered["inbounds"] if entry["tag"] == "api")
    assert stats_inbound["port"] == api_port, rendered
    assert rendered["dns"] == base["dns"], rendered
    stop_core()
    start("xray-restored", XRAY, "run", "-config", str(config))
    wait_port(api_port)
    transfer()
    recorded = until(lambda: sampled() if api("accounts")["accounts"][0]["monthDownBytes"] > restored["monthDownBytes"] else False, seconds=17)
    assert recorded["monthDownBytes"] >= restored["monthDownBytes"] + len(PAYLOAD), recorded
    print("Real VLESS/RAW/REALITY + Vision: quota, history, live port change, restart and backup restore (port, DNS and fresh traffic) OK")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="xport-reality-stats-") as temp, contextlib.ExitStack() as cleanup:
        root = pathlib.Path(temp)
        try:
            verify(root, cleanup)
        except Exception:
            for path in root.glob("*.log"):
                print(path.name, path.read_text(errors="replace"), file=sys.stderr)
            raise

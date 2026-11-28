#!/usr/bin/env python3
"""Exercise both installer entry points without root, networking or systemd."""
import errno
import hashlib
import os
from pathlib import Path
import pty
import selectors
import shlex
import signal
import subprocess
import tempfile
import time

REPO = Path(__file__).resolve().parents[1]
PASSWORD = r"  test-only pass\word  "
PROMPTS = [b"Admin password (minimum 12 characters): ", b"Repeat admin password: "]


def write_script(path, body):
    path.write_text("#!/usr/bin/env bash\nset -euo pipefail\n" + body + "\n")
    path.chmod(0o755)


def without_root_check(original, destination):
    # Leave all other source unchanged. The patched copy uses real install(1)
    # only within our temporary prefix, and our systemctl/curl mocks below.
    lines = original.read_text().splitlines(keepends=True)
    matches = [i for i, line in enumerate(lines) if line.startswith(("if [[ ${EUID", "[[ ${EUID"))]
    assert len(matches) == 1, original
    i = matches[0]
    n = 4 if lines[i].startswith("if ") else 1
    assert n == 1 or lines[i + n - 1].strip() == "fi"
    destination.write_text("".join(lines[:i] + lines[i + n:]))


def run_tty(command, env, answers, prompts=PROMPTS):
    pid, fd = pty.fork()
    if pid == 0:
        os.execvpe("bash", ["bash", "-c", command], env)
    captured = b""
    sent = 0
    offset = 0
    deadline = time.monotonic() + 12
    reaped = False
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(fd, selectors.EVENT_READ)
            while True:
                remaining = deadline - time.monotonic()
                if remaining <= 0 or not selector.select(remaining):
                    raise AssertionError(f"Installer hung or did not prompt: {captured!r}")
                try:
                    data = os.read(fd, 4096)
                except OSError as exc:
                    if exc.errno != errno.EIO:
                        raise
                    break
                if not data:
                    break
                captured += data
                if sent < len(answers):
                    found = captured.find(prompts[sent], offset)
                    if found >= 0:
                        offset = found + len(prompts[sent])
                        answer = answers[sent]
                        os.write(fd, b"\x04" if answer is None else answer.encode() + b"\n")
                        sent += 1
        _, status = os.waitpid(pid, 0)
        reaped = True
        assert sent == len(answers), captured
        return os.waitstatus_to_exitcode(status), captured
    finally:
        os.close(fd)
        if not reaped:
            try:
                os.killpg(pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            os.waitpid(pid, 0)


def check_case(label, entry, answers=(), password=None, error=None, legacy=False):
    with tempfile.TemporaryDirectory(prefix="xport-install-test-") as name:
        root = Path(name)
        mocks = root / "mock"
        fixtures = root / "fixtures"
        scripts = fixtures / "scripts"
        mocks.mkdir()
        scripts.mkdir(parents=True)
        outer = fixtures / "install.sh"
        inner = scripts / "install.sh"
        without_root_check(REPO / "install.sh", outer)
        without_root_check(REPO / "scripts/install.sh", inner)
        (scripts / "migrate-xpanel.sh").write_text("#!/usr/bin/env bash\n")
        if legacy:
            # Older releases read their own stdin, not /dev/tty.
            write_script(inner, '''
read -r -s -p "Admin password (minimum 12 characters): " password
read -r -s -p "Repeat admin password: " confirm
[[ "$password" == "$confirm" && "$password" == 'legacy test credential' ]]
touch "$TEST_ROOT/validated"
''')
        fake_binary = fixtures / "binary"
        write_script(fake_binary, '''
case "$1" in
  init)
    IFS= read -r credential
    [[ "$credential" == "$TEST_PASSWORD" ]]
    touch "$TEST_ROOT/validated"
    ;;
  xray-update) cp /bin/true "$3" ;;
  render|repair) ;;
  *) exit 29 ;;
esac
''')
        (fixtures / "SHA256SUMS").write_text(
            f"{hashlib.sha256(fake_binary.read_bytes()).hexdigest()}  xport-linux-amd64\n"
        )
        write_script(mocks / "uname", 'printf "%s\\n" x86_64')
        write_script(mocks / "systemctl", '[[ "$1" == restart ]]')
        write_script(mocks / "curl", '''
out=
while (($# > 1)); do
  if [[ "$1" == -o ]]; then out="$2"; shift; fi
  shift
done
case "$1" in
  */releases/latest) printf "%s" "https://example.invalid/releases/tag/v0.0.0" ;;
  */xport-linux-amd64) cp "$TEST_FIXTURES/binary" "$out" ;;
  */SHA256SUMS) cp "$TEST_FIXTURES/SHA256SUMS" "$out" ;;
  */scripts/install.sh) cp "$TEST_FIXTURES/scripts/install.sh" "$out" ;;
  */scripts/migrate-xpanel.sh) cp "$TEST_FIXTURES/scripts/migrate-xpanel.sh" "$out" ;;
  *) exit 28 ;;
esac
''')
        env = {k: v for k, v in os.environ.items() if not k.startswith("XPORT_")}
        env.update(
            PATH=f"{mocks}:{os.environ['PATH']}", TEST_ROOT=name, TEST_FIXTURES=str(fixtures),
            TEST_PASSWORD=PASSWORD, XPORT_DATA_DIR=str(root / "data"), XPORT_PREFIX=str(root / "prefix"),
            XPORT_LIB_DIR=str(root / "lib"), XPORT_BIN=str(root / "xport"), XPORT_BINARY=str(fake_binary),
        )
        if password is not None:
            env["XPORT_ADMIN_PASSWORD"] = password
        if entry == "piped":
            cmd = f"set -o pipefail; cat {shlex.quote(str(outer))} | bash"
        elif entry == "outer":
            cmd = f"bash {shlex.quote(str(outer))}"
        else:
            cmd = f"bash {shlex.quote(str(inner))}"
        if answers:
            code, output = run_tty(cmd, env, answers)
            for answer in filter(None, answers):
                assert answer.encode() not in output, "The terminal echoed a password"
        else:
            result = subprocess.run(
                ["bash", "-c", cmd], env=env, stdin=subprocess.DEVNULL,
                stderr=subprocess.STDOUT, stdout=subprocess.PIPE, start_new_session=True, timeout=12,
            )
            code, output = result.returncode, result.stdout
        if error:
            assert code == 1 and error.encode() in output, (label, code, output)
            assert not any((root / p).exists() for p in ("data", "prefix", "lib", "xport", "validated")), label
        else:
            assert code == 0 and (root / "validated").exists(), (label, code, output)
        print(f"PASS: {label}")


if __name__ == "__main__":
    check_case("README pipeline with a terminal", "piped", (PASSWORD, PASSWORD))
    check_case("downloaded bootstrap with a terminal", "outer", (PASSWORD, PASSWORD))
    check_case("direct helper with a terminal", "inner", (PASSWORD, PASSWORD))
    check_case("README pipeline with an older helper", "piped", ("legacy test credential",) * 2, legacy=True)
    check_case("piped bootstrap without a terminal", "piped", error="No controlling terminal")
    check_case("direct helper without a terminal", "inner", error="No controlling terminal")
    check_case("unattended bootstrap supplies a password", "piped", password=PASSWORD)
    check_case("password mismatch before file changes", "inner", (PASSWORD, "different test credential"),
               error="Passwords do not match.")
    check_case("short password before file changes", "inner", password="short",
               error="Password must be at least 12 characters.")
    check_case("canceled password prompt before file changes", "inner", (None,),
               error="Admin password input ended before completion.")

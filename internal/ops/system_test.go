package ops

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestPanelSupervisorActivationRequiresArm(t *testing.T) {
	for _, scenario := range []string{"never-armed", "stale", "activated", "same-inode-backup", "unhealthy", "unhealthy-rollback"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			stage, err := os.MkdirTemp(dir, ".xport-stage-")
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(dir, "xport")
			bak := bin + ".previous"
			candidate := filepath.Join(stage, "candidate")
			status := filepath.Join(dir, "result")
			systemctl := filepath.Join(dir, "systemctl")
			journal := filepath.Join(dir, "restarts")
			writeExecutable(t, bin, "old")
			if err := os.Link(bin, filepath.Join(stage, "expected")); err != nil {
				t.Fatal(err)
			}
			if scenario == "same-inode-backup" {
				if err := os.Link(bin, bak); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "stale" {
				if err := os.Remove(bin); err != nil {
					t.Fatal(err)
				}
				writeExecutable(t, bin, "unrelated-current")
			}
			if scenario == "never-armed" {
				writeExecutable(t, candidate, "new")
			} else {
				writeExecutable(t, candidate+".ready", "new")
			}
			writeExecutable(t, systemctl, "#!/bin/sh\nprintf '%s\\n' \"$1\" >>\"$TEST_JOURNAL\"\n[ \"$1\" != is-active ] || { [ \"$TEST_SCENARIO\" != unhealthy-rollback ] && { [ \"$TEST_SCENARIO\" != unhealthy ] || [ \"$(cat \"$TEST_BINARY\")\" = old ]; }; }\n")
			writeExecutable(t, filepath.Join(dir, "sleep"), "#!/bin/sh\nexit 0\n")
			cmd := exec.Command("/bin/sh", "-c", verifiedBinaryRestartScript(), "xport-self-update", "xport.service", bin, bak, status, "test-operation", candidate)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_BINARY="+bin, "TEST_JOURNAL="+journal, "TEST_SCENARIO="+scenario)
			out, err := cmd.CombinedOutput()
			want, outcome := "old", "rolled_back"
			if scenario == "unhealthy-rollback" {
				outcome = "rollback_failed"
				if err == nil {
					t.Fatal("unhealthy rollback claimed success")
				}
			}
			if scenario == "stale" {
				want = "unrelated-current"
			}
			if scenario == "activated" || scenario == "same-inode-backup" {
				want, outcome = "new", "updated"
				if err != nil {
					t.Fatalf("%v: %s", err, out)
				}
			}
			if got, _ := os.ReadFile(bin); string(got) != want {
				t.Fatalf("binary=%q want %q", got, want)
			}
			if got, _ := os.ReadFile(status); string(got) != "test-operation\n"+outcome+"\n" {
				t.Fatalf("outcome=%q: %v %s", got, err, out)
			}
			if _, err := os.Stat(stage); !os.IsNotExist(err) {
				t.Fatalf("staging not cleaned: %v", err)
			}
			if scenario == "never-armed" || scenario == "stale" {
				if _, err := os.Stat(journal); !os.IsNotExist(err) {
					t.Fatalf("unarmed or stale activation restarted service: %v", err)
				}
			}
		})
	}
}

func TestPanelSupervisorResumesInterruptedActivation(t *testing.T) {
	dir := t.TempDir()
	stage, err := os.MkdirTemp(dir, ".xport-stage-")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "xport")
	bak := bin + ".previous"
	candidate := filepath.Join(stage, "candidate")
	status := filepath.Join(dir, "result")
	writeExecutable(t, bin, "old")
	if err := os.Link(bin, filepath.Join(stage, "expected")); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, candidate+".ready", "new")
	writeExecutable(t, filepath.Join(dir, "sleep"), "#!/bin/sh\nexit 0\n")
	writeExecutable(t, filepath.Join(dir, "systemctl"), `#!/bin/sh
case "$1" in
restart)
  if [ "$(cat "$TEST_BINARY")" = new ]; then
    touch "$TEST_LIMIT"
    kill -KILL "$PPID"
    exit 1
  fi
  [ ! -f "$TEST_LIMIT" ] ;;
show)
  [ ! -f "$TEST_LIMIT" ] || echo start-limit-hit ;;
reset-failed)
  rm -f -- "$TEST_LIMIT"
  touch "$TEST_LIMIT.reset" ;;
is-active)
  [ ! -f "$TEST_LIMIT" ] ;;
esac
`)
	env := append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "TEST_BINARY="+bin, "TEST_LIMIT="+filepath.Join(dir, "limit"))
	run := func() ([]byte, error) {
		cmd := exec.Command("/bin/sh", "-c", verifiedBinaryRestartScript(), "xport-self-update", "xport.service", bin, bak, status, "restart-transaction", candidate)
		cmd.Env = env
		return cmd.CombinedOutput()
	}
	if out, err := run(); err == nil {
		t.Fatalf("interruption not simulated: %s", out)
	}
	if value, _ := os.ReadFile(bin); string(value) != "new" {
		t.Fatalf("candidate not activated: %q", value)
	}
	if _, err := os.Stat(filepath.Join(stage, "activating")); err != nil {
		t.Fatal(err)
	}
	if out, err := run(); err != nil {
		t.Fatalf("re-entry failed: %v\n%s", err, out)
	}
	if value, _ := os.ReadFile(bin); string(value) != "old" {
		t.Fatalf("old binary not restored: %q", value)
	}
	if value, _ := os.ReadFile(status); string(value) != "restart-transaction\nrolled_back\n" {
		t.Fatalf("wrong outcome: %q", value)
	}
	if _, err := os.Stat(filepath.Join(dir, "limit.reset")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stage); !os.IsNotExist(err) {
		t.Fatalf("unexpected leftover journal: %v", err)
	}
}

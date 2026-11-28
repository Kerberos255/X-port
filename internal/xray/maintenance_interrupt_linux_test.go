package xray

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestInterruptedMaintenanceHelper(t *testing.T) {
	dir := os.Getenv("XPORT_INTERRUPTED_TEST_DIR")
	if dir == "" {
		return
	}
	mode := os.Getenv("XPORT_INTERRUPTED_TEST_MODE")
	m, err := lockMaintenance(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	if mode == "copy" {
		if err := m.replace(filepath.Join(dir, "gate"), filepath.Join(dir, "xray"), 0755); err != nil {
			t.Fatal(err)
		}
		t.Fatal("copy fixture did not remain blocked")
	}
	if mode == "previous" {
		bin := filepath.Join(dir, "xray")
		if err := m.replace(filepath.Join(dir, "payload"), bin, 0755); err != nil {
			t.Fatal(err)
		}
		if err := m.keepPrevious(bin); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := m.replace(filepath.Join(dir, "payload"), filepath.Join(dir, "geoip.dat"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "paused"), []byte("ready"), 0600); err != nil {
		t.Fatal(err)
	}
	for {
		time.Sleep(time.Second)
	}
}

func waitMaintenanceFixture(t *testing.T, predicate func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("fixture did not reach the interruption point")
}

func TestInterruptedMaintenanceRestoresAfterProcessDeath(t *testing.T) {
	for _, mode := range []string{"copy", "half GeoData", "previous"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			original := map[string]string{
				"xray": "old core", "xray.previous": "older core",
				"geoip.dat": "old geoip", "geosite.dat": "old geosite",
			}
			for name, content := range original {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "payload"), []byte("replacement"), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "copy" {
				if err := unix.Mkfifo(filepath.Join(dir, "gate"), 0600); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedMaintenanceHelper$")
			cmd.Env = append(os.Environ(), "XPORT_INTERRUPTED_TEST_DIR="+dir, "XPORT_INTERRUPTED_TEST_MODE="+mode)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			})

			var writer int
			if mode == "copy" {
				waitMaintenanceFixture(t, func() bool {
					fd, err := unix.Open(filepath.Join(dir, "gate"), unix.O_WRONLY|unix.O_NONBLOCK, 0)
					if err != nil {
						return false
					}
					writer = fd
					return true
				})
				defer unix.Close(writer)
				got, err := os.ReadFile(filepath.Join(dir, "xray"))
				if err != nil || string(got) != original["xray"] {
					t.Fatalf("live binary absent or changed during copy: %q %v", got, err)
				}
			} else {
				waitMaintenanceFixture(t, func() bool {
					_, err := os.Stat(filepath.Join(dir, "paused"))
					return err == nil
				})
				switched := "geoip.dat"
				if mode == "previous" {
					switched = "xray"
				}
				got, err := os.ReadFile(filepath.Join(dir, switched))
				if err != nil || string(got) != "replacement" {
					t.Fatalf("fixture did not switch expected file: %q %v", got, err)
				}
			}
			if lock, err := lockMaintenance(dir); !errors.Is(err, errMaintenanceBusy) {
				if lock != nil {
					lock.close()
				}
				t.Fatalf("second process was not blocked: %v", err)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err == nil {
				t.Fatal("fixture exited normally instead of being killed")
			}

			u := Updater{BinaryPath: filepath.Join(dir, "xray")}
			if recovered, err := u.RecoverInterruptedMaintenance(); err != nil || !recovered {
				t.Fatalf("startup did not recover interrupted update: %t %v", recovered, err)
			}
			for name, want := range original {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != want {
					t.Errorf("%s: got %q (%v), want %q", name, got, err, want)
				}
			}
			if recovered, err := u.RecoverInterruptedMaintenance(); err != nil || recovered {
				t.Fatalf("finished recovery left an active transaction: %t %v", recovered, err)
			}
		})
	}
}

func TestRecoveryCanRepeatAfterRestoringOneOfTheFiles(t *testing.T) {
	dir := t.TempDir()
	src, bin := filepath.Join(dir, "new"), filepath.Join(dir, "xray")
	for path, content := range map[string]string{src: "new", bin: "old"} {
		if err := os.WriteFile(path, []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	m, err := lockMaintenance(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	if err := m.replace(src, bin, 0755); err != nil {
		t.Fatal(err)
	}
	backup := m.backupFor(bin)
	if err := m.installBackup(backup, bin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("first recovery attempt consumed the only backup: %v", err)
	}
	m.close()
	u := Updater{BinaryPath: bin}
	if recovered, err := u.RecoverInterruptedMaintenance(); err != nil || !recovered {
		t.Fatalf("second recovery attempt did not finish: %t %v", recovered, err)
	}
	if got, err := os.ReadFile(bin); err != nil || string(got) != "old" {
		t.Fatalf("previous core not restored: %q %v", got, err)
	}
}

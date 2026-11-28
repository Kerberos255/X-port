package xray

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCoreMaintenanceWithRealSystemd(t *testing.T) {
	core, panel := os.Getenv("XPORT_QA_REAL_XRAY"), os.Getenv("XPORT_QA_PANEL")
	if core == "" || panel == "" {
		t.Skip("disposable systemd runner and test binaries required")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Geteuid() != 0 {
		t.Fatal("requires dedicated GitHub Actions runner with sudo")
	}
	if comm, err := os.ReadFile("/proc/1/comm"); err != nil || strings.TrimSpace(string(comm)) != "systemd" {
		t.Fatalf("real systemd is required: %s %v", comm, err)
	}
	dir := t.TempDir()
	bin, config := filepath.Join(dir, "xray"), filepath.Join(dir, "config.json")
	if err := copyFile(core, bin, 0755); err != nil {
		t.Fatal(err)
	}
	port := qaLocalPort(t)
	raw := fmt.Sprintf(`{"inbounds":[{"tag":"qa","listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"noauth"}}],"outbounds":[{"protocol":"freedom"}]}`, port)
	if err := os.WriteFile(config, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}
	unit := fmt.Sprintf("xport-qa-maint-%d", os.Getpid())
	unitName := unit + ".service"
	qaRun(t, "systemd-run", "--quiet", "--unit="+unit, "--property=Type=exec",
		"--property=PrivateTmp=yes", "--property=ProtectSystem=strict",
		"--setenv=XRAY_LOCATION_ASSET="+dir, bin, "run", "-config", config)
	t.Cleanup(func() {
		if t.Failed() {
			out, _ := exec.Command("journalctl", "--no-pager", "-n", "60", "-u", unitName).CombinedOutput()
			t.Logf("%s", out)
		}
		_, _ = exec.Command("systemctl", "stop", unitName).CombinedOutput()
	})
	qaWaitListening(t, port)
	oldVersion := binaryVersion(bin)

	release := releaseServer(t, xrayReleaseArchiveWithBinary(t, []byte(`#!/bin/sh
case "$1 $2" in
  "version ") echo 'Xray 26.9.9'; exit 0;;
  "run -test") exit 0;;
esac
exit 13
`)))
	u := &Updater{BinaryPath: bin, ConfigPath: config, Service: unitName, Client: release.Client(), ReleasesURL: release.URL}
	_, err := u.Update(context.Background())
	if err == nil || errors.Is(err, ErrRecoveryUnconfirmed) || !strings.Contains(err.Error(), "previous files and service restored") {
		t.Fatalf("expected verified real rollback, got %v", err)
	}
	if got := binaryVersion(bin); got == "" || got != oldVersion {
		t.Fatalf("rolled back to %q, wanted %q", got, oldVersion)
	}
	qaWaitListening(t, port)
	t.Log("PASS: intentionally failed Xray upgrade rolled back, service listening again")

	// Kill the maintenance writer after it has activated only the first asset.
	for _, name := range geodataNames {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old "+name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "payload"), []byte("new geoip"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedMaintenanceHelper$")
	cmd.Env = append(os.Environ(), "XPORT_INTERRUPTED_TEST_DIR="+dir, "XPORT_INTERRUPTED_TEST_MODE=half")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	waitMaintenanceFixture(t, func() bool { _, e := os.Stat(filepath.Join(dir, "paused")); return e == nil })
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	pid := qaRun(t, "systemctl", "show", "-p", "MainPID", "--value", unitName)
	data := filepath.Join(dir, "panel-data")
	init := exec.Command(panel, "init", "--data", data)
	init.Stdin = strings.NewReader("temporary-xport-ci-credential\n")
	if b, err := init.CombinedOutput(); err != nil {
		t.Fatalf("init panel: %v: %s", err, b)
	}
	webPort := qaLocalPort(t)
	webUnit := unit + "-panel"
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	qaRun(t, "systemd-run", "--quiet", "--unit="+webUnit, "--property=Type=exec",
		"--property=PrivateTmp=yes", "--property=ProtectSystem=strict", "--property=ReadWritePaths="+dir,
		panel, "serve", "--data", data, "--listen", fmt.Sprintf("127.0.0.1:%d", webPort),
		"--xray-binary", bin, "--xray-config", config, "--xray-service", unitName)
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := exec.Command("journalctl", "--no-pager", "-n", "40", "-u", webUnit+".service").CombinedOutput()
			t.Logf("%s", b)
		}
		_, _ = exec.Command("systemctl", "stop", webUnit+".service").CombinedOutput()
	})
	qaWaitListening(t, webPort)
	for _, name := range geodataNames {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != "old "+name {
			t.Fatalf("panel did not restore %s: %q %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, maintenanceJournal)); !os.IsNotExist(err) {
		t.Fatalf("recovery journal was not finalized: %v", err)
	}
	if next := qaRun(t, "systemctl", "show", "-p", "MainPID", "--value", unitName); next == pid || next == "0" {
		t.Fatalf("core was not restarted after asset restoration: %s -> %s", pid, next)
	}
	qaWaitListening(t, port)
	t.Log("PASS: real panel unit recovered a SIGKILL-interrupted GeoData pair and restarted real Xray")
}

func qaRun(t *testing.T, name string, args ...string) string {
	t.Helper()
	b, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v: %s", name, args, err, b)
	}
	return strings.TrimSpace(string(b))
}

func qaLocalPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func qaWaitListening(t *testing.T, port int) {
	t.Helper()
	for until := time.Now().Add(25 * time.Second); time.Now().Before(until); {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
		if err == nil {
			c.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("loopback port %d did not start accepting connections", port)
}

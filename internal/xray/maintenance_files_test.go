package xray

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMaintenanceRecoveryReportsActualServiceState(t *testing.T) {
	for _, operation := range []string{"core update", "core rollback", "GeoData"} {
		t.Run(operation, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "xray")
			writeFakeXray(t, bin, "26.9.8")
			writeFakeXray(t, bin+".previous", "26.9.7")
			for _, name := range geodataNames {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("installed "+name), 0644); err != nil {
					t.Fatal(err)
				}
			}
			service := filepath.Join(dir, "systemctl")
			if err := os.WriteFile(service, []byte(`#!/bin/sh
case "$1" in
  restart)
    printf '%s\n' restart >> "$TEST_RESTART_CALLS"
    [ "$(wc -l < "$TEST_RESTART_CALLS")" -gt 1 ] && [ "$TEST_RESTART_RECOVERS" = yes ] && exit 0
    echo fixture-start-failed >&2
    exit 1;;
  is-active) exit 0;;
  *) exit 1;;
esac
`), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			calls := filepath.Join(dir, "calls")
			t.Setenv("TEST_RESTART_CALLS", calls)
			if operation == "GeoData" {
				t.Setenv("TEST_RESTART_RECOVERS", "yes")
			} else {
				t.Setenv("TEST_RESTART_RECOVERS", "no")
			}
			release := releaseServer(t, xrayReleaseArchive(t))
			u := Updater{BinaryPath: bin, Service: "fixture.service", Client: release.Client(), ReleasesURL: release.URL}
			var err error
			switch operation {
			case "core update":
				_, err = u.Update(context.Background())
			case "core rollback":
				_, err = u.Rollback()
			case "GeoData":
				_, err = u.UpdateGeodata(context.Background())
			}
			if err == nil || !strings.Contains(err.Error(), "fixture-start-failed") {
				t.Fatalf("did not report original start failure: %v", err)
			}
			if operation == "GeoData" {
				if errors.Is(err, ErrRecoveryUnconfirmed) || !strings.Contains(err.Error(), "previous files and service restored") {
					t.Fatalf("verified recovery was not reported: %v", err)
				}
			} else if !errors.Is(err, ErrRecoveryUnconfirmed) || !strings.Contains(err.Error(), "Xray did not recover") {
				t.Fatalf("failed recovery was hidden: %v", err)
			}
			c, readErr := os.ReadFile(calls)
			if readErr != nil || string(c) != "restart\nrestart\n" {
				t.Fatalf("expected both starts, got %q: %v", c, readErr)
			}
			if binaryVersion(bin) != "26.9.8" || binaryVersion(bin+".previous") != "26.9.7" {
				t.Fatal("failed operation did not preserve both original binaries")
			}
			for _, name := range geodataNames {
				buf, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(buf) != "installed "+name {
					t.Fatalf("lost installed %s: %q %v", name, buf, err)
				}
			}
		})
	}
}

func TestMaintenanceKeepsBackupWhenFileCannotBeRestored(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "asset")
	for path, data := range map[string]string{src: "new", dst: "old"} {
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := lockMaintenance(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.close()
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	if err := m.replace(src, dst, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dst); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dst, 0755); err != nil {
		t.Fatal(err)
	}
	cause := errors.New("fixture operation failure")
	err = m.recover(cause, "", false)
	if !errors.Is(err, cause) || !errors.Is(err, ErrRecoveryUnconfirmed) {
		t.Fatalf("restore failure hidden: %v", err)
	}
	buf, err := os.ReadFile(m.backupFor(dst))
	if err != nil || string(buf) != "old" {
		t.Fatalf("recoverable backup missing: %q %v", buf, err)
	}
}

package system

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestCoreStatusUsesConfiguredServiceAndBinary(t *testing.T) {
	dir := t.TempDir()
	create := func(name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	create("systemctl", `[ "$1 $2 $3 $4" = "is-active --quiet -- alternate.service" ]`)
	alternate := create("xray-custom", `echo "Xray 26.11.9 (test)"`)
	second := create("xray-other", `echo "Xray 27.1.2 (test)"`)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	a := NewCoreStatus(alternate, "alternate.service", nil)
	b := NewCoreStatus(second, "different.service", nil)
	if active, version := a.Read(context.Background()); !active || version != "26.11.9" {
		t.Fatalf("configured service and binary ignored: %t %s", active, version)
	}
	if active, version := b.Read(context.Background()); active || version != "27.1.2" {
		t.Fatalf("different instance used wrong status/cache entry: %t %s", active, version)
	}
}

func TestUnmanagedCoreStatusFollowsStatsAddress(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := NewCoreStatus("", "", func() string { return l.Addr().String() })
	if active, _ := s.Read(context.Background()); !active {
		t.Fatal("did not detect live stats listener")
	}
	l.Close()
	if active, _ := s.Read(context.Background()); active {
		t.Fatal("reported stopped listener as active")
	}
}

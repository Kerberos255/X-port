package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/backup"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestTrafficRetentionRequiresFirstCheckpoint(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h, err := bcrypt.GenerateFromPassword([]byte("retention-fixture"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	old := store.Snapshot{Version: 1, Admins: []model.Admin{{Username: "admin", PasswordHash: string(h)}},
		Accounts:       []model.Account{{ID: 1, Tag: "sample", TrafficKey: "sample", Port: 23456, Protocol: "vless", SettingsJSON: "{}", StreamSettingsJSON: "{}", SniffingJSON: "{}", AllTimeBytes: 7}},
		MonthlyTraffic: []store.MonthlyTraffic{{AccountKey: "sample", Month: "2025-12", Up: 5, Down: 2}}}
	if err := st.ReplaceSnapshot(old); err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(dir, "blocked")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := maintainTrafficHistory(st, now, blocked); err == nil {
		t.Fatal("checkpoint error not returned")
	}
	if expired, err := st.HasExpiredTrafficHistory(now); err != nil || !expired {
		t.Fatalf("history lost before backup: %v %v", expired, err)
	}
	target := filepath.Join(dir, "backup")
	if err := maintainTrafficHistory(st, now, target); err != nil {
		t.Fatal(err)
	}
	if err := maintainTrafficHistory(st, now, target); err != nil {
		t.Fatal(err)
	}
	files, err := backup.List(target)
	if err != nil || len(files) != 1 {
		t.Fatalf("checkpoint list: %+v %v", files, err)
	}
	copy, err := backup.Load(target, files[0].Name)
	if err != nil || len(copy.MonthlyTraffic) != 1 || copy.MonthlyTraffic[0].Up != 5 {
		t.Fatalf("bad checkpoint: %+v %v", copy.MonthlyTraffic, err)
	}
	if expired, err := st.HasExpiredTrafficHistory(now); err != nil || expired {
		t.Fatalf("history not compacted: %v %v", expired, err)
	}
}

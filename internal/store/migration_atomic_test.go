package store

import (
	"path/filepath"
	"testing"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestApplyMigrationIsAtomicAndPreservesOmissions(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	original := model.Account{Name: "original", Tag: "original", Port: 25131}
	if err := s.ApplyMigration([]model.Account{original}, []model.Admin{{Username: "old", PasswordHash: "fixture"}},
		map[string]string{"panel_listen": "127.0.0.1:8080", "keep_me": "value"}); err != nil {
		t.Fatal(err)
	}
	incoming := model.Account{Name: "incoming", Tag: "incoming", Port: 25132}
	duplicate := model.Admin{Username: "duplicate", PasswordHash: "fixture"}
	settings := map[string]string{"panel_listen": "127.0.0.1:8081"}
	check := func(account, panel string) {
		t.Helper()
		accounts, err := s.Accounts()
		if err != nil || len(accounts) != 1 || accounts[0].Name != account {
			t.Fatalf("account mismatch: %v %v", accounts, err)
		}
		admins, err := s.Admins()
		if err != nil || len(admins) != 1 || admins[0].Username != "old" {
			t.Fatalf("admin mismatch: %v %v", admins, err)
		}
		got, err := s.Settings()
		if err != nil || got["panel_listen"] != panel || got["keep_me"] != "value" {
			t.Fatalf("settings mismatch: %v %v", got, err)
		}
	}
	if err := s.ApplyMigration([]model.Account{incoming}, []model.Admin{duplicate, duplicate}, settings); err == nil {
		t.Fatal("migration with duplicate admins unexpectedly succeeded")
	}
	check("original", "127.0.0.1:8080")
	if err := s.ApplyMigration([]model.Account{incoming}, nil, settings); err != nil {
		t.Fatal(err)
	}
	check("incoming", "127.0.0.1:8081")
}

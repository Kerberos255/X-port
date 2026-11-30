package backup

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/Kerberos255/X-port/internal/auth"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
)

func fixtureAdmins(t *testing.T) []model.Admin {
	t.Helper()
	sum, err := bcrypt.GenerateFromPassword([]byte("disposable-backup-fixture"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return []model.Admin{{Username: "admin", PasswordHash: string(sum)}}
}

func TestBackupRoundTripPreservesRuntimeAndQuotaCycle(t *testing.T) {
	dir := t.TempDir()
	account := model.Account{
		ID: 4, Name: "test", Enabled: true, Port: 12345, Tag: "test", Protocol: "vless",
		SettingsJSON:       `{"clients":[{"id":"fixture-only"}]}`,
		StreamSettingsJSON: `{"network":"raw","security":"reality","realitySettings":{"shortIds":["abcd"]}}`,
		SniffingJSON:       `{"enabled":true}`,
		LastMonthlyReset:   "2026-11", TrafficKey: "stable-key",
	}
	snapshot := store.Snapshot{Version: 1, CreatedAt: 123, Accounts: []model.Account{account},
		Admins:          fixtureAdmins(t),
		Settings:        map[string]string{"xray_api_port": "10086"},
		MonthlyTraffic:  []store.MonthlyTraffic{{AccountKey: "stable-key", Month: "2026-11", Up: 32, DisplayBaseUp: 7}},
		ArchivedTraffic: []store.ArchivedTraffic{{AccountKey: "stable-key", Up: 56, Down: 22}},
	}
	plain, err := json.Marshal(account)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "fixture-only") || strings.Contains(string(plain), "lastMonthlyReset") {
		t.Fatal("ordinary account serialization exposes backup-only fields")
	}
	info, err := Create(dir, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir, info.Name)
	if err != nil || !reflect.DeepEqual(got, snapshot) {
		t.Fatalf("snapshot did not round-trip: %v", err)
	}
	mode, err := os.Stat(filepath.Join(dir, info.Name))
	if err != nil || mode.Mode().Perm() != 0600 {
		t.Fatalf("backup permissions are not private: %v", err)
	}
}

func TestLegacyBackupWithMissingRuntimeSettingsIsRejected(t *testing.T) {
	dir := t.TempDir()
	for _, hasAccounts := range []bool{true, false} {
		name := "legacy.json.gz"
		file, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		out := gzip.NewWriter(file)
		snapshot := store.Snapshot{Version: 1, Admins: fixtureAdmins(t)}
		if hasAccounts {
			snapshot.Accounts = []model.Account{{ID: 1, Name: "old account", Port: 12345, Enabled: true, SettingsJSON: "{}"}}
		}
		if err := json.NewEncoder(out).Encode(map[string]any{"format": "xport-backup-v1", "snapshot": snapshot}); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		_, err = Load(dir, name)
		if hasAccounts {
			if err == nil || !strings.Contains(err.Error(), "missing raw Xray account settings") {
				t.Fatalf("incomplete legacy backup accepted: %v", err)
			}
		} else if err != nil {
			t.Fatalf("account-free legacy backup should remain readable: %v", err)
		}
	}
}

func TestFirewallConfirmationIsNotPortable(t *testing.T) {
	const key = "firewall_pending:fixture"
	const note = "firewall_note:fixture"
	s := store.Snapshot{Version: 1, Admins: fixtureAdmins(t), Settings: map[string]string{key: "not portable", note: "save me"}}
	encoded, err := encodeSnapshot(s)
	if err != nil {
		t.Fatal(err)
	}
	if encoded.Settings[key] != "" || encoded.Settings[note] != "save me" || s.Settings[key] == "" {
		t.Fatalf("wrong export settings %#v", encoded.Settings)
	}
	encoded.Settings[key] = "from older backup"
	decoded, err := (archiveFile{Format: archiveFormat, Snapshot: encoded}).decodeSnapshot()
	if err != nil || decoded.Settings[key] != "" || decoded.Settings[note] != "save me" {
		t.Fatalf("wrong import settings %#v / %v", decoded.Settings, err)
	}
}

func TestImportRejectsInvalidAdministratorCredentials(t *testing.T) {
	good := fixtureAdmins(t)[0]
	for _, tc := range []struct {
		name   string
		admins []model.Admin
	}{
		{"absent", nil},
		{"malformed", []model.Admin{{Username: "admin", PasswordHash: "wrong"}}},
		{"malformed-bcrypt-encoding", []model.Admin{{Username: "admin", PasswordHash: good.PasswordHash[:59] + "!"}}},
		{"duplicate", []model.Admin{good, good}},
		{"unloginable-name", []model.Admin{{Username: " admin ", PasswordHash: good.PasswordHash}}},
		{"oversized-name", []model.Admin{{Username: strings.Repeat("中", 43), PasswordHash: good.PasswordHash}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			// Simulate an external archive; it must not reach restore.
			info, err := Create(dir, store.Snapshot{Version: 1, Admins: tc.admins})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Load(dir, info.Name); err == nil {
				t.Fatal("invalid credentials accepted")
			}
		})
	}
}

func TestBackupRejectsUnsupportedPasswordHashCost(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("disposable-cost-fixture"), auth.MaxPasswordHashCost+1)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := archiveSnapshot{Snapshot: store.Snapshot{
		Version: 1, Admins: []model.Admin{{Username: "admin", PasswordHash: string(hash)}},
	}}
	_, err = (archiveFile{Format: archiveFormat, Snapshot: snapshot}).decodeSnapshot()
	if err == nil || !strings.Contains(err.Error(), "above the supported maximum") {
		t.Fatalf("backup validation did not require resetting unsupported hash: %v", err)
	}
}

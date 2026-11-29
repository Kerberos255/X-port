package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

 "golang.org/x/crypto/bcrypt"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

func restoreFixture(t *testing.T) (*store.Store, store.Snapshot) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	hash, err := bcrypt.GenerateFromPassword([]byte("disposable-restore-fixture"), bcrypt.MinCost)
	if err != nil { t.Fatal(err) }
	before := store.Snapshot{
		Accounts: []model.Account{{ID: 1, Name: "original", Port: 23456, Tag: "original", Protocol: "socks"}},
		Admins:   []model.Admin{{Username: "admin", PasswordHash: string(hash)}},
		Settings: map[string]string{"xray_api_port": "10085", "xray_global_config": `{"dns":{"servers":["1.1.1.1"]}}`},
	}
	if err := st.ReplaceSnapshot(before); err != nil {
		t.Fatal(err)
	}
	after := store.Snapshot{
		Accounts: []model.Account{{ID: 1, Name: "restored", Port: 23457, Tag: "restored", Protocol: "socks"}},
		Admins:   []model.Admin{{Username: "restored-admin", PasswordHash: string(hash)}},
		Settings: map[string]string{"xray_api_port": "10086", "xray_global_config": `{"dns":{"servers":["9.9.9.9"]}}`},
	}
	return st, after
}

type restoreApplier struct {
	applyRestore func([]model.Account, int, string) error
	rollback     func([]model.Account) error
}

func (a restoreApplier) Apply(accounts []model.Account) error { return a.rollback(accounts) }
func (a restoreApplier) ApplyWithRuntimeConfig(accounts []model.Account, port int, base string) error {
	return a.applyRestore(accounts, port, base)
}

func TestRestoreRuntimeWhenRollbackFails(t *testing.T) {
	for _, tc := range []struct {
		name, want     string
		dbFail, xrFail bool
	}{
		{name: "successful", want: "were rolled back"},
		{name: "xray", want: "Xray rollback failed", xrFail: true},
		{name: "database", want: "database rollback failed", dbFail: true},
		{name: "both", want: "rollback could not be confirmed", dbFail: true, xrFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, snap := restoreFixture(t)
			applyErr, rollbackErr := errors.New("test apply error"), errors.New("test rollback error")
			applier := restoreApplier{
				applyRestore: func(rows []model.Account, port int, base string) error {
					if len(rows) != 1 || rows[0].Name != "restored" || port != 10086 || !strings.Contains(base, "9.9.9.9") {
						t.Fatalf("unexpected restore inputs: %+v %d %q", rows, port, base)
					}
					if tc.dbFail {
						if err := st.Close(); err != nil {
							t.Fatal(err)
						}
					}
					return applyErr
				},
				rollback: func(rows []model.Account) error {
					if len(rows) != 1 || rows[0].Name != "original" {
						t.Fatalf("unexpected rollback account set: %+v", rows)
					}
					if tc.xrFail {
						return rollbackErr
					}
					return nil
				},
			}
			err := NewAccounts(st, applier).RestoreSnapshot(snap)
			if !errors.Is(err, applyErr) || !strings.Contains(err.Error(), tc.want) ||
				errors.Is(err, ErrRestoreRollbackUnconfirmed) != (tc.dbFail || tc.xrFail) ||
				errors.Is(err, rollbackErr) != tc.xrFail {
				t.Fatalf("incorrect restore outcome: %v", err)
			}
			if !tc.dbFail {
				p, _, err := st.Setting("xray_api_port")
				if err != nil || p != "10085" {
					t.Fatalf("database setting not rolled back: %q %v", p, err)
				}
			}
		})
	}
}

func TestRestoreRuntimeWithRealXray(t *testing.T) {
	binary := os.Getenv("XPORT_INTEGRATION_XRAY")
	if binary == "" {
		t.Skip("set XPORT_INTEGRATION_XRAY for real configuration validation")
	}
	st, snap := restoreFixture(t)
	m := &xray.Manager{BinaryPath: binary, ConfigPath: filepath.Join(t.TempDir(), "xray.json"),
		APIPort: 10085, BaseConfigJSON: `{"dns":{"servers":["1.1.1.1"]}}`}
	service := NewAccounts(st, m)
	verify := func(port int, dns string) {
		t.Helper()
		blob, err := os.ReadFile(m.ConfigPath)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			DNS      struct{ Servers []string }
			Inbounds []struct {
				Port int
				Tag  string
			}
		}
		if err := json.Unmarshal(blob, &cfg); err != nil {
			t.Fatal(err)
		}
		if len(cfg.Inbounds) != 1 || cfg.Inbounds[0].Tag != "api" || cfg.Inbounds[0].Port != port ||
			len(cfg.DNS.Servers) != 1 || cfg.DNS.Servers[0] != dns {
			t.Fatalf("incorrect rendered runtime: %+v", cfg)
		}
	}
	if err := service.RestoreSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	verify(10086, "9.9.9.9")
	if got := m.StatsServer(); got != "127.0.0.1:10086" {
		t.Fatalf("stats points to %s", got)
	}
	// Schema is valid JSON; the real Xray validator rejects it. The original
	// config file and manager settings must remain in agreement with SQLite.
	snap.Settings["xray_api_port"] = "10087"
	snap.Settings["xray_global_config"] = `{"dns":{"servers":[{}]}}`
	if err := service.RestoreSnapshot(snap); err == nil || !strings.Contains(err.Error(), "were rolled back") {
		t.Fatalf("invalid runtime did not cleanly roll back: %v", err)
	}
	verify(10086, "9.9.9.9")
	p, _, err := st.Setting("xray_api_port")
	if p != "10086" || err != nil || m.StatsServer() != "127.0.0.1:10086" {
		t.Fatalf("rollback settings diverged: database=%q runtime=%q error=%v", p, m.StatsServer(), err)
	}
}

func TestTrafficHistoryDoesNotShowZeroBeforeAccountCreation(t *testing.T) {
	st, snap := restoreFixture(t)
	zone := time.FixedZone("local", 8*60*60)
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, zone)
	snap.Settings["traffic_history_since"] = "2026-09-14T08:00:00Z"
	newAccount := snap.Accounts[0]
	newAccount.CreatedAt = time.Date(2026, 10, 31, 18, 0, 0, 0, time.UTC).UnixMilli() // Nov 1 locally
	oldAccount := model.Account{ID: 2, Name: "older", Tag: "older", Port: 23458, CreatedAt: time.Date(2026, 8, 10, 0, 0, 0, 0, zone).UnixMilli()}
	snap.Accounts = []model.Account{newAccount, oldAccount}
	if err := st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordTraffic([]store.TrafficDelta{{Tag: newAccount.Tag, Up: 64}}, time.Date(2026, 11, 10, 0, 0, 0, 0, zone)); err != nil {
		t.Fatal(err)
	}
	service := NewAccounts(st, nil)
	h, err := service.TrafficHistory(1, now)
	if err != nil {
		t.Fatal(err)
	}
	if h.Since != "2026-11-01" || h.Months[0].Status != "recorded" || h.Months[0].Up != 0 ||
		h.Months[1].Month != "2026-11" || h.Months[1].Status != "partial" || h.Months[1].Up != 64 ||
		h.Months[2].Month != "2026-10" || h.Months[2].Status != "unrecorded" {
		t.Fatalf("unexpected new account coverage: %+v", h)
	}
	old, err := service.TrafficHistory(2, now)
	if err != nil || old.Since != "2026-09-14" || old.Months[3].Status != "partial" || old.Months[4].Status != "unrecorded" {
		t.Fatalf("unexpected legacy account coverage: %+v %v", old, err)
	}
}

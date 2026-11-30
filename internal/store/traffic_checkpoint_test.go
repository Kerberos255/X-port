package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestTrafficCheckpointIsAtomicAndSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	now := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	a := model.Account{ID: 1, Name: "node", Tag: "node", Protocol: "vless", Port: 21001, QuotaBytes: 1000}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil {
		t.Fatal(err)
	}
	record := func(generation string, up, down int64, downSeen bool) error {
		t.Helper()
		return st.RecordTrafficSnapshot(generation, []TrafficCounter{
			{TrafficDelta: TrafficDelta{Tag: "node", Up: up, Down: down}, UpSeen: true, DownSeen: downSeen},
		}, now)
	}
	check := func(up, down int64) {
		t.Helper()
		_, got, err := st.AccountsWithTraffic("2026-02")
		expect := AccountTrafficTotals{MonthUp: up, MonthDown: down, LifetimeUp: up, LifetimeDown: down}
		if err != nil || got[1] != expect {
			t.Fatalf("ledger %+v, expected %+v (%v)", got[1], expect, err)
		}
		rows, err := st.Accounts()
		if err != nil || len(rows) != 1 || rows[0].UpBytes != up || rows[0].DownBytes != down || rows[0].AllTimeBytes != up+down {
			t.Fatalf("quota/lifetime rows %+v, expected %d / %d (%v)", rows, up, down, err)
		}
	}
	mustRecord := func(generation string, up, down int64, seen bool) {
		t.Helper()
		if err := record(generation, up, down, seen); err != nil {
			t.Fatal(err)
		}
	}
	mustRecord("core-one", 10, 15, true)
	// Fail only the second accounting write, after checkpoint and ledger.
	if _, err := st.db.Exec(`CREATE TRIGGER fail_counter_update BEFORE UPDATE OF all_time_bytes ON accounts BEGIN SELECT RAISE(ABORT,'temporary write failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := record("core-one", 60, 90, true); err == nil {
		t.Fatal("failed transaction unexpectedly succeeded")
	}
	check(10, 15)
	if _, err := st.db.Exec("DROP TRIGGER fail_counter_update"); err != nil {
		t.Fatal(err)
	}
	mustRecord("core-one", 70, 105, true)
	check(70, 105)

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st = reopened
	mustRecord("core-one", 70, 105, true) // Same alive core after panel restart.
	check(70, 105)
	mustRecord("core-one", 75, 0, false)
	mustRecord("core-one", 80, 110, true)
	check(80, 110)                         // An absent direction was not treated as a reset.
	mustRecord("core-two", 120, 140, true) // New core already exceeds previous values.
	mustRecord("core-two", 120, 140, true)
	check(200, 250)
	mustRecord("core-two", 1, 145, true) // Explicit reset of just the up counter.
	check(201, 255)
}

package store

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
	"golang.org/x/crypto/bcrypt"
)

func TestRollingMonthlyHistoryPreservesCountersAndLegacyTotals(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "traffic.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	loc := time.FixedZone("server", 8*60*60)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	if got := FirstTrafficMonth(now).Format("2006-01"); got != "2025-02" {
		t.Fatal(got)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("local-fixture"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	snap := Snapshot{Version: 1, Admins: []model.Admin{{Username: "admin", PasswordHash: string(hash)}},
		Accounts: []model.Account{
			{ID: 1, Port: 23456, Tag: "one", TrafficKey: "one", Protocol: "vless", AllTimeBytes: 123, QuotaBytes: 700, UpBytes: 8, DownBytes: 9, LastMonthlyReset: "2026-01"},
			{ID: 2, Port: 23457, Tag: "two", TrafficKey: "two", Protocol: "vless", AllTimeBytes: 40},
		},
		MonthlyTraffic: []MonthlyTraffic{
			{AccountKey: "one", Month: "2025-01", Up: 10, Down: 20, DisplayBaseUp: 9, DisplayBaseDown: 17},
			{AccountKey: "one", Month: "2025-02", Up: 8, Down: 2},
			{AccountKey: "one", Month: "2026-01", Up: 30, Down: 40, DisplayBaseUp: 12, DisplayBaseDown: 14},
			{AccountKey: "two", Month: "2024-01", Up: 5, Down: 6},
		}}
	if err := st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	rows, totals, err := st.AccountsWithTraffic("2026-01")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CompactTrafficHistory(now); err != nil {
		t.Fatal(err)
	}
	if err := st.CompactTrafficHistory(now); err != nil {
		t.Fatal(err)
	}
	after, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.MonthlyTraffic) != 2 || after.MonthlyTraffic[0].Month != "2025-02" || len(after.ArchivedTraffic) != 2 ||
		after.ArchivedTraffic[0].Up != 10 || after.ArchivedTraffic[0].Down != 20 {
		t.Fatalf("unexpected rollup: %+v %+v", after.MonthlyTraffic, after.ArchivedTraffic)
	}
	gotRows, gotTotals, err := st.AccountsWithTraffic("2026-01")
	if err != nil || !reflect.DeepEqual(rows, gotRows) || !reflect.DeepEqual(totals, gotTotals) {
		t.Fatalf("rollup changed counters: %+v %+v %v", gotRows, gotTotals, err)
	}
	// Older backup recovery compacts instead of resurrecting discarded months.
	if err := st.RestoreSnapshot(snap, now); err != nil {
		t.Fatal(err)
	}
	// Restore a compacted backup after another month boundary.
	if err := st.RestoreSnapshot(after, now.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	newState, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if len(newState.MonthlyTraffic) != 1 || newState.ArchivedTraffic[0].Up != 18 || newState.ArchivedTraffic[0].Down != 22 {
		t.Fatalf("later restore: %+v %+v", newState.MonthlyTraffic, newState.ArchivedTraffic)
	}
	if err := st.ReplaceAccounts(newState.Accounts[1:]); err != nil {
		t.Fatal(err)
	}
	newState, err = st.Snapshot()
	if err != nil || len(newState.ArchivedTraffic) != 1 || newState.ArchivedTraffic[0].AccountKey != "two" {
		t.Fatalf("removed account left archived rows: %+v %v", newState.ArchivedTraffic, err)
	}
}

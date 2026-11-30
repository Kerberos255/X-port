package store

import (
	"path/filepath"
	"testing"

 "golang.org/x/crypto/bcrypt"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

func trafficFixtureHash(t *testing.T) string {
	t.Helper()
	sum, err := bcrypt.GenerateFromPassword([]byte("disposable-traffic-fixture"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(sum)
}

func TestMonthlyTrafficLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.SetAdmin("admin", trafficFixtureHash(t)); err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("test UTC+8", 8*60*60)
	jan := time.Date(2026, 1, 31, 23, 59, 58, 0, zone)
	feb := jan.Add(4 * time.Second)
	a := model.Account{ID: 1, Name: "before", Port: 10401, Tag: "tag-before", Protocol: "vless", QuotaBytes: 400, UpBytes: 19, DownBytes: 21, AllTimeBytes: 500, MonthlyReset: true, LastMonthlyReset: "2026-01"}
	b := model.Account{ID: 2, Name: "unlimited", Port: 10402, Tag: "unlimited", Protocol: "vless", Enabled: true}
	if err = st.ReplaceAccounts([]model.Account{a, b}); err != nil {
		t.Fatal(err)
	}
	record := func(tg string, up, down int64, at time.Time) {
		t.Helper()
		if err = st.RecordTraffic([]TrafficDelta{{Tag: tg, Up: up, Down: down}}, at); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []model.Account {
		t.Helper()
		rows, err := st.Accounts()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	record(a.Tag, 3, 4, jan)
	record(a.Tag, 5, 11, feb)
	record(b.Tag, 2, 8, feb)
	actual := read()
	if x := actual[0]; x.UpBytes != 5 || x.DownBytes != 11 || x.AllTimeBytes != 523 || x.LastMonthlyReset != "2026-02" {
		t.Fatalf("cross-month quota: %+v", x)
	}
	if x := actual[1]; x.UpBytes != 0 || x.DownBytes != 0 || x.AllTimeBytes != 10 {
		t.Fatalf("unlimited quota or lifetime: %+v", x)
	}
	// Apply the account state that the service persists for a manual quota reset.
	a = actual[0]
	a.UpBytes, a.DownBytes = 0, 0
	a.Tag = "changed"
	a.Port = 10501
	if err = st.ReplaceAccounts([]model.Account{a, actual[1]}); err != nil {
		t.Fatal(err)
	}
	record(a.Tag, 1, 2, feb)
	rowsSnapshot, err := st.ReadAccountTraffic(1, "2026-01", "2026-02")
	rows := rowsSnapshot.Months
	if err != nil || len(rows) != 2 || rows[0].Up != 6 || rows[0].Down != 13 || rows[1].Up != 3 || rows[1].Down != 4 {
		t.Fatalf("monthly after edit/reset: %+v %v", rows, err)
	}
	otherSnapshot, err := st.ReadAccountTraffic(2, "2026-02", "2026-02")
	other := otherSnapshot.Months
	if err != nil || len(other) != 1 || other[0].Up != 2 || other[0].Down != 8 || read()[1].AllTimeBytes != 10 {
		t.Fatalf("editing or resetting one account changed the other account: %+v %v", other, err)
	}
	_, totals, err := st.AccountsWithTraffic("2026-02")
	if err != nil || totals[1] != (AccountTrafficTotals{MonthUp: 6, MonthDown: 13, LifetimeUp: 9, LifetimeDown: 17}) ||
		totals[2] != (AccountTrafficTotals{MonthUp: 2, MonthDown: 8, LifetimeUp: 2, LifetimeDown: 8}) {
		t.Fatalf("directional totals after edit and reset: %+v %v", totals, err)
	}
	snap, err := st.Snapshot()
	if err != nil || len(snap.MonthlyTraffic) != 3 {
		t.Fatalf("snapshot monthly rows: %v %v", len(snap.MonthlyTraffic), err)
	}
	b.TrafficKey = actual[1].TrafficKey
	if err = st.ReplaceAccounts([]model.Account{b}); err != nil {
		t.Fatal(err)
	}
	a.TrafficKey = ""
	a.AllTimeBytes = 0
	if err = st.ReplaceAccounts([]model.Account{a, b}); err != nil {
		t.Fatal(err)
	}
	rowsSnapshot, err = st.ReadAccountTraffic(1, "2026-01", "2026-02")
	rows = rowsSnapshot.Months
	if err != nil || len(rows) != 0 {
		t.Fatalf("reused ID inherited history: %+v %v", rows, err)
	}
	if err = st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	rowsSnapshot, err = st.ReadAccountTraffic(1, "2026-01", "2026-02")
	rows = rowsSnapshot.Months
	if err != nil || len(rows) != 2 || rows[0].Down != 13 {
		t.Fatalf("history after restore: %+v %v", rows, err)
	}
	snap.MonthlyTraffic = nil
	for i := range snap.Accounts {
		snap.Accounts[i].TrafficKey = ""
	}
	delete(snap.Settings, trafficCoverageKey)
	if err = st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	if x := read()[0]; x.AllTimeBytes != 526 || x.TrafficKey == "" {
		t.Fatalf("legacy snapshot lost lifetime or lacks identity: %+v", x)
	}
	rowsSnapshot, err = st.ReadAccountTraffic(1, "2026-01", "2026-02")
	rows = rowsSnapshot.Months
	if err != nil || len(rows) != 0 {
		t.Fatalf("legacy backup fabricated history: %+v %v", rows, err)
	}
	if since, _, err := st.Setting(trafficCoverageKey); err != nil || since == "" {
		t.Fatalf("legacy backup missing coverage timestamp: %q %v", since, err)
	}
}

func TestMonthlyTrafficFailedBatchDoesNotRolloverOrAccumulate(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := model.Account{ID: 1, Name: "one", Port: 21000, Tag: "one", UpBytes: 45, AllTimeBytes: 45, QuotaBytes: 100, MonthlyReset: true, LastMonthlyReset: "2026-01"}
	if err = st.ReplaceAccounts([]model.Account{a}); err != nil {
		t.Fatal(err)
	}
	err = st.RecordTraffic([]TrafficDelta{{Tag: "one", Up: 3}, {Tag: "one", Down: -1}}, time.Date(2026, 2, 1, 0, 0, 1, 0, time.UTC))
	if err == nil {
		t.Fatal("negative batch accepted")
	}
	got, err := st.Accounts()
	if err != nil || got[0].UpBytes != 45 || got[0].LastMonthlyReset != "2026-01" {
		t.Fatalf("partial account write: %+v %v", got, err)
	}
	_, rows, err := st.AccountsWithTraffic("2026-02")
	if err != nil || len(rows) != 0 {
		t.Fatalf("partial monthly write: %+v %v", rows, err)
	}
}

func TestUnlimitedMonthlyDisplayResetKeepsLedger(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetAdmin("admin", trafficFixtureHash(t)); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAccounts([]model.Account{
		{ID: 1, Name: "unlimited", Port: 10401, Tag: "one"},
		{ID: 2, Name: "other", Port: 10402, Tag: "two", QuotaBytes: 100},
	}); err != nil {
		t.Fatal(err)
	}
	nov := time.Date(2026, 11, 30, 23, 59, 58, 0, time.Local)
	dec := nov.Add(4 * time.Second)
	record := func(at time.Time, up, down int64) {
		t.Helper()
		if err := st.RecordTraffic([]TrafficDelta{{Tag: "one", Up: up, Down: down}}, at); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(month string, want AccountTrafficTotals) {
		t.Helper()
		_, got, err := st.AccountsWithTraffic(month)
		if err != nil || got[1] != want {
			t.Fatalf("%s: got %+v, want %+v, err %v", month, got[1], want, err)
		}
	}
	record(nov, 10, 20)
	if err := st.RecordTraffic([]TrafficDelta{{Tag: "two", Up: 8, Down: 9}}, nov); err != nil {
		t.Fatal(err)
	}
	if err := st.ResetMonthDisplay(1, "2026-11"); err != nil {
		t.Fatal(err)
	}
	verify("2026-11", AccountTrafficTotals{LifetimeUp: 10, LifetimeDown: 20})
	record(nov, 3, 4)
	verify("2026-11", AccountTrafficTotals{MonthUp: 3, MonthDown: 4, LifetimeUp: 13, LifetimeDown: 24})
	historySnapshot, err := st.ReadAccountTraffic(1, "2026-11", "2026-11")
	history := historySnapshot.Months
	if err != nil || len(history) != 1 || history[0].Up != 13 || history[0].Down != 24 {
		t.Fatalf("monthly ledger changed: %+v %v", history, err)
	}
	snap, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ResetMonthDisplay(1, "2026-11"); err != nil {
		t.Fatal(err)
	}
	verify("2026-11", AccountTrafficTotals{LifetimeUp: 13, LifetimeDown: 24})
	if err := st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	verify("2026-11", AccountTrafficTotals{MonthUp: 3, MonthDown: 4, LifetimeUp: 13, LifetimeDown: 24})
	_, all, err := st.AccountsWithTraffic("2026-11")
	if err != nil || all[2].MonthUp != 8 || all[2].MonthDown != 9 {
		t.Fatalf("another account changed: %+v %v", all, err)
	}
	record(dec, 5, 6)
	verify("2026-12", AccountTrafficTotals{MonthUp: 5, MonthDown: 6, LifetimeUp: 18, LifetimeDown: 30})
	accts, err := st.Accounts()
	if err != nil || accts[0].AllTimeBytes != 48 || accts[1].AllTimeBytes != 17 {
		t.Fatalf("lifetime account totals changed: %+v %v", accts, err)
	}
}

func TestRecordTrafficBatchAcrossAccounts(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	accounts := []model.Account{
		{Name: "A", Port: 21001, Protocol: "vless", SettingsJSON: "{}", StreamSettingsJSON: "{}", SniffingJSON: "{}", Tag: "a", QuotaBytes: 100},
		{Name: "B", Port: 21002, Protocol: "vless", SettingsJSON: "{}", StreamSettingsJSON: "{}", SniffingJSON: "{}", Tag: "b", QuotaBytes: 100},
	}
	if err := st.ReplaceAccounts(accounts); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	if err := st.RecordTraffic([]TrafficDelta{{Tag: "a", Up: 10, Down: 20}, {Tag: "b", Up: 3, Down: 4}}, now); err != nil {
		t.Fatal(err)
	}
	got, err := st.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	if got[0].UpBytes != 10 || got[0].DownBytes != 20 || got[0].AllTimeBytes != 30 {
		t.Fatalf("account A traffic = %+v", got[0])
	}
	if got[1].UpBytes != 3 || got[1].DownBytes != 4 || got[1].AllTimeBytes != 7 {
		t.Fatalf("account B traffic = %+v", got[1])
	}
	_, totals, err := st.AccountsWithTraffic("2026-02")
	if err != nil || totals[got[0].ID] != (AccountTrafficTotals{MonthUp: 10, MonthDown: 20, LifetimeUp: 10, LifetimeDown: 20}) ||
		totals[got[1].ID] != (AccountTrafficTotals{MonthUp: 3, MonthDown: 4, LifetimeUp: 3, LifetimeDown: 4}) {
		t.Fatalf("monthly and lifetime totals = %+v (%v)", totals, err)
	}
}

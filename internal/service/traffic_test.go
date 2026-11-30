package service

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
)

func TestTrafficSummaryPreservesResetAndLifetime(t *testing.T) {
	st, snap := restoreFixture(t)
	now := time.Now()
	snap.Settings["traffic_history_since"] = now.AddDate(-2, 0, 0).Format(time.RFC3339)
	snap.Accounts[0].AllTimeBytes = 900
	snap.Accounts = append(snap.Accounts, model.Account{ID: 2, Name: "limited", Tag: "limited", Port: 23459, Protocol: "socks", QuotaBytes: 1000, Enabled: true})
	if err := st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	svc := NewAccounts(st, nil)
	get := func(id, visible, raw, lifetime int64) {
		t.Helper()
		h, err := svc.TrafficHistory(id, now)
		if err != nil || h.MonthTotal != visible || h.LifetimeTotal != lifetime || h.Months[0].Up+h.Months[0].Down != raw {
			t.Fatalf("traffic id %d: %+v %v, want visible=%d raw=%d lifetime=%d", id, h, err, visible, raw, lifetime)
		}
	}
	get(1, 0, 0, 900)
	if _, err := svc.TrafficHistory(999, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing account: %v", err)
	}
	// This historical ledger row is outside the response horizon.
	if err := st.RecordTraffic([]store.TrafficDelta{{Tag: "restored", Up: 50}}, now.AddDate(0, -13, 0)); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordTraffic([]store.TrafficDelta{{Tag: "restored", Up: 60, Down: 40}, {Tag: "limited", Up: 10}}, now); err != nil {
		t.Fatal(err)
	}
	get(1, 100, 100, 1050)
	get(2, 10, 10, 10)
	for _, id := range []int64{1, 2} {
		if err := svc.ResetTraffic(id); err != nil {
			t.Fatal(err)
		}
	}
	get(1, 0, 100, 1050)
	get(2, 10, 10, 10)
	if err := st.RecordTraffic([]store.TrafficDelta{{Tag: "restored", Up: 3, Down: 27}}, now); err != nil {
		t.Fatal(err)
	}
	get(1, 30, 130, 1080)
}

func TestExistingMonthlyRecordIsNotHiddenByIncompleteCoverage(t *testing.T) {
	st, snap := restoreFixture(t)
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, time.Local)
	snap.Settings["traffic_history_since"] = now.Format(time.RFC3339)
	snap.Accounts[0].TrafficKey = "documented"
	snap.MonthlyTraffic = []store.MonthlyTraffic{{AccountKey: "documented", Month: "2026-10", Up: 45}}
	if err := st.ReplaceSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	got, err := NewAccounts(st, nil).TrafficHistory(snap.Accounts[0].ID, now)
	if err != nil || got.Months[1].Status != "partial" || got.Months[1].Up != 45 || got.Months[2].Status != "unrecorded" {
		t.Fatalf("existing history hidden or missing months reported as zero: %+v %v", got, err)
	}
}

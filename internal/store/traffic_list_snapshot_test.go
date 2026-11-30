package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestAccountListReadsConsistentTrafficWhileAnotherConnectionWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xport.db")
	web, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	cli, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if err := web.ReplaceAccounts([]model.Account{
		{ID: 1, Name: "has traffic", Port: 23456, Tag: "one", Protocol: "vless", AllTimeBytes: 25},
		{ID: 2, Name: "new", Port: 23457, Tag: "two", Protocol: "vless"},
	}); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	const samples = 100
	deltas := []TrafficDelta{{Tag: "one", Up: 3, Down: 5}}
	done := make(chan error, 1)
	go func() {
		for range samples {
			if err := cli.RecordTraffic(deltas, now); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	defer func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for range samples {
		rows, totals, err := web.AccountsWithTraffic("2026-11")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 2 || rows[0].ID != 1 || rows[1].ID != 2 || totals[2] != (AccountTrafficTotals{}) {
			t.Fatalf("new account or sorting changed: %+v, %+v", rows, totals)
		}
		traffic := totals[1]
		if rows[0].AllTimeBytes != 25+traffic.LifetimeUp+traffic.LifetimeDown ||
			traffic.MonthUp != traffic.LifetimeUp || traffic.MonthDown != traffic.LifetimeDown ||
			traffic.LifetimeUp*5 != traffic.LifetimeDown*3 {
			t.Fatalf("mixed traffic snapshot: total %d, directions %+v", rows[0].AllTimeBytes, traffic)
		}
	}
}

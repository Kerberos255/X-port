package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestSampleOrderAcrossTwoStoreHandles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xport.db")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := a.ReplaceAccounts([]model.Account{{ID: 1, Name: "one", Port: 22001, Tag: "one", Enabled: true}}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old, err := a.StartTrafficSample(ctx)
	if err != nil {
		t.Fatal(err)
	}
	newer, err := b.StartTrafficSample(ctx)
	if err != nil || newer <= old {
		t.Fatalf("ordering: %v, %d, %d", err, old, newer)
	}
	counter := func(up int64) []TrafficCounter {
		return []TrafficCounter{{TrafficDelta: TrafficDelta{Tag: "one", Up: up}, UpSeen: true}}
	}
	now := time.Now()
	if err := b.RecordOrderedTrafficSnapshot("live", counter(130), now, newer); err != nil {
		t.Fatal(err)
	}
	if err := a.RecordOrderedTrafficSnapshot("live", counter(120), now, old); !errors.Is(err, ErrStaleTrafficSample) {
		t.Fatalf("stale sample not rejected: %v", err)
	}
	next, err := a.StartTrafficSample(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RecordOrderedTrafficSnapshot("after-restart", counter(5), now, next); err != nil {
		t.Fatal(err)
	}
	rows, err := b.Accounts()
	if err != nil || rows[0].AllTimeBytes != 135 {
		t.Fatalf("wrong traffic across generation: %+v %v", rows, err)
	}
}

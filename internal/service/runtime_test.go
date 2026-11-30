package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

 "golang.org/x/crypto/bcrypt"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

func TestMonthlyResetReenablesOnlyQuotaSuspendedAccount(t *testing.T) {
	st,err:=store.Open(filepath.Join(t.TempDir(),"db.sqlite"));if err!=nil{t.Fatal(err)};defer st.Close()
	a,err:=accountcfg.New(accountcfg.Input{Name:"A",Enabled:true,Port:21001,Protocol:"vless",ServerName:"example.com",QuotaBytes:100,MonthlyReset:true},21001);if err!=nil{t.Fatal(err)};a.LastMonthlyReset="2026-01"
	if err:=st.ReplaceAccounts([]model.Account{a});err!=nil{t.Fatal(err)};svc:=NewAccounts(st,&fakeApply{});jan:=time.Date(2026,1,31,23,59,0,0,time.Local)
	if err:=svc.PollTraffic(jan, testTrafficSample("first-core", a.Tag, 120));err!=nil{t.Fatal(err)};got,_:=st.Accounts();if got[0].Enabled||got[0].DisabledReason!="quota"||got[0].UpBytes!=120||got[0].AllTimeBytes!=120{t.Fatalf("quota state: %+v",got[0])}
	// Simulate the service missing Feb 1 entirely; it must catch up on Feb 2.
	feb2:=time.Date(2026,2,2,8,1,0,0,time.Local);if err:=svc.PollTraffic(feb2, testTrafficSample("second-core", "", 0));err!=nil{t.Fatal(err)};got,_=st.Accounts();if !got[0].Enabled||got[0].DisabledReason!=""||got[0].UpBytes!=0||got[0].DownBytes!=0||got[0].AllTimeBytes!=120||got[0].LastMonthlyReset!="2026-02"{t.Fatalf("monthly reset: %+v",got[0])}
	if err:=svc.PollTraffic(feb2.Add(time.Hour), testTrafficSample("third-core", a.Tag, 5));err!=nil{t.Fatal(err)};got,_=st.Accounts();if got[0].UpBytes!=5||got[0].AllTimeBytes!=125{t.Fatalf("reset repeated: %+v",got[0])}
}

func TestMonthlyResetDoesNotEnableManualDisable(t *testing.T) {
	st,err:=store.Open(filepath.Join(t.TempDir(),"db.sqlite"));if err!=nil{t.Fatal(err)};defer st.Close()
	a,err:=accountcfg.New(accountcfg.Input{Name:"B",Enabled:false,Port:21002,Protocol:"vless",ServerName:"example.com",QuotaBytes:100,MonthlyReset:true},21002);if err!=nil{t.Fatal(err)};a.UpBytes=42;a.AllTimeBytes=42;a.LastMonthlyReset="2026-02"
	if err:=st.ReplaceAccounts([]model.Account{a});err!=nil{t.Fatal(err)};svc:=NewAccounts(st,&fakeApply{});if err:=svc.PollTraffic(time.Date(2026,3,2,8,0,0,0,time.Local), testTrafficSample("core", "", 0));err!=nil{t.Fatal(err)};got,_:=st.Accounts();if got[0].Enabled||got[0].DisabledReason!="manual"||got[0].UpBytes!=0||got[0].AllTimeBytes!=42{t.Fatalf("manual disable changed: %+v",got[0])}
}

func TestManualTrafficResetPreservesMonthlyLedgerAndLifetime(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	accounts := []model.Account{
		{ID: 1, Name: "limited", Port: 21001, Protocol: "vless", Tag: "limited", QuotaBytes: 10, DisabledReason: "quota"},
		{ID: 2, Name: "unlimited", Port: 21002, Protocol: "vless", Tag: "unlimited", Enabled: true},
	}
	if err := st.ReplaceAccounts(accounts); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	month := now.Format("2006-01")
	if err := st.RecordTraffic([]store.TrafficDelta{{Tag: "limited", Up: 8, Down: 5}, {Tag: "unlimited", Up: 3, Down: 7}}, now); err != nil {
		t.Fatal(err)
	}
	svc := NewAccounts(st, &fakeApply{})
	for _, a := range accounts {
		if err := svc.ResetTraffic(a.ID); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || !rows[0].Enabled || rows[0].DisabledReason != "" ||
		rows[0].UpBytes != 0 || rows[0].DownBytes != 0 || rows[0].AllTimeBytes != 13 ||
		rows[1].UpBytes != 0 || rows[1].DownBytes != 0 || rows[1].AllTimeBytes != 10 {
		t.Fatalf("manual reset altered lifetime or quota enforcement: %+v", rows)
	}
	_, totals, err := st.AccountsWithTraffic(month)
	if err != nil || totals[1] != (store.AccountTrafficTotals{MonthUp: 8, MonthDown: 5, LifetimeUp: 8, LifetimeDown: 5}) ||
		totals[2] != (store.AccountTrafficTotals{LifetimeUp: 3, LifetimeDown: 7}) {
		t.Fatalf("wrong reset display and lifetime totals: %+v (%v)", totals, err)
	}
	for i, want := range [][2]int64{{8, 5}, {3, 7}} {
		rawSnapshot, err := st.ReadAccountTraffic(int64(i+1), month, month)
	raw := rawSnapshot.Months
		if err != nil || len(raw) != 1 || raw[0].Up != want[0] || raw[0].Down != want[1] {
			t.Fatalf("account %d lost raw history: %+v (%v)", i+1, raw, err)
		}
	}
}

func testTrafficSample(generation, tag string, up int64) func() (xray.TrafficSnapshot, error) {
	return func() (xray.TrafficSnapshot, error) {
		sample := xray.TrafficSnapshot{Generation: generation}
		if tag != "" {
			sample.Counters = map[string]xray.Counter{tag: {Traffic: xray.Traffic{Up: up}, UpSeen: true}}
		}
		return sample, nil
	}
}

type failRuntimeRollback struct {
	st *store.Store
	calls int
}

func (f *failRuntimeRollback) Apply([]model.Account) error {
	f.calls++
	if f.calls == 1 {
		// Simulate storage becoming unavailable after Xray has accepted the change.
		return f.st.Close()
	}
	return errFake
}

func TestRuntimeReportsFailedRollbackAfterDatabaseWriteFailure(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	a := model.Account{ID: 1, Name: "quota", Port: 21005, Tag: "quota", Protocol: "vless", Enabled: true, QuotaBytes: 10}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil {
		t.Fatal(err)
	}
	applier := &failRuntimeRollback{st: st}
	s := NewAccounts(st, applier)
	err = s.PollTraffic(time.Now(), testTrafficSample("core", a.Tag, 20))
	if !errors.Is(err, ErrAccountRollbackUnconfirmed) || !errors.Is(err, errFake) || applier.calls != 2 {
		t.Fatalf("expected explicit rollback failure after write failure; calls=%d err=%v", applier.calls, err)
	}
}

func TestTrafficReadFailureDoesNotBlockExpiry(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	account := model.Account{
		ID: 1, Name: "expiring", Port: 21005, Tag: "expiring", Protocol: "vless",
		Enabled: true, ExpiryTime: now.Add(-time.Hour).UnixMilli(),
	}
	if err := st.ReplaceAccounts([]model.Account{account}); err != nil {
		t.Fatal(err)
	}
	missing := errors.New("stats temporarily unavailable")
	err = NewAccounts(st, &fakeApply{}).PollTraffic(now, func() (xray.TrafficSnapshot, error) {
		return xray.TrafficSnapshot{}, missing
	})
	if !errors.Is(err, missing) {
		t.Fatalf("sampling error was lost: %v", err)
	}
	rows, err := st.Accounts()
	if err != nil || len(rows) != 1 || rows[0].Enabled || rows[0].DisabledReason != "expiry" {
		t.Fatalf("failed sampling blocked time-based expiry: %+v (%v)", rows, err)
	}
}

func TestTrafficResetSettlesPendingCountersAndDiscardsStalePoll(t *testing.T) {
	for _, quota := range []int64{0, 1000} {
		name := "unlimited"
		if quota > 0 {
			name = "limited"
		}
		t.Run(name, func(t *testing.T) {
			st, err := store.Open(filepath.Join(t.TempDir(), "audit.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			a := model.Account{ID: 1, Name: "local", Port: 23001, Tag: "local", Protocol: "vless", Enabled: true, QuotaBytes: quota}
			if err := st.ReplaceAccounts([]model.Account{a}); err != nil {
				t.Fatal(err)
			}
			s := NewAccounts(st, &fakeApply{}).WithTrafficReader(func(context.Context) (xray.TrafficSnapshot, error) {
				return testTrafficSample("core", a.Tag, 130)()
			})
			now := time.Now()
			if err := s.PollTraffic(now, testTrafficSample("core", a.Tag, 100)); err != nil {
				t.Fatal(err)
			}
			started, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
			t.Cleanup(func() { if release != nil { close(release) } })
			slowRelease := release
			go func() {
				done <- s.PollTraffic(now, func() (xray.TrafficSnapshot, error) {
					close(started)
					<-slowRelease
					return testTrafficSample("core", a.Tag, 120)()
				})
			}()
			<-started
			listed := make(chan error, 1)
			go func() { _, err := s.List(); listed <- err }()
			select {
			case err := <-listed:
				if err != nil { t.Fatal(err) }
			case <-time.After(2*time.Second):
				t.Fatal("a slow Stats API blocked the account list")
			}
			if err := s.ResetTrafficContext(context.Background(), 1); err != nil {
				t.Fatal(err)
			}
			close(release)
			release = nil
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if err := s.PollTraffic(now, testTrafficSample("core", a.Tag, 135)); err != nil {
				t.Fatal(err)
			}
			rows, err := s.List()
			if err != nil { t.Fatal(err) }
			got := rows[0]
			if got.AllTime != 135 || (quota == 0 && got.MonthUp != 5) ||
				(quota > 0 && (got.UpBytes != 5 || got.MonthUp != 135)) {
				t.Fatalf("reset included pre-reset bytes or counted a stale poll: %+v", got)
			}
		})
	}
}

func TestTrafficSettlementFailureLeavesResetUntouchedAndAllowsExplicitRestart(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "audit.sqlite"))
	if err != nil { t.Fatal(err) }
	defer st.Close()
	a := model.Account{ID: 1, Name: "local", Port: 23001, Tag: "local", Protocol: "vless", Enabled: true, QuotaBytes: 100, UpBytes: 40}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil { t.Fatal(err) }
	unavailable := errors.New("stats RPC unavailable")
	s := NewAccounts(st, &fakeApply{}).WithTrafficReader(func(context.Context) (xray.TrafficSnapshot, error) {
		return xray.TrafficSnapshot{}, unavailable
	})
	if err := s.ResetTrafficContext(context.Background(), 1); !errors.Is(err, ErrTrafficSettlement) || !errors.Is(err, unavailable) {
		t.Fatalf("reset should have been refused: %v", err)
	}
	got, err := st.Accounts()
	if err != nil || got[0].UpBytes != 40 { t.Fatalf("reset modified usage: %+v (%v)", got, err) }
	called := false
	settlement, restart := s.RestartCore(context.Background(), func() error { called = true; return nil })
	if !called || !errors.Is(settlement, unavailable) || restart != nil {
		t.Fatalf("operator recovery was blocked or lost the warning: %v %v %t", settlement, restart, called)
	}
}

func TestRestartSettlesTrafficBeforeInvokingCoreRestart(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "audit.sqlite"))
	if err != nil { t.Fatal(err) }
	defer st.Close()
	a := model.Account{ID: 1, Name: "local", Port: 23001, Tag: "local", Protocol: "vless", Enabled: true}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil { t.Fatal(err) }
	s := NewAccounts(st, &fakeApply{}).WithTrafficReader(func(context.Context) (xray.TrafficSnapshot, error) {
		return testTrafficSample("core", a.Tag, 81)()
	})
	settlement, restart := s.RestartCore(context.Background(), func() error {
		rows, err := st.Accounts()
		if err != nil || len(rows) != 1 || rows[0].AllTimeBytes != 81 {
			t.Fatalf("core restarted before usage was persisted: %+v (%v)", rows, err)
		}
		return nil
	})
	if settlement != nil || restart != nil { t.Fatalf("settle/restart: %v, %v", settlement, restart) }
}

func TestAccountUpdateKeepsNewlySettledTrafficAfterTagChange(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "traffic.sqlite"))
	if err != nil { t.Fatal(err) }
	defer st.Close()
	applier := &fakeApply{}
	s := NewAccounts(st, applier)
	in := accountcfg.Input{Name: "local", Port: 23971, Protocol: "vless", Enabled: true, ServerName: "example.com", QuotaBytes: 1000, MonthlyReset: true}
	view, err := s.Create(in)
	if err != nil { t.Fatal(err) }
	old, err := s.Raw(view.ID)
	if err != nil { t.Fatal(err) }
	if err := s.PollTraffic(time.Now(), testTrafficSample("old-core", old.Tag, 40)); err != nil { t.Fatal(err) }

	seen := 0
	s.WithTrafficReader(func(context.Context) (xray.TrafficSnapshot, error) {
		seen++
		if got := applier.last[0].Tag; got != old.Tag { t.Fatalf("settled after tag switched: %q", got) }
		return testTrafficSample("old-core", old.Tag, 85)()
	})
	in.Port++
	got, err := s.Update(view.ID, in)
	if err != nil { t.Fatal(err) }
	if seen != 1 || got.UpBytes != 85 || got.AllTime != 85 || got.Tag == old.Tag {
		t.Fatalf("account edit lost settled counters: %+v (reads=%d)", got, seen)
	}
	if err := s.PollTraffic(time.Now(), testTrafficSample("new-core", got.Tag, 7)); err != nil { t.Fatal(err) }
	list, err := s.List()
	if err != nil { t.Fatal(err) }
	if list[0].UpBytes != 92 || list[0].MonthUp != 92 || list[0].AllTime != 92 {
		t.Fatalf("changed tag lost or double-counted traffic: %+v", list[0])
	}
}

func TestTrafficPolicyDeferredWhileCountersStillAccumulate(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "traffic.sqlite"))
	if err != nil { t.Fatal(err) }
	defer st.Close()
	a := model.Account{ID: 1, Name: "local", Port: 23971, Tag: "local", Protocol: "vless", Enabled: true, QuotaBytes: 100}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil { t.Fatal(err) }
	applier := &fakeApply{}
	s := NewAccounts(st, applier)
	allowed := false
	s.SetTrafficPolicyGuard(func() (func(), bool) { return func(){}, allowed })
	now := time.Now()
	if err := s.PollTraffic(now, testTrafficSample("core", a.Tag, 120)); err != nil { t.Fatal(err) }
	got, err := s.Raw(1)
	if err != nil || !got.Enabled || got.AllTimeBytes != 120 || applier.calls != 0 {
		t.Fatalf("pending maintenance failed to defer policy: %+v / %d / %v", got, applier.calls, err)
	}
	allowed = true
	if err := s.PollTraffic(now, testTrafficSample("core", a.Tag, 125)); err != nil { t.Fatal(err) }
	got, err = s.Raw(1)
	if err != nil || got.Enabled || got.AllTimeBytes != 125 || applier.calls != 1 {
		t.Fatalf("policy failed to catch up: %+v / %d / %v", got, applier.calls, err)
	}
}

func TestPreRestoreCheckpointIncludesFinalTrafficSample(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "traffic.sqlite"))
	if err != nil { t.Fatal(err) }
	defer st.Close()
	a := model.Account{ID: 1, Name: "local", Port: 23971, Tag: "local", Protocol: "vless", Enabled: true}
	if err := st.ReplaceAccounts([]model.Account{a}); err != nil { t.Fatal(err) }
	hash, err := bcrypt.GenerateFromPassword([]byte("disposable-checkpoint-fixture"), bcrypt.MinCost)
	if err != nil { t.Fatal(err) }
	if err = st.SetAdmin("admin", string(hash)); err != nil { t.Fatal(err) }
	target, err := st.Snapshot()
	if err != nil { t.Fatal(err) }
	s := NewAccounts(st, &fakeApply{}).WithTrafficReader(func(context.Context) (xray.TrafficSnapshot, error) {
		return testTrafficSample("core", a.Tag, 120)()
	})
	refused := errors.New("could not write archive")
	err = s.RestoreSnapshotWithCheckpoint(target, func(current store.Snapshot) error {
		if current.Accounts[0].AllTimeBytes != 120 { t.Fatalf("backup omitted settled traffic: %+v", current.Accounts) }
		return refused
	})
	got, rawErr := s.Raw(1)
	if !errors.Is(err, refused) || rawErr != nil || got.AllTimeBytes != 120 {
		t.Fatalf("backup failure changed the live state: %+v / %v / %v", got, rawErr, err)
	}
}

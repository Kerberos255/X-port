package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

type saveGate struct{ entered, release chan struct{} }

func (g saveGate) Apply([]model.Account) error { close(g.entered); <-g.release; return nil }
func TestCLISettlementSurvivesWebAccountSave(t *testing.T) {
	db := filepath.Join(t.TempDir(), "xport.db")
	web, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	cli, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	a := model.Account{ID: 1, Name: "old", Port: 23001, Tag: "account-1", Protocol: "vless", Enabled: true, QuotaBytes: 1000}
	if err := web.ReplaceAccounts([]model.Account{a}); err != nil {
		t.Fatal(err)
	}
	read := func(bytes int64) func(context.Context) (xray.TrafficSnapshot, error) {
		return func(context.Context) (xray.TrafficSnapshot, error) {
			return xray.TrafficSnapshot{Generation: "core", Counters: map[string]xray.Counter{a.Tag: {Traffic: xray.Traffic{Up: bytes}, UpSeen: true}}}, nil
		}
	}
	gate := saveGate{make(chan struct{}), make(chan struct{})}
	webAccounts := NewAccounts(web, gate).WithTrafficReader(read(100))
	cliAccounts := NewAccounts(cli, nil).WithTrafficReader(read(150))
	done := make(chan error, 1)
	go func() {
		_, err := webAccounts.Create(accountcfg.Input{Name: "new", Enabled: true, Port: 23002, ServerName: "test.example"})
		done <- err
	}()
	select {
	case <-gate.entered:
	case err := <-done:
		t.Fatalf("never reached gate: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("gate timeout")
	}
	cliAccounts.SettleBeforeActivation()
	mid, midErr := web.Accounts()
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	fin, err := web.Accounts()
	if err != nil {
		t.Fatal(err)
	}
	_, stats, err := web.AccountsWithTraffic(time.Now().Format("2006-01"))
	if err != nil {
		t.Fatal(err)
	}
	if midErr != nil || len(mid) != 1 || len(fin) != 2 {
		t.Fatalf("unexpected accounts: %d, %d, %v", len(mid), len(fin), midErr)
	}
	if mid[0].UpBytes != 150 || fin[0].UpBytes != 150 || fin[0].AllTimeBytes != 150 || stats[1].MonthUp != 150 {
		t.Fatalf("unexpected result: mid %d, final quota %d lifetime %d month %d", mid[0].UpBytes, fin[0].UpBytes, fin[0].AllTimeBytes, stats[1].MonthUp)
	}
	if fin[1].AllTimeBytes != 0 || fin[1].TrafficKey == fin[0].TrafficKey {
		t.Fatal("new account inherited old traffic")
	}
	if err := cliAccounts.ResetTraffic(fin[0].ID); err != nil {
		t.Fatal(err)
	}
	after, err := web.Accounts()
	if err != nil || len(after) != 2 || after[0].UpBytes != 0 || after[0].AllTimeBytes != 150 {
		t.Fatalf("explicit reset must clear only quota and keep lifetime: %+v, %v", after, err)
	}
	if err := webAccounts.PollTraffic(time.Now(), func() (xray.TrafficSnapshot, error) { return read(155)(context.Background()) }); err != nil {
		t.Fatal(err)
	}
	after, err = web.Accounts()
	if err != nil || len(after) != 2 || after[0].UpBytes != 5 || after[0].AllTimeBytes != 155 {
		t.Fatalf("checkpoint must resume from the newest sample: %+v, %v", after, err)
	}
}

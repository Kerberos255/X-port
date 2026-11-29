package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/backup"
	"github.com/Kerberos255/X-port/internal/xray"
)

func TestManualBackupTrafficFreshness(t *testing.T) {
	for _, tt := range []struct {
		name         string
		readErr      error
		unconfigured bool
		want         int64
		fresh        bool
	}{
		{name: "live", want: 150, fresh: true},
		{name: "stopped core", readErr: xray.ErrStatsListenerAbsent, want: 100},
		{name: "collector error", readErr: errors.New("fixture collection error"), want: 100},
		{name: "reader not configured", unconfigured: true, want: 100},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, h := newSecurityTestServer(t)
			s.WithRuntime(RuntimeOptions{DataDir: t.TempDir()})
			cookie := loginSecurityTest(t, h)
			a, err := s.accounts.Create(accountcfg.Input{Name: "fixture", Enabled: true, Port: 25055, ServerName: "example.com"})
			if err != nil {
				t.Fatal(err)
			}
			sample := func(n int64) xray.TrafficSnapshot {
				return xray.TrafficSnapshot{Generation: "fixture-core", Counters: map[string]xray.Counter{
					a.Tag: {Traffic: xray.Traffic{Up: n}, UpSeen: true},
				}}
			}
			if err := s.accounts.PollTraffic(time.Now(), func() (xray.TrafficSnapshot, error) { return sample(100), nil }); err != nil {
				t.Fatal(err)
			}
			calls := 0
			if !tt.unconfigured {
				s.accounts.WithTrafficReader(func(ctx context.Context) (xray.TrafficSnapshot, error) {
					calls++
					if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 4*time.Second {
						t.Error("backup traffic read must have a bounded deadline")
					}
					return sample(150), tt.readErr
				})
			}
			req := httptest.NewRequest(http.MethodPost, "http://panel/api/backups", nil)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("backup failed: %d %s", rec.Code, rec.Body)
			}
			var result struct {
				backup.Info
				TrafficFresh *bool `json:"trafficFresh"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.TrafficFresh == nil || *result.TrafficFresh != tt.fresh {
				t.Fatalf("want trafficFresh=%v, response: %s", tt.fresh, rec.Body)
			}
			if !tt.unconfigured && calls != 1 {
				t.Fatalf("expected one live sample; got %d", calls)
			}
			archived, err := backup.Load(s.backupDir(), result.Name)
			if err != nil {
				t.Fatal(err)
			}
			if len(archived.Accounts) != 1 || len(archived.MonthlyTraffic) != 1 {
				t.Fatalf("unexpected backup shape: %d accounts, %d monthly rows", len(archived.Accounts), len(archived.MonthlyTraffic))
			}
			if archived.Accounts[0].AllTimeBytes != tt.want || archived.MonthlyTraffic[0].Up != tt.want {
				t.Fatalf("lifetime %d, month %d, want both %d", archived.Accounts[0].AllTimeBytes, archived.MonthlyTraffic[0].Up, tt.want)
			}
		})
	}
}

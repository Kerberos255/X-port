package server

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/backup"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/service"
)

type failedRestoreApplier struct{}

func (failedRestoreApplier) Apply([]model.Account) error {
	return errors.New("test Xray rollback failed")
}
func (failedRestoreApplier) ApplyWithRuntimeConfig([]model.Account, int, string) error {
	return errors.New("test Xray apply failed")
}

func TestRestoreUnconfirmedRollbackRequiresNewLogin(t *testing.T) {
	s, _ := newSecurityTestServer(t)
	s.accounts = service.NewAccounts(s.store, failedRestoreApplier{})
	h := s.WithRuntime(RuntimeOptions{DataDir: t.TempDir()}).Handler()
	snapshot, err := s.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Settings["xray_api_port"] = "10086"
	archive, err := backup.Create(s.backupDir(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	cookie := loginSecurityTest(t, h)
	req := httptest.NewRequest(http.MethodPost, "http://panel/api/backups/"+archive.Name+"/restore", nil)
	req.AddCookie(cookie)
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), `"loginRequired":true`) ||
		!strings.Contains(res.Body.String(), "rollback could not be confirmed") || strings.Contains(res.Body.String(), "were rolled back") {
		t.Fatalf("misleading restore response: %d %s", res.Code, res.Body)
	}
	req = httptest.NewRequest(http.MethodGet, "http://panel/api/settings", nil)
	req.AddCookie(cookie)
	res = httptest.NewRecorder()
	h.ServeHTTP(res, req)
	if res.Code != http.StatusUnauthorized {
		t.Fatalf("uncertain restore left an old session active: %d", res.Code)
	}
}

func TestRestorePanelPreflightPreservesCheckpointAndSession(t *testing.T) {
	for _, name := range []string{"occupied", "missing certificate", "pending API collision", "invalid address", "CLI override", "saved API collision under CLI override", "saved account collision under CLI override"} {
		t.Run(name, func(t *testing.T) {
			s, _ := newSecurityTestServer(t)
			listen := func() net.Listener {
				t.Helper()
				l, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { l.Close() })
				return l
			}
			current, occupied := listen(), listen()
			addr := current.Addr().String()
			if err := s.store.SetSetting("panel_listen", addr); err != nil {
				t.Fatal(err)
			}
			opts := RuntimeOptions{DataDir: t.TempDir(), PanelListen: addr}
			snapshot, err := s.store.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			port := strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port)
			want := http.StatusConflict
			switch name {
			case "occupied", "CLI override":
				snapshot.Settings["panel_listen"] = occupied.Addr().String()
				if name == "CLI override" {
					opts.PanelListenOverride = addr
					want = http.StatusOK
				}
			case "saved API collision under CLI override", "saved account collision under CLI override":
				opts.PanelListenOverride = addr
				snapshot.Settings["panel_listen"] = occupied.Addr().String()
				if name == "saved API collision under CLI override" {
					snapshot.Settings["xray_api_port"] = port
				} else {
					a, err := accountcfg.New(accountcfg.Input{Name: "fixture", Port: occupied.Addr().(*net.TCPAddr).Port, Protocol: "vless", Security: "none"}, 0)
					if err != nil {
						t.Fatal(err)
					}
					a.ID = 1
					snapshot.Accounts = []model.Account{a}
				}
			case "missing certificate":
				snapshot.Settings["panel_cert_file"] = filepath.Join(opts.DataDir, "no-cert")
				snapshot.Settings["panel_key_file"] = filepath.Join(opts.DataDir, "no-key")
				want = http.StatusBadRequest
			case "pending API collision":
				snapshot.Settings["panel_listen"] = occupied.Addr().String()
				snapshot.Settings["xray_api_port"] = port
			case "invalid address":
				snapshot.Settings["panel_listen"] = "127.0.0.1:0"
				want = http.StatusBadRequest
			}
			h := s.WithRuntime(opts).Handler()
			archive, err := backup.Create(s.backupDir(), snapshot)
			if err != nil {
				t.Fatal(err)
			}
			cookie := loginSecurityTest(t, h)
			request := func(method, path string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "http://panel"+path, nil)
				req.AddCookie(cookie)
				out := httptest.NewRecorder()
				h.ServeHTTP(out, req)
				return out
			}
			res := request(http.MethodPost, "/api/backups/"+archive.Name+"/restore")
			if res.Code != want {
				t.Fatalf("restore %d want %d: %s", res.Code, want, res.Body)
			}
			stored, _, err := s.store.Setting("panel_listen")
			if err != nil {
				t.Fatal(err)
			}
			backups, err := backup.List(s.backupDir())
			if err != nil {
				t.Fatal(err)
			}
			got := request(http.MethodGet, "/api/settings").Code
			if want == http.StatusOK {
				if stored != occupied.Addr().String() || len(backups) != 2 || got != http.StatusUnauthorized {
					t.Fatalf("expected restore and new login: %q / %d / %d", stored, len(backups), got)
				}
			} else if stored != addr || len(backups) != 1 || got != http.StatusOK {
				t.Fatalf("preflight changed existing state: %q / %d / %d", stored, len(backups), got)
			}
		})
	}
}

func TestRestoreDefersDuringFirewallConfirmation(t *testing.T) {
	s, _ := newSecurityTestServer(t)
	h := s.WithRuntime(RuntimeOptions{DataDir: t.TempDir()}).Handler()
	snapshot, err := s.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Settings["firewall_note:fixture"] = "saved note"
	archive, err := backup.Create(s.backupDir(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	key := firewallPendingKey("fixture")
	pending, err := s.firewallPendingSave("fixture", "fixture.timer", time.Now().Add(time.Minute).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	cookie := loginSecurityTest(t, h)
	run := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://panel"+path, nil)
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	out := run(http.MethodPost, "/api/backups/"+archive.Name+"/restore")
	if out.Code != 409 || !strings.Contains(out.Body.String(), "pending firewall") {
		t.Fatalf("%d: %s", out.Code, out.Body)
	}
	raw, _, err := s.store.Setting(key)
	if err != nil || !strings.Contains(raw, pending.Token) {
		t.Fatalf("guard changed state: %q/%v", raw, err)
	}
	if out = run(http.MethodGet, "/api/settings"); out.Code != 200 {
		t.Fatalf("guard cleared session: %d", out.Code)
	}
	if n, err := backup.List(s.backupDir()); err != nil || len(n) != 1 {
		t.Fatalf("blocked restore made checkpoint: %v/%v", n, err)
	}
	if err := s.store.SetSetting(key, ""); err != nil {
		t.Fatal(err)
	}
	if out = run(http.MethodPost, "/api/backups/"+archive.Name+"/restore"); out.Code != 200 {
		t.Fatalf("confirmed window ended: %d %s", out.Code, out.Body)
	}
	if note, _, err := s.store.Setting("firewall_note:fixture"); err != nil || note != "saved note" {
		t.Fatalf("note=%q %v", note, err)
	}
}

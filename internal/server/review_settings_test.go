package server

import (
	"encoding/json"
	"github.com/Kerberos255/X-port/internal/accountcfg"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsPreflightPanelListen(t *testing.T) {
	s, h := newSecurityTestServer(t)
	listen := func() net.Listener {
		t.Helper()
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		return l
	}
	current, occupied := listen(), listen()
	addr := current.Addr().String()
	s.panelListen = addr
	if err := s.store.SetSetting("panel_listen", addr); err != nil {
		t.Fatal(err)
	}
	cookie := loginSecurityTest(t, h)
	save := func(address string, code int, restart bool) {
		t.Helper()
		raw, _ := json.Marshal(settingsInput{PanelListen: address, XrayAPIPort: 10085, PortMin: 21000, PortMax: 60000})
		req := httptest.NewRequest(http.MethodPut, "http://panel/api/settings", strings.NewReader(string(raw)))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("status=%d, want %d: %s", rec.Code, code, rec.Body)
		}
		stored, _, err := s.store.Setting("panel_listen")
		want := addr
		if code == 200 {
			want = address
			var result struct{ RestartRequired bool }
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.RestartRequired != restart {
				t.Fatalf("restartRequired=%v, want %v: %v", result.RestartRequired, restart, err)
			}
		}
		if err != nil || stored != want {
			t.Fatalf("stored=%q, want %q: %v", stored, want, err)
		}
	}
	save("127.0.0.1:65536", http.StatusBadRequest, false)
	save("127.0.0.1:0", http.StatusBadRequest, false)
	save("127.0.0.1:10085", http.StatusConflict, false)
	save(occupied.Addr().String(), http.StatusConflict, false)
	save(addr, http.StatusOK, false)
	free := listen()
	freeAddr := free.Addr().String()
	if err := free.Close(); err != nil {
		t.Fatal(err)
	}
	save(freeAddr, http.StatusOK, true)
}

func TestLoginWaitsForStableCredentials(t *testing.T) {
	s, h := newSecurityTestServer(t)
	s.credentialsMu.Lock()
	req := httptest.NewRequest(http.MethodPost, "http://panel/api/login",
		strings.NewReader(`{"username":"admin","password":"correct-horse-battery"}`))
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	s.credentialsMu.Unlock()
	if out.Code != http.StatusServiceUnavailable || out.Header().Get("Retry-After") != "1" || len(out.Result().Cookies()) != 0 {
		t.Fatalf("login during credential commit: %d %v", out.Code, out.Header())
	}
	loginSecurityTest(t, h)
}

func TestAccountPortCannotClaimPendingPanelAddress(t *testing.T) {
	s, _ := newSecurityTestServer(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port, addr := l.Addr().(*net.TCPAddr).Port, l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.store.SetSetting("panel_listen", addr); err != nil {
		t.Fatal(err)
	}
	if _, err := s.accounts.Create(accountcfg.Input{Name: "fixture", Port: port}); err == nil ||
		!strings.Contains(err.Error(), "reserved for the configured panel") {
		t.Fatalf("pending panel port should be reserved: %v", err)
	}
}

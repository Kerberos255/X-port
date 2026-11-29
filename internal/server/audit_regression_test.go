package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Kerberos255/X-port/internal/accountcfg"
)

func TestLoginAtCapacityReturnsRetryAndRecovers(t *testing.T) {
	s, h := newSecurityTestServer(t)
	body := `{"username":"admin","password":"correct-horse-battery"}`
	for i := 0; i < cap(s.loginSlots); i++ {
		s.loginSlots <- struct{}{}
	}
	blocked := httptest.NewRecorder()
	h.ServeHTTP(blocked, httptest.NewRequest(http.MethodPost, "http://panel/api/login", strings.NewReader(body)))
	if blocked.Code != http.StatusTooManyRequests || blocked.Header().Get("Retry-After") != "1" ||
		blocked.Header().Get("Set-Cookie") != "" {
		t.Fatalf("capacity response: %d %v", blocked.Code, blocked.Header())
	}
	<-s.loginSlots
	loginSecurityTest(t, h)
	if len(s.loginSlots) != cap(s.loginSlots)-1 {
		t.Fatal("successful login leaked a slot")
	}

	bad := httptest.NewRecorder()
	h.ServeHTTP(bad, httptest.NewRequest(http.MethodPost, "http://panel/api/login",
		strings.NewReader(`{"username":"admin","password":"incorrect"}`)))
	if bad.Code != http.StatusUnauthorized || len(s.loginSlots) != cap(s.loginSlots)-1 {
		t.Fatalf("failed login response or leaked slot: %d", bad.Code)
	}
}

func TestOverviewCountsAccountsWithoutLoadingEditorList(t *testing.T) {
	s, h := newSecurityTestServer(t)
	cookie := loginSecurityTest(t, h)
	check := func(wantTotal, wantEnabled int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://panel/api/overview", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		var body struct {
			Accounts map[string]int
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil ||
			body.Accounts["total"] != wantTotal || body.Accounts["enabled"] != wantEnabled {
			t.Fatalf("wanted %d/%d; got %d %s", wantEnabled, wantTotal, rec.Code, rec.Body.String())
		}
	}
	accounts := s.accounts
	s.accounts = nil
	check(0, 0)
	for i := range 3 {
		if _, err := accounts.Create(accountcfg.Input{
			Name: "fixture", Port: 25730 + i, Enabled: i != 1, ServerName: "example.com",
		}); err != nil {
			t.Fatal(err)
		}
	}
	check(3, 2)
}

func TestTruncatedBackupUploadLeavesNoFile(t *testing.T) {
	s, h := newSecurityTestServer(t)
	s.dataDir = t.TempDir()
	h = s.Handler()
	cookie := loginSecurityTest(t, h)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "http://panel"+path, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	created := call(http.MethodPost, "/api/backups", "")
	var info struct{ Name string }
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &info) != nil {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	full := call(http.MethodGet, "/api/backups/"+info.Name+"/download", "")
	if full.Code != http.StatusOK || full.Body.Len() <= 8 {
		t.Fatalf("download: %d", full.Code)
	}
	truncated := full.Body.String()[:full.Body.Len()-8]
	rejected := call(http.MethodPost, "/api/backups/import", truncated)
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("import accepted truncated archive: %d %s", rejected.Code, rejected.Body.String())
	}
	files, err := os.ReadDir(s.backupDir())
	if err != nil || len(files) != 1 || files[0].Name() != info.Name {
		t.Fatalf("unexpected files after rejected import: %v (%v)", files, err)
	}
}

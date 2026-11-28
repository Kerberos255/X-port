package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

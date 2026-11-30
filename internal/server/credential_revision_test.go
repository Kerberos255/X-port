package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kerberos255/X-port/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestAccountMaintenanceRevokesPanelSessionsWithoutRestart(t *testing.T) {
	s, h := newSecurityTestServer(t)
	first := loginSecurityTest(t, h)
	cli, err := store.Open(filepath.Join(s.store.Dir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	check := func(cookie *http.Cookie, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "http://panel/api/health", nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("health status %d, want %d", rec.Code, want)
		}
	}
	login := func(name, password string) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://panel/api/login",
			strings.NewReader(`{"username":"`+name+`","password":"`+password+`"}`))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
			t.Fatalf("new credentials rejected: HTTP %d", rec.Code)
		}
		return rec.Result().Cookies()[0]
	}
	check(first, http.StatusOK)
	old, err := cli.Admin("admin")
	if err != nil {
		t.Fatal(err)
	}
	base, err := cli.CredentialRevision(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ApplySettings(nil, "admin", strings.Repeat("中", 43), old.PasswordHash); err == nil {
		t.Fatal("accepted oversized username")
	}
	if _, err := cli.ApplySettings(map[string]string{"panel_domain": "example.test"}, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if rev, err := cli.CredentialRevision(context.Background()); err != nil || rev != base {
		t.Fatalf("rejected edit or ordinary settings affected credential revision: %d %v", rev, err)
	}
	check(first, http.StatusOK)

	hash, err := bcrypt.GenerateFromPassword([]byte("fixture-new-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cli.ApplySettings(nil, "admin", "admin", string(hash)); err != nil {
		t.Fatal(err)
	}
	check(first, http.StatusUnauthorized)
	second := login("admin", "fixture-new-password")
	check(second, http.StatusOK)

	if _, err := cli.ApplySettings(nil, "admin", "renamed", string(hash)); err != nil {
		t.Fatal(err)
	}
	// Return to the previous name and credentials before the next request.
	// An earlier login must still stay revoked.
	if _, err := cli.ApplySettings(nil, "renamed", "admin", string(hash)); err != nil {
		t.Fatal(err)
	}
	check(second, http.StatusUnauthorized)
	third := login("admin", "fixture-new-password")
	check(third, http.StatusOK)
}

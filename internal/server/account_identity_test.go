package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Kerberos255/X-port/internal/accountcfg"
)

func TestAccountIdentityGuardsStalePanelActionsAfterRestore(t *testing.T) {
	s, h := newSecurityTestServer(t)
	cookie := loginSecurityTest(t, h)
	call := func(method, path, body, identity string, expectedStatus int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://panel"+path, strings.NewReader(body))
		req.AddCookie(cookie)
		req.Header.Set("Content-Type", "application/json")
		if identity != "" {
			req.Header.Set(accountIdentityHeader, identity)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != expectedStatus {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rec.Code, expectedStatus, rec.Body)
		}
		return rec
	}
	var original, replacement accountcfg.View
	getView := func(rec *httptest.ResponseRecorder, into *accountcfg.View) {
		t.Helper()
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	getView(call("POST", "/api/accounts", `{"name":"original","protocol":"socks","enabled":true}`, "", 201), &original)
	if len(original.Identity) != 64 {
		t.Fatalf("invalid identity %q", original.Identity)
	}
	path := "/api/accounts/" + itoa(original.ID)
	oldSnapshot, err := s.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	call("DELETE", path, "", original.Identity, 200)
	getView(call("POST", "/api/accounts", `{"name":"other","protocol":"socks","enabled":true}`, "", 201), &replacement)
	if replacement.ID <= original.ID {
		t.Fatalf("new ID %d reused old ID %d", replacement.ID, original.ID)
	}
	call("PUT", path, `{"name":"old draft","protocol":"socks","enabled":true}`, original.Identity, 412)
	replacementRecord, err := s.accounts.Raw(replacement.ID)
	if err != nil {
		t.Fatal(err)
	}

	// A backup may still intentionally bring the same logical account back.
	if err := s.accounts.RestoreSnapshot(oldSnapshot); err != nil {
		t.Fatal(err)
	}
	call("GET", path, "", "", 401)
	cookie = loginSecurityTest(t, h)
	var same accountcfg.View
	getView(call("GET", path, "", "", 200), &same)
	if same.Identity != original.Identity {
		t.Fatalf("an unchanged restored account lost its identity")
	}

	// A different backup may carry the same numeric ID for a different
	// logical account. Simulate independently created account identities.
	otherSnapshot := oldSnapshot
	otherSnapshot.Accounts[0].Name = "restored replacement"
	otherSnapshot.Accounts[0].TrafficKey = replacementRecord.TrafficKey
	if err := s.accounts.RestoreSnapshot(otherSnapshot); err != nil {
		t.Fatal(err)
	}
	call("GET", path, "", "", 401)
	cookie = loginSecurityTest(t, h)
	routes := []struct{ method, suffix, body string }{
		{"PUT", "", `{"name":"old draft","protocol":"socks","enabled":true}`},
		{"DELETE", "", ""},
		{"POST", "/clone", `{"name":"old clone"}`},
		{"PATCH", "/enabled", `{"enabled":false}`},
		{"POST", "/traffic/reset", "{}"},
		{"GET", "/expert", ""},
		{"PUT", "/expert", "{}"},
	}
	for _, route := range routes {
		call(route.method, path+route.suffix, route.body, original.Identity, 412)
	}
	getView(call("GET", path, "", "", 200), &replacement)
	if replacement.Identity == original.Identity || replacement.Name != "restored replacement" || !replacement.Enabled {
		t.Fatalf("stale action changed replacement: %+v", replacement)
	}
	// A refreshed panel still can operate on the intended account.
	call("PATCH", path+"/enabled", `{"enabled":false}`, replacement.Identity, 200)
	call("DELETE", path, "", replacement.Identity, 200)
}

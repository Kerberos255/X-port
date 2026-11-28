package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestIndependentSettingsAndCredentials(t *testing.T) {
	s, h := newSecurityTestServer(t)
	session := loginSecurityTest(t, h)
	otherSession := loginSecurityTest(t, h)
	send := func(method, path string, payload any, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://panel"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	expect := func(res *httptest.ResponseRecorder, code int) {
		t.Helper()
		if res.Code != code {
			t.Fatalf("status=%d, want %d: %s", res.Code, code, res.Body)
		}
	}
	const settings = "/api/settings"
	const credentials = settings + "/credentials"
	before, err := s.store.Admin("admin")
	if err != nil {
		t.Fatal(err)
	}
	expect(send("PUT", settings, map[string]any{
		"panelListen": "127.0.0.1:8080", "xrayApiPort": 10085, "portMin": 21000, "portMax": 60000,
	}, session), 200)
	after, err := s.store.Admin("admin")
	if err != nil || after.PasswordHash != before.PasswordHash {
		t.Fatal("general settings changed credentials")
	}

	secret := map[string]any{"adminUsername": "new-admin", "newPassword": "replacement-test-password", "currentPassword": "not-the-password"}
	expect(send("PUT", credentials, secret, nil), 401)
	expect(send("PUT", credentials, secret, session), 403)
	secret["currentPassword"] = "correct-horse-battery"
	secret["portMin"] = 23456
	expect(send("PUT", credentials, secret, session), 400)
	delete(secret, "portMin")

	updated := send("PUT", credentials, secret, session)
	expect(updated, 200)
	cookies := updated.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("credential update did not issue new session")
	}
	expect(send("GET", settings, nil, session), 401)
	expect(send("GET", settings, nil, otherSession), 401)
	fresh := send("GET", settings, nil, cookies[0])
	expect(fresh, 200)
	var view settingsView
	if err := json.Unmarshal(fresh.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.AdminUsername != "new-admin" || view.PortMin != 21000 || view.XrayAPIPort != 10085 || view.PanelListen != "127.0.0.1:8080" {
		t.Fatalf("unexpected settings after changing credentials: %+v", view)
	}
	admin, err := s.store.Admin("new-admin")
	if err != nil || bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("replacement-test-password")) != nil {
		t.Fatal("replacement password was not saved")
	}
}

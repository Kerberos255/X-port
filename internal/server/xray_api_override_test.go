package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSettingsPreserveSavedXrayAPIPortUnderOverride(t *testing.T) {
	s, _ := newSecurityTestServer(t)
	if err := s.store.SetSetting("xray_api_port", "10086"); err != nil {
		t.Fatal(err)
	}
	h := s.WithRuntime(RuntimeOptions{XrayAPIPortOverride: 10087}).Handler()
	cookie := loginSecurityTest(t, h)
	send := func(method string, payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, "http://panel/api/settings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	assertView := func() {
		t.Helper()
		out := send(http.MethodGet, nil)
		var view settingsView
		if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || out.Code != 200 ||
			!view.XrayAPIPortOverridden || view.XrayAPIPort != 10087 {
			t.Fatalf("GET: status %d, view %+v, error %v", out.Code, view, err)
		}
	}
	assertView()
	payload := map[string]any{"panelListen": "127.0.0.1:8080", "portMin": 21000, "portMax": 60000}
	payload["xrayApiPort"] = 10088
	if out := send(http.MethodPut, payload); out.Code != 409 {
		t.Fatalf("changed override: %d %s", out.Code, out.Body)
	}
	// Saving unrelated settings works both with a visible (read-only)
	// effective port in the payload and with the field omitted.
	payload["xrayApiPort"] = 10087
	for i := 0; i < 2; i++ {
		if out := send(http.MethodPut, payload); out.Code != 200 {
			t.Fatalf("save with override: %d %s", out.Code, out.Body)
		}
		delete(payload, "xrayApiPort")
	}
	if saved, _, err := s.store.Setting("xray_api_port"); err != nil || saved != "10086" {
		t.Fatalf("saved port = %q, error %v", saved, err)
	}
	assertView()
}

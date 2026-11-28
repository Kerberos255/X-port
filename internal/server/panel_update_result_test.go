package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPanelVersionReportsOnlyMatchingUpdateOutcome(t *testing.T) {
	s, h := newSecurityTestServer(t)
	s.dataDir = t.TempDir()
	id := strings.Repeat("a", 32)
	for _, expected := range []string{"pending", "updated", "rolled_back", "rollback_failed"} {
		if err := writePanelUpdateResult(s.panelUpdateResultPath(), id, expected); err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{"", "?update=" + strings.Repeat("b", 32), "?update=" + id} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://panel/api/xport/version"+query, nil))
			var result map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &result); rec.Code != http.StatusOK || err != nil {
				t.Fatalf("version probe: %d %s (%v)", rec.Code, rec.Body, err)
			}
			want := ""
			if query == "?update="+id {
				want = expected
			}
			if result["updateResult"] != want {
				t.Fatalf("query %q: got %q, want %q", query, result["updateResult"], want)
			}
		}
	}
}

func TestPendingPanelUpdateGatesFreshProcessUntilOutcomeOrExpiry(t *testing.T) {
	old, _ := newSecurityTestServer(t)
	replacement, handler := newSecurityTestServer(t)
	old.dataDir = t.TempDir()
	replacement.dataDir = old.dataDir
	id := newPanelUpdateID()
	write := func(status string) {
		t.Helper()
		if err := writePanelUpdateResult(old.panelUpdateResultPath(), id, status); err != nil {
			t.Fatal(err)
		}
	}
	write("pending")
	cookie := loginSecurityTest(t, handler)
	request := func(method, path, body string) int {
		t.Helper()
		req := httptest.NewRequest(method, "http://panel"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	if got := request(http.MethodGet, "/api/accounts", ""); got != http.StatusOK {
		t.Fatalf("read-only accounts should stay available: %d", got)
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/accounts", "{}"},
		{http.MethodPost, "/api/xray/restart", "{}"},
		{http.MethodDelete, "/api/backups/safe.tar.gz", ""},
		{http.MethodPost, "/api/backups/import", ""},
		{http.MethodPut, "/api/firewall/notes", `{"id":"rule","note":"test"}`},
		{http.MethodPost, "/api/firewall/rules", `{"action":"add","port":31971,"protocol":"tcp"}`},
	} {
		if got := request(tc.method, tc.path, tc.body); got != http.StatusConflict {
			t.Errorf("%s %s during update: %d", tc.method, tc.path, got)
		}
	}
	if unlock, ok := replacement.TrafficPolicyGuard(); ok {
		unlock()
		t.Fatal("quota/expiry reconciliation was allowed")
	}
	checkAvailable := func() {
		t.Helper()
		if !replacement.acquireMaintenance(httptest.NewRecorder()) {
			t.Fatal("maintenance remained blocked")
		}
		replacement.maintenanceMu.Unlock()
	}
	write("updated")
	checkAvailable()
	write("rolled_back")
	checkAvailable()
	write("rollback_failed")
	checkAvailable()
	write("pending")
	oldTime := time.Now().Add(-panelUpdateResultLifetime - time.Minute)
	if err := os.Chtimes(old.panelUpdateResultPath(), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	checkAvailable()
	if got := replacement.panelUpdateResult(id); got != "" {
		t.Fatalf("expired outcome was exposed: %q", got)
	}
	write("pending\nmalformed")
	checkAvailable()
}

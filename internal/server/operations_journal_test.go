//go:build linux

package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestJournalReportsConfiguredUnit(t *testing.T) {
	dir := t.TempDir()
	journal := "#!/bin/sh\n[ \"$1\" = -u ] || exit 2\ncase \"$2\" in\nfailing.service) exit 1;;\n*) printf '%s\\n' \"$2\";;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(journal), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	srv := (&Server{}).WithRuntime(RuntimeOptions{XrayService: "custom-xray.service", PanelService: "failing.service"})
	for _, tc := range []struct {
		path   string
		status int
		unit   string
	}{
		{"/api/logs?service=xray", 200, "custom-xray.service"},
		{"/api/logs?service=xport", 502, "failing.service"},
	} {
		res := httptest.NewRecorder()
		srv.logs(res, httptest.NewRequest("GET", tc.path, nil))
		var body struct {
			JournalUnit string
			Logs        string
			Error       string
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if res.Code != tc.status || body.JournalUnit != tc.unit {
			t.Fatalf("%s: got HTTP %d and %+v", tc.path, res.Code, body)
		}
		if tc.status == 200 && body.Logs != tc.unit+"\n" || tc.status == 502 && body.Error == "" {
			t.Fatalf("%s: unexpected payload %+v", tc.path, body)
		}
	}

	res := httptest.NewRecorder()
	srv.logs(res, httptest.NewRequest("GET", "/api/logs?service=xray&download=1", nil))
	if res.Code != 200 || res.Body.String() != "custom-xray.service\n" ||
		res.Header().Get("Content-Disposition") != "attachment; filename=\"xport-xray-log.txt\"" {
		t.Fatalf("unexpected download: HTTP %d, headers %v, body %q", res.Code, res.Header(), res.Body.String())
	}
}

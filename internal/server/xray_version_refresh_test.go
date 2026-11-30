package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	sysinfo "github.com/Kerberos255/X-port/internal/system"
	"github.com/Kerberos255/X-port/internal/xray"
)

func TestOverviewRefreshesCoreVersionAfterUpdateAndRollback(t *testing.T) {
	assetName := map[string]string{"amd64": "Xray-linux-64.zip", "arm64": "Xray-linux-arm64-v8a.zip"}[runtime.GOARCH]
	if assetName == "" {
		t.Skip("architecture not supported by the Xray updater")
	}
	const old, next = "26.10.31", "26.11.1"
	versionProbe := func(version string) string {
		return "#!/bin/sh\nif [ \"$1\" = version ]; then echo 'Xray " + version + "'; fi\n"
	}
	var bundle bytes.Buffer
	zw := zip.NewWriter(&bundle)
	for _, file := range []struct{ name, data string }{{"xray", versionProbe(next)}, {"geoip.dat", "fixture"}, {"geosite.dat", "fixture"}} {
		f, err := zw.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(file.data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(bundle.Bytes())
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			_, _ = w.Write(bundle.Bytes())
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v%s","assets":[{"name":%q,"digest":"sha256:%x","size":%d,"browser_download_url":%q}]}]`, next, assetName, digest, bundle.Len(), "http://"+r.Host+"/asset")
	}))
	defer releases.Close()
	dir := t.TempDir()
	binary, config := filepath.Join(dir, "xray"), filepath.Join(dir, "config.json")
	if err := os.WriteFile(binary, []byte(versionProbe(old)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	s, h := newSecurityTestServer(t)
	s.updater = &xray.Updater{BinaryPath: binary, ConfigPath: config, Client: releases.Client(), ReleasesURL: releases.URL}
	s.xrayStatus = sysinfo.NewCoreStatus(binary, "", nil)
	cookie := loginSecurityTest(t, h)
	request := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://panel"+path, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
		return rec
	}
	check := func(want string) {
		t.Helper()
		res := request("GET", "/api/overview", "", 200)
		var data struct {
			System struct {
				Version string `json:"xrayVersion"`
			}
		}
		if err := json.Unmarshal(res.Body.Bytes(), &data); err != nil || data.System.Version != want {
			t.Fatalf("overview: want %s, response %s, error %v", want, res.Body.String(), err)
		}
	}
	check(old)
	request("POST", "/api/xray/update", `{"expectedVersion":"26.10.31"}`, 409)
	check(old)
	request("POST", "/api/xray/update", `{"expectedVersion":"26.11.1"}`, 200)
	check(next)
	request("POST", "/api/xray/rollback", "", 200)
	check(old)
}

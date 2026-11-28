package xray

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func xrayReleaseArchive(t *testing.T) []byte {
	return xrayReleaseArchiveWithBinary(t, []byte("#!/bin/sh\nif [ \"$1\" = version ]; then echo 'Xray 26.9.9'; exit 0; fi\nif [ \"$1\" = run ]; then exit 0; fi\nexit 0\n"))
}

func xrayReleaseArchiveWithBinary(t *testing.T, binary []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := []struct {
		name string
		mode os.FileMode
		body string
	}{
		{"xray", 0755, string(binary)},
		{"geoip.dat", 0644, "geoip-test-data"},
		{"geosite.dat", 0644, "geosite-test-data"},
	}
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func releaseServer(t *testing.T, archive []byte) *httptest.Server {
	t.Helper()
	sum := sha256.Sum256(archive)
	assetName, err := linuxAssetName()
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x.zip" {
			_, _ = w.Write(archive)
			return
		}
		fmt.Fprintf(w, `[{"tag_name":"v26.9.9","draft":false,"prerelease":false,"published_at":"2026-09-08T22:28:10Z","assets":[{"name":%q,"size":%d,"digest":"sha256:%x","browser_download_url":%q}]}]`, assetName, len(archive), sum, srv.URL+"/x.zip")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdaterInstallsVerifiedBinaryAndBootstrapsGeodata(t *testing.T) {
	archive := xrayReleaseArchive(t)
	srv := releaseServer(t, archive)
	dir := t.TempDir()
	bin := filepath.Join(dir, "xray")
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	u := Updater{BinaryPath: bin, ConfigPath: cfg, Client: srv.Client(), ReleasesURL: srv.URL}
	info, err := u.Update(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if info.Current != "26.9.9" || info.Available {
		t.Fatalf("%+v", info)
	}
	for _, name := range []string{"xray", "geoip.dat", "geosite.dat"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
		if st.Size() == 0 {
			t.Fatalf("%s is empty", name)
		}
	}
}

func TestUpdaterPreservesExistingGeodata(t *testing.T) {
	archive := xrayReleaseArchive(t)
	srv := releaseServer(t, archive)
	dir := t.TempDir()
	bin := filepath.Join(dir, "xray")
	cfg := filepath.Join(dir, "config.json")
	oldGeoIP := []byte("keep-old-geoip")
	oldGeoSite := []byte("keep-old-geosite")
	if err := os.WriteFile(cfg, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geoip.dat"), oldGeoIP, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geosite.dat"), oldGeoSite, 0644); err != nil {
		t.Fatal(err)
	}
	u := Updater{BinaryPath: bin, ConfigPath: cfg, Client: srv.Client(), ReleasesURL: srv.URL}
	if _, err := u.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	gotGeoIP, err := os.ReadFile(filepath.Join(dir, "geoip.dat"))
	if err != nil {
		t.Fatal(err)
	}
	gotGeoSite, err := os.ReadFile(filepath.Join(dir, "geosite.dat"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotGeoIP, oldGeoIP) || !bytes.Equal(gotGeoSite, oldGeoSite) {
		t.Fatalf("existing GeoData was overwritten")
	}
}

func TestUpdaterSettlesBeforeReplacingLiveFiles(t *testing.T) {
	srv := releaseServer(t, xrayReleaseArchive(t))
	dir := t.TempDir()
	// A benign service stub ensures all three transitions stay in this test.
	systemctl := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(systemctl, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	bin := filepath.Join(dir, "xray")
	geo := filepath.Join(dir, "geoip.dat")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'Xray 26.9.8'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(geo, []byte("previous-rules"), 0644); err != nil {
		t.Fatal(err)
	}
	u := Updater{BinaryPath: bin, Service: "fixture.service", Client: srv.Client(), ReleasesURL: srv.URL}

	check := func(wantVersion string) *int {
		calls := 0
		u.BeforeActivation = func() {
			calls++
			raw, err := os.ReadFile(geo)
			if err != nil || string(raw) != "previous-rules" || binaryVersion(bin) != wantVersion {
				t.Fatalf("settlement invoked after replacing live files: rules=%q binary=%q err=%v", raw, binaryVersion(bin), err)
			}
		}
		return &calls
	}
	calls := check("26.9.8")
	if _, err := u.Update(context.Background()); err != nil || *calls != 1 {
		t.Fatalf("core update: calls=%d, err=%v", *calls, err)
	}
	if _, err := u.Update(context.Background()); err != nil || *calls != 1 {
		t.Fatalf("no-op core update: calls=%d, err=%v", *calls, err)
	}
	calls = check("26.9.9")
	if _, err := u.Rollback(); err != nil || *calls != 1 {
		t.Fatalf("core rollback: calls=%d, err=%v", *calls, err)
	}
	calls = check("26.9.8")
	if _, err := u.UpdateGeodata(context.Background()); err != nil || *calls != 1 {
		t.Fatalf("GeoData update: calls=%d, err=%v", *calls, err)
	}
	if _, err := u.UpdateGeodata(context.Background()); err != nil || *calls != 1 {
		t.Fatalf("no-op GeoData update: calls=%d, err=%v", *calls, err)
	}
}

func TestCoreUpdatePreflightsTheEffectiveGeoDataBeforeTouchingLiveFiles(t *testing.T) {
	// Require both an installed (preserved) file and a bundled (missing) file,
	// plus local custom data. Deliberately poison the parent's env overrides.
	candidate := []byte(`#!/bin/sh
if [ "$1" = version ]; then echo 'Xray 26.9.9'; exit 0; fi
[ "$(cat "$XRAY_LOCATION_ASSET/geoip.dat")" = installed ] &&
[ "$(cat "$XRAY_LOCATION_ASSET/geosite.dat")" = geosite-test-data ] &&
[ "$(cat "$XRAY_LOCATION_ASSET/custom.dat")" = custom ] &&
[ -z "$(env | grep '^xray\.location\.asset=')" ]
`)
	for _, preserve := range []string{"installed", "invalid"} {
		t.Run(preserve, func(t *testing.T) {
			release := releaseServer(t, xrayReleaseArchiveWithBinary(t, candidate))
			t.Setenv("XRAY_LOCATION_ASSET", t.TempDir())
			t.Setenv("xray.location.asset", t.TempDir())
			dir := t.TempDir()
			bin := filepath.Join(dir, "xray")
			writeFakeXray(t, bin, "26.9.8")
			for name, data := range map[string]string{"geoip.dat": preserve, "custom.dat": "custom", "config.json": "{}"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
					t.Fatal(err)
				}
			}
			u := Updater{BinaryPath: bin, ConfigPath: filepath.Join(dir, "config.json"), Client: release.Client(), ReleasesURL: release.URL}
			_, err := u.Update(context.Background())
			if preserve == "invalid" {
				if err == nil || !strings.Contains(err.Error(), "rejected current config with installed rules") {
					t.Fatalf("unusable installed assets were not rejected: %v", err)
				}
				if binaryVersion(bin) != "26.9.8" {
					t.Fatal("validation failure replaced the live binary")
				}
				if _, err := os.Stat(filepath.Join(dir, "geosite.dat")); !os.IsNotExist(err) {
					t.Fatalf("validation failure changed files on disk: %v", err)
				}
			} else if err != nil || binaryVersion(bin) != "26.9.9" {
				t.Fatalf("valid effective asset configuration was rejected: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "geoip.dat"))
			if err != nil || string(got) != preserve {
				t.Fatalf("installed rule overwritten: %q %v", got, err)
			}
		})
	}
}

func TestCoreUpdateWithRealXrayAndPreservedGeoData(t *testing.T) {
	archive := os.Getenv("XPORT_INTEGRATION_XRAY_ARCHIVE")
	if archive == "" {
		t.Skip("real verified Xray archive not supplied")
	}
	body, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sourceDir := t.TempDir()
	if err := extractSelected(archive, sourceDir); err != nil {
		t.Fatal(err)
	}
	release := releaseServer(t, body)
	for _, valid := range []bool{false, true} {
		t.Run(fmt.Sprint(valid), func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "xray")
			writeFakeXray(t, bin, "26.9.8")
			cfg := filepath.Join(dir, "config.json")
			if err := os.WriteFile(cfg, []byte(`{"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"rules":[{"type":"field","ip":["geoip:private"],"outboundTag":"direct"}]}}`), 0644); err != nil {
				t.Fatal(err)
			}
			geo := filepath.Join(dir, "geoip.dat")
			if valid {
				err = copyFile(filepath.Join(sourceDir, "geoip.dat"), geo, 0644)
			} else {
				err = os.WriteFile(geo, []byte("bad fixture"), 0644)
			}
			if err != nil {
				t.Fatal(err)
			}
			u := Updater{BinaryPath: bin, ConfigPath: cfg, Client: release.Client(), ReleasesURL: release.URL}
			info, err := u.Update(context.Background())
			if valid {
				if err != nil || info.Current == "" || info.Current == "26.9.8" {
					t.Fatalf("new binary did not activate with valid local data: %+v %v", info, err)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), "rejected current config with installed rules") {
					t.Fatalf("expected rejection with installed corrupted rules: %v", err)
				}
				if binaryVersion(bin) != "26.9.8" {
					t.Fatal("invalid installed asset touched the old core")
				}
				if _, err := os.Stat(filepath.Join(dir, "geosite.dat")); !os.IsNotExist(err) {
					t.Fatalf("preflight touched rule files: %v", err)
				}
			}
		})
	}
}

package xray

import (
	"context"
	"errors"
	"fmt"
	"github.com/Kerberos255/X-port/internal/releaseversion"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestOlderStableCoreIsNotOfferedAsUpdate(t *testing.T) {
	asset, _ := linuxAssetName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":"v26.10.30","assets":[{"name":%q}]}]`, asset)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "xray")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho Xray 26.10.31\n"), 0755); err != nil {
		t.Fatal(err)
	}
	u := Updater{BinaryPath: path, ReleasesURL: srv.URL, Client: srv.Client()}
	got, _, err := u.Check(context.Background())
	if err != nil || got.Available {
		t.Fatalf("expected downgrade blocked; got %+v %v", got, err)
	}
	t.Logf("current=%s published=%s offered=%t", got.Current, got.Latest, got.Available)
}

func TestUpdateRejectsChangedReleaseBeforeDownload(t *testing.T) {
	asset, err := linuxAssetName()
	if err != nil {
		t.Skip(err)
	}
	var newer atomic.Bool
	var downloads atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			downloads.Add(1)
			http.Error(w, "unexpected download", 500)
			return
		}
		tag := "v26.10.32"
		if newer.Load() {
			tag = "v26.10.33"
		}
		fmt.Fprintf(w, `[{"tag_name":%q,"assets":[{"name":%q,"size":8,"browser_download_url":%q}]}]`, tag, asset, "http://"+r.Host+"/asset")
	}))
	defer srv.Close()
	u := Updater{BinaryPath: filepath.Join(t.TempDir(), "xray"), ReleasesURL: srv.URL, Client: srv.Client()}
	info, _, err := u.Check(context.Background())
	if err != nil || !info.Available {
		t.Fatalf("check: %+v %v", info, err)
	}
	old := info.Latest
	newer.Store(true)
	if _, err := u.UpdateExpected(context.Background(), old); !errors.Is(err, releaseversion.ErrTargetChanged) {
		t.Fatalf("Xray update: %v", err)
	}
	if _, err := u.UpdateGeodataExpected(context.Background(), old); !errors.Is(err, releaseversion.ErrTargetChanged) {
		t.Fatalf("GeoData update: %v", err)
	}
	if downloads.Load() != 0 {
		t.Fatal("a release the user did not confirm was downloaded")
	}
}

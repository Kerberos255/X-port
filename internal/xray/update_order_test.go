package xray

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

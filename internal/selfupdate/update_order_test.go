package selfupdate

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOlderStablePanelIsNotOfferedAsUpdate(t *testing.T) {
	asset, _ := assetName()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":"v0.3.1","assets":[{"name":%q}]}]`, asset)
	}))
	defer srv.Close()
	u := Updater{CurrentVersion: "0.3.2", ReleasesURL: srv.URL, Client: srv.Client()}
	got, _, err := u.Check(context.Background())
	if err != nil || got.Available {
		t.Fatalf("expected downgrade blocked; got %+v %v", got, err)
	}
	t.Logf("current=%s published=%s offered=%t", got.Current, got.Latest, got.Available)
}

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kerberos255/X-port/internal/store"
)

func TestCLIPanelProbeFollowsRunningOverrideAndRefusesWrongListener(t *testing.T) {
	context := context.Background()
	p := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/xport/version" {
			t.Errorf("wrong URL: %s", r.URL)
		}
		fmt.Fprint(w, `{"version":"0.3.2","instance":"live-panel"}`)
	}))
	defer p.Close()
	url, err := url.Parse(p.URL)
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	running, err := parseRunningPanel(10, []string{"/usr/local/bin/xport", "serve", "--data", data, "--listen=" + url.Host, "--xray-api-port", "11000"})
	if err != nil || running.data != data || running.override != url.Host {
		t.Fatalf("effective runtime: %+v (%v)", running, err)
	}
	st, err := store.Open(dbPath(data))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for k, v := range map[string]string{"panel_listen": "127.0.0.1:1", "panel_cert_file": "/custom/cert.pem"} {
		if err := st.SetSetting(k, v); err != nil {
			t.Fatal(err)
		}
	}
	probe, err := cliPanelProbe(running, st)
	if err != nil || probe != p.URL+"/api/xport/version" {
		t.Fatalf("wrong target: %s (%v)", probe, err)
	}
	if instance, err := checkLivePanel(context, probe, "0.3.2"); err != nil || instance != "live-panel" {
		t.Fatalf("TLS probe: %q %v", instance, err)
	}
	if _, err := checkLivePanel(context, probe, "0.3.1"); err == nil {
		t.Fatal("accepted wrong version")
	}
	if _, err := checkLivePanel(context, "http://"+url.Host+"/api/xport/version", "0.3.2"); err == nil {
		t.Fatal("accepted unapplied TLS setting")
	}
}

func TestCLIXrayTrafficUsesManagedStatsAddressAndSkipsInstall(t *testing.T) {
	config := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(config, []byte(`{"inbounds":[{"tag":"unrelated","listen":"127.0.0.1","port":1111},{"tag":"api","listen":"127.0.0.1","port":11223}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if addr, err := cliXrayStatsAddress(config); err != nil || addr != "127.0.0.1:11223" {
		t.Fatalf("wrong stats address: %q %v", addr, err)
	}
	u, err := xrayFlags("xray-update", []string{"--config", config})
	if err != nil || u.BeforeActivation != nil {
		t.Fatalf("installer should not touch traffic: %v", err)
	}
	u, err = xrayFlags("xray-update", []string{"--config", config, "--service", "xport-xray.service"})
	if err != nil || u.BeforeActivation == nil {
		t.Fatalf("live update should settle traffic: %v", err)
	}
}

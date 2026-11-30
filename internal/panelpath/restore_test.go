package panelpath

import (
	"errors"
	"github.com/Kerberos255/X-port/internal/model"
	"testing"
)

func TestRestoreListenSharesPanelPortPolicy(t *testing.T) {
	settings := map[string]string{"panel_listen": "127.0.0.1:8080", "xray_api_port": "10085"}
	accounts := []model.Account{{Name: "fixture", Port: 8080}}
	if _, err := RestoreListen(settings, accounts, ""); !errors.Is(err, ErrRestorePortConflict) {
		t.Fatalf("account: %v", err)
	}
	if _, err := RestoreListen(settings, accounts, ":10085"); !errors.Is(err, ErrRestorePortConflict) {
		t.Fatalf("API: %v", err)
	}
	if _, err := RestoreListen(settings, accounts, "[::]:8081"); !errors.Is(err, ErrRestorePortConflict) {
		t.Fatalf("stored panel port with override: %v", err)
	}
	if got, err := RestoreListen(settings, nil, "[::]:8081"); err != nil || got != "[::]:8081" {
		t.Fatalf("override: %q %v", got, err)
	}
	settings["panel_listen"] = "broken"
	if _, err := RestoreListen(settings, nil, "127.0.0.1:8081"); err == nil {
		t.Fatal("invalid stored address accepted")
	}
}

func TestVersionProbeURL(t *testing.T) {
	for _, tc := range []struct {
		addr string
		tls  bool
		want string
	}{
		{":8080", false, "http://127.0.0.1:8080/api/xport/version"},
		{"0.0.0.0:8080", true, "https://127.0.0.1:8080/api/xport/version"},
		{"[::]:8080", true, "https://[::1]:8080/api/xport/version"},
		{"[fe80::1%eth0]:8080", false, "http://[fe80::1%25eth0]:8080/api/xport/version"},
	} {
		got, err := VersionProbeURL(tc.addr, tc.tls)
		if err != nil || got != tc.want {
			t.Errorf("%q: %q %v", tc.addr, got, err)
		}
	}
}

func TestRestoreListenChecksXrayAPIOverride(t *testing.T) {
	settings := map[string]string{"panel_listen": "127.0.0.1:11000", "xray_api_port": "10085"}
	if _, err := RestoreListenWithAPIOverride(settings, nil, "", 11000); !errors.Is(err, ErrRestorePortConflict) {
		t.Fatalf("running Xray API: %v", err)
	}
	if _, err := RestoreListenWithAPIOverride(settings, nil, ":11000", 11001); err != nil {
		t.Fatalf("nonconflicting override: %v", err)
	}
}

func TestRestoreListenReservesBothSavedAndEffectivePorts(t *testing.T) {
	s := map[string]string{"panel_listen": "127.0.0.1:8080", "xray_api_port": "10085"}
	for _, port := range []int{8080, 8081} {
		if _, err := RestoreListenWithAPIOverride(s, []model.Account{{Port: port}}, ":8081", 10086); !errors.Is(err, ErrRestorePortConflict) {
			t.Fatalf("account on panel port %d: %v", port, err)
		}
	}
	for _, port := range []int{10085, 10086} {
		if _, err := RestoreListenWithAPIOverride(s, []model.Account{{Port: port}}, ":8081", 10086); !errors.Is(err, ErrAPIPortConflict) {
			t.Fatalf("account on API port %d: %v", port, err)
		}
	}
	s["xray_api_port"] = "8080"
	if _, err := RestoreListen(s, nil, ":8081"); !errors.Is(err, ErrRestorePortConflict) {
		t.Fatalf("stored panel/API conflict with only --listen: %v", err)
	}
}

package service

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/store"
)

func TestCombinedAccountSaveAppliesOnlyCompleteDraft(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "accounts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	applier := &fakeApply{}
	accounts := NewAccounts(st, applier)
	in := accountcfg.Input{Name: "original", Protocol: "vless", Network: "tcp", Security: "none", Enabled: true}
	original, err := accounts.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Name, in.Security = "edited", "tls"
	bad := &ExpertConfig{TLSCertificatesJSON: "[not-json"}
	if _, err := accounts.UpdateWithExpert(original.ID, in, bad); err == nil || applier.calls != 1 {
		t.Fatalf("invalid edit must not reach Xray: err=%v, apply calls=%d", err, applier.calls)
	}
	if _, err := accounts.CreateWithExpert(in, bad); err == nil || applier.calls != 1 {
		t.Fatalf("invalid create must not reach Xray: err=%v, apply calls=%d", err, applier.calls)
	}
	good := &ExpertConfig{TLSALPN: []string{"http/1.1"}}
	applier.fail = true
	if _, err := accounts.UpdateWithExpert(original.ID, in, good); !errors.Is(err, errFake) {
		t.Fatalf("apply failure not returned: %v", err)
	}
	rows, err := accounts.List()
	if err != nil || len(rows) != 1 || rows[0].Name != original.Name || rows[0].Security != "none" {
		t.Fatalf("failed saves changed stored accounts: %+v, %v", rows, err)
	}
	applier.fail = false
	updated, err := accounts.UpdateWithExpert(original.ID, in, good)
	if err != nil || updated.Name != in.Name || updated.Security != "tls" || applier.calls != 3 {
		t.Fatalf("valid combined edit: name=%q security=%q calls=%d err=%v", updated.Name, updated.Security, applier.calls, err)
	}
	var config struct {
		Security    string
		TLSSettings struct {
			ALPN []string
		}
	}
	if err := json.Unmarshal([]byte(applier.last[0].StreamSettingsJSON), &config); err != nil {
		t.Fatal(err)
	}
	if config.Security != "tls" || len(config.TLSSettings.ALPN) != 1 || config.TLSSettings.ALPN[0] != "http/1.1" {
		t.Fatalf("Xray did not receive the complete draft in one apply: %+v", config)
	}
}

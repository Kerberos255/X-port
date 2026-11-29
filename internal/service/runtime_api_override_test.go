package service

import (
	"fmt"
	"testing"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestRestoreAppliesEffectiveXrayAPIPortAndPreservesPreference(t *testing.T) {
	st, target := restoreFixture(t)
	const effectivePort = 12345
	calls := 0
	applier := restoreApplier{
		applyRestore: func(rows []model.Account, port int, base string) error {
			calls++
			if len(rows) != 1 || rows[0].Name != "restored" || port != effectivePort {
				t.Fatalf("restore runtime = %d, %+v", port, rows)
			}
			return nil
		},
		rollback: func([]model.Account) error { return fmt.Errorf("unexpected rollback") },
	}
	svc := NewAccounts(st, applier)
	svc.WithAPIPortOverride(effectivePort)
	for _, reserved := range []int{effectivePort, 10085} {
		if err := svc.ensureAccountPortFree(reserved); err == nil {
			t.Fatalf("manual port %d was not reserved", reserved)
		}
		for key, value := range map[string]string{"port_min": fmt.Sprint(reserved), "port_max": fmt.Sprint(reserved)} {
			if err := st.SetSetting(key, value); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, _, err := svc.SuggestPort(); err == nil {
			t.Fatalf("automatic port %d was not reserved", reserved)
		}
	}
	originalPort := target.Accounts[0].Port
	for _, reserved := range []int{effectivePort, 10086} {
		target.Accounts[0].Port = reserved
		if err := svc.RestoreSnapshot(target); err == nil || calls != 0 {
			t.Fatalf("restore of reserved port %d was not rejected: calls=%d, err=%v", reserved, calls, err)
		}
	}
	target.Accounts[0].Port = originalPort
	if err := svc.RestoreSnapshot(target); err != nil || calls != 1 {
		t.Fatalf("restore: calls=%d, err=%v", calls, err)
	}
	if got, _, err := st.Setting("xray_api_port"); err != nil || got != "10086" {
		t.Fatalf("stored preference = %q, err=%v", got, err)
	}
}

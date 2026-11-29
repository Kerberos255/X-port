package store

import (
	"path/filepath"
	"testing"

	"github.com/Kerberos255/X-port/internal/model"
)

func TestReserveAccountIDSurvivesRestoringOlderSnapshotAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.sqlite")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	if err := st.SetAdmin("admin", trafficFixtureHash(t)); err != nil {
		t.Fatal(err)
	}
	account := model.Account{ID: 12, Name: "existing", Port: 21401, Protocol: "socks", SettingsJSON: "{}", Tag: "existing"}
	if err := st.ReplaceAccounts([]model.Account{account}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := st.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceAccounts(nil); err != nil {
		t.Fatal(err)
	}
	first, err := st.ReserveAccountID()
	if err != nil || first != 13 {
		t.Fatalf("first reservation = %d, err %v, want 13", first, err)
	}
	if err := st.ReplaceSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.ReserveAccountID()
	if err != nil || second != 14 {
		t.Fatalf("second reservation = %d, err %v, want 14", second, err)
	}
}

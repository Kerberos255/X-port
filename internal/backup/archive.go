package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
)

const (
	archiveFormat           = "xport-backup-v2"
	archiveFormatWithRollup = "xport-backup-v3"
)

type archiveFile struct {
	Format    string          `json:"format"`
	CreatedAt int64           `json:"createdAt"`
	Snapshot  archiveSnapshot `json:"snapshot"`
}

// Keep private Xray fields out of model.Account's ordinary JSON. They are
// preserved only in the authenticated, filesystem-private backup archive.
type archiveAccount struct {
	model.Account
	SettingsJSON       string `json:"settingsJson"`
	StreamSettingsJSON string `json:"streamSettingsJson"`
	SniffingJSON       string `json:"sniffingJson"`
	LastMonthlyReset   string `json:"lastMonthlyReset"`
}

type archiveSnapshot struct {
	store.Snapshot
	Accounts []archiveAccount `json:"accounts"`
}

func portableSettings(settings map[string]string) map[string]string {
	result := make(map[string]string, len(settings))
	for key, value := range settings {
		if !strings.HasPrefix(key, store.FirewallPendingPrefix) {
			result[key] = value
		}
	}
	return result
}

func encodeSnapshot(snapshot store.Snapshot) (archiveSnapshot, error) {
	out := archiveSnapshot{Snapshot: snapshot, Accounts: make([]archiveAccount, 0, len(snapshot.Accounts))}
	out.Settings = portableSettings(snapshot.Settings)
	for _, a := range snapshot.Accounts {
		p := archiveAccount{Account: a, SettingsJSON: a.SettingsJSON, StreamSettingsJSON: a.StreamSettingsJSON, SniffingJSON: a.SniffingJSON, LastMonthlyReset: a.LastMonthlyReset}
		if !p.hasRuntimeConfig() {
			return archiveSnapshot{}, fmt.Errorf("account %q has incomplete Xray configuration; backup not created", a.Name)
		}
		out.Accounts = append(out.Accounts, p)
	}
	return out, nil
}

func (p archiveAccount) hasRuntimeConfig() bool {
	return json.Valid([]byte(p.SettingsJSON)) && json.Valid([]byte(p.StreamSettingsJSON)) &&
		json.Valid([]byte(p.SniffingJSON))
}

func (f archiveFile) decodeSnapshot() (store.Snapshot, error) {
	if f.Snapshot.Version != 1 || (f.Format != archiveFormatWithRollup && f.Format != archiveFormat && f.Format != "xport-backup-v1") {
		return store.Snapshot{}, errors.New("unsupported X-port backup format")
	}
	snapshot := f.Snapshot.Snapshot
	if f.Format != archiveFormatWithRollup && len(snapshot.ArchivedTraffic) > 0 {
		return store.Snapshot{}, errors.New("traffic rollup requires a v3 backup")
	}
	if err := store.ValidateBackupAdmins(snapshot.Admins); err != nil {
		return store.Snapshot{}, err
	}
	snapshot.Settings = portableSettings(snapshot.Settings)
	snapshot.Accounts = make([]model.Account, 0, len(f.Snapshot.Accounts))
	for _, p := range f.Snapshot.Accounts {
		if !p.hasRuntimeConfig() {
			if f.Format == "xport-backup-v1" {
				return store.Snapshot{}, errors.New("legacy backup is missing raw Xray account settings; create a new backup from the original panel or recover from its database")
			}
			return store.Snapshot{}, fmt.Errorf("backup account %q has incomplete Xray configuration", p.Name)
		}
		a := p.Account
		a.SettingsJSON, a.StreamSettingsJSON = p.SettingsJSON, p.StreamSettingsJSON
		a.SniffingJSON, a.LastMonthlyReset = p.SniffingJSON, p.LastMonthlyReset
		snapshot.Accounts = append(snapshot.Accounts, a)
	}
	return snapshot, nil
}

package store

import (
	"database/sql"
	"errors"
	"fmt"
	"encoding/json"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

const FirewallPendingPrefix = "firewall_pending:"

// Pending firewall confirmations name a local systemd job, not portable settings.
func (s *Store) HasPendingFirewallChanges() (bool, error) {
	settings, err := s.Settings()
	if err != nil { return false, err }
	now := time.Now().UnixMilli()
	for key, value := range settings {
		if !strings.HasPrefix(key, FirewallPendingPrefix) || value == "" { continue }
		var pending struct { Deadline int64 `json:"deadline"` }
		if json.Unmarshal([]byte(value), &pending) != nil || pending.Deadline <= 0 || pending.Deadline > now-60_000 { return true, nil }
	}
	return false, nil
}

type Snapshot struct {
	Version   int               `json:"version"`
	CreatedAt int64             `json:"createdAt"`
	Accounts  []model.Account   `json:"accounts"`
	Admins    []model.Admin     `json:"admins"`
	Settings  map[string]string `json:"settings"`
	MonthlyTraffic []MonthlyTraffic `json:"monthlyTraffic,omitempty"`
	ArchivedTraffic []ArchivedTraffic `json:"archivedTraffic,omitempty"`
}

func (s *Store) Admins() ([]model.Admin, error) {
	return scanAdmins(s.db.Query(allAdminsQuery))
}

const allAdminsQuery = `SELECT username,password_hash FROM admins ORDER BY username`

func scanAdmins(rows *sql.Rows, err error) ([]model.Admin, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Admin
	for rows.Next() {
		var a model.Admin
		if err := rows.Scan(&a.Username, &a.PasswordHash); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) Settings() (map[string]string, error) {
	return scanSettings(s.db.Query(allSettingsQuery))
}

const allSettingsQuery = `SELECT key,value FROM settings ORDER BY key`

func scanSettings(rows *sql.Rows, err error) (map[string]string, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (s *Store) Snapshot() (Snapshot, error) {
	tx, err := s.db.Begin()
	if err != nil { return Snapshot{}, err }
	defer tx.Rollback()
	accounts, err := scanAccounts(tx.Query(allAccountsQuery))
	if err != nil {
		return Snapshot{}, err
	}
	admins, err := scanAdmins(tx.Query(allAdminsQuery))
	if err != nil {
		return Snapshot{}, err
	}
	settings, err := scanSettings(tx.Query(allSettingsQuery))
	if err != nil {
		return Snapshot{}, err
	}
	history, err := monthlyRows(tx.Query(allMonthlyTrafficQuery))
	if err != nil { return Snapshot{}, err }
	archived, err := snapshotArchivedTraffic(tx)
	if err != nil { return Snapshot{}, err }
	if err = tx.Commit(); err != nil { return Snapshot{}, err }
	return Snapshot{Version: 1, CreatedAt: time.Now().UnixMilli(), Accounts: accounts, Admins: admins, Settings: settings, MonthlyTraffic: history, ArchivedTraffic: archived}, nil
}

// ReplaceSnapshot reinstates an internal checkpoint exactly, without aging it.
func (s *Store) ReplaceSnapshot(snapshot Snapshot) error {
	return s.replaceSnapshot(snapshot, time.Time{})
}

// RestoreSnapshot applies the retention policy within an external restore transaction.
func (s *Store) RestoreSnapshot(snapshot Snapshot, now time.Time) error {
	return s.replaceSnapshot(snapshot, now)
}

func (s *Store) replaceSnapshot(snapshot Snapshot, now time.Time) error {
	if err := validateBackupAdmins(snapshot.Admins, !now.IsZero()); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM accounts`); err != nil {
		return err
	}
	if err := insertAccountsTx(tx, snapshot.Accounts); err != nil {
		return err
	}
	if err := replaceAdminsTx(tx, snapshot.Admins); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM settings WHERE substr(key,1,?)<>?`, len(FirewallPendingPrefix), FirewallPendingPrefix); err != nil {
		return err
	}
	for k, v := range snapshot.Settings {
		if k == "" || strings.HasPrefix(k, FirewallPendingPrefix) {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?)`, k, v); err != nil {
			return err
		}
	}
	if err := restoreMonthlyTraffic(tx, snapshot.MonthlyTraffic); err != nil { return err }
	if err := restoreArchivedTraffic(tx, snapshot.ArchivedTraffic); err != nil { return err }
	if !now.IsZero() {
		if err := compactTrafficHistory(tx, now); err != nil { return err }
	}
	return tx.Commit()
}

func insertAccountsTx(tx *sql.Tx, accounts []model.Account) error {
	now := time.Now().UnixMilli()
	for _, a := range accounts {
		if a.Port < 1 || a.Port > 65535 {
			return fmt.Errorf("invalid port %d", a.Port)
		}
		if a.CreatedAt == 0 {
			a.CreatedAt = now
		}
		if a.UpdatedAt == 0 {
			a.UpdatedAt = now
		}
		var q string
		var args []any
		if a.ID > 0 {
			q = `INSERT INTO accounts(id,name,enabled,disabled_reason,listen,port,protocol,settings_json,stream_settings_json,sniffing_json,tag,traffic_key,up_bytes,down_bytes,quota_bytes,all_time_bytes,expiry_time,monthly_reset,last_monthly_reset,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,COALESCE(NULLIF(?, ''),lower(hex(randomblob(16)))),?,?,?,?,?,?,?,?,?)`
			args = []any{a.ID, a.Name, a.Enabled, a.DisabledReason, a.Listen, a.Port, a.Protocol, a.SettingsJSON, a.StreamSettingsJSON, a.SniffingJSON, a.Tag, a.TrafficKey, a.UpBytes, a.DownBytes, a.QuotaBytes, a.AllTimeBytes, a.ExpiryTime, a.MonthlyReset, a.LastMonthlyReset, a.CreatedAt, a.UpdatedAt}
		} else {
			q = `INSERT INTO accounts(name,enabled,disabled_reason,listen,port,protocol,settings_json,stream_settings_json,sniffing_json,tag,traffic_key,up_bytes,down_bytes,quota_bytes,all_time_bytes,expiry_time,monthly_reset,last_monthly_reset,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,COALESCE(NULLIF(?, ''),lower(hex(randomblob(16)))),?,?,?,?,?,?,?,?,?)`
			args = []any{a.Name, a.Enabled, a.DisabledReason, a.Listen, a.Port, a.Protocol, a.SettingsJSON, a.StreamSettingsJSON, a.SniffingJSON, a.Tag, a.TrafficKey, a.UpBytes, a.DownBytes, a.QuotaBytes, a.AllTimeBytes, a.ExpiryTime, a.MonthlyReset, a.LastMonthlyReset, a.CreatedAt, a.UpdatedAt}
		}
		if _, err := tx.Exec(q, args...); err != nil {
			return fmt.Errorf("insert account %q: %w", a.Name, err)
		}
	}
	return nil
}

// ApplyMigration replaces account data and applies optional admins/settings as
// one transaction. Missing source admins or settings preserve destination values.
func (s *Store) ApplyMigration(accounts []model.Account, admins []model.Admin, values map[string]string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceAccountsTx(tx, accounts); err != nil {
		return err
	}
	if len(admins) > 0 {
		if err := replaceAdminsTx(tx, admins); err != nil {
			return err
		}
	}
	if err := upsertSettingsTx(tx, values); err != nil {
		return err
	}
	return tx.Commit()
}

func upsertSettingsTx(tx *sql.Tx, values map[string]string) error {
	for key, value := range values {
		if key == "" {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value); err != nil {
			return err
		}
	}
	return nil
}

// Initialize saves bootstrap credentials and settings in one transaction.
func (s *Store) Initialize(username, passwordHash string, values map[string]string) error {
	if err := ValidateBackupAdmins([]model.Admin{{Username: username, PasswordHash: passwordHash}}); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	if _, err := tx.Exec(`INSERT INTO admins(username,password_hash,created_at,updated_at) VALUES(?,?,?,?)
		ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash,updated_at=excluded.updated_at`,
		username, passwordHash, now, now); err != nil {
		return err
	}
	if err := upsertSettingsTx(tx, values); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ApplySettings(values map[string]string, oldUsername, newUsername, passwordHash string) (int64, error) {
	if oldUsername != "" {
		if err := ValidateBackupAdmins([]model.Admin{{Username: newUsername, PasswordHash: passwordHash}}); err != nil {
			return 0, err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := upsertSettingsTx(tx, values); err != nil {
		return 0, err
	}
	if oldUsername != "" {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM admins WHERE username=?`, oldUsername).Scan(&count); err != nil {
			return 0, err
		}
		if count == 0 {
			return 0, errors.New("admin not found")
		}
		if oldUsername != newUsername {
			if err := tx.QueryRow(`SELECT COUNT(*) FROM admins WHERE username=?`, newUsername).Scan(&count); err != nil {
				return 0, err
			}
			if count != 0 {
				return 0, errors.New("admin username already exists")
			}
			if _, err := tx.Exec(`DELETE FROM admins WHERE username=?`, oldUsername); err != nil {
				return 0, err
			}
			if _, err := tx.Exec(`INSERT INTO admins(username,password_hash,created_at,updated_at) VALUES(?,?,?,?)`, newUsername, passwordHash, time.Now().UnixMilli(), time.Now().UnixMilli()); err != nil {
				return 0, err
			}
		} else if _, err := tx.Exec(`UPDATE admins SET password_hash=?,updated_at=? WHERE username=?`, passwordHash, time.Now().UnixMilli(), oldUsername); err != nil {
			return 0, err
		}
	}
	var revision int64
	if oldUsername != "" {
		if err := tx.QueryRow(credentialRevisionQuery).Scan(&revision); err != nil {
			return 0, err
		}
	}
	return revision, tx.Commit()
}

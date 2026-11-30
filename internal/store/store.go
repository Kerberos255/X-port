package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Kerberos255/X-port/internal/auth"
 "github.com/Kerberos255/X-port/internal/model"
)

type Store struct{ db *sql.DB; dir string }

func Open(path string) (*Store, error) {
	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil { return nil, err }
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;`); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, dir: dir}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Dir is the absolute parent of the panel database, writable under the
// existing systemd ReadWritePaths sandbox configuration.
func (s *Store) Dir() string { return s.dir }

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) Ping() error  { return s.db.Ping() }

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS accounts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  disabled_reason TEXT NOT NULL DEFAULT '',
  listen TEXT NOT NULL DEFAULT '',
  port INTEGER NOT NULL UNIQUE CHECK(port > 0 AND port <= 65535),
  protocol TEXT NOT NULL,
  settings_json TEXT NOT NULL,
  stream_settings_json TEXT NOT NULL DEFAULT '{}',
  sniffing_json TEXT NOT NULL DEFAULT '{}',
  tag TEXT NOT NULL UNIQUE,
  traffic_key TEXT NOT NULL DEFAULT '',
  up_bytes INTEGER NOT NULL DEFAULT 0,
  down_bytes INTEGER NOT NULL DEFAULT 0,
  quota_bytes INTEGER NOT NULL DEFAULT 0,
  all_time_bytes INTEGER NOT NULL DEFAULT 0,
  expiry_time INTEGER NOT NULL DEFAULT 0,
  monthly_reset INTEGER NOT NULL DEFAULT 0,
  last_monthly_reset TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS admins (
  username TEXT PRIMARY KEY,
  password_hash TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS traffic_sample_order (
 id INTEGER PRIMARY KEY CHECK (id=1),
 started INTEGER NOT NULL,
 accepted INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);`); err != nil {
		return err
	}
	if _, err := s.db.Exec(credentialRevisionSchema); err != nil {
		return err
	}
	// Upgrade databases created by early X-port builds in place.
	for _, c := range []struct{ name, ddl string }{
		{"traffic_key", `traffic_key TEXT NOT NULL DEFAULT ''`},
		{"disabled_reason", `disabled_reason TEXT NOT NULL DEFAULT ''`},
		{"monthly_reset", `monthly_reset INTEGER NOT NULL DEFAULT 0`},
		{"last_monthly_reset", `last_monthly_reset TEXT NOT NULL DEFAULT ''`},
	} {
		if err := s.ensureColumn("accounts", c.name, c.ddl); err != nil {
			return err
		}
	}
	return s.migrateTraffic()
}

func (s *Store) ensureColumn(table, name, ddl string) error {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid, notnull, pk int
		var column, typ string
		var dflt any
		if err := rows.Scan(&cid, &column, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if column == name {
			found = true
		}
	}
	err = rows.Close()
	if err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + ddl)
	return err
}

const allAccountsQuery = `SELECT id,name,enabled,disabled_reason,listen,port,protocol,settings_json,stream_settings_json,sniffing_json,tag,traffic_key,up_bytes,down_bytes,quota_bytes,all_time_bytes,expiry_time,monthly_reset,last_monthly_reset,created_at,updated_at FROM accounts ORDER BY id ASC`

func (s *Store) Accounts() ([]model.Account, error) {
	return scanAccounts(s.db.Query(allAccountsQuery))
}

func (s *Store) CountAccounts(ctx context.Context) (total, enabled int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN enabled <> 0 THEN 1 END) FROM accounts`).Scan(&total, &enabled)
	return
}

type AccountPort struct{ID int64; Port int}

// AccountPorts is the narrow projection used by the online-counter poll.
func (s *Store) AccountPorts(ctx context.Context) ([]AccountPort,error) {
 rows,err:=s.db.QueryContext(ctx,`SELECT id,port FROM accounts`)
 if err!=nil {return nil,err}
 defer rows.Close()
 out:=make([]AccountPort,0)
 for rows.Next(){
  var a AccountPort
  if err:=rows.Scan(&a.ID,&a.Port);err!=nil{return nil,err}
  out=append(out,a)
 }
 return out,rows.Err()
}

func scanAccounts(rows *sql.Rows, err error) ([]model.Account, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Account, 0)
	for rows.Next() {
		var a model.Account
		if err := rows.Scan(&a.ID, &a.Name, &a.Enabled, &a.DisabledReason, &a.Listen, &a.Port, &a.Protocol, &a.SettingsJSON, &a.StreamSettingsJSON, &a.SniffingJSON, &a.Tag, &a.TrafficKey, &a.UpBytes, &a.DownBytes, &a.QuotaBytes, &a.AllTimeBytes, &a.ExpiryTime, &a.MonthlyReset, &a.LastMonthlyReset, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReplaceAccounts atomically replaces the account set. Existing positive IDs are
// preserved; ID 0 lets SQLite allocate a new ID.
func (s *Store) ReplaceAccounts(accounts []model.Account) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceAccountsTx(tx, accounts); err != nil {
		return err
	}
	return tx.Commit()
}

// ReplaceLiveAccounts commits a panel edit without replacing the newer traffic
// counters another process may have committed while Xray was applying it.
// Only an explicit quota reset can clear a surviving account's quota counters.
func (s *Store) ReplaceLiveAccounts(accounts []model.Account, resetQuotaID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Acquire SQLite's writer reservation before reading. A deferred read
	// transaction cannot safely upgrade if another handle commits meanwhile.
	if _, err := tx.Exec(`UPDATE accounts SET id=id WHERE 0`); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT traffic_key,up_bytes,down_bytes,all_time_bytes,quota_bytes,monthly_reset,last_monthly_reset FROM accounts`)
	if err != nil {
		return err
	}
	current := make(map[string]model.Account, len(accounts))
	for rows.Next() {
		var a model.Account
		if err := rows.Scan(&a.TrafficKey, &a.UpBytes, &a.DownBytes, &a.AllTimeBytes, &a.QuotaBytes, &a.MonthlyReset, &a.LastMonthlyReset); err != nil {
			rows.Close()
			return err
		}
		current[a.TrafficKey] = a
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	next := append([]model.Account(nil), accounts...)
	for i := range next {
		a := &next[i]
		if live, ok := current[a.TrafficKey]; a.TrafficKey != "" && ok {
			a.AllTimeBytes = live.AllTimeBytes
			if a.QuotaBytes > 0 && live.QuotaBytes > 0 {
				a.UpBytes, a.DownBytes = live.UpBytes, live.DownBytes
				if a.MonthlyReset && live.MonthlyReset && a.LastMonthlyReset < live.LastMonthlyReset {
					a.LastMonthlyReset = live.LastMonthlyReset
				}
			} else {
				a.UpBytes, a.DownBytes = 0, 0
			}
			if resetQuotaID > 0 && a.ID == resetQuotaID {
				a.UpBytes, a.DownBytes = 0, 0
			}
		}
	}
	if err := replaceAccountsTx(tx, next); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceAccountsTx(tx *sql.Tx, accounts []model.Account) error {
	if _, err := tx.Exec(`DELETE FROM accounts`); err != nil {
		return err
	}
	if err := insertAccountsTx(tx, accounts); err != nil {
		return err
	}
	// A deleted account no longer belongs to the panel totals.
	if _, err := tx.Exec(`DELETE FROM account_monthly_traffic WHERE account_key NOT IN (SELECT traffic_key FROM accounts)`); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM account_archived_traffic WHERE account_key NOT IN (SELECT traffic_key FROM accounts)`)
	return err
}

func (s *Store) SetAdmin(username, passwordHash string) error {
	if username == "" || passwordHash == "" {
		return errors.New("username and password hash are required")
	}
	now := time.Now().UnixMilli()
	_, err := s.db.Exec(`INSERT INTO admins(username,password_hash,created_at,updated_at) VALUES(?,?,?,?) ON CONFLICT(username) DO UPDATE SET password_hash=excluded.password_hash,updated_at=excluded.updated_at`, username, passwordHash, now, now)
	return err
}

func replaceAdminsTx(tx *sql.Tx, admins []model.Admin) error {
	for _, a := range admins {
		if err := auth.ValidateUsername(a.Username); err != nil {
			return err
		}
		if a.PasswordHash == "" {
			return errors.New("admin password hash is required")
		}
	}
	if _, err := tx.Exec(`DELETE FROM admins`); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	for _, a := range admins {
		if _, err := tx.Exec(`INSERT INTO admins(username,password_hash,created_at,updated_at) VALUES(?,?,?,?)`, a.Username, a.PasswordHash, now, now); err != nil {
			return fmt.Errorf("insert admin %q: %w", a.Username, err)
		}
	}
	return nil
}

func (s *Store) Admin(username string) (model.Admin, error) {
	var a model.Admin
	err := s.db.QueryRow(`SELECT username,password_hash FROM admins WHERE username=?`, username).Scan(&a.Username, &a.PasswordHash)
	return a, err
}

func (s *Store) SetSetting(key, value string) error {
	if key == "" {
		return errors.New("setting key is required")
	}
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func (s *Store) Setting(key string) (string, bool, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&value)
	if err == nil {
		return value, true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return "", false, err
}

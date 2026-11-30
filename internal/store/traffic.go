package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Kerberos255/X-port/internal/model"
)

const trafficCoverageKey = "traffic_history_since"

type TrafficDelta struct {
	Tag  string
	Up   int64
	Down int64
}

type MonthlyTraffic struct {
	AccountKey      string `json:"accountKey,omitempty"`
	Month           string `json:"month"`
	Up              int64  `json:"up"`
	Down            int64  `json:"down"`
	DisplayBaseUp   int64  `json:"displayBaseUp,omitempty"`
	DisplayBaseDown int64  `json:"displayBaseDown,omitempty"`
}

func (s *Store) migrateTraffic() error {
	_, err := s.db.Exec(`
UPDATE accounts SET traffic_key=lower(hex(randomblob(16))) WHERE traffic_key='';
CREATE UNIQUE INDEX IF NOT EXISTS accounts_traffic_identity ON accounts(traffic_key);
CREATE TABLE IF NOT EXISTS account_monthly_traffic (
  account_key TEXT NOT NULL,
  month TEXT NOT NULL,
  up_bytes INTEGER NOT NULL CHECK(up_bytes >= 0),
  down_bytes INTEGER NOT NULL CHECK(down_bytes >= 0),
  display_base_up INTEGER NOT NULL DEFAULT 0,
  display_base_down INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(account_key, month)
);
CREATE TABLE IF NOT EXISTS traffic_counter_checkpoints (
  account_key TEXT PRIMARY KEY,
  tag TEXT NOT NULL,
  generation TEXT NOT NULL,
  up_bytes INTEGER NOT NULL,
  down_bytes INTEGER NOT NULL
);
INSERT OR IGNORE INTO settings(key,value) VALUES (?,?);`, trafficCoverageKey, time.Now().Format(time.RFC3339))
	if err != nil {
		return err
	}
	for _, name := range []string{"display_base_up", "display_base_down"} {
		if err := s.ensureColumn("account_monthly_traffic", name, name+" INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
	}
	_, err = s.db.Exec(trafficArchiveSchema)
	return err
}

// ResetMonthDisplay advances only the display baseline, leaving the raw monthly
// ledger and lifetime counters intact. No row is needed for a month with no traffic.
func (s *Store) ResetMonthDisplay(accountID int64, month string) error {
	_, err := s.db.Exec(`UPDATE account_monthly_traffic SET display_base_up=up_bytes,display_base_down=down_bytes
		WHERE month=? AND account_key=(SELECT traffic_key FROM accounts WHERE id=?)`, month, accountID)

	return err
}

// RecordTraffic settles the new quota period before applying the first batch of
// the month. Quota, lifetime and monthly accounting commit together.
func (s *Store) RecordTraffic(deltas []TrafficDelta, now time.Time) error {
	return s.recordTraffic(deltas, "", nil, now, 0)
}

type TrafficCounter struct {
	TrafficDelta
	UpSeen, DownSeen bool
}

// RecordTrafficSnapshot advances raw counter checkpoints in the same
// transaction as monthly, lifetime and quota accounting. A failed write can
// therefore be retried by reading the still-accumulating Xray counters.
func (s *Store) RecordTrafficSnapshot(generation string, counters []TrafficCounter, now time.Time) error {
	if generation == "" {
		return errors.New("missing Xray counter generation")
	}
	return s.RecordOrderedTrafficSnapshot(generation, counters, now, 0)
}

// StartTrafficSample reserves a database-wide ordering ticket before sampling.
// A CLI and the running panel may share this database after they read Xray.
func (s *Store) StartTrafficSample(ctx context.Context) (int64, error) {
	var ticket int64
	err := s.db.QueryRowContext(ctx, `INSERT INTO traffic_sample_order(id,started,accepted) VALUES(1,1,0)
		ON CONFLICT(id) DO UPDATE SET started=started+1 RETURNING started`).Scan(&ticket)
	return ticket, err
}

var ErrStaleTrafficSample = errors.New("a newer Xray traffic sample has already been accepted")

func (s *Store) RecordOrderedTrafficSnapshot(generation string, counters []TrafficCounter, now time.Time, ticket int64) error {
	if generation == "" {
		return errors.New("missing Xray counter generation")
	}
	return s.recordTraffic(nil, generation, counters, now, ticket)
}

func (s *Store) recordTraffic(deltas []TrafficDelta, generation string, counters []TrafficCounter, now time.Time, ticket int64) error {
	month := now.Format("2006-01")
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ticket > 0 {
		res, err := tx.Exec(`UPDATE traffic_sample_order SET accepted=? WHERE id=1 AND accepted < ? AND started >= ?`, ticket, ticket, ticket)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrStaleTrafficSample
		}
	}
	if _, err = tx.Exec(`UPDATE accounts SET up_bytes=CASE WHEN last_monthly_reset='' THEN up_bytes ELSE 0 END,
		down_bytes=CASE WHEN last_monthly_reset='' THEN down_bytes ELSE 0 END, last_monthly_reset=?
		WHERE quota_bytes > 0 AND monthly_reset=1 AND last_monthly_reset < ?`, month, month); err != nil {
		return err
	}
	if generation != "" {
		// Prune live checkpoint metadata on successful polls, not on backup
		// restore: an unsuccessful restore may need to reinstate those accounts.
		if _, err = tx.Exec(`DELETE FROM traffic_counter_checkpoints WHERE account_key NOT IN (SELECT traffic_key FROM accounts)`); err != nil {
			return err
		}
	}
	for _, counter := range counters {
		delta, err := checkpointTraffic(tx, generation, counter)
		if err != nil {
			return err
		}
		deltas = append(deltas, delta)
	}
	for _, d := range deltas {
		if d.Up < 0 || d.Down < 0 {
			return errors.New("traffic delta cannot be negative")
		}
		if d.Tag == "" || d.Up == 0 && d.Down == 0 {
			continue
		}
		if _, err = tx.Exec(`INSERT INTO account_monthly_traffic(account_key,month,up_bytes,down_bytes)
			SELECT traffic_key,?,?,? FROM accounts WHERE tag=?
			ON CONFLICT(account_key,month) DO UPDATE SET up_bytes=up_bytes+excluded.up_bytes,down_bytes=down_bytes+excluded.down_bytes`, month, d.Up, d.Down, d.Tag); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE accounts SET
			up_bytes=up_bytes+CASE WHEN quota_bytes>0 THEN ? ELSE 0 END,
			down_bytes=down_bytes+CASE WHEN quota_bytes>0 THEN ? ELSE 0 END,
			all_time_bytes=all_time_bytes+?, updated_at=? WHERE tag=?`, d.Up, d.Down, d.Up+d.Down, now.UnixMilli(), d.Tag); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func checkpointTraffic(tx *sql.Tx, generation string, counter TrafficCounter) (TrafficDelta, error) {
	delta := TrafficDelta{Tag: counter.Tag}
	if counter.Up < 0 || counter.Down < 0 {
		return delta, errors.New("traffic counter cannot be negative")
	}
	var key, lastTag, lastGeneration string
	var lastUp, lastDown int64
	err := tx.QueryRow(`SELECT a.traffic_key, COALESCE(c.tag,''), COALESCE(c.generation,''),
		COALESCE(c.up_bytes,0), COALESCE(c.down_bytes,0)
		FROM accounts a LEFT JOIN traffic_counter_checkpoints c ON c.account_key=a.traffic_key
		WHERE a.tag=?`, counter.Tag).Scan(&key, &lastTag, &lastGeneration, &lastUp, &lastDown)
	if errors.Is(err, sql.ErrNoRows) {
		return delta, nil // Not an account (e.g. the Xray API inbound).
	}
	if err != nil {
		return delta, err
	}
	same := lastGeneration == generation && lastTag == counter.Tag
	if !same {
		lastUp, lastDown = 0, 0
	}
	up, down := lastUp, lastDown
	if counter.UpSeen {
		up = counter.Up
		delta.Up = counterDifference(up, lastUp)
	}
	if counter.DownSeen {
		down = counter.Down
		delta.Down = counterDifference(down, lastDown)
	}
	if same && up == lastUp && down == lastDown {
		return delta, nil
	}
	_, err = tx.Exec(`INSERT INTO traffic_counter_checkpoints(account_key,tag,generation,up_bytes,down_bytes)
		VALUES(?,?,?,?,?) ON CONFLICT(account_key) DO UPDATE SET
		tag=excluded.tag,generation=excluded.generation,up_bytes=excluded.up_bytes,down_bytes=excluded.down_bytes`,
		key, counter.Tag, generation, up, down)
	return delta, err
}

func counterDifference(current, previous int64) int64 {
	if current < previous {
		return current // An explicit reset of this direction within the same generation.
	}
	return current - previous
}

type AccountTrafficTotals struct {
	MonthUp, MonthDown       int64
	LifetimeUp, LifetimeDown int64
}

// AccountsWithTraffic returns the rows and their directional totals from one
// SQLite snapshot. Legacy combined totals remain in Account.AllTimeBytes.
func (s *Store) AccountsWithTraffic(month string) ([]model.Account, map[int64]AccountTrafficTotals, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	accounts, err := scanAccounts(tx.Query(allAccountsQuery))
	if err != nil {
		return nil, nil, err
	}
	traffic, err := accountTraffic(tx, month)
	if err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return accounts, traffic, nil
}

func accountTraffic(tx *sql.Tx, month string) (map[int64]AccountTrafficTotals, error) {
	rows, err := tx.Query(`SELECT a.id,
		COALESCE(SUM(CASE WHEN t.month=? THEN t.up_bytes-t.display_base_up ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN t.month=? THEN t.down_bytes-t.display_base_down ELSE 0 END),0),
		COALESCE(SUM(t.up_bytes),0)+COALESCE(h.up_bytes,0),
		COALESCE(SUM(t.down_bytes),0)+COALESCE(h.down_bytes,0)
		FROM accounts a
		LEFT JOIN account_monthly_traffic t ON a.traffic_key=t.account_key
		LEFT JOIN account_archived_traffic h ON a.traffic_key=h.account_key
		GROUP BY a.id HAVING COUNT(t.month)>0 OR h.account_key IS NOT NULL`, month, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]AccountTrafficTotals{}
	for rows.Next() {
		var id int64
		var t AccountTrafficTotals
		if err := rows.Scan(&id, &t.MonthUp, &t.MonthDown, &t.LifetimeUp, &t.LifetimeDown); err != nil {
			return nil, err
		}
		out[id] = t
	}
	return out, rows.Err()
}

// AccountTrafficSnapshot reads the lifetime counter, coverage and raw monthly
// ledger together, including when another process commits a traffic sample.
type AccountTrafficSnapshot struct {
	CreatedAt int64
	Lifetime  int64
	Since     string
	Months    []MonthlyTraffic
}

func (s *Store) ReadAccountTraffic(id int64, from, through string) (AccountTrafficSnapshot, error) {
	rows, err := s.db.Query(`SELECT a.created_at, a.all_time_bytes,
		COALESCE((SELECT value FROM settings WHERE key=?), ''),
		COALESCE(t.month, ''), COALESCE(t.up_bytes, 0), COALESCE(t.down_bytes, 0),
		COALESCE(t.display_base_up, 0), COALESCE(t.display_base_down, 0)
		FROM accounts a LEFT JOIN account_monthly_traffic t
			ON t.account_key=a.traffic_key AND t.month BETWEEN ? AND ?
		WHERE a.id=? ORDER BY t.month DESC`, trafficCoverageKey, from, through, id)
	if err != nil {
		return AccountTrafficSnapshot{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return AccountTrafficSnapshot{}, err
		}
		return AccountTrafficSnapshot{}, sql.ErrNoRows
	}
	var out AccountTrafficSnapshot
	for {
		var month MonthlyTraffic
		if err := rows.Scan(&out.CreatedAt, &out.Lifetime, &out.Since,
			&month.Month, &month.Up, &month.Down, &month.DisplayBaseUp, &month.DisplayBaseDown); err != nil {
			return AccountTrafficSnapshot{}, err
		}
		if month.Month != "" {
			out.Months = append(out.Months, month)
		}
		if !rows.Next() {
			break
		}
	}
	return out, rows.Err()
}

const allMonthlyTrafficQuery = `SELECT account_key,month,up_bytes,down_bytes,display_base_up,display_base_down FROM account_monthly_traffic ORDER BY account_key,month`

func monthlyRows(rows *sql.Rows, err error) ([]MonthlyTraffic, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MonthlyTraffic{}
	for rows.Next() {
		var t MonthlyTraffic
		if err := rows.Scan(&t.AccountKey, &t.Month, &t.Up, &t.Down, &t.DisplayBaseUp, &t.DisplayBaseDown); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func restoreMonthlyTraffic(tx *sql.Tx, records []MonthlyTraffic) error {
	if _, err := tx.Exec(`DELETE FROM account_monthly_traffic`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES (?,?)`, trafficCoverageKey, time.Now().Format(time.RFC3339)); err != nil {
		return err
	}
	for _, t := range records {
		if _, err := time.Parse("2006-01", t.Month); err != nil || t.Up < 0 || t.Down < 0 || t.AccountKey == "" ||
			t.DisplayBaseUp < 0 || t.DisplayBaseUp > t.Up || t.DisplayBaseDown < 0 || t.DisplayBaseDown > t.Down {
			return errors.New("invalid monthly traffic record")
		}
		res, err := tx.Exec(`INSERT INTO account_monthly_traffic(account_key,month,up_bytes,down_bytes,display_base_up,display_base_down)
			SELECT traffic_key,?,?,?,?,? FROM accounts WHERE traffic_key=?`, t.Month, t.Up, t.Down, t.DisplayBaseUp, t.DisplayBaseDown, t.AccountKey)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("monthly traffic record does not match an account")
		}
	}
	return nil
}

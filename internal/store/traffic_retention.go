package store

import (
	"database/sql"
	"errors"
	"time"
)

const TrafficHistoryMonths = 12

func FirstTrafficMonth(now time.Time) time.Time {
	head := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return head.AddDate(0, 1-TrafficHistoryMonths, 0)
}

// ArchivedTraffic stores only directional totals, never a second copy of a month.
type ArchivedTraffic struct {
	AccountKey string `json:"accountKey"`
	Up         int64  `json:"up"`
	Down       int64  `json:"down"`
}

const trafficArchiveSchema = `
CREATE TABLE IF NOT EXISTS account_archived_traffic (
  account_key TEXT PRIMARY KEY,
  up_bytes INTEGER NOT NULL CHECK(typeof(up_bytes)='integer' AND up_bytes>=0),
  down_bytes INTEGER NOT NULL CHECK(typeof(down_bytes)='integer' AND down_bytes>=0)
);
CREATE INDEX IF NOT EXISTS account_monthly_traffic_by_month ON account_monthly_traffic(month);`

func (s *Store) HasExpiredTrafficHistory(now time.Time) (bool, error) {
	var expired bool
	err := s.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM account_monthly_traffic WHERE month < ?)`,
		FirstTrafficMonth(now).Format("2006-01")).Scan(&expired)
	return expired, err
}

func (s *Store) CompactTrafficHistory(now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := compactTrafficHistory(tx, now); err != nil {
		return err
	}
	return tx.Commit()
}

func compactTrafficHistory(tx *sql.Tx, now time.Time) error {
	cutoff := FirstTrafficMonth(now).Format("2006-01")
	if _, err := tx.Exec(`INSERT INTO account_archived_traffic(account_key, up_bytes, down_bytes)
		SELECT account_key, SUM(up_bytes), SUM(down_bytes) FROM account_monthly_traffic
		WHERE month < ? GROUP BY account_key
		ON CONFLICT(account_key) DO UPDATE SET
		  up_bytes=up_bytes+excluded.up_bytes, down_bytes=down_bytes+excluded.down_bytes`, cutoff); err != nil {
		return err
	}
	_, err := tx.Exec(`DELETE FROM account_monthly_traffic WHERE month < ?`, cutoff)
	return err
}

func snapshotArchivedTraffic(tx *sql.Tx) ([]ArchivedTraffic, error) {
	rows, err := tx.Query(`SELECT account_key, up_bytes, down_bytes FROM account_archived_traffic ORDER BY account_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var records []ArchivedTraffic
	for rows.Next() {
		var r ArchivedTraffic
		if err := rows.Scan(&r.AccountKey, &r.Up, &r.Down); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, rows.Err()
}

func restoreArchivedTraffic(tx *sql.Tx, records []ArchivedTraffic) error {
	if _, err := tx.Exec(`DELETE FROM account_archived_traffic`); err != nil {
		return err
	}
	for _, r := range records {
		if r.AccountKey == "" || r.Up < 0 || r.Down < 0 {
			return errors.New("invalid archived traffic totals")
		}
		res, err := tx.Exec(`INSERT INTO account_archived_traffic(account_key, up_bytes, down_bytes)
			SELECT traffic_key,?,? FROM accounts WHERE traffic_key=?`, r.Up, r.Down, r.AccountKey)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("archived traffic totals do not match an account")
		}
	}
	return nil
}

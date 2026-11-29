package store

import (
	"errors"
	"math"
)

// ReserveAccountID durably advances the same high-water mark used by SQLite
// AUTOINCREMENT before the account's generated config is applied. A failed
// apply may leave a gap; allocated IDs must never be returned to the pool.
func (s *Store) ReserveAccountID() (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Claim the writer before reading, even for a never-populated database.
	if _, err := tx.Exec(`INSERT INTO sqlite_sequence(name,seq)
		SELECT 'accounts', 0 WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name='accounts')`); err != nil {
		return 0, err
	}
	var high int64
	if err := tx.QueryRow(`SELECT MAX(COALESCE((SELECT MAX(seq) FROM sqlite_sequence WHERE name='accounts'),0),
		COALESCE((SELECT MAX(id) FROM accounts),0))`).Scan(&high); err != nil {
		return 0, err
	}
	if high == math.MaxInt64 {
		return 0, errors.New("account ID sequence exhausted")
	}
	id := high + 1
	if _, err := tx.Exec(`UPDATE sqlite_sequence SET seq=? WHERE name='accounts'`, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

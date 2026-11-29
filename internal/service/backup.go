package service

import (
	"context"
	"log"
	"time"

	"github.com/Kerberos255/X-port/internal/store"
)

// SnapshotForBackup samples traffic without applying account policy, then
// snapshots under the same lock. If collection fails, the operator can still
// make a backup containing the last recorded counters.
func (s *Accounts) SnapshotForBackup(ctx context.Context) (store.Snapshot, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	fresh, err := s.sampleTrafficLocked(ctx)
	if err != nil {
		log.Printf("Xray traffic settlement before backup: %v", err)
	}
	snapshot, err := s.store.Snapshot()
	return snapshot, fresh, err
}

package service

import (
	"context"
	"errors"
	"encoding/json"
	"reflect"
	"fmt"
	"sync"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

type Accounts struct {
	store   *store.Store
	applier xray.Applier
	mu      sync.Mutex
	trafficPollMu sync.Mutex
	trafficEpoch uint64
	readTraffic func(context.Context) (xray.TrafficSnapshot, error)
	trafficPolicyGuard func() (func(), bool)
}

func NewAccounts(st *store.Store, applier xray.Applier) *Accounts {
	return &Accounts{store: st, applier: applier}
}

// WithTrafficReader configures the local collector before the service starts.
func (s *Accounts) WithTrafficReader(read func(context.Context) (xray.TrafficSnapshot, error)) *Accounts {
	s.readTraffic = read
	return s
}

func (s *Accounts) List() ([]accountcfg.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	accounts, err := s.store.Accounts()
	if err != nil {
		return nil, err
	}
	traffic, err := s.store.AccountTraffic(time.Now().Format("2006-01"))
	if err != nil {
		return nil, err
	}
	out := make([]accountcfg.View, 0, len(accounts))
	for _, a := range accounts {
		v := editorPublicView(a)
		totals := traffic[a.ID]
		v.MonthUp, v.MonthDown = totals.MonthUp, totals.MonthDown
		v.LifetimeUp, v.LifetimeDown = totals.LifetimeUp, totals.LifetimeDown
		out = append(out, v)
	}
	return out, nil
}

func (s *Accounts) Get(id int64) (accountcfg.View, error) {
	a, err := s.raw(id)
	if err != nil {
		return accountcfg.View{}, err
	}
	return editorView(a)
}

func (s *Accounts) Raw(id int64) (model.Account, error) { return s.raw(id) }

func (s *Accounts) Create(in accountcfg.Input) (accountcfg.View, error) {
	return s.CreateWithExpert(in, nil)
}

func (s *Accounts) CreateWithExpert(in accountcfg.Input, expert *ExpertConfig) (accountcfg.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.store.Accounts()
	if err != nil {
		return accountcfg.View{}, err
	}
	normalizeEditorInput(&in)
	if err := s.prepareInput(&in, old); err != nil {
		return accountcfg.View{}, err
	}
	if err := uniquePort(old, in.Port, 0); err != nil {
		return accountcfg.View{}, err
	}
	if err := s.ensureAccountPortFree(in.Port); err != nil {
		return accountcfg.View{}, err
	}
	a, err := accountcfg.New(in, in.Port)
	if err != nil {
		return accountcfg.View{}, err
	}
	if expert != nil {
		if err := applyExpertInput(&a, *expert); err != nil {
			return accountcfg.View{}, err
		}
	}
	a.ID = nextAvailableAccountID(old)
	initializeMonthlyCycle(&a, false)
	next := append(copyAccounts(old), a)
	if err := s.applyAccountChange(old, next); err != nil {
		return accountcfg.View{}, err
	}
	saved, err := s.findByPort(in.Port)
	if err != nil {
		return accountcfg.View{}, err
	}
	return editorView(saved)
}

func (s *Accounts) Update(id int64, in accountcfg.Input) (accountcfg.View, error) {
	return s.UpdateWithExpert(id, in, nil)
}

func (s *Accounts) UpdateWithExpert(id int64, in accountcfg.Input, expert *ExpertConfig) (accountcfg.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	old, err := s.store.Accounts()
	if err != nil {
		return accountcfg.View{}, err
	}
	idx := indexID(old, id)
	if idx < 0 {
		return accountcfg.View{}, errors.New("account not found")
	}
	normalizeEditorInput(&in)
	if in.Port == 0 {
		in.Port = old[idx].Port
	}
	if err := uniquePort(old, in.Port, id); err != nil {
		return accountcfg.View{}, err
	}
	if in.Port != old[idx].Port {
		if err := s.ensureAccountPortFree(in.Port); err != nil {
			return accountcfg.View{}, err
		}
	}

	base := sanitizeEditableBaseForExplicitClears(old[idx], in)
	a, err := accountcfg.Update(base, in)
	if err != nil {
		return accountcfg.View{}, err
	}
	if expert != nil {
		if err := applyExpertInput(&a, *expert); err != nil {
			return accountcfg.View{}, err
		}
	}
	if !old[idx].Enabled && !a.Enabled {
		a.DisabledReason = old[idx].DisabledReason
	}
	initializeMonthlyCycle(&a, !old[idx].MonthlyReset || old[idx].QuotaBytes == 0)
	// An unchanged editor submission must never activate a freshly added
	// security policy or restart active connections after a panel-only upgrade.
	if accountStateEqual(old[idx], a) {
		return editorView(old[idx])
	}
	next := copyAccounts(old)
	next[idx] = a
	if err := s.applyAccountChange(old, next); err != nil {
		return accountcfg.View{}, err
	}
	saved, err := s.findByPort(a.Port)
	if err != nil {
		return accountcfg.View{}, err
	}
	return editorView(saved)
}

func (s *Accounts) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.store.Accounts()
	if err != nil {
		return err
	}
	idx := indexID(old, id)
	if idx < 0 {
		return errors.New("account not found")
	}
	next := append(copyAccounts(old[:idx]), old[idx+1:]...)
	return s.applyAccountChange(old, next)
}

func (s *Accounts) Clone(id int64, name string, port int) (accountcfg.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.store.Accounts()
	if err != nil {
		return accountcfg.View{}, err
	}
	idx := indexID(old, id)
	if idx < 0 {
		return accountcfg.View{}, errors.New("account not found")
	}
	if port == 0 {
		port, _, _, err = s.automaticPort(old)
		if err != nil {
			return accountcfg.View{}, err
		}
	} else if err := s.ensureAccountPortFree(port); err != nil {
		return accountcfg.View{}, err
	}
	if err := uniquePort(old, port, 0); err != nil {
		return accountcfg.View{}, err
	}
	a, err := accountcfg.Clone(old[idx], name, port)
	if err != nil {
		return accountcfg.View{}, err
	}
	a.ID = nextAvailableAccountID(old)
	initializeMonthlyCycle(&a, true)
	next := append(copyAccounts(old), a)
	if err := s.applyAccountChange(old, next); err != nil {
		return accountcfg.View{}, err
	}
	saved, err := s.findByPort(port)
	if err != nil {
		return accountcfg.View{}, err
	}
	return editorView(saved)
}

func initializeMonthlyCycle(a *model.Account, newlyEnabled bool) {
	if a.QuotaBytes == 0 { a.MonthlyReset = false; a.LastMonthlyReset = ""; return }
	if a.MonthlyReset && (newlyEnabled || a.LastMonthlyReset == "") {
		a.LastMonthlyReset = time.Now().Format("2006-01")
	}
}

// The drafts were built before the final traffic sample. Merge only traffic
// columns for accounts that survive the edit; never copy counters into a clone.
func (s *Accounts) applyAccountChange(old, next []model.Account) error {
	if s.readTraffic != nil && s.applier != nil {
		s.settleTrafficBestEffortLocked()
		var err error
		old, err = s.store.Accounts()
		if err != nil {
			return err
		}
		byID := make(map[int64]model.Account, len(old))
		for _, current := range old {
			byID[current.ID] = current
		}
		month := time.Now().Format("2006-01")
		for i := range next {
			a := &next[i]
			if current, ok := byID[a.ID]; ok {
				a.UpBytes, a.DownBytes, a.AllTimeBytes = current.UpBytes, current.DownBytes, current.AllTimeBytes
				if a.MonthlyReset && current.MonthlyReset && a.QuotaBytes > 0 && current.QuotaBytes > 0 && current.LastMonthlyReset == month {
					a.LastMonthlyReset = month
				}
			}
		}
	}
	return s.applyAndPersist(old, next)
}

func (s *Accounts) applyAndPersist(old, next []model.Account) error {
	s.trafficEpoch++
	if s.applier == nil {
		return errors.New("Xray applier is not configured")
	}
	if err := s.applier.Apply(next); err != nil {
		return err
	}
	if err := s.store.ReplaceAccounts(next); err != nil {
		rollback := s.applier.Apply(old)
		if rollback != nil {
			return fmt.Errorf("%w: database update failed: %w; Xray rollback also failed: %w", ErrAccountRollbackUnconfirmed, err, rollback)
		}
		return fmt.Errorf("database update failed; Xray was rolled back: %w", err)
	}
	return nil
}

func (s *Accounts) raw(id int64) (model.Account, error) {
	a, err := s.store.Accounts()
	if err != nil {
		return model.Account{}, err
	}
	idx := indexID(a, id)
	if idx < 0 {
		return model.Account{}, errors.New("account not found")
	}
	return a[idx], nil
}

func (s *Accounts) findByPort(port int) (model.Account, error) {
	a, err := s.store.Accounts()
	if err != nil {
		return model.Account{}, err
	}
	for _, v := range a {
		if v.Port == port {
			return v, nil
		}
	}
	return model.Account{}, errors.New("account not found after save")
}

func copyAccounts(in []model.Account) []model.Account {
	out := make([]model.Account, len(in))
	copy(out, in)
	return out
}

func indexID(a []model.Account, id int64) int {
	for i, v := range a {
		if v.ID == id {
			return i
		}
	}
	return -1
}

func nextAvailableAccountID(a []model.Account) int64 {
	used := make(map[int64]struct{}, len(a))
	for _, v := range a {
		if v.ID > 0 {
			used[v.ID] = struct{}{}
		}
	}
	for id := int64(1); ; id++ {
		if _, exists := used[id]; !exists {
			return id
		}
	}
}

func uniquePort(a []model.Account, port int, exceptID int64) error {
	for _, v := range a {
		if v.Port == port && v.ID != exceptID {
			return fmt.Errorf("port %d is already used by %q", port, v.Name)
		}
	}
	return nil
}

// accountStateEqual checks every persisted field except the edit timestamp.
// Compare JSON structurally because editor round-trips may reorder object keys
// without changing the actual Xray account or its sharing credentials.
func accountStateEqual(left, right model.Account) bool {
	if !sameAccountJSON(left.SettingsJSON, right.SettingsJSON) ||
		!sameAccountJSON(left.StreamSettingsJSON, right.StreamSettingsJSON) ||
		!sameAccountJSON(left.SniffingJSON, right.SniffingJSON) {
		return false
	}
	left.UpdatedAt, right.UpdatedAt = 0, 0
	left.SettingsJSON, right.SettingsJSON = "", ""
	left.StreamSettingsJSON, right.StreamSettingsJSON = "", ""
	left.SniffingJSON, right.SniffingJSON = "", ""
	return reflect.DeepEqual(left, right)
}

func sameAccountJSON(left, right string) bool {
	if left == right { return true }
	var a, b any
	if err := json.Unmarshal([]byte(left), &a); err != nil { return false }
	if err := json.Unmarshal([]byte(right), &b); err != nil { return false }
	return reflect.DeepEqual(a, b)
}

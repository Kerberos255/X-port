package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

// PollTraffic reads outside the account lock. A reset or a change to the
// account/core mapping invalidates any sample that was already in flight.
func (s *Accounts) PollTraffic(now time.Time, read func() (xray.TrafficSnapshot, error)) error {
	s.trafficPollMu.Lock()
	defer s.trafficPollMu.Unlock()
	s.mu.Lock()
	epoch := s.trafficEpoch
	s.mu.Unlock()

	ticket, err := s.store.StartTrafficSample(context.Background())
	if err != nil {
		return fmt.Errorf("reserve Xray traffic sample: %w", err)
	}
	sample, readErr := read()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trafficEpoch != epoch {
		return nil // Next poll can read the cumulative counters again safely.
	}
	if readErr != nil {
		// Expiry and quota rollover still run if the counters are unavailable.
		err := s.store.RecordTraffic(nil, now)
		if err == nil {
			err = s.enforceTrafficPolicy(now)
		}
		return errors.Join(fmt.Errorf("Xray stats unavailable: %w", readErr), err)
	}
	if err := s.persistTrafficSample(now, sample, ticket); err != nil && !errors.Is(err, store.ErrStaleTrafficSample) {
		return err
	}
	return s.enforceTrafficPolicy(now)
}

func (s *Accounts) persistTrafficSample(now time.Time, sample xray.TrafficSnapshot, ticket int64) error {
	counters := make([]store.TrafficCounter, 0, len(sample.Counters))
	for tag, t := range sample.Counters {
		counters = append(counters, store.TrafficCounter{
			TrafficDelta: store.TrafficDelta{Tag: tag, Up: t.Up, Down: t.Down},
			UpSeen: t.UpSeen, DownSeen: t.DownSeen,
		})
	}
	if err := s.store.RecordOrderedTrafficSnapshot(sample.Generation, counters, now, ticket); err != nil {
		return fmt.Errorf("persist Xray counters: %w", err)
	}
	return nil
}

// settleTrafficLocked books use up to the operation boundary without applying
// account policy mid-operation. Callers hold the account lock.
func (s *Accounts) settleTrafficLocked(ctx context.Context) error {
	_, err := s.sampleTrafficLocked(ctx)
	if errors.Is(err, xray.ErrStatsListenerAbsent) {
		return nil // A stopped core has no live counters left to settle.
	}
	return err
}

// sampleTrafficLocked distinguishes a saved live sample from an unconfigured
// reader; callers decide whether an absent stats listener is actionable.
func (s *Accounts) sampleTrafficLocked(ctx context.Context) (bool, error) {
	s.trafficEpoch++
	if s.readTraffic == nil {
		return false, nil
	}
	// A separate CLI collector may have already committed a newer ticket.
	for attempt := 0; attempt < 2; attempt++ {
		ticket, err := s.store.StartTrafficSample(ctx)
		if err != nil {
			return false, fmt.Errorf("reserve Xray traffic sample: %w", err)
		}
		sample, err := s.readTraffic(ctx)
		if err != nil {
			return false, fmt.Errorf("could not settle live Xray traffic: %w", err)
		}
		if err := s.persistTrafficSample(time.Now(), sample, ticket); !errors.Is(err, store.ErrStaleTrafficSample) {
			return err == nil, err
		}
	}
	return false, store.ErrStaleTrafficSample
}

// SetTrafficPolicyGuard configures the maintenance gate before polling starts.
func (s *Accounts) SetTrafficPolicyGuard(guard func() (func(), bool)) {
	s.trafficPolicyGuard = guard
}

func (s *Accounts) settleTrafficBestEffortLocked() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if err := s.settleTrafficLocked(ctx); err != nil {
		log.Printf("Xray traffic settlement before maintenance: %v", err)
	}
}

// SettleBeforeActivation is used after downloads and validation, while the
// installed Xray binary and its old stats listener are both still available.
func (s *Accounts) SettleBeforeActivation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settleTrafficBestEffortLocked()
}

// RestartCore settles traffic before an explicit core restart. A collection
// failure is reported separately; it must not prevent operator recovery.
func (s *Accounts) RestartCore(ctx context.Context, restart func() error) (settlementErr, restartErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settlementErr = s.settleTrafficLocked(ctx)
	return settlementErr, restart()
}

func (s *Accounts) enforceTrafficPolicy(now time.Time) error {
	current, err := s.store.Accounts()
	if err != nil { return err }
	var next []model.Account
	configChanged := false
	nowMS := now.UnixMilli()
	for i, a := range current {
		expired := a.ExpiryTime > 0 && nowMS >= a.ExpiryTime
		overQuota := a.QuotaBytes > 0 && a.UpBytes+a.DownBytes >= a.QuotaBytes
		switch {
		case expired && (a.Enabled || a.DisabledReason == "quota"):
			a.Enabled, a.DisabledReason = false, "expiry"
		case overQuota && a.Enabled:
			a.Enabled, a.DisabledReason = false, "quota"
		case !expired && !overQuota && !a.Enabled && a.DisabledReason == "quota":
			a.Enabled, a.DisabledReason = true, ""
		default:
			continue
		}
		if next == nil { next = copyAccounts(current) }
		configChanged = configChanged || a.Enabled != current[i].Enabled
		a.UpdatedAt = nowMS
		next[i] = a
	}
	if next == nil { return nil }
	if s.trafficPolicyGuard != nil {
		release, ok := s.trafficPolicyGuard()
		if !ok {
			return nil
		}
		defer release()
	}
	return s.persistRuntimeState(current, next, configChanged, 0)
}

// ResetTraffic resets the monthly display for unlimited accounts, or clears
// the quota counters for limited accounts. If X-port suspended the
// account for quota, a manual reset restores it unless the account has expired.
func (s *Accounts) ResetTraffic(id int64) error {
	return s.ResetTrafficContext(context.Background(), id)
}

func (s *Accounts) ResetTrafficContext(ctx context.Context, id int64, expected ...string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.rawExpected(id, expected); err != nil {
		return err
	}
	if err := s.settleTrafficLocked(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrTrafficSettlement, err)
	}
	current, err := s.store.Accounts(); if err != nil { return err }
	idx, err := accountMutationIndex(current, id, expected); if err != nil { return err }
	if current[idx].QuotaBytes == 0 {
		return s.store.ResetMonthDisplay(id, time.Now().Format("2006-01"))
	}
	next := copyAccounts(current); a := &next[idx]
	a.UpBytes, a.DownBytes = 0, 0; a.UpdatedAt = time.Now().UnixMilli()
	configChanged := false
	if !a.Enabled && a.DisabledReason == "quota" && (a.ExpiryTime == 0 || a.UpdatedAt < a.ExpiryTime) {
		a.Enabled = true; a.DisabledReason = ""; configChanged = true
	}
	return s.persistRuntimeState(current, next, configChanged, id)
}

var ErrTrafficSettlement = errors.New("traffic reset not performed")

// ErrAccountRollbackUnconfirmed means Xray and SQLite may no longer agree.
var ErrAccountRollbackUnconfirmed = errors.New("account rollback could not be confirmed")

func (s *Accounts) persistRuntimeState(current, next []model.Account, configChanged bool, resetQuotaID int64) error {
	if configChanged {
		return s.applyAndPersist(current, next, resetQuotaID)
	}
	if err := s.store.ReplaceLiveAccounts(next, resetQuotaID); err != nil {
		return fmt.Errorf("persist account state: %w", err)
	}
	return nil
}

// ErrRestoreRollbackUnconfirmed marks failures where at least one rollback
// step failed. A caller must not treat the old credentials or runtime as verified.
var ErrRestoreRollbackUnconfirmed = errors.New("backup rollback could not be confirmed")

type runtimeConfigApplier interface {
	ApplyWithRuntimeConfig([]model.Account, int, string) error
}

func (s *Accounts) RestoreSnapshot(snapshot store.Snapshot) error {
	return s.RestoreSnapshotWithCheckpoint(snapshot, nil)
}

// The safety backup and the rollback both use the same settled pre-restore state.
func (s *Accounts) RestoreSnapshotWithCheckpoint(snapshot store.Snapshot, checkpoint func(store.Snapshot) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trafficEpoch++
	if s.applier == nil {
		return errors.New("Xray applier is not configured")
	}

	if err := store.ValidateBackupAdmins(snapshot.Admins); err != nil {
		return err
	}
	port, base, err := snapshotRuntimeConfig(snapshot, s.apiPortOverride)
	if err != nil {
		return err
	}
	s.settleTrafficBestEffortLocked()
	old, err := s.store.Snapshot()
	if err != nil {
		return err
	}
	configApplier, supportsRuntimeConfig := s.applier.(runtimeConfigApplier)
	if !supportsRuntimeConfig {
		oldPort, oldBase, err := snapshotRuntimeConfig(old, s.apiPortOverride)
		if err != nil {
			return err
		}
		if port != oldPort || base != oldBase {
			return errors.New("Xray runtime configuration applier is not configured")
		}
	}

	if checkpoint != nil {
		if err := checkpoint(old); err != nil {
			return err
		}
	}
	if err := s.store.RestoreSnapshot(snapshot, time.Now()); err != nil {
		return fmt.Errorf("restore database failed: %w", err)
	}
	var applyErr error
	if supportsRuntimeConfig {
		applyErr = configApplier.ApplyWithRuntimeConfig(snapshot.Accounts, port, base)
	} else {
		applyErr = s.applier.Apply(snapshot.Accounts)
	}
	if applyErr == nil {
		return nil
	}

	// The manager restores its previous port/base on a failed apply. Retry
	// that configuration for the original account set and verify its outcome.
	dbErr := s.store.ReplaceSnapshot(old)
	runtimeErr := s.applier.Apply(old.Accounts)
	if dbErr == nil && runtimeErr == nil {
		return fmt.Errorf("backup Xray apply failed; database and Xray were rolled back: %w", applyErr)
	}
	errs := []error{ErrRestoreRollbackUnconfirmed, fmt.Errorf("backup Xray apply failed: %w", applyErr)}
	if dbErr != nil {
		errs = append(errs, fmt.Errorf("database rollback failed: %w", dbErr))
	}
	if runtimeErr != nil {
		errs = append(errs, fmt.Errorf("Xray rollback failed: %w", runtimeErr))
	}
	return fmt.Errorf("%w; preserve the pre-restore backup and verify the database and Xray before retrying",
		errors.Join(errs...))
}

func snapshotRuntimeConfig(snapshot store.Snapshot, apiOverride int) (int, string, error) {
	port := defaults.XrayAPIPort
	if raw := strings.TrimSpace(snapshot.Settings["xray_api_port"]); raw != "" {
		var err error
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return 0, "", errors.New("invalid Xray API port in backup")
		}
	}
	for _, a := range snapshot.Accounts {
		if a.Port == port || (apiOverride != 0 && a.Port == apiOverride) {
			return 0, "", fmt.Errorf("Xray API port conflicts with backup account %q", a.Name)
		}
	}
	base := snapshot.Settings["xray_global_config"]
	if _, err := xray.EditableGlobalConfig(base); err != nil {
		return 0, "", fmt.Errorf("invalid global Xray configuration in backup: %w", err)
	}
	if apiOverride != 0 { port = apiOverride }
	return port, strings.TrimSpace(base), nil
}

func (s *Accounts) prepareInput(in *accountcfg.Input, accounts []model.Account) error {
	if in.Protocol==""{in.Protocol="vless"}
	if in.Port==0{
		port,_,_,err:=s.automaticPort(accounts)
		if err!=nil{return err}
		in.Port=port
	}
	protocol:=strings.ToLower(strings.TrimSpace(in.Protocol))
	if (protocol=="vless"||protocol=="trojan")&&(in.Security==""||in.Security=="reality"){
		if strings.TrimSpace(in.ServerName)==""{if v,ok,_:=s.store.Setting("default_reality_sni");ok{in.ServerName=strings.TrimSpace(v)}}
		if strings.TrimSpace(in.Dest)==""{if v,ok,_:=s.store.Setting("default_reality_dest");ok{in.Dest=strings.TrimSpace(v)}}
	}
	return nil
}
func (s *Accounts) portDefaults()(int,int,int){minPort:=settingInt(s.store,"port_min",defaults.PortMin);maxPort:=settingInt(s.store,"port_max",defaults.PortMax);apiPort:=settingInt(s.store,"xray_api_port",defaults.XrayAPIPort);if minPort<1||minPort>65535{minPort=defaults.PortMin};if maxPort<minPort||maxPort>65535{maxPort=defaults.PortMax};return minPort,maxPort,apiPort}
func settingInt(st *store.Store,key string,fallback int)int{v,ok,err:=st.Setting(key);if err!=nil||!ok{return fallback};n,err:=strconv.Atoi(strings.TrimSpace(v));if err!=nil{return fallback};return n}

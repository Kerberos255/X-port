package service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/model"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

// ApplyTraffic persists Xray deltas, applies monthly per-account reset policy,
// and enforces expiry/quota state. Monthly reset clears only the current-period
// counters: AllTimeBytes intentionally remains lifetime traffic.
func (s *Accounts) ApplyTraffic(stats map[string]xray.Traffic, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	deltas := make([]store.TrafficDelta, 0, len(stats))
	for tag, t := range stats {
		deltas = append(deltas, store.TrafficDelta{Tag: tag, Up: t.Up, Down: t.Down})
	}
	if err := s.store.RecordTraffic(deltas, now); err != nil { return err }
	current, err := s.store.Accounts(); if err != nil { return err }
	next := copyAccounts(current)
	dbChanged, configChanged := false, false
	nowMS := now.UnixMilli()

	for i := range next {
		a := &next[i]
		changedThis := false
		expired := a.ExpiryTime > 0 && nowMS >= a.ExpiryTime
		overQuota := a.QuotaBytes > 0 && a.UpBytes+a.DownBytes >= a.QuotaBytes
		switch {
		case expired && a.Enabled:
			a.Enabled, a.DisabledReason = false, "expiry"
			configChanged, changedThis = true, true
		case overQuota && a.Enabled:
			a.Enabled, a.DisabledReason = false, "quota"
			configChanged, changedThis = true, true
		case expired && a.DisabledReason == "quota":
			a.DisabledReason = "expiry"
			changedThis = true
		case !expired && !overQuota && !a.Enabled && a.DisabledReason == "quota":
			a.Enabled, a.DisabledReason = true, ""
			configChanged, changedThis = true, true
		}
		if changedThis { a.UpdatedAt = nowMS; dbChanged = true }
	}
	if !dbChanged && !configChanged { return nil }
	return s.persistRuntimeState(current, next, configChanged)
}

// ResetTraffic resets the monthly display for unlimited accounts, or clears
// the quota counters for limited accounts. If X-port suspended the
// account for quota, a manual reset restores it unless the account has expired.
func (s *Accounts) ResetTraffic(id int64) error {
	s.mu.Lock(); defer s.mu.Unlock()
	current, err := s.store.Accounts(); if err != nil { return err }
	idx := indexID(current,id); if idx < 0 { return errors.New("account not found") }
	if current[idx].QuotaBytes == 0 {
		return s.store.ResetMonthDisplay(id, time.Now().Format("2006-01"))
	}
	next := copyAccounts(current); a := &next[idx]
	a.UpBytes, a.DownBytes = 0, 0; a.UpdatedAt = time.Now().UnixMilli()
	configChanged := false
	if !a.Enabled && a.DisabledReason == "quota" && (a.ExpiryTime == 0 || a.UpdatedAt < a.ExpiryTime) {
		a.Enabled = true; a.DisabledReason = ""; configChanged = true
	}
	return s.persistRuntimeState(current,next,configChanged)
}

func (s *Accounts) persistRuntimeState(current, next []model.Account, configChanged bool) error {
	if configChanged {
		if s.applier == nil { return errors.New("Xray applier is not configured") }
		if err := s.applier.Apply(next); err != nil { return fmt.Errorf("apply automatic account state: %w",err) }
	}
	if err := s.store.ReplaceAccounts(next); err != nil {
		if configChanged { _ = s.applier.Apply(current) }
		return fmt.Errorf("persist account state: %w",err)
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.applier == nil {
		return errors.New("Xray applier is not configured")
	}

	port, base, err := snapshotRuntimeConfig(snapshot)
	if err != nil {
		return err
	}
	old, err := s.store.Snapshot()
	if err != nil {
		return err
	}
	configApplier, supportsRuntimeConfig := s.applier.(runtimeConfigApplier)
	if !supportsRuntimeConfig {
		oldPort, oldBase, err := snapshotRuntimeConfig(old)
		if err != nil {
			return err
		}
		if port != oldPort || base != oldBase {
			return errors.New("Xray runtime configuration applier is not configured")
		}
	}

	if err := s.store.ReplaceSnapshot(snapshot); err != nil {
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

func snapshotRuntimeConfig(snapshot store.Snapshot) (int, string, error) {
	port := defaults.XrayAPIPort
	if raw := strings.TrimSpace(snapshot.Settings["xray_api_port"]); raw != "" {
		var err error
		port, err = strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return 0, "", errors.New("invalid Xray API port in backup")
		}
	}
	for _, a := range snapshot.Accounts {
		if a.Port == port {
			return 0, "", fmt.Errorf("Xray API port conflicts with backup account %q", a.Name)
		}
	}
	base := snapshot.Settings["xray_global_config"]
	if _, err := xray.EditableGlobalConfig(base); err != nil {
		return 0, "", fmt.Errorf("invalid global Xray configuration in backup: %w", err)
	}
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

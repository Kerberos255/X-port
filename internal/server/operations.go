package server

import (
	"log"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Kerberos255/X-port/internal/backup"
	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/ops"
	"github.com/Kerberos255/X-port/internal/panelpath"
	"github.com/Kerberos255/X-port/internal/service"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

type RuntimeOptions struct {
	DataDir      string
	XrayService  string
	PanelService string
	PanelListen   string
	PanelListenOverride string
	Manager      *xray.Manager
}

func (s *Server) WithRuntime(opts RuntimeOptions) *Server {
	s.dataDir = opts.DataDir
	s.xrayService = opts.XrayService
	s.panelService = opts.PanelService
	s.panelListen = opts.PanelListen
	s.panelListenOverride = opts.PanelListenOverride
	s.manager = opts.Manager
	return s
}

func (s *Server) resetTraffic(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	id, err := pathID(r)
	if err != nil {
		writeError(w, 400, "invalid account id")
		return
	}
	if err := s.accounts.ResetTrafficContext(r.Context(), id); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrAccountRollbackUnconfirmed) || errors.Is(err, service.ErrTrafficSettlement) {
			status = http.StatusBadGateway
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	service := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("service")))
	unit := ""
	switch service {
	case "xray":
		unit = s.xrayService
	case "xport":
		unit = s.panelService
	default:
		writeError(w, 400, "service must be xray or xport")
		return
	}
	if unit == "" {
		writeError(w, 503, "service logging is not configured")
		return
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	text, err := ops.Journal(unit, lines)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error(), "journalUnit": unit})
		return
	}
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="xport-`+service+`-log.txt"`)
		_, _ = w.Write([]byte(text))
		return
	}
	writeJSON(w, 200, map[string]any{"service": service, "journalUnit": unit, "logs": text})
}

func (s *Server) restartXray(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	if s.xrayService == "" {
		writeError(w, 503, "Xray service is not configured")
		return
	}
	settlement, err := s.accounts.RestartCore(r.Context(), func() error { return ops.RestartService(s.xrayService) })
	if settlement != nil {
		log.Printf("pre-restart Xray traffic settlement failed: %v", settlement)
	}
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	result := map[string]any{"ok": true}
	if settlement != nil {
		result["trafficWarning"] = "could not settle traffic before restart"
	}
	writeJSON(w, 200, result)
}
func (s *Server) backupDir() string {
	if strings.TrimSpace(s.dataDir) == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "backups", "manual")
}
func (s *Server) listBackups(w http.ResponseWriter, r *http.Request) {
	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	items, err := backup.List(dir)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"backups": items})
}
func (s *Server) createBackup(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	snapshot, err := s.store.Snapshot()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	info, err := backup.Create(dir, snapshot)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, info)
}
func (s *Server) downloadBackup(w http.ResponseWriter, r *http.Request) {
	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	name := r.PathValue("name")
	f, info, err := backup.Open(dir, name)
	if err != nil {
		writeError(w, 404, err.Error())
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+info.Name+`"`)
	http.ServeContent(w, r, info.Name, time.UnixMilli(info.CreatedAt), f)
}
func (s *Server) probePanelListen(ctx context.Context, addr string) (net.Listener, error) {
	running := s.panelListen
	if running == "" { running = settingString(s.store, "panel_listen", defaults.PanelListen) }
	if canonical, _, _ := panelpath.ParseListen(running); canonical == addr { return nil, nil }
	var config net.ListenConfig
	config.SetMultipathTCP(false)
	listener, err := config.Listen(ctx, "tcp", addr)
	if err != nil { return nil, fmt.Errorf("panel cannot listen on the requested address: %w", err) }
	// Hold through commit, not through a later restart.
	return listener, nil
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	// Reject a missing or invalid archive before creating a safety snapshot.
	// The pre-restore checkpoint is only needed for a valid restore attempt.
	snapshot, err := backup.Load(dir, r.PathValue("name"))
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	s.firewallMu.Lock()
	defer s.firewallMu.Unlock()
	pending, err := s.hasPendingFirewallChanges()
	if err != nil { writeError(w, 500, "cannot verify pending firewall changes"); return }
	if pending { writeError(w, 409, "confirm or restore pending firewall changes before restoring a backup"); return }

	addr := strings.TrimSpace(snapshot.Settings["panel_listen"])
	if addr == "" { addr = defaults.PanelListen }
	addr, _, err = panelpath.ParseListen(addr)
	if err != nil { writeError(w, 400, err.Error()); return }
	if s.panelListenOverride != "" { addr = s.panelListenOverride }
	addr, port, err := panelpath.ParseListen(addr)
	if err != nil { writeError(w, 400, err.Error()); return }
	if err := panelpath.ValidateTLS(strings.TrimSpace(snapshot.Settings["panel_cert_file"]), strings.TrimSpace(snapshot.Settings["panel_key_file"])); err != nil {
		writeError(w, 400, err.Error()); return
	}
	apiPort := defaults.XrayAPIPort
	if value := strings.TrimSpace(snapshot.Settings["xray_api_port"]); value != "" {
		apiPort, err = strconv.Atoi(value)
		if err != nil || apiPort < 1 || apiPort > 65535 { writeError(w, 400, "invalid Xray API port"); return }
	}
	if port == apiPort { writeError(w, 409, "panel listen port conflicts with the Xray API port"); return }
	for _, account := range snapshot.Accounts {
		if account.Port == port {
			writeError(w, 409, fmt.Sprintf("panel listen port conflicts with account %q", account.Name)); return
		}
	}
	probe, err := s.probePanelListen(r.Context(), addr)
	if err != nil { writeError(w, 409, err.Error()); return }
	if probe != nil { defer probe.Close() }

	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	var checkpointErr error
	if err := s.accounts.RestoreSnapshotWithCheckpoint(snapshot, func(current store.Snapshot) error {
		_, checkpointErr = backup.Create(dir, current)
		return checkpointErr
	}); err != nil {
		if checkpointErr != nil {
			writeError(w, 500, "pre-restore backup failed: "+checkpointErr.Error())
			return
		}
		if errors.Is(err, service.ErrRestoreRollbackUnconfirmed) {
			s.sessions.Clear()
			writeJSON(w, 502, map[string]any{"error": err.Error(), "loginRequired": true})
			return
		}
		writeError(w, 502, err.Error())
		return
	}
	s.sessions.Clear()
	writeJSON(w, 200, map[string]any{"ok": true, "loginRequired": true, "restartRecommended": true})
}
func (s *Server) deleteBackup(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	if err := backup.Delete(dir, r.PathValue("name")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, 404, "backup not found")
		} else {
			writeError(w, 400, err.Error())
		}
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

type settingsView struct {
	PanelListen        string `json:"panelListen"`
	PanelBasePath      string `json:"panelBasePath"`
	PanelCertFile      string `json:"panelCertFile"`
	PanelKeyFile       string `json:"panelKeyFile"`
	PanelDomain        string `json:"panelDomain"`
	PanelTLS           bool   `json:"panelTLS"`
	XrayAPIPort        int    `json:"xrayApiPort"`
	PortMin            int    `json:"portMin"`
	PortMax            int    `json:"portMax"`
	DefaultRealitySNI  string `json:"defaultRealitySni"`
	DefaultRealityDest string `json:"defaultRealityDest"`
	AdminUsername      string `json:"adminUsername"`
}
type settingsInput struct {
	PanelListen        string `json:"panelListen"`
	PanelBasePath      string `json:"panelBasePath"`
	PanelCertFile      string `json:"panelCertFile"`
	PanelKeyFile       string `json:"panelKeyFile"`
	PanelDomain        string `json:"panelDomain"`
	XrayAPIPort        int    `json:"xrayApiPort"`
	PortMin            int    `json:"portMin"`
	PortMax            int    `json:"portMax"`
	DefaultRealitySNI  string `json:"defaultRealitySni"`
	DefaultRealityDest string `json:"defaultRealityDest"`
	AdminUsername      string `json:"adminUsername"`
	CurrentPassword    string `json:"currentPassword"`
	NewPassword        string `json:"newPassword"`
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	username, ok := s.sessionUsername(r)
	if !ok {
		writeError(w, 401, "unauthorized")
		return
	}
	cert := settingString(s.store, "panel_cert_file", "")
	key := settingString(s.store, "panel_key_file", "")
	writeJSON(w, 200, settingsView{PanelListen: settingString(s.store, "panel_listen", "127.0.0.1:8080"), PanelBasePath: panelpath.Normalize(settingString(s.store, "panel_base_path", "/")), PanelCertFile: cert, PanelKeyFile: key, PanelDomain: settingString(s.store, "panel_domain", ""), PanelTLS: cert != "" && key != "", XrayAPIPort: settingIntServer(s.store, "xray_api_port", 10085), PortMin: settingIntServer(s.store, "port_min", 20000), PortMax: settingIntServer(s.store, "port_max", 60000), DefaultRealitySNI: settingString(s.store, "default_reality_sni", ""), DefaultRealityDest: settingString(s.store, "default_reality_dest", ""), AdminUsername: username})
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	var in settingsInput
	if decodeJSON(w, r, &in) != nil {
		return
	}
	currentUser, ok := s.sessionUsername(r)
	if !ok {
		writeError(w, 401, "unauthorized")
		return
	}
	in.AdminUsername = strings.TrimSpace(in.AdminUsername)
	if in.AdminUsername == "" && in.CurrentPassword == "" && in.NewPassword == "" {
		in.AdminUsername = currentUser
	}
	in.PanelListen = strings.TrimSpace(in.PanelListen)
	in.PanelBasePath = panelpath.Normalize(in.PanelBasePath)
	in.PanelCertFile = strings.TrimSpace(in.PanelCertFile)
	in.PanelKeyFile = strings.TrimSpace(in.PanelKeyFile)
	in.PanelDomain = strings.TrimSpace(in.PanelDomain)
	if err := validateSettingsInput(in); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if in.AdminUsername == "" {
		writeError(w, 400, "admin username is required")
		return
	}
	var panelPort int
	var err error
	in.PanelListen, panelPort, err = panelpath.ParseListen(in.PanelListen)
	if err != nil { writeError(w, 400, err.Error()); return }
	if !panelpath.Valid(in.PanelBasePath) {
		writeError(w, 400, "invalid panel base path")
		return
	}
	if err := panelpath.ValidateTLS(in.PanelCertFile, in.PanelKeyFile); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if in.XrayAPIPort < 1 || in.XrayAPIPort > 65535 {
		writeError(w, 400, "invalid Xray API port")
		return
	}
	if in.PortMin < 1 || in.PortMax > 65535 || in.PortMax < in.PortMin {
		writeError(w, 400, "invalid account port range")
		return
	}
	oldPanel := settingString(s.store, "panel_listen", "127.0.0.1:8080")
	effectivePanel := s.panelListen
	if effectivePanel == "" {
		effectivePanel = oldPanel
	}
	oldAPI := settingIntServer(s.store, "xray_api_port", 10085)
	if (in.PanelListen != effectivePanel || in.XrayAPIPort != oldAPI) && panelPort == in.XrayAPIPort {
		writeError(w, 409, "panel listen port conflicts with the Xray API port")
		return
	}
	probe, err := s.probePanelListen(r.Context(), in.PanelListen)
	if err != nil { writeError(w, 409, err.Error()); return }
	if probe != nil { defer probe.Close() }
	accounts, err := s.store.Accounts()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	for _, a := range accounts {
		if in.PanelListen != effectivePanel && a.Port == panelPort {
			writeError(w, 409, fmt.Sprintf("panel listen port conflicts with account %q", a.Name))
			return
		}
		if a.Port == in.XrayAPIPort {
			writeError(w, 400, fmt.Sprintf("Xray API port conflicts with account %q", a.Name))
			return
		}
	}
	newHash, adminChanging, status, err := s.settingsCredentialHash(currentUser, in.AdminUsername, in.CurrentPassword, in.NewPassword)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	oldBase := panelpath.Normalize(settingString(s.store, "panel_base_path", "/"))
	oldCert := settingString(s.store, "panel_cert_file", "")
	oldKey := settingString(s.store, "panel_key_file", "")
	apiChanged := oldAPI != in.XrayAPIPort
	if apiChanged {
		if s.manager == nil {
			writeError(w, 503, "Xray manager is not configured")
			return
		}
		s.accounts.SettleBeforeActivation()
		if err := s.manager.ApplyWithAPIPort(accounts, in.XrayAPIPort); err != nil {
			writeError(w, 502, "Xray API port change failed: "+err.Error())
			return
		}
	}
	values := map[string]string{"panel_listen": in.PanelListen, "panel_base_path": in.PanelBasePath, "panel_cert_file": in.PanelCertFile, "panel_key_file": in.PanelKeyFile, "panel_domain": in.PanelDomain, "xray_api_port": strconv.Itoa(in.XrayAPIPort), "port_min": strconv.Itoa(in.PortMin), "port_max": strconv.Itoa(in.PortMax), "default_reality_sni": strings.TrimSpace(in.DefaultRealitySNI), "default_reality_dest": strings.TrimSpace(in.DefaultRealityDest)}
	oldUsername := ""
	if adminChanging {
		s.credentialsMu.Lock()
		defer s.credentialsMu.Unlock()
		oldUsername = currentUser
	}
	if err := s.store.ApplySettings(values, oldUsername, in.AdminUsername, newHash); err != nil {
		if apiChanged {
			s.accounts.SettleBeforeActivation()
			if rollbackErr := s.manager.ApplyWithAPIPort(accounts, oldAPI); rollbackErr != nil {
				writeError(w, 502, fmt.Sprintf("settings save failed: %v; Xray API port rollback also failed: %v", err, rollbackErr))
				return
			}
		}
		writeError(w, 400, err.Error())
		return
	}

	if adminChanging && !s.rotateSettingsSession(w, r, in.AdminUsername) {
		return
	}
	restartRequired := effectivePanel != in.PanelListen || oldBase != in.PanelBasePath || oldCert != in.PanelCertFile || oldKey != in.PanelKeyFile
	writeJSON(w, 200, map[string]any{"ok": true, "restartRequired": restartRequired, "xrayApiApplied": apiChanged, "sessionRotated": adminChanging})
}

func (s *Server) updateCredentials(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) {
		return
	}
	defer s.maintenanceMu.Unlock()
	var in struct {
		AdminUsername   string `json:"adminUsername"`
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if decodeJSON(w, r, &in) != nil {
		return
	}
	currentUser, ok := s.sessionUsername(r)
	if !ok {
		writeError(w, 401, "unauthorized")
		return
	}
	in.AdminUsername = strings.TrimSpace(in.AdminUsername)
	if in.AdminUsername == "" {
		writeError(w, 400, "admin username is required")
		return
	}
	if err := validateCredentialInput(in.AdminUsername, in.CurrentPassword, in.NewPassword); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	hash, changed, status, err := s.settingsCredentialHash(currentUser, in.AdminUsername, in.CurrentPassword, in.NewPassword)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if changed {
		s.credentialsMu.Lock()
		defer s.credentialsMu.Unlock()
		if err := s.store.ApplySettings(nil, currentUser, in.AdminUsername, hash); err != nil {
			writeError(w, 400, err.Error())
			return
		}
		if !s.rotateSettingsSession(w, r, in.AdminUsername) {
			return
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "sessionRotated": changed})
}

func (s *Server) settingsCredentialHash(currentUser, newUser, currentPassword, newPassword string) (string, bool, int, error) {
	admin, err := s.store.Admin(currentUser)
	if err != nil {
		return "", false, 500, errors.New("admin lookup failed")
	}
	if currentUser == newUser && newPassword == "" {
		return admin.PasswordHash, false, 0, nil
	}
	if bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(currentPassword)) != nil {
		return "", false, 403, errors.New("current password is incorrect")
	}
	if newPassword == "" {
		return admin.PasswordHash, true, 0, nil
	}
	if len(newPassword) < 12 || strings.TrimSpace(newPassword) == "" {
		return "", false, 400, errors.New("new password must be non-blank and at least 12 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", false, 500, errors.New("password hashing failed")
	}
	return string(hash), true, 0, nil
}

func (s *Server) rotateSettingsSession(w http.ResponseWriter, r *http.Request, username string) bool {
	s.sessions.Clear()
	token, err := s.sessions.Create(username)
	if err != nil {
		writeError(w, 500, "settings saved but session rotation failed; sign in again")
		return false
	}
	s.setSessionCookie(w, r, token)
	return true
}

func (s *Server) sessionUsername(r *http.Request) (string, bool) {
	c, err := r.Cookie("xport_session")
	if err != nil {
		return "", false
	}
	return s.sessions.Username(c.Value)
}
func settingString(st interface {
	Setting(string) (string, bool, error)
}, key, fallback string) string {
	v, ok, err := st.Setting(key)
	if err != nil || !ok {
		return fallback
	}
	return v
}
func settingIntServer(st interface {
	Setting(string) (string, bool, error)
}, key string, fallback int) int {
	v := settingString(st, key, "")
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

type settingTextLimit struct {
	name, value string
	max         int
}

func validateCredentialInput(username, currentPassword, newPassword string) error {
	return validateSettingText([]settingTextLimit{
		{"admin username", username, 128}, {"current password", currentPassword, 4096},
		{"new password", newPassword, 72},
	})
}

func validateSettingsInput(in settingsInput) error {
	if err := validateCredentialInput(in.AdminUsername, in.CurrentPassword, in.NewPassword); err != nil {
		return err
	}
	checks := []settingTextLimit{
		{"panel listen", in.PanelListen, 256},
		{"panel base path", in.PanelBasePath, 256}, {"panel certificate path", in.PanelCertFile, 4096},
		{"panel private key path", in.PanelKeyFile, 4096}, {"panel domain", in.PanelDomain, 253},
		{"default REALITY SNI", in.DefaultRealitySNI, 512}, {"default REALITY target", in.DefaultRealityDest, 1024},
	}
	if in.PanelDomain != "" && strings.ContainsAny(in.PanelDomain, "/\\?#@ \t") {
		return errors.New("invalid panel domain")
	}
	return validateSettingText(checks)
}

func validateSettingText(checks []settingTextLimit) error {
	for _, c := range checks {
		if len(c.value) > c.max {
			return fmt.Errorf("%s is too long", c.name)
		}
		if strings.ContainsRune(c.value, '\x00') || strings.ContainsAny(c.value, "\r\n") {
			return fmt.Errorf("%s contains invalid control characters", c.name)
		}
	}
	return nil
}

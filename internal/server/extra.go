package server

import (
	"log"
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/backup"
	"github.com/Kerberos255/X-port/internal/buildinfo"
	"github.com/Kerberos255/X-port/internal/ops"
	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/panelpath"
	"github.com/Kerberos255/X-port/internal/selfupdate"
)

func (s *Server) registerExtraRoutes(mux *http.ServeMux) {
 mux.Handle("GET /api/firewall", s.require(http.HandlerFunc(s.firewallRead)))
 mux.Handle("PUT /api/firewall/notes", s.require(http.HandlerFunc(s.firewallNote)))
 mux.Handle("PUT /api/firewall/purpose", s.require(http.HandlerFunc(s.firewallPurpose)))
 mux.Handle("POST /api/firewall/rules", s.require(http.HandlerFunc(s.firewallRuleChange)))
 mux.Handle("POST /api/firewall/control", s.require(http.HandlerFunc(s.firewallControl)))
 mux.Handle("POST /api/firewall/edit", s.require(http.HandlerFunc(s.firewallExternalEdit)))
	mux.Handle("POST /api/firewall/external/remove", s.require(http.HandlerFunc(s.firewallExternalRemove)))
 mux.Handle("POST /api/firewall/rules/confirm", s.require(http.HandlerFunc(s.firewallRuleConfirm)))
 mux.Handle("GET /api/firewall/raw", s.require(http.HandlerFunc(s.firewallRaw)))
	mux.Handle("GET /api/accounts/export", s.require(http.HandlerFunc(s.exportAccounts)))
	mux.Handle("GET /api/xray/geodata", s.require(http.HandlerFunc(s.checkGeodata)))
	mux.Handle("POST /api/xray/geodata", s.require(http.HandlerFunc(s.updateGeodata)))
	mux.Handle("POST /api/backups/import", s.require(http.HandlerFunc(s.importBackup)))
	mux.Handle("POST /api/xport/restart", s.require(http.HandlerFunc(s.restartPanel)))
	mux.Handle("GET /api/xport/version", http.HandlerFunc(s.panelVersion))
	mux.Handle("GET /api/xport/update-state", s.require(http.HandlerFunc(s.panelUpdateState)))
	mux.Handle("GET /api/xport/update", s.require(http.HandlerFunc(s.checkPanelUpdate)))
	mux.Handle("POST /api/xport/update", s.require(http.HandlerFunc(s.updatePanel)))
	s.registerUXRoutes(mux)
}

func (s *Server) exportAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := s.store.Accounts()
	if err != nil { writeError(w, 500, "database error"); return }
	host := shareHost(r)
	if strings.TrimSpace(host) == "" { writeError(w, 400, "host is required"); return }
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	links, warnings := &strings.Builder{}, &strings.Builder{}
	exported := 0
	for _, a := range accounts {
		uri, err := accountcfg.ShareURI(a, host)
		if err != nil { fmt.Fprintf(warnings, "%s (:%d): %v\n", a.Name, a.Port, err); continue }
		exported++
		fmt.Fprintln(links, uri)
		code, err := qr.Encode(uri, qr.M)
		if err != nil { fmt.Fprintf(warnings, "%s (:%d): QR generation failed: %v\n", a.Name, a.Port, err); continue }
		code.Scale = 6
		name := fmt.Sprintf("qr/%02d-%s.png", exported, safeExportName(a.Name))
		entry, err := zw.Create(name); if err != nil { _ = zw.Close(); writeError(w, 500, err.Error()); return }
		if _, err := entry.Write(code.PNG()); err != nil { _ = zw.Close(); writeError(w, 500, err.Error()); return }
	}
	entry, err := zw.Create("links.txt"); if err != nil { writeError(w, 500, err.Error()); return }
	if _, err := io.WriteString(entry, links.String()); err != nil { writeError(w, 500, err.Error()); return }
	if warnings.Len() > 0 {
		entry, err = zw.Create("warnings.txt"); if err != nil { writeError(w, 500, err.Error()); return }
		if _, err := io.WriteString(entry, warnings.String()); err != nil { writeError(w, 500, err.Error()); return }
	}
	if err := zw.Close(); err != nil { writeError(w, 500, err.Error()); return }
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="xport-accounts.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Xport-Exported", fmt.Sprintf("%d", exported))
	w.WriteHeader(http.StatusOK); _, _ = w.Write(buf.Bytes())
}

var exportNameRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
func safeExportName(name string) string { name = strings.Trim(exportNameRE.ReplaceAllString(strings.TrimSpace(name), "-"), "-._"); if name == "" { return "account" }; if len(name) > 64 { name = name[:64] }; return name }

func (s *Server) checkGeodata(w http.ResponseWriter, r *http.Request) {
	if s.updater == nil { writeError(w, 503, "updater not configured"); return }
	ctx, cancel := contextWithTimeout(r, 12*time.Second); defer cancel()
	info, _, err := s.updater.CheckGeodata(ctx); if err != nil { writeError(w, 502, err.Error()); return }
	writeJSON(w, 200, info)
}
func (s *Server) updateGeodata(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	if s.updater == nil { writeError(w, 503, "updater not configured"); return }
 var in updateRequest
 if !readUpdateRequest(w, r, &in) { return }
 ctx, cancel := contextWithTimeout(r, 2*time.Minute); defer cancel()
 info, err := s.updater.UpdateGeodataExpected(ctx, in.ExpectedVersion)
 if err != nil { writeUpdateError(w, err); return }
	writeJSON(w, 200, info)
}

const (
	backupUploadTimeout       = 2 * time.Minute
	backupUploadResponseGrace = 15 * time.Second
)

func (s *Server) importBackup(w http.ResponseWriter, r *http.Request) {
	// Keep the start-of-request maintenance gate without holding it while
	// reading a slow body. Recheck the gate immediately before publishing.
	if !s.acquireMaintenance(w) {
		return
	}
	s.maintenanceMu.Unlock()
	const sizeMessage = "backup exceeds 64 MiB limit"
	if r.ContentLength > backup.MaxArchiveBytes {
		writeError(w, http.StatusRequestEntityTooLarge, sizeMessage)
		return
	}
	if !s.backupImportMu.TryLock() {
		writeError(w, http.StatusConflict, "another backup import is in progress; retry after it finishes")
		return
	}
	defer s.backupImportMu.Unlock()

	dir := s.backupDir()
	if dir == "" {
		writeError(w, 503, "backup directory is not configured")
		return
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	f, err := os.CreateTemp(dir, ".xport-import-*.tmp")
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()

	// Extend only this authenticated handler's body deadline. The response
	// needs time after the final byte or a timeout cannot be reported.
	controller := http.NewResponseController(w)
	readDeadline := time.Now().Add(backupUploadTimeout)
	if err := controller.SetWriteDeadline(readDeadline.Add(backupUploadResponseGrace)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeError(w, 500, "could not prepare backup upload")
		return
	}
	if err := controller.SetReadDeadline(readDeadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		writeError(w, 500, "could not prepare backup upload")
		return
	}
	if _, err := io.Copy(f, http.MaxBytesReader(w, r.Body, backup.MaxArchiveBytes)); err != nil {
		var tooLarge *http.MaxBytesError
		switch {
		case errors.As(err, &tooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, sizeMessage)
		case errors.Is(err, os.ErrDeadlineExceeded) || os.IsTimeout(err):
			writeError(w, http.StatusRequestTimeout, "backup upload timed out; retry on a faster or more stable connection")
		default:
			writeError(w, http.StatusBadRequest, "could not read backup upload; retry with the original backup file")
		}
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if _, err := backup.Read(f); err != nil {
		writeError(w, 400, "invalid X-port backup: "+err.Error())
		return
	}
	st, err := f.Stat()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if err := f.Close(); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if r.Context().Err() != nil || !s.acquireMaintenance(w) {
		return
	}
	defer s.maintenanceMu.Unlock()
	// A restore or credential update could revoke sessions while the body
	// was being staged. Do not publish using an old session.
	cookie, err := r.Cookie("xport_session")
	if err != nil || !s.sessions.Valid(cookie.Value) {
		writeError(w, http.StatusUnauthorized, "session expired during backup upload; sign in and retry")
		return
	}
	name := "xport-import-" + time.Now().Format("20060102-150405.000") + ".json.gz"
	if err := os.Rename(f.Name(), filepath.Join(dir, name)); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	writeJSON(w, 201, backup.Info{Name: name, Size: st.Size(), CreatedAt: st.ModTime().UnixMilli()})
}

func (s *Server) restartPanel(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	if s.panelService == "" { writeError(w, 503, "panel service is not configured"); return }
	if err := ops.ScheduleRestart(s.panelService, time.Second); err != nil { writeError(w, 502, err.Error()); return }
	s.panelHandoffUntil = time.Now().Add(30 * time.Second)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "scheduled": true})
}

// A pending native firewall rollback must not be interrupted by a panel
// upgrade. Return only a boolean; never expose confirmation tokens here.
func (s *Server) hasPendingFirewallChanges()(bool,error){
 return s.store.HasPendingFirewallChanges()
}
// The public version probe returns the binary version and a random process
// generation. Session cookies are invalidated by restarts, so this endpoint
// must work without authentication for the browser to verify a handoff.
func (s *Server) panelVersion(w http.ResponseWriter,r *http.Request){
 info := map[string]any{"version": buildinfo.Current, "instance": s.instanceID}
 if status := s.panelUpdateResult(r.URL.Query().Get("update")); status != "" {
  info["updateResult"] = status
 }
 writeJSON(w, 200, info)
}
func (s *Server) panelUpdateState(w http.ResponseWriter,r *http.Request){
 pending,err:=s.hasPendingFirewallChanges()
 if err!=nil{writeError(w,500,"cannot verify pending firewall changes");return}
 writeJSON(w,200,map[string]any{"firewallPending":pending})
}

func panelSelfUpdater() (*selfupdate.Updater, error) {
	exe, err := os.Executable(); if err != nil { return nil, err }
	return &selfupdate.Updater{CurrentVersion: buildinfo.Current, BinaryPath: exe, Repo: "Kerberos255/X-port", Token: os.Getenv("XPORT_GITHUB_TOKEN")}, nil
}
func (s *Server) checkPanelUpdate(w http.ResponseWriter, r *http.Request) {
	u, err := panelSelfUpdater(); if err != nil { writeError(w, 500, err.Error()); return }
	ctx, cancel := contextWithTimeout(r, 12*time.Second); defer cancel()
	info, _, err := u.Check(ctx); if err != nil { writeError(w, 502, err.Error()); return }
	writeJSON(w, 200, info)
}
func (s *Server) updatePanel(w http.ResponseWriter, r *http.Request) {
	if !s.acquireMaintenance(w) { return }
	defer s.maintenanceMu.Unlock()
	if s.panelService == "" { writeError(w, 503, "panel service is not configured"); return }
	listen := s.panelListenOverride
	if listen == "" { listen = settingString(s.store, "panel_listen", defaults.PanelListen) }
	tls := strings.TrimSpace(settingString(s.store, "panel_cert_file", "")) != ""
	probe, err := panelpath.VersionProbeURL(listen, tls)
	if err != nil { writeError(w, 409, "cannot determine local panel readiness URL"); return }
	if s.panelListen != "" {
		if running, err := panelpath.VersionProbeURL(s.panelListen, s.panelTLS); err != nil || running != probe {
			writeError(w, 409, "restart the panel to apply pending listener or TLS settings before updating")
			return
		}
	}
	var req updateRequest
	if !readUpdateRequest(w, r, &req) { return }
	if req.OperationID == "" { req.OperationID = newPanelUpdateID() }
	if !validPanelUpdateID(req.OperationID) {
		writeError(w, http.StatusBadRequest, "invalid panel update operation ID")
		return
	}
	pending,err:=s.hasPendingFirewallChanges()
	if err!=nil{writeError(w,500,"cannot verify pending firewall changes");return}
	if pending{writeError(w,409,"confirm or restore pending firewall changes before updating X-port");return}
	u, err := panelSelfUpdater(); if err != nil { writeError(w, 500, err.Error()); return }
	ctx, cancel := contextWithTimeout(r, 2*time.Minute); defer cancel()
	info, prepared, err := u.PrepareExpected(ctx, req.ExpectedVersion)
	if err != nil { writeUpdateError(w, err); return }
	if prepared == nil { writeJSON(w, 200, info); return }
	armed := false
	defer func() { if !armed { prepared.Discard() } }()
	// Recheck after download, before the supervisor can activate anything.
	s.firewallMu.Lock()
	defer s.firewallMu.Unlock()
	pending, err = s.hasPendingFirewallChanges()
	if err != nil { writeError(w, 500, "cannot verify pending firewall changes"); return }
	if pending { writeError(w, 409, "firewall confirmation is pending; update deferred"); return }
	statusPath := s.panelUpdateResultPath()
	if statusPath != "" {
		if err := writePanelUpdateResult(statusPath, req.OperationID, "pending"); err != nil {
			writeError(w, 500, "cannot record pending X-port update: "+err.Error()); return
		}
	}
	scheduleErr := ops.SchedulePanelActivation(s.panelService, prepared.Binary, prepared.Candidate, time.Second, statusPath, req.OperationID, probe)
	if scheduleErr == nil { scheduleErr = prepared.Arm() }
	if scheduleErr != nil {
		if statusPath != "" {
			if err := writePanelUpdateResult(statusPath, req.OperationID, "rolled_back"); err != nil {
				log.Printf("could not record X-port update outcome: %v", err)
			}
		}
		writeError(w, 502, "X-port activation was not armed: "+scheduleErr.Error())
		return
	}
	armed = true
	if statusPath == "" { s.panelHandoffUntil = time.Now().Add(30*time.Second) }
	response := map[string]any{"update": info, "scheduled": true}
	if statusPath != "" { response["operationId"] = req.OperationID }
	writeJSON(w, http.StatusAccepted, response)
}

package server

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func validPanelUpdateID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func newPanelUpdateID() string {
	var id [16]byte
	// crypto/rand.Read always fills the buffer or fails the process.
	_, _ = rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func (s *Server) panelUpdateResultPath() string {
	if s.dataDir == "" {
		return ""
	}
	return filepath.Join(s.dataDir, "panel-update.result")
}

func writePanelUpdateResult(path, id, status string) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".panel-update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(id + "\n" + status + "\n")
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

const panelUpdateResultLifetime = 10 * time.Minute

func (s *Server) readPanelUpdateResult() (id, status string) {
	path := s.panelUpdateResultPath()
	if path == "" {
		return "", ""
	}
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > 96 {
		return "", ""
	}
	age := time.Since(st.ModTime())
	if age < 0 || age >= panelUpdateResultLifetime {
		return "", ""
	}
	raw, err := io.ReadAll(io.LimitReader(f, 97))
	if err != nil || len(raw) > 96 {
		return "", ""
	}
	id, status, ok := strings.Cut(strings.TrimSuffix(string(raw), "\n"), "\n")
	if !ok || !validPanelUpdateID(id) {
		return "", ""
	}
	switch status {
	case "pending", "updated", "rolled_back", "rollback_failed":
		return id, status
	}
	return "", ""
}

func (s *Server) panelUpdatePending() bool {
	_, status := s.readPanelUpdateResult()
	return status == "pending"
}

func (s *Server) panelUpdateResult(id string) string {
	// The public probe discloses only the outcome for the supplied, unguessable ID.
	if !validPanelUpdateID(id) {
		return ""
	}
	recordID, status := s.readPanelUpdateResult()
	if recordID != id {
		return ""
	}
	return status
}

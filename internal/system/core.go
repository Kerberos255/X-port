package system

import (
	"context"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// CoreStatus reports the exact instance selected by the panel. For a
// separately supervised Xray process, the managed stats socket is its probe.
type CoreStatus struct {
	binary, unit string
	statsAddr    func() string
	mu           sync.Mutex
	version      string
	expires      time.Time
}

func NewCoreStatus(binary, unit string, statsAddr func() string) *CoreStatus {
	return &CoreStatus{binary: binary, unit: unit, statsAddr: statsAddr}
}

// InvalidateVersion forces the next status read to probe the replaced binary.
func (s *CoreStatus) InvalidateVersion() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version, s.expires = "", time.Time{}
}

func (s *CoreStatus) Read(ctx context.Context) (bool, string) {
	activeCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	active := false
	if s.unit != "" {
		active = exec.CommandContext(activeCtx, "systemctl", "is-active", "--quiet", "--", s.unit).Run() == nil
	} else if s.statsAddr != nil {
		if conn, err := (&net.Dialer{}).DialContext(activeCtx, "tcp", s.statsAddr()); err == nil {
			active = true
			conn.Close()
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.expires) || s.binary == "" || ctx.Err() != nil {
		return active, s.version
	}
	versionCtx, stop := context.WithTimeout(ctx, 800*time.Millisecond)
	defer stop()
	out, err := exec.CommandContext(versionCtx, s.binary, "version").Output()
	if ctx.Err() != nil {
		return active, s.version
	}
	s.version = ""
	s.expires = time.Now().Add(5 * time.Second)
	if err == nil {
		first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		parts := strings.Fields(strings.TrimPrefix(first, "Xray "))
		if len(parts) != 0 {
			s.version = parts[0]
			s.expires = time.Now().Add(30 * time.Second)
		}
	}
	return active, s.version
}

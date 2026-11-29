package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/panelpath"
	"github.com/Kerberos255/X-port/internal/service"
	"github.com/Kerberos255/X-port/internal/store"
	"github.com/Kerberos255/X-port/internal/xray"
)

type runningPanel struct {
	pid            int
	data, override string
}

func parseRunningPanel(pid int, argv []string) (runningPanel, error) {
	p := runningPanel{pid: pid}
	if len(argv) < 2 || argv[1] != "serve" {
		return p, errors.New("active unit is not running the X-port serve command")
	}
	flags := flag.NewFlagSet("running panel", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&p.data, "data", managerDataDir, "")
	flags.StringVar(&p.override, "listen", "", "")
	for _, name := range []string{"xray-binary", "xray-config", "xray-service", "xray-api-port"} {
		flags.String(name, "", "")
	}
	if err := flags.Parse(argv[2:]); err != nil || flags.NArg() != 0 {
		return p, errors.New("cannot read effective X-port service arguments")
	}
	if !filepath.IsAbs(p.data) {
		return p, errors.New("X-port service data directory is not absolute")
	}
	p.override = strings.TrimSpace(p.override)
	return p, nil
}

func readRunningPanel(ctx context.Context, unit, binary string) (runningPanel, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	value, err := exec.CommandContext(ctx, "systemctl", "show", "--property=MainPID", "--value", "--", unit).Output()
	if err != nil {
		return runningPanel{}, fmt.Errorf("read X-port service PID: %w", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(value)))
	if err != nil || pid <= 1 {
		return runningPanel{}, errors.New("could not confirm a running X-port process")
	}
	proc := filepath.Join("/proc", strconv.Itoa(pid))
	live, err := os.Stat(filepath.Join(proc, "exe"))
	if err != nil {
		return runningPanel{}, fmt.Errorf("inspect running X-port binary: %w", err)
	}
	installed, err := os.Stat(binary)
	if err != nil || !os.SameFile(live, installed) {
		return runningPanel{}, errors.New("运行中的面板和待更新文件不同，请先确认实际安装位置或重启")
	}
	raw, err := os.ReadFile(filepath.Join(proc, "cmdline"))
	if err != nil {
		return runningPanel{}, fmt.Errorf("read X-port service arguments: %w", err)
	}
	return parseRunningPanel(pid, strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00"))
}

func cliPanelProbe(p runningPanel, st *store.Store) (string, error) {
	addr := p.override
	if addr == "" {
		addr = stringSetting(st, "panel_listen", defaults.PanelListen)
	}
	tlsEnabled := strings.TrimSpace(stringSetting(st, "panel_cert_file", "")) != ""
	return panelpath.VersionProbeURL(addr, tlsEnabled)
}

func checkLivePanel(ctx context.Context, probe, expected string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// Match the supervisor's direct local probe, including self-signed TLS.
	out, err := exec.CommandContext(ctx, "curl", "--fail", "--silent", "--show-error", "--noproxy", "*",
		"--insecure", "--max-time", "2", "--max-filesize", "16384", "--", probe).Output()
	if err != nil {
		return "", fmt.Errorf("当前监听地址无法探活，请先应用监听或 TLS 设置：%w", err)
	}
	var status struct{ Version, Instance string }
	if json.Unmarshal(out, &status) != nil ||
		strings.TrimPrefix(status.Version, "v") != strings.TrimPrefix(expected, "v") || status.Instance == "" {
		return "", errors.New("当前监听地址未返回有效的 X-port 版本和进程标识，未安排更新")
	}
	return status.Instance, nil
}

// The generated config is the source of truth for a runtime API-port override.
// Refuse to sample an unrelated process if the selected config has no stats API.
func cliXrayStatsAddress(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var cfg struct {
		Inbounds []struct {
			Tag, Listen string
			Port        int
		}
	}
	if err := json.NewDecoder(io.LimitReader(f, 32<<20)).Decode(&cfg); err != nil {
		return "", err
	}
	for _, rule := range cfg.Inbounds {
		if rule.Tag == "api" && rule.Listen == "127.0.0.1" && rule.Port > 0 && rule.Port <= 65535 {
			return net.JoinHostPort(rule.Listen, strconv.Itoa(rule.Port)), nil
		}
	}
	return "", errors.New("managed Xray stats listener is not present in the selected config")
}

func configureCLITraffic(u *xray.Updater, data string) {
	if u.Service == "" {
		return // First installation has no live core to settle.
	}
	u.BeforeActivation = func() {
		addr, err := cliXrayStatsAddress(u.ConfigPath)
		if err != nil {
			log.Printf("Xray traffic settlement before CLI maintenance: %v", err)
			return
		}
		// Do not silently create an unrelated database on a custom installation.
		if _, err := os.Stat(dbPath(data)); err != nil {
			log.Printf("Xray traffic settlement before CLI maintenance: %v", err)
			return
		}
		st, err := store.Open(dbPath(data))
		if err != nil {
			log.Printf("Xray traffic settlement before CLI maintenance: %v", err)
			return
		}
		defer st.Close()
		reader := &xray.StatsReader{BinaryPath: u.BinaryPath, Server: addr, Timeout: 4 * time.Second}
		service.NewAccounts(st, nil).WithTrafficReader(reader.Read).SettleBeforeActivation()
	}
}

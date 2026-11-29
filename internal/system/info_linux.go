//go:build linux

package system

import (
	"bufio"
	"context"
	"math"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

type cpuTimes struct{ total, idle uint64 }

var sampledCPU atomic.Uint64

// SampleCPU updates the rolling one-second reading without blocking HTTP requests.
func SampleCPU(ctx context.Context) {
	previous := readCPU()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current := readCPU()
			if previous.total != 0 && current.total != 0 {
				sampledCPU.Store(math.Float64bits(cpuPercent(previous, current)))
			}
			previous = current
		}
	}
}

var xrayVersionCache struct {
	sync.Mutex
	value   string
	expires time.Time
}

func Snapshot() Info {
	host, _ := os.Hostname()
	load1, load5, load15 := readLoadAverages()
	address, ipv6 := readHostAddresses()
	mu, mt := readMemory()
	du, dt := readDisk()
	rx, tx := readNetwork()
	uptime := readUptime()
	bootTime := int64(0)
	if uptime > 0 {
		bootTime = time.Now().Add(-time.Duration(uptime) * time.Second).UnixMilli()
	}
	return Info{
		Hostname:      host,
		OS:            "Linux",
		Distribution:  readDistribution(),
		KernelVersion: readKernelVersion(),
		SystemType:    runtime.GOOS + " / " + runtime.GOARCH,
		HostAddress:   address,
		HostIPv6:      ipv6,
		BootTime:      bootTime,
		UptimeSeconds: uptime,
		CPUPercent:    math.Float64frombits(sampledCPU.Load()),
		CPUCores:      runtime.NumCPU(),
		Load1:         load1,
		Load5:         load5,
		Load15:        load15,
		MemoryUsed:    mu,
		MemoryTotal:   mt,
		DiskUsed:      du,
		DiskTotal:     dt,
		NetworkRX:     rx,
		NetworkTX:     tx,
		XrayActive:    serviceActive("xport-xray.service"),
		XrayVersion:   xrayVersion(),
	}
}

func readDistribution() string {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return ""
	}
	defer f.Close()
	values := map[string]string{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.Trim(strings.TrimSpace(value), "\"")
		values[key] = value
	}
	if v := values["PRETTY_NAME"]; v != "" {
		return v
	}
	name := values["NAME"]
	if ver := values["VERSION_ID"]; ver != "" {
		if name != "" {
			return name + " " + ver
		}
		return ver
	}
	return name
}

func readKernelVersion() string {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// readHostAddresses returns the former preferred address (IPv4 first) plus an
// optional usable IPv6 address. One interface enumeration serves both fields.
// Prefer globally routable IPv6 over ULA; omit loopback/link-local addresses.
func readHostAddresses() (primary, ipv6 string) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "", ""
	}
	var fallbackIPv6, privateIPv6 string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil || ip == nil || !ip.IsGlobalUnicast() || ip.IsLinkLocalUnicast() {
				continue
			}
			if v4 := ip.To4(); v4 != nil {
				if primary == "" {
					primary = v4.String()
				}
				continue
			}
			if fallbackIPv6 == "" {
				fallbackIPv6 = ip.String()
			}
			if ip.IsPrivate() {
				if privateIPv6 == "" {
					privateIPv6 = ip.String()
				}
			} else if ipv6 == "" {
				ipv6 = ip.String()
			}
		}
	}
	if ipv6 == "" {
		ipv6 = privateIPv6
	}
	if primary == "" {
		primary = fallbackIPv6
	}
	return primary, ipv6
}

func readCPU() cpuTimes {
	file, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		return cpuTimes{}
	}
	return parseCPU(scanner.Text())
}

func parseCPU(line string) cpuTimes {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}
	}
	var times cpuTimes
	// guest/guest_nice are already counted in user/nice.
	for i, field := range fields[1:min(len(fields), 9)] {
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuTimes{}
		}
		times.total += value
		if i == 3 || i == 4 {
			times.idle += value
		}
	}
	return times
}

func cpuPercent(a, b cpuTimes) float64 {
	if b.total <= a.total {
		return 0
	}
	dt := b.total - a.total
	di := b.idle - a.idle
	if di > dt {
		return 0
	}
	return float64(dt-di) * 100 / float64(dt)
}

func readUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return int64(v)
}

func readLoadAverages() (one, five, fifteen float64) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return
	}
	parts := strings.Fields(string(b))
	if len(parts) < 3 {
		return
	}
	one, _ = strconv.ParseFloat(parts[0], 64)
	five, _ = strconv.ParseFloat(parts[1], 64)
	fifteen, _ = strconv.ParseFloat(parts[2], 64)
	return
}

func readMemory() (uint64, uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var total, avail uint64
	s := bufio.NewScanner(f)
	for s.Scan() {
		p := strings.Fields(s.Text())
		if len(p) < 2 {
			continue
		}
		v, _ := strconv.ParseUint(p[1], 10, 64)
		switch p[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		}
	}
	if avail > total {
		avail = total
	}
	return total - avail, total
}

func readDisk() (uint64, uint64) {
	var st unix.Statfs_t
	if unix.Statfs("/", &st) != nil {
		return 0, 0
	}
	if st.Bsize <= 0 {
		return 0, 0
	}
	blockSize := uint64(st.Bsize)
	total := st.Blocks * blockSize
	free := st.Bavail * blockSize
	if free > total {
		free = total
	}
	return total - free, total
}

func readNetwork() (uint64, uint64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	var rx, tx uint64
	s := bufio.NewScanner(f)
	for s.Scan() {
		p := strings.SplitN(strings.TrimSpace(s.Text()), ":", 2)
		if len(p) != 2 || strings.TrimSpace(p[0]) == "lo" {
			continue
		}
		v := strings.Fields(p[1])
		if len(v) < 9 {
			continue
		}
		a, _ := strconv.ParseUint(v[0], 10, 64)
		b, _ := strconv.ParseUint(v[8], 10, 64)
		rx += a
		tx += b
	}
	return rx, tx
}

func serviceActive(name string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	return exec.CommandContext(ctx, "systemctl", "is-active", "--quiet", name).Run() == nil
}

func xrayVersion() string {
	now := time.Now()
	xrayVersionCache.Lock()
	defer xrayVersionCache.Unlock()
	if now.Before(xrayVersionCache.expires) {
		return xrayVersionCache.value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/local/x-port/bin/xray", "version").Output()
	if err != nil {
		xrayVersionCache.value = ""
		xrayVersionCache.expires = now.Add(5 * time.Second)
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	line = strings.TrimPrefix(line, "Xray ")
	f := strings.Fields(line)
	if len(f) == 0 {
		xrayVersionCache.value = ""
		xrayVersionCache.expires = now.Add(5 * time.Second)
		return ""
	}
	xrayVersionCache.value = f[0]
	xrayVersionCache.expires = now.Add(30 * time.Second)
	return xrayVersionCache.value
}

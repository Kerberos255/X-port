package xray

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

var ErrStatsListenerAbsent = errors.New("Xray statistics listener not found")

// The local API socket survives a panel restart but is recreated by Xray.
// Include the Linux boot ID so a reused socket inode after reboot is not the
// same counter generation. Do not guess a generation if procfs is unreadable.
func statsGeneration(server string) (string, error) {
	host, portText, err := net.SplitHostPort(server)
	if err != nil || host != "127.0.0.1" {
		return "", fmt.Errorf("unsupported Xray statistics address %q", server)
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 {
		return "", fmt.Errorf("invalid Xray statistics port %q", portText)
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", fmt.Errorf("read boot ID: %w", err)
	}
	bootID := strings.TrimSpace(string(boot))
	if bootID == "" {
		return "", fmt.Errorf("empty boot ID")
	}

	ipv4 := binary.NativeEndian.Uint32([]byte{127, 0, 0, 1})
	mapped := binary.NativeEndian.Uint32([]byte{0, 0, 255, 255})
	var readErr error
	for _, table := range []struct{ path, address string }{
		{"/proc/net/tcp", fmt.Sprintf("%08X:%04X", ipv4, port)},
		{"/proc/net/tcp6", fmt.Sprintf("0000000000000000%08X%08X:%04X", mapped, ipv4, port)},
	} {
		f, err := os.Open(table.path)
		if err != nil {
			if table.path != "/proc/net/tcp6" || !errors.Is(err, os.ErrNotExist) {
				readErr = err
			}
			continue
		}
		inode, err := statsListenerInode(f, table.address)
		f.Close()
		if err != nil {
			readErr = err
			continue
		}
		if inode != "" {
			return bootID + ":" + inode, nil
		}
	}
	if readErr != nil {
		return "", fmt.Errorf("read Xray statistics listener: %w", readErr)
	}
	return "", fmt.Errorf("%w at %s", ErrStatsListenerAbsent, server)
}

func statsListenerInode(r io.Reader, address string) (string, error) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 10 || fields[1] != address || fields[3] != "0A" {
			continue
		}
		if n, err := strconv.ParseUint(fields[9], 10, 64); err == nil && n != 0 {
			return fields[9], nil
		}
	}
	return "", scanner.Err()
}

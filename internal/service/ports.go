package service

import (
	cryptorand "crypto/rand"
	"fmt"
	"math/big"
	"net"
	"strconv"

	"github.com/Kerberos255/X-port/internal/model"
)

func ensurePortFree(port int) error {
	addr := net.JoinHostPort("", strconv.Itoa(port))
	tcp, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("port %d is already in use (TCP)", port)
	}
	_ = tcp.Close()
	udp, err := net.ListenPacket("udp", addr)
	if err != nil {
		return fmt.Errorf("port %d is already in use (UDP)", port)
	}
	_ = udp.Close()
	return nil
}

func randomPortStart(minPort, maxPort int) int {
	count := maxPort - minPort + 1
	if count <= 1 {
		return minPort
	}
	n, err := cryptorand.Int(cryptorand.Reader, big.NewInt(int64(count)))
	if err != nil {
		return minPort
	}
	return minPort + int(n.Int64())
}

func nextFreePortFrom(accounts []model.Account, minPort, maxPort, reserved, start int, alsoReserved ...int) int {
	if minPort < 1 || maxPort < minPort {
		return 0
	}
	if start < minPort || start > maxPort {
		start = minPort
	}
	used := map[int]bool{reserved: true}
	for _, port := range alsoReserved {
		used[port] = true
	}
	for _, a := range accounts {
		used[a.Port] = true
	}
	count := maxPort - minPort + 1
	for i := 0; i < count; i++ {
		p := minPort + ((start - minPort + i) % count)
		if used[p] {
			continue
		}
		if ensurePortFree(p) == nil {
			return p
		}
	}
	return 0
}

func (s *Accounts) configuredPanelPort() (int, error) {
	listen, _, err := s.store.Setting("panel_listen")
	if err != nil {
		return 0, err
	}
	_, raw, err := net.SplitHostPort(listen)
	if err != nil {
		return 0, nil
	}
	port, _ := strconv.Atoi(raw)
	return port, nil
}

func (s *Accounts) ensureAccountPortFree(port int) error {
	panelPort, err := s.configuredPanelPort()
	if err != nil {
		return err
	}
	if s.apiPortOverride != 0 {
		_, _, configuredAPI := s.portDefaults()
		if port == s.apiPortOverride || port == configuredAPI {
			return fmt.Errorf("port %d is reserved for the Xray API", port)
		}
	}
	if panelPort != 0 && port == panelPort {
		return fmt.Errorf("port %d is reserved for the configured panel address", port)
	}
	return ensurePortFree(port)
}

func (s *Accounts) automaticPort(accounts []model.Account) (port, minPort, maxPort int, err error) {
	minPort, maxPort, apiPort := s.portDefaults()
	panelPort, err := s.configuredPanelPort()
	if err != nil {
		return 0, minPort, maxPort, err
	}
	port = nextFreePortFrom(accounts, minPort, maxPort, apiPort, randomPortStart(minPort, maxPort), panelPort, s.apiPortOverride)
	if port == 0 {
		return 0, minPort, maxPort, fmt.Errorf("no automatic port available in %d-%d", minPort, maxPort)
	}
	return port, minPort, maxPort, nil
}

func (s *Accounts) SuggestPort() (port, minPort, maxPort int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	accounts, err := s.store.Accounts()
	if err != nil {
		return 0, 0, 0, err
	}
	return s.automaticPort(accounts)
}

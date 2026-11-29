package panelpath

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
)

func ParseListen(addr string) (string, int, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, errors.New("panel listen must be host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return "", 0, errors.New("panel listen port must be between 1 and 65535")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), port, nil
}

func ValidateTLS(cert, key string) error {
	if (cert == "") != (key == "") {
		return errors.New("panel certificate and private key must be configured together")
	}
	if cert == "" {
		return nil
	}
	if !filepath.IsAbs(cert) || !filepath.IsAbs(key) {
		return errors.New("panel certificate paths must be absolute")
	}
	if _, err := tls.LoadX509KeyPair(cert, key); err != nil {
		return fmt.Errorf("panel TLS certificate/key cannot be loaded: %w", err)
	}
	return nil
}

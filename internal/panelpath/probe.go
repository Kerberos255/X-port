package panelpath

import (
	"net"
	"strings"
)

// VersionProbeURL targets the panel itself, without a reverse proxy.
func VersionProbeURL(addr string, tls bool) (string, error) {
	addr, _, err := ParseListen(addr)
	if err != nil {
		return "", err
	}
	host, port, _ := net.SplitHostPort(addr)
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	scheme := "http"
	if tls {
		scheme = "https"
	}
	// net.JoinHostPort brackets IPv6; escape zone delimiters for the URL.
	return scheme + "://" + net.JoinHostPort(strings.ReplaceAll(host, "%", "%25"), port) + "/api/xport/version", nil
}

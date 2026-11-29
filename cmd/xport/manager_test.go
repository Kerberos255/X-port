package main

import "testing"

func TestManagerCommandRouting(t *testing.T) {
	for _, cmd := range []string{"menu", "status", "start", "stop", "restart", "restart-xray", "logs", "autostart", "settings", "admin", "update", "update-xray", "update-geodata", "backup", "firewall", "repair", "uninstall"} {
		if !isManagerCommand(cmd) { t.Fatalf("expected %q to be a manager command", cmd) }
	}
	for _, cmd := range []string{"serve", "init", "migrate", "render", "xray-check", "xray-update", "version", "unknown"} {
		if isManagerCommand(cmd) { t.Fatalf("did not expect %q to be intercepted by manager", cmd) }
	}
}

func TestPrivateReleaseTokenPrefersEnvironment(t *testing.T) {
	t.Setenv("XPORT_GITHUB_TOKEN", "test-token")
	if got := privateReleaseToken(); got != "test-token" { t.Fatalf("privateReleaseToken() = %q", got) }
}

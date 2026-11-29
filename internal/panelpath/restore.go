package panelpath

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Kerberos255/X-port/internal/defaults"
	"github.com/Kerberos255/X-port/internal/model"
)

var ErrRestorePortConflict = errors.New("panel listen port conflicts")

// RestoreListen validates the settings that would take effect after restore.
// Check the stored address even when a running service overrides it.
func RestoreListen(settings map[string]string, accounts []model.Account, override string) (string, error) {
	addr := strings.TrimSpace(settings["panel_listen"])
	if addr == "" {
		addr = defaults.PanelListen
	}
	normalized, port, err := ParseListen(addr)
	if err != nil {
		return "", err
	}
	if override != "" {
		normalized, port, err = ParseListen(override)
		if err != nil {
			return "", err
		}
	}
	if err := ValidateTLS(strings.TrimSpace(settings["panel_cert_file"]), strings.TrimSpace(settings["panel_key_file"])); err != nil {
		return "", err
	}
	api := defaults.XrayAPIPort
	if value := strings.TrimSpace(settings["xray_api_port"]); value != "" {
		api, err = strconv.Atoi(value)
		if err != nil || api < 1 || api > 65535 {
			return "", fmt.Errorf("invalid Xray API port")
		}
	}
	if port == api {
		return "", fmt.Errorf("%w with the Xray API port", ErrRestorePortConflict)
	}
	for _, a := range accounts {
		if port == a.Port {
			return "", fmt.Errorf("%w with account %q", ErrRestorePortConflict, a.Name)
		}
	}
	return normalized, nil
}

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
var ErrAPIPortConflict = errors.New("Xray API port conflicts")

// ValidatePortConflicts reserves saved and effective management ports alike.
func ValidatePortConflicts(accounts []model.Account, panelPorts, apiPorts []int) error {
	for _, panel := range panelPorts {
		if panel == 0 {
			continue
		}
		for _, api := range apiPorts {
			if panel == api {
				return fmt.Errorf("%w with the Xray API port", ErrRestorePortConflict)
			}
		}
		for _, a := range accounts {
			if panel == a.Port {
				return fmt.Errorf("%w with account %q", ErrRestorePortConflict, a.Name)
			}
		}
	}
	for _, api := range apiPorts {
		if api == 0 {
			continue
		}
		for _, a := range accounts {
			if api == a.Port {
				return fmt.Errorf("%w with account %q", ErrAPIPortConflict, a.Name)
			}
		}
	}
	return nil
}

// RestoreListen validates the settings that would take effect after restore.
// Check the stored address even when a running service overrides it.
func RestoreListen(settings map[string]string, accounts []model.Account, override string) (string, error) {
	return RestoreListenWithAPIOverride(settings, accounts, override, 0)
}

// RestoreListenWithAPIOverride also checks the Xray API override of the running panel.
func RestoreListenWithAPIOverride(settings map[string]string, accounts []model.Account, override string, apiOverride int) (string, error) {
	addr := strings.TrimSpace(settings["panel_listen"])
	if addr == "" {
		addr = defaults.PanelListen
	}
	normalized, port, err := ParseListen(addr)
	if err != nil {
		return "", err
	}
	storedPort := port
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
	if err := ValidatePortConflicts(accounts, []int{storedPort, port}, []int{api, apiOverride}); err != nil {
		return "", err
	}
	return normalized, nil
}

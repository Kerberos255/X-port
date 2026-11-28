package xray

import (
	"errors"
	"fmt"
)

type RollbackInfo struct {
	Current   string `json:"current"`
	Previous  string `json:"previous"`
	Available bool   `json:"available"`
}

func (u *Updater) CheckRollback() RollbackInfo {
	current := binaryVersion(u.BinaryPath)
	previous := binaryVersion(u.BinaryPath + ".previous")
	return RollbackInfo{Current: current, Previous: previous, Available: previous != ""}
}

// Rollback swaps the installed core with the .previous binary left by the last
// successful update. The previous core is validated against the current config
// before any files are moved. If restart fails, the current core is restored.
// On success the former current core becomes .previous, so the operation can be
// reversed again if needed.
func (u *Updater) Rollback() (RollbackInfo, error) {
	files, _, err := u.openMaintenance(true)
	if err != nil {
		return RollbackInfo{}, err
	}
	defer files.close()
	info := u.CheckRollback()
	if !info.Available {
		return info, errors.New("no previous Xray version is available")
	}
	previousPath := u.BinaryPath + ".previous"
	if err := validateCoreConfig(previousPath, u.ConfigPath, files.assetDir); err != nil {
		return info, fmt.Errorf("previous Xray rejected current config with installed rules: %w", err)
	}
	u.beforeActivation()
	if err := files.start(); err != nil {
		return info, err
	}
	if err := files.replace(previousPath, u.BinaryPath, 0755); err != nil {
		return info, files.recover(err, u.Service, false)
	}
	if u.Service != "" {
		if err := restartAndVerify(u.Service); err != nil {
			return info, files.recover(fmt.Errorf("Xray rollback failed: %w", err), u.Service, true)
		}
	}
	if err := files.keepPrevious(u.BinaryPath); err != nil {
		return info, files.recover(fmt.Errorf("save replaced Xray binary: %w", err), u.Service, u.Service != "")
	}
	if err := files.finish(); err != nil {
		return info, fmt.Errorf("Xray maintenance commit not confirmed: %w", err)
	}
	return u.CheckRollback(), nil
}

//go:build !linux

package xray

import (
	"errors"
	"os"
)

func tryMaintenanceLock(*os.File) error {
	return errors.New("Xray maintenance requires Linux")
}

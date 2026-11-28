package xray

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

func tryMaintenanceLock(file *os.File) error {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return errMaintenanceBusy
	}
	return err
}

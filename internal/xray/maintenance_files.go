package xray

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

var (
	// ErrRecoveryUnconfirmed means that previous files or the service could
	// not be verified. Recovery material is retained for another attempt.
	ErrRecoveryUnconfirmed = errors.New("Xray recovery could not be confirmed")
	errMaintenanceBusy     = errors.New("another Xray file operation is in progress")
)

const maintenanceJournal = ".xport-maintenance.json"

type fileChange struct {
	Name        string `json:"name"`
	HadOriginal bool   `json:"hadOriginal"`
}

type fileJournal struct {
	BackupDir string       `json:"backupDir"`
	Changes   []fileChange `json:"changes"`
}

type maintenanceFiles struct {
	assetDir string
	dir      string
	lock     *os.File
	journal  fileJournal
}

func lockMaintenance(assetDir string) (*maintenanceFiles, error) {
	lock, err := os.OpenFile(filepath.Join(assetDir, ".xport-maintenance.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := tryMaintenanceLock(lock); err != nil {
		lock.Close()
		return nil, err
	}
	return &maintenanceFiles{assetDir: assetDir, lock: lock}, nil
}

func (m *maintenanceFiles) close() { m.lock.Close() }

func (m *maintenanceFiles) openExisting(binary string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(m.assetDir, maintenanceJournal))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var j fileJournal
	if err := json.Unmarshal(raw, &j); err != nil {
		return false, err
	}
	if filepath.Base(j.BackupDir) != j.BackupDir ||
		!strings.HasPrefix(j.BackupDir, ".xport-recovery-") || len(j.Changes) == 0 || len(j.Changes) > 5 {
		return false, errors.New("invalid Xray maintenance recovery record")
	}
	base := filepath.Base(binary)
	allowed := map[string]bool{
		base: true, base + ".previous": true,
		"geoip.dat": true, "geosite.dat": true, ".xport-geodata-version": true,
	}
	for _, c := range j.Changes {
		if !allowed[c.Name] {
			return false, errors.New("invalid Xray maintenance recovery file")
		}
		delete(allowed, c.Name)
	}
	dir := filepath.Join(m.assetDir, j.BackupDir)
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return false, errors.New("Xray maintenance recovery directory is unavailable")
	}
	m.dir, m.journal = dir, j
	return true, nil
}

func (m *maintenanceFiles) start() error {
	dir, err := os.MkdirTemp(m.assetDir, ".xport-recovery-")
	if err != nil {
		return err
	}
	m.dir = dir
	m.journal = fileJournal{BackupDir: filepath.Base(dir)}
	return nil
}

func syncDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Persist the rollback entry before the atomic rename or removal of any live
// file. The old inode always remains reachable in the backup directory.
func (m *maintenanceFiles) record(dst string) error {
	dir, err := filepath.Abs(filepath.Dir(dst))
	if err != nil {
		return err
	}
	if dir != m.assetDir {
		return fmt.Errorf("Xray maintenance destination is outside asset directory: %s", dst)
	}
	c := fileChange{Name: filepath.Base(dst)}
	if st, err := os.Lstat(dst); err == nil {
		if !st.Mode().IsRegular() && st.Mode()&os.ModeSymlink == 0 {
			return fmt.Errorf("%s is not a regular file or symlink", dst)
		}
		if err := os.Link(dst, filepath.Join(m.dir, c.Name)); err != nil {
			return fmt.Errorf("preserve %s: %w", dst, err)
		}
		c.HadOriginal = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncDirectory(m.dir); err != nil {
		return err
	}
	m.journal.Changes = append(m.journal.Changes, c)
	f, err := os.CreateTemp(m.dir, ".xport-journal-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(m.journal)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(m.assetDir, maintenanceJournal)); err != nil {
		return err
	}
	return syncDirectory(m.assetDir)
}

func (m *maintenanceFiles) replace(src, dst string, mode os.FileMode) error {
	if err := m.record(dst); err != nil {
		return err
	}
	if err := copyFileIn(src, dst, mode, m.dir); err != nil {
		return fmt.Errorf("install %s: %w", dst, err)
	}
	return syncDirectory(m.assetDir)
}

func (m *maintenanceFiles) backupFor(path string) string {
	for _, c := range m.journal.Changes {
		if c.Name == filepath.Base(path) && c.HadOriginal {
			return filepath.Join(m.dir, c.Name)
		}
	}
	return ""
}

// Replace via a second link: even interrupted recovery can repeat safely,
// and relative symlinks retain their original meaning at the live path.
func (m *maintenanceFiles) installBackup(src, dst string) error {
	f, err := os.CreateTemp(m.dir, "restore-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Remove(name); err != nil {
		return err
	}
	if err := os.Link(src, name); err != nil {
		return err
	}
	return os.Rename(name, dst)
}

func (m *maintenanceFiles) keepPrevious(path string) error {
	backup := m.backupFor(path)
	if backup == "" {
		return nil
	}
	dst := path + ".previous"
	if err := m.record(dst); err != nil {
		return err
	}
	if err := m.installBackup(backup, dst); err != nil {
		return err
	}
	return syncDirectory(m.assetDir)
}

func (m *maintenanceFiles) finish() error {
	err := os.Remove(filepath.Join(m.assetDir, maintenanceJournal))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := syncDirectory(m.assetDir); err != nil {
		return err // Keep backups if journal deletion could not be made durable.
	}
	if err := os.RemoveAll(m.dir); err != nil {
		log.Printf("could not remove Xray maintenance files at %s: %v", m.dir, err)
	}
	return nil
}

func (m *maintenanceFiles) restore(service string, cause error) error {
	var errs []error
	for i := len(m.journal.Changes) - 1; i >= 0; i-- {
		c := m.journal.Changes[i]
		dst := filepath.Join(m.assetDir, c.Name)
		var err error
		if c.HadOriginal {
			err = m.installBackup(filepath.Join(m.dir, c.Name), dst)
		} else if err = os.Remove(dst); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("restore %s: %w", dst, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := syncDirectory(m.assetDir); err != nil {
		return err
	}
	if service != "" {
		if err := clearStartLimitForRollback(service, cause); err != nil {
			return err
		}
		if err := restartAndVerify(service); err != nil {
			return fmt.Errorf("previous files restored, but Xray did not recover: %w", err)
		}
	}
	return m.finish()
}

func (m *maintenanceFiles) recover(cause error, service string, restartAttempted bool) error {
	if !restartAttempted {
		service = ""
	}
	if err := m.restore(service, cause); err != nil {
		return fmt.Errorf("%w: %w; %w; recovery files kept at %s", ErrRecoveryUnconfirmed, cause, err, m.dir)
	}
	if service != "" {
		return fmt.Errorf("%w; previous files and service restored", cause)
	}
	return cause
}

func (u *Updater) openMaintenance(create bool) (*maintenanceFiles, bool, error) {
	dir, err := filepath.Abs(filepath.Dir(u.BinaryPath))
	if err != nil {
		return nil, false, err
	}
	if create {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, false, err
		}
	} else if _, err := os.Lstat(filepath.Join(dir, maintenanceJournal)); errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	} else if err != nil {
		return nil, false, err
	}
	m, err := lockMaintenance(dir)
	if err != nil {
		return nil, false, err
	}
	found, err := m.openExisting(u.BinaryPath)
	if err == nil && found {
		// An interrupted first install has no service binary to restart.
		service := u.Service
		foundCore := false
		for _, c := range m.journal.Changes {
			if c.Name == filepath.Base(u.BinaryPath) {
				foundCore = true
				if !c.HadOriginal {
					service = ""
				}
				break
			}
		}
		if !foundCore {
			if _, statErr := os.Stat(u.BinaryPath); errors.Is(statErr, os.ErrNotExist) {
				service = ""
			}
		}
		err = m.restore(service, errors.New("interrupted Xray maintenance"))
	}
	if err != nil {
		m.close()
		return nil, false, fmt.Errorf("%w: %w", ErrRecoveryUnconfirmed, err)
	}
	return m, found, nil
}

// RecoverInterruptedMaintenance is called at panel startup, before polling or
// serving writes. An active CLI maintenance operation owns its own recovery.
func (u *Updater) RecoverInterruptedMaintenance() (bool, error) {
	m, found, err := u.openMaintenance(false)
	if errors.Is(err, errMaintenanceBusy) {
		return false, nil
	}
	if m != nil {
		m.close()
	}
	return found, err
}

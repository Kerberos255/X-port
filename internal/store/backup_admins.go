package store

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Kerberos255/X-port/internal/auth"
	"github.com/Kerberos255/X-port/internal/model"
	"golang.org/x/crypto/bcrypt"
)

// ValidateBackupAdmins rejects unusable credentials before importing or
// replacing the current administrators. Never include the hash in errors.
func ValidateBackupAdmins(admins []model.Admin) error {
	return validateBackupAdmins(admins, true)
}

// An internal rollback may have to reinstate an existing legacy hash. Login
// still rejects excessive costs until an administrator resets that password.
func validateBackupAdmins(admins []model.Admin, limitCost bool) error {
	if len(admins) == 0 {
		return errors.New("backup has no administrator")
	}
	seen := make(map[string]struct{}, len(admins))
	for _, a := range admins {
		if err := auth.ValidateUsername(a.Username); err != nil {
			return fmt.Errorf("backup contains an invalid administrator name: %w", err)
		}
		if _, ok := seen[a.Username]; ok {
			return fmt.Errorf("backup contains duplicate administrator %q", a.Username)
		}
		seen[a.Username] = struct{}{}
		if limitCost && auth.PasswordHashCostTooHigh(a.PasswordHash) {
			return fmt.Errorf("backup administrator %q has a bcrypt cost above the supported maximum (%d); reset the password on the source panel first", a.Username, auth.MaxPasswordHashCost)
		}
		if !validBcryptHash(a.PasswordHash) {
			return fmt.Errorf("backup administrator %q has an invalid password hash", a.Username)
		}
	}
	return nil
}

func validBcryptHash(hash string) bool {
	// Modern hashes have a one-letter minor version. Keep the original
	// $2$ form for old imported databases that Go's bcrypt also accepts.
	saltAndDigest := 0
	switch {
	case len(hash) == 60 && (strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$")):
		saltAndDigest = 7
	case len(hash) == 59 && strings.HasPrefix(hash, "$2$"):
		saltAndDigest = 6
	default:
		return false
	}
	if hash[saltAndDigest-1] != '$' || hash[saltAndDigest-2] < '0' || hash[saltAndDigest-2] > '9' ||
		hash[saltAndDigest-3] < '0' || hash[saltAndDigest-3] > '9' {
		return false
	}
	if _, err := bcrypt.Cost([]byte(hash)); err != nil {
		return false
	}
	return strings.IndexFunc(hash[saltAndDigest:], func(r rune) bool {
		return !(r == '.' || r == '/' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z')
	}) == -1
}

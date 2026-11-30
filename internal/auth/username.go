package auth

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const MaxUsernameBytes = 128

// ValidateUsername uses the same limits for login and every credential writer.
func ValidateUsername(username string) error {
	switch {
	case username == "" || !utf8.ValidString(username) || strings.TrimSpace(username) != username:
		return errors.New("admin username must be valid UTF-8 and non-empty with no surrounding whitespace")
	case len(username) > MaxUsernameBytes:
		return errors.New("admin username is too long (maximum 128 bytes)")
	case strings.ContainsAny(username, "\x00\r\n"):
		return errors.New("admin username contains invalid control characters")
	default:
		return nil
	}
}

package auth

import (
	"strings"
	"testing"
)

func TestValidateUsernameBoundaries(t *testing.T) {
	for _, username := range []string{"admin", strings.Repeat("x", 128), strings.Repeat("中", 42) + "ab"} {
		if err := ValidateUsername(username); err != nil {
			t.Errorf("valid username (%d bytes) rejected: %v", len(username), err)
		}
	}
	for _, username := range []string{"", " admin", "a\nb", "a\x00b", "\xff", strings.Repeat("x", 129), strings.Repeat("中", 43)} {
		if err := ValidateUsername(username); err == nil {
			t.Errorf("invalid username (%d bytes) accepted", len(username))
		}
	}
}

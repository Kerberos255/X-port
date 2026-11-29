// Package releaseversion guards automatic updates from silently going backwards.
package releaseversion

import (
	"fmt"
	"strconv"
	"strings"
)

type version struct {
	numbers    [3]uint64
	prerelease bool
}

func parse(value string) (version, error) {
	var v version
	value = strings.TrimPrefix(strings.TrimSpace(value), "v")
	core, _, _ := strings.Cut(value, "+")
	core, suffix, pre := strings.Cut(core, "-")
	if pre && suffix == "" {
		return v, fmt.Errorf("invalid release version %q", value)
	}
	fields := strings.Split(core, ".")
	if len(fields) != len(v.numbers) {
		return v, fmt.Errorf("invalid release version %q", value)
	}
	for i, field := range fields {
		if field == "" || strings.IndexFunc(field, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return v, fmt.Errorf("invalid release version %q", value)
		}
		n, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return v, fmt.Errorf("invalid release version %q: %w", value, err)
		}
		v.numbers[i] = n
	}
	v.prerelease = pre
	return v, nil
}

// NewerStable allows a first installation or a strictly newer stable release.
// The caller already excludes prerelease/draft GitHub releases; also reject a
// prerelease tag even if GitHub metadata marks it stable.
func NewerStable(current, candidate string) (bool, error) {
	next, err := parse(candidate)
	if err != nil {
		return false, err
	}
	if next.prerelease {
		return false, fmt.Errorf("expected stable release: %q", candidate)
	}
	if strings.TrimSpace(current) == "" {
		return true, nil
	}
	old, err := parse(current)
	if err != nil {
		return false, err
	}
	for i, n := range next.numbers {
		if n != old.numbers[i] {
			return n > old.numbers[i], nil
		}
	}
	return old.prerelease, nil
}

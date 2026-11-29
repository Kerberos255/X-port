package releaseversion

import "testing"

func TestNewerStable(t *testing.T) {
	for _, tc := range []struct {
		current, next string
		newer, fail   bool
	}{
		{"0.3.2", "v0.3.1", false, false}, {"26.10.31", "v26.10.30", false, false},
		{"v26.9.31", "v26.10.1", true, false}, {"0.3.09", "v0.3.10", true, false},
		{"0.3.2+local", "v0.3.2", false, false}, {"v0.3.2-rc1", "0.3.2", true, false},
		{"", "v0.3.2", true, false}, {"0.3.2", "v0.3.3-rc1", false, true},
		{"0.3.2", "unknown", false, true}, {"custom", "v0.3.2", false, true},
	} {
		newer, err := NewerStable(tc.current, tc.next)
		if newer != tc.newer || (err != nil) != tc.fail {
			t.Errorf("%q -> %q = %t, %v", tc.current, tc.next, newer, err)
		}
	}
}

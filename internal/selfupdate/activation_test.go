package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallCandidateLeavesCurrentExecutableOnPreparationFailure(t *testing.T) {
	tmp := t.TempDir()
	current := filepath.Join(tmp, "xport")
	candidate := filepath.Join(tmp, "download")
	previous := current + ".previous"
	if err := os.WriteFile(current, []byte("original"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidate, []byte("replacement"), 0755); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(current)
	if err != nil {
		t.Fatal(err)
	}
	// Force a filesystem error on publishing the rollback path.
	if err := os.Mkdir(previous, 0755); err != nil {
		t.Fatal(err)
	}
	if err := installCandidate(candidate, current, previous); err == nil {
		t.Fatal("expected activation to fail")
	}
	after, err := os.Stat(current)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("live executable changed or disappeared: %v", err)
	}
	items, err := os.ReadDir(tmp)
	if err != nil || len(items) != 3 {
		t.Fatalf("leftover staging directory: %v, %v", items, err)
	}
	if err := os.Remove(previous); err != nil {
		t.Fatal(err)
	}
	if err := installCandidate(candidate, current, previous); err != nil {
		t.Fatal(err)
	}
	old, err := os.Stat(previous)
	if err != nil || !os.SameFile(before, old) {
		t.Fatalf("backup does not retain original inode: %v", err)
	}
	replacement, err := os.ReadFile(current)
	if err != nil || string(replacement) != "replacement" {
		t.Fatalf("invalid candidate after success: %q %v", replacement, err)
	}
}

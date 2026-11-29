package ops

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJournalTailRetainsLatestWithinByteLimit(t *testing.T) {
	tail := journalTail{}
	for _, part := range [][]byte{[]byte("old"), bytes.Repeat([]byte("x"), maxJournalBytes), []byte("\nnewest\n")} {
		if n, err := tail.Write(part); n != len(part) || err != nil {
			t.Fatalf("write=%d, %v", n, err)
		}
	}
	got := tail.String()
	body := strings.TrimPrefix(got, "[Earlier log output truncated]\n")
	if got == body || len(body) != maxJournalBytes || !strings.HasSuffix(body, "\nnewest\n") {
		t.Fatal("log tail not bounded or lost newest entry")
	}
	exact := journalTail{}
	exact.Write(bytes.Repeat([]byte("a"), maxJournalBytes-1))
	exact.Write([]byte("b"))
	if got := exact.String(); len(got) != maxJournalBytes || got[len(got)-1] != 'b' {
		t.Fatal("exact limit was truncated")
	}
	exact.Write([]byte("c"))
	if got := exact.String(); !strings.HasSuffix(got, "bc") || !strings.Contains(got, "truncated") {
		t.Fatal("failed to wrap")
	}
}

func TestJournalRunsBoundedReader(t *testing.T) {
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "journalctl"), "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$TEST_ARGS\"\nhead -c 1200000 /dev/zero | tr '\\000' a\nprintf '\\nlast line\\n'\n")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("TEST_ARGS", filepath.Join(dir, "args"))
	out, err := Journal("xport-xray.service", 9000)
	if err != nil || !strings.HasSuffix(out, "\nlast line\n") || len(out) > maxJournalBytes+100 {
		t.Fatalf("unexpected log: %d, %v", len(out), err)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil || !strings.Contains(string(args), "-n 2000 --no-pager") {
		t.Fatalf("lost line ceiling: %s (%v)", args, err)
	}
}

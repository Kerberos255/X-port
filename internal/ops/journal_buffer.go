package ops

import "strings"

const maxJournalBytes = 1 << 20

// journalTail drains the command without retaining arbitrarily large entries.
type journalTail struct {
	buf       []byte
	next      int
	full      bool
	truncated bool
}

func (t *journalTail) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return n, nil
	}
	if len(t.buf) == 0 {
		t.buf = make([]byte, maxJournalBytes)
	}
	if n >= len(t.buf) {
		t.truncated = t.full || t.next != 0 || n > len(t.buf)
		copy(t.buf, p[n-len(t.buf):])
		t.next, t.full = 0, true
		return n, nil
	}
	first := copy(t.buf[t.next:], p)
	if t.full || first < n {
		t.truncated = true
	}
	t.next += first
	if t.next == len(t.buf) {
		t.full = true
		t.next = copy(t.buf, p[first:])
	}
	return n, nil
}

func (t *journalTail) String() string {
	result := string(t.buf[:t.next])
	if t.full {
		result = string(t.buf[t.next:]) + result
	}
	if t.truncated {
		result = "[Earlier log output truncated]\n" + result
	}
	return strings.ToValidUTF8(result, "\uFFFD")
}

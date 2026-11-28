package xray

import (
	"net"
	"runtime"
	"strings"
	"testing"
)

func TestStatsListenerInodeUsesOnlyTheMatchingListener(t *testing.T) {
	proc := " 0: 0100007F:2745 00000000:0000 01 0 0 0 0 0 21\n" +
		" 1: 0100007F:2746 00000000:0000 0A 0 0 0 0 0 22\n" +
		" 2: 0100007F:2745 00000000:0000 0A 0 0 0 0 0 23\n"
	inode, err := statsListenerInode(strings.NewReader(proc), "0100007F:2745")
	if err != nil || inode != "23" {
		t.Fatalf("listener inode = %q (%v)", inode, err)
	}
}

func TestStatsGenerationChangesWhenAnAPISocketIsRecreated(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("X-port collects statistics on Linux")
	}
	first, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	addr := first.Addr().String()
	before, err := statsGeneration(addr)
	if err != nil {
		t.Fatal(err)
	}
	again, err := statsGeneration(addr)
	if err != nil || again != before {
		t.Fatalf("live socket generation was unstable: %q vs %q (%v)", before, again, err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	after, err := statsGeneration(addr)
	if err != nil || after == before {
		t.Fatalf("recreated socket has same generation: %q vs %q (%v)", before, after, err)
	}
}

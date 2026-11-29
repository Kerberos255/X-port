//go:build linux

package system

import "testing"

func TestCPUUsageUsesDeltasWithoutCountingGuestTwice(t *testing.T) {
	first := parseCPU("cpu  30 0 10 55 5 0 0 0 10 0")
	next := parseCPU("cpu  70 0 10 110 10 0 0 0 30 0")
	if first != (cpuTimes{100, 60}) || next != (cpuTimes{200, 120}) {
		t.Fatalf("unexpected CPU counters: %+v, %+v", first, next)
	}
	if got := cpuPercent(first, next); got != 40 {
		t.Fatalf("CPU usage = %g, want 40", got)
	}
	for _, invalid := range []string{"", "cpu0 1 2 3 4", "cpu bad 1 2 3"} {
		if got := parseCPU(invalid); got != (cpuTimes{}) {
			t.Fatalf("invalid input %q parsed: %+v", invalid, got)
		}
	}
}

//go:build !linux

package system

import (
	"context"
	"os"
	"runtime"
)

func Snapshot() Info {
	h, _ := os.Hostname()
	return Info{Hostname: h, OS: runtime.GOOS, CPUCores: runtime.NumCPU()}
}

func SampleCPU(context.Context) {}

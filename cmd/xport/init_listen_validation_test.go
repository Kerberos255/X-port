package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInitRefusesBadListenWithoutCreatingDatabase(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:65536", "127.0.0.1:0", "127.0.0.1:invalid", "127.0.0.1:10085"} {
		t.Run(addr, func(t *testing.T) {
			data := filepath.Join(t.TempDir(), "must-not-create")
			if err := initDB([]string{"--data", data, "--listen", addr}); err == nil {
				t.Fatal("bad listen accepted")
			}
			if _, err := os.Stat(data); !os.IsNotExist(err) {
				t.Fatalf("invalid init touched data directory: %v", err)
			}
		})
	}
}

package xray

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/model"
)

func TestShadowsocksAccountConfigurationWithRealXray(t *testing.T) {
	binary := os.Getenv("XPORT_INTEGRATION_XRAY")
	if binary == "" {
		t.Skip("real Xray binary not supplied")
	}
	for _, method := range []string{"", "2022-blake3-aes-128-gcm", "chacha20-ietf-poly1305", "aes-256-gcm"} {
		t.Run(method, func(t *testing.T) {
			a, err := accountcfg.New(accountcfg.Input{Name: "isolated-ss", Enabled: true, Protocol: "shadowsocks", Method: method, Port: 24631}, 0)
			if err != nil {
				t.Fatal(err)
			}
			clone, err := accountcfg.Clone(a, "isolated-ss-copy", 24632)
			if err != nil {
				t.Fatal(err)
			}
			manager := Manager{BinaryPath: binary, ConfigPath: filepath.Join(t.TempDir(), "xray.json")}
			if err := manager.Apply([]model.Account{a, clone}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

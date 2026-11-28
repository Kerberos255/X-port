package accountcfg

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
)

const defaultShadowsocksMethod = "2022-blake3-aes-256-gcm"

func shadowsocks2022(method string) bool { return strings.HasPrefix(method, "2022-") }

// In classic multi-user configurations the method on a client takes
// precedence. SS2022 gets its method from the inbound even with a client list.
func effectiveShadowsocksMethod(settings, client map[string]any) string {
	method := strings.ToLower(strings.TrimSpace(stringValue(settings["method"])))
	if client != nil && !shadowsocks2022(method) {
		if clientMethod := strings.ToLower(strings.TrimSpace(stringValue(client["method"]))); clientMethod != "" {
			return clientMethod
		}
	}
	return method
}

func shadowsocksShareURL(u *url.URL, method, password string) string {
	if shadowsocks2022(method) {
		// SIP002 uses percent-encoded credentials for AEAD-2022, not
		// Base64URL userinfo. Escape the PSK separator and Base64 symbols.
		escape := func(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }
		return "ss://" + escape(method) + ":" + escape(password) + "@" + strings.TrimPrefix(u.String(), "ss://")
	}
	u.User = url.User(base64.RawURLEncoding.EncodeToString([]byte(method + ":" + password)))
	return u.String()
}

func shadowsocksKeySize(method string, single bool) (int, error) {
	switch method {
	case "2022-blake3-aes-128-gcm":
		return 16, nil
	case "2022-blake3-aes-256-gcm":
		return 32, nil
	case "2022-blake3-chacha20-poly1305":
		if single {
			return 32, nil
		}
		return 0, fmt.Errorf("%s is not supported for multi-user Shadowsocks; choose a 2022 AES-GCM method", method)
	default:
		return 0, fmt.Errorf("unsupported Shadowsocks 2022 method %q", method)
	}
}

func newShadowsocksKey(size int) string {
	key := make([]byte, size)
	_, _ = rand.Read(key)
	return base64.StdEncoding.EncodeToString(key)
}

func prepareShadowsocks(in *Input, single bool) error {
	in.Method = strings.ToLower(strings.TrimSpace(in.Method))
	if in.Method == "" {
		in.Method = defaultShadowsocksMethod
	}
	if !shadowsocks2022(in.Method) {
		if in.ServerPassword == "" {
			in.ServerPassword = randomSecret(24)
		}
		if !single && in.Password == "" {
			in.Password = randomSecret(20)
		}
		return nil
	}
	size, err := shadowsocksKeySize(in.Method, single)
	if err != nil {
		return err
	}
	if err := prepareShadowsocksKey(&in.ServerPassword, "server", size); err != nil {
		return err
	}
	if !single {
		return prepareShadowsocksKey(&in.Password, "client", size)
	}
	return nil
}

func prepareShadowsocksKey(key *string, label string, size int) error {
	if *key == "" {
		*key = newShadowsocksKey(size)
		return nil
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(*key)
	if err != nil || len(raw) != size {
		return fmt.Errorf("Shadowsocks 2022 %s key must be standard Base64 encoding of exactly %d bytes; leave blank to generate a key when changing the method", label, size)
	}
	return nil
}

// Xray reads the method on each client for classic AEAD. In 2022 multi-user
// mode Xray requires the client method to be absent and reads the server one.
func setShadowsocksClient(client map[string]any, method, password, email string) {
	client["password"], client["email"] = password, email
	if shadowsocks2022(method) {
		delete(client, "method")
	} else {
		client["method"] = method
	}
}

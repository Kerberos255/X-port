package accountcfg

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/Kerberos255/X-port/internal/model"
)

func requireGeneratedSSKey(t *testing.T, key string, size int) {
	t.Helper()
	b, err := base64.StdEncoding.Strict().DecodeString(key)
	if err != nil || len(b) != size {
		t.Fatalf("invalid generated key size: %d, error: %v", len(b), err)
	}
}

func TestShadowsocksDefaultCloneEditAndShare(t *testing.T) {
	a, err := New(Input{Name: "fixture", Protocol: "shadowsocks", Port: 33111}, 0)
	if err != nil {
		t.Fatal(err)
	}
	first, err := ToView(a)
	if err != nil || first.Method != defaultShadowsocksMethod {
		t.Fatalf("unexpected Shadowsocks default method %q: %v", first.Method, err)
	}
	requireGeneratedSSKey(t, first.ServerPassword, 32)
	requireGeneratedSSKey(t, first.Password, 32)
	clone, err := Clone(a, "fixture clone", 33112)
	if err != nil {
		t.Fatal(err)
	}
	cv, _ := ToView(clone)
	requireGeneratedSSKey(t, cv.Password, 32)
	if cv.Password == first.Password || cv.ServerPassword != first.ServerPassword {
		t.Fatal("clone must rotate the client key and keep the server key")
	}
	renamed, err := Update(a, Input{Name: "renamed"})
	if err != nil {
		t.Fatal(err)
	}
	rv, _ := ToView(renamed)
	if rv.Password != first.Password || rv.ServerPassword != first.ServerPassword {
		t.Fatal("editing the label changed existing keys")
	}
	switched, err := Update(a, Input{Name: "different method", Method: "2022-blake3-aes-128-gcm"})
	if err != nil {
		t.Fatal(err)
	}
	sv, _ := ToView(switched)
	requireGeneratedSSKey(t, sv.ServerPassword, 16)
	requireGeneratedSSKey(t, sv.Password, 16)
	link, err := ShareURI(switched, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	password, ok := u.User.Password()
	if !ok || u.User.Username() != sv.Method || password != sv.ServerPassword+":"+sv.Password {
		t.Fatal("share link did not encode method and both keys")
	}
	if _, err := Update(a, Input{Name: "bad key", Password: "bad"}); err == nil || !strings.Contains(err.Error(), "client key") {
		t.Fatalf("invalid manual key was not identified: %v", err)
	}
}

func TestShadowsocksClientMethodDependsOnMode(t *testing.T) {
	a, err := New(Input{Name: "legacy", Protocol: "shadowsocks", Port: 33114, Method: "chacha20-ietf-poly1305"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	clientMethod := func(a model.Account) string {
		t.Helper()
		var settings map[string]any
		if err := json.Unmarshal([]byte(a.SettingsJSON), &settings); err != nil {
			t.Fatal(err)
		}
		c, err := oneObject(settings, "clients")
		if err != nil {
			t.Fatal(err)
		}
		return stringValue(c["method"])
	}
	if got := clientMethod(a); got != "chacha20-ietf-poly1305" {
		t.Fatalf("classic client method was not set: %q", got)
	}
	next, err := Update(a, Input{Name: "modern", Method: defaultShadowsocksMethod})
	if err != nil {
		t.Fatal(err)
	}
	if got := clientMethod(next); got != "" {
		t.Fatalf("2022 client still has an explicit method: %q", got)
	}
	const chacha = "2022-blake3-chacha20-poly1305"
	if _, err := New(Input{Name: "unsupported", Protocol: "shadowsocks", Port: 33114, Method: chacha}, 0); err == nil {
		t.Fatal("accepted 2022 ChaCha in multi-user layout")
	}
	old := model.Account{
		Name: "imported", Protocol: "shadowsocks", Port: 33113,
		SettingsJSON: `{"method":"2022-blake3-chacha20-poly1305","password":"` + newShadowsocksKey(32) + `"}`,
	}
	oldView, _ := ToView(old)
	if !oldView.ShadowsocksSingle {
		t.Fatal("lost single-user layout")
	}
	edited, err := Update(old, Input{Name: "preserved"})
	if err != nil {
		t.Fatal(err)
	}
	newView, _ := ToView(edited)
	if !newView.ShadowsocksSingle || newView.ServerPassword != oldView.ServerPassword || newView.Method != chacha {
		t.Fatal("editing changed the imported account layout or identity")
	}
}

func TestShadowsocks2022ShareEscapesSIP002Credentials(t *testing.T) {
	// The fixed dummy keys exercise plus, slash, padding and separator.
	server := strings.Repeat("+/", 21) + "8="
	client := strings.Repeat("/+", 21) + "8="
	a, err := New(Input{Name: "fixture", Protocol: "shadowsocks", Port: 33112,
		ServerPassword: server, Password: client}, 0)
	if err != nil {
		t.Fatal(err)
	}
	link, err := ShareURI(a, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	wantPrefix := "ss://2022-blake3-aes-256-gcm:" +
		strings.Repeat("%2B%2F", 21) + "8%3D%3A" + strings.Repeat("%2F%2B", 21) + "8%3D@"
	if !strings.HasPrefix(link, wantPrefix) {
		t.Fatal("SS2022 userinfo was not encoded as SIP002")
	}
	got, ok := u.User.Password()
	if !ok || u.User.Username() != defaultShadowsocksMethod || got != server+":"+client {
		t.Fatal("decoded SS2022 keys did not round-trip")
	}
}

func TestImportedClassicSSUsesEffectiveClientMethod(t *testing.T) {
	for _, root := range []string{"", "none", "chacha20-ietf-poly1305"} {
		t.Run(root, func(t *testing.T) {
			const expectedClient = "aes-256-gcm"
			const expectedPassword = "disposable-fixture-client-password"
			original := model.Account{
				Name: "imported", Protocol: "shadowsocks", Port: 33115,
				SettingsJSON: `{"method":"` + root + `","clients":[{"method":"aes-256-gcm","password":"` + expectedPassword + `","level":4}]}`,
			}
			edited, err := Update(original, Input{Name: "renamed", Method: expectedClient})
			if err != nil {
				t.Fatal(err)
			}
			copy, err := Clone(original, "copied", 33116)
			if err != nil {
				t.Fatal(err)
			}
			for _, a := range []model.Account{original, edited, copy} {
				v, err := ToView(a)
				if err != nil || !v.Editable || v.Method != expectedClient || v.ServerPassword != "" {
					t.Fatalf("incorrect effective or top-level configuration: method=%q err=%v", v.Method, err)
				}
				var settings map[string]any
				if err = json.Unmarshal([]byte(a.SettingsJSON), &settings); err != nil {
					t.Fatal(err)
				}
				if stringValue(settings["method"]) != root {
					t.Fatal("classic inbound method was silently rewritten")
				}
				client, err := oneObject(settings, "clients")
				if err != nil || client["method"] != expectedClient || client["level"] != float64(4) {
					t.Fatal("editing or cloning replaced the classic client settings")
				}
				link, err := ShareURI(a, "example.com")
				if err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(link)
				if err != nil {
					t.Fatal(err)
				}
				auth, err := base64.RawURLEncoding.DecodeString(u.User.Username())
				if err != nil || string(auth) != expectedClient+":"+v.Password {
					t.Fatal("classic share did not use effective client configuration")
				}
				if (a.Name == "copied") == (v.Password == expectedPassword) {
					t.Fatal("rename must preserve keys, clone must rotate them")
				}
			}
		})
	}
}

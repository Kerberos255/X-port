package server

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kerberos255/X-port/internal/accountcfg"
	"github.com/Kerberos255/X-port/internal/service"
)

func TestAccountLifecycleThroughCurrentHTTPRoutes(t *testing.T) {
	_, h := newSecurityTestServer(t)
	cookie := loginSecurityTest(t, h)
	call := func(method, path string, input any, want int, output any) {
		t.Helper()
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
		}
		req := httptest.NewRequest(method, "http://panel"+path, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		if output != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), output); err != nil {
				t.Fatal(err)
			}
		}
	}
	listen, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listen.Addr().(*net.TCPAddr).Port
	if err := listen.Close(); err != nil {
		t.Fatal(err)
	}
	input := accountcfg.Input{Name: "Lifecycle", Port: port, Protocol: "vless", Enabled: true, ServerName: "www.example.com"}
	var original accountcfg.View
	call(http.MethodPost, "/api/accounts", input, http.StatusCreated, &original)
	path := "/api/accounts/" + itoa(original.ID)

	var config service.ExpertConfig
	call(http.MethodGet, path+"/expert", nil, http.StatusOK, &config)
	call(http.MethodGet, path+"/advanced", nil, http.StatusNotFound, nil)
	call(http.MethodPut, path+"/advanced", map[string]bool{"acceptProxyProtocol": true}, http.StatusNotFound, nil)
	config.AcceptProxyProtocol = true
	call(http.MethodPut, path+"/expert", config, http.StatusOK, nil)
	config = service.ExpertConfig{}
	call(http.MethodGet, path+"/expert", nil, http.StatusOK, &config)
	if !config.AcceptProxyProtocol || len(config.RealityServerNames) == 0 || config.RealityServerNames[0] != input.ServerName {
		t.Fatalf("current expert config was not preserved: %+v", config)
	}

	input.Name, input.Credential = "Lifecycle edited", original.Credential
	var updated, cloned accountcfg.View
	call(http.MethodPut, path, input, http.StatusOK, &updated)
	if updated.ID != original.ID || updated.Name != input.Name || updated.Credential != original.Credential {
		t.Fatalf("edit returned wrong account: %+v", updated)
	}
	call(http.MethodPost, path+"/clone", map[string]string{"name": "Lifecycle clone"}, http.StatusCreated, &cloned)
	if cloned.ID == original.ID || cloned.Port == original.Port || cloned.Credential == "" || cloned.Credential == original.Credential {
		t.Fatalf("clone did not have independent ID, port and credentials: %+v", cloned)
	}
	call(http.MethodDelete, path, nil, http.StatusOK, nil)
	call(http.MethodGet, path, nil, http.StatusNotFound, nil)
	var remaining struct {
		Accounts []accountcfg.View `json:"accounts"`
	}
	call(http.MethodGet, "/api/accounts", nil, http.StatusOK, &remaining)
	if len(remaining.Accounts) != 1 || remaining.Accounts[0].ID != cloned.ID {
		t.Fatalf("delete affected the wrong account: %+v", remaining.Accounts)
	}
}

func TestCreateAccountHonorsExplicitFlowWithoutChangingDefault(t *testing.T) {
	for _, security := range []string{"tls", "reality"} {
		for _, tc := range []struct {
			name string
			flow *string
			want string
		}{
			{name: "omitted", want: "xtls-rprx-vision"},
			{name: "none", flow: new(string)},
		} {
			t.Run(security+"/"+tc.name, func(t *testing.T) {
				_, h := newSecurityTestServer(t)
				input := map[string]any{"name": "flow fixture", "protocol": "vless",
					"network": "tcp", "security": security, "serverName": "example.com", "enabled": true}
				if tc.flow != nil {
					input["flow"] = *tc.flow
				}
				data, err := json.Marshal(input)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest(http.MethodPost, "http://panel/api/accounts", bytes.NewReader(data))
				req.Header.Set("Content-Type", "application/json")
				req.AddCookie(loginSecurityTest(t, h))
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				var account accountcfg.View
				if rec.Code != http.StatusCreated {
					t.Fatalf("create status = %d: %s", rec.Code, rec.Body)
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
					t.Fatal(err)
				}
				if account.Flow != tc.want {
					t.Fatalf("created Flow = %q, want %q", account.Flow, tc.want)
				}
			})
		}
	}
}

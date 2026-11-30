package server

import (
 "context"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"
 "testing/fstest"

 "github.com/Kerberos255/X-port/internal/store"
 "github.com/Kerberos255/X-port/internal/buildinfo"
)

func TestStaticEntryDisablesCacheWithoutDisablingAssetCaching(t *testing.T) {
 st, err := store.Open(filepath.Join(t.TempDir(), "cache-test.db"))
 if err != nil { t.Fatal(err) }
 defer st.Close()

 assets := fstest.MapFS{
  "index.html": &fstest.MapFile{Data: []byte(`<!doctype html><meta name="xport-build-version" content="__XPORT_VERSION__"><script src="/app.js?v=__XPORT_VERSION__"></script>`)},
  "status-gauges.js": &fstest.MapFile{Data: []byte("/* cached static asset */")},
 }
 handler := New(st, nil, nil, assets).Handler()

 for _, tc := range []struct{ path string; wantNoStore bool }{
  {"/", true}, {"/index.html", true}, {"/unknown-route", true},
  {"/status-gauges.js?v=0.2.5", false},
 } {
  t.Run(strings.ReplaceAll(tc.path, "/", "_"), func(t *testing.T) {
   rec := httptest.NewRecorder()
   req := httptest.NewRequest(http.MethodGet, "http://panel"+tc.path, nil)
   handler.ServeHTTP(rec,req)
   if rec.Code >= 400 { t.Fatalf("HTTP %d: %s",rec.Code,rec.Body.String()) }
   got := strings.Contains(rec.Header().Get("Cache-Control"),"no-store")
   if got != tc.wantNoStore { t.Fatalf("Cache-Control=%q, want no-store=%t",rec.Header().Get("Cache-Control"),tc.wantNoStore) }
   if tc.wantNoStore{
    if strings.Contains(rec.Body.String(),"__XPORT_VERSION__") ||
      !strings.Contains(rec.Body.String(),"v="+buildinfo.Current){
      t.Fatalf("index must stamp current build version: %s",rec.Body.String())
    }
   }
  })
 }
}

func TestAPINoStoreOnBasePathAlias(t *testing.T) {
 st,err:=store.Open(filepath.Join(t.TempDir(),"cache.db"))
 if err!=nil{t.Fatal(err)}
 defer st.Close()
 if err:=st.SetSetting("panel_base_path","/fixture/");err!=nil{t.Fatal(err)}
 s:=New(st,nil,nil,nil)
 revision,err:=st.CredentialRevision(context.Background())
 if err!=nil{t.Fatal(err)}
 token,err:=s.sessions.Create("fixture", revision)
 if err!=nil{t.Fatal(err)}
 for _,path:=range []string{"/api/health","/fixture/api/health"}{
  for _,auth:=range []bool{false,true}{
   req:=httptest.NewRequest(http.MethodGet,"http://panel"+path,nil)
   if auth {req.AddCookie(&http.Cookie{Name:"xport_session",Value:token})}
   rr:=httptest.NewRecorder()
   s.Handler().ServeHTTP(rr,req)
   want:=http.StatusUnauthorized
   if auth{want=http.StatusOK}
   if rr.Code!=want||!strings.Contains(rr.Header().Get("Cache-Control"),"no-store"){
    t.Fatalf("%s status %d headers %v",path,rr.Code,rr.Header())
   }
  }
 }
}

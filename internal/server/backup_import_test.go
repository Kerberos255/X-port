package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kerberos255/X-port/internal/backup"
)

type importTestResult struct {
	status, protocol int
	body             string
	err              error
}

// Keep the actual HTTP/1.1 or HTTP/2 implementation and shorten only the
// test's endpoint deadline so the timeout case need not wait two minutes.
type briefUploadReadDeadline struct {
	http.ResponseWriter
}

func (w briefUploadReadDeadline) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w briefUploadReadDeadline) SetReadDeadline(time.Time) error {
	return http.NewResponseController(w.ResponseWriter).SetReadDeadline(time.Now().Add(350 * time.Millisecond))
}

func backupImportFixture(t *testing.T, h2, shortenDeadline bool) (*Server, *httptest.Server, *http.Cookie, []byte) {
	t.Helper()
	s, h := newSecurityTestServer(t)
	s.dataDir = t.TempDir()
	cookie := loginSecurityTest(t, h)
	snapshot, err := s.store.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	archiveDir := t.TempDir()
	arc, err := backup.Create(archiveDir, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(archiveDir, arc.Name))
	if err != nil {
		t.Fatal(err)
	}

	handler := h
	if shortenDeadline {
		handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/backups/import" {
				w = briefUploadReadDeadline{w}
			}
			h.ServeHTTP(w, r)
		})
	}
	ts := httptest.NewUnstartedServer(handler)
	ts.Config.ReadTimeout = 300 * time.Millisecond
	ts.Config.WriteTimeout = 400 * time.Millisecond
	ts.EnableHTTP2 = h2
	if h2 {
		ts.StartTLS()
	} else {
		ts.Start()
	}
	t.Cleanup(ts.Close)
	return s, ts, cookie, body
}

func backupImportTestRequest(ts *httptest.Server, cookie *http.Cookie, method, endpoint string, src io.Reader, size int64) importTestResult {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, ts.URL+endpoint, src)
	if err != nil {
		return importTestResult{err: err}
	}
	if src != nil {
		req.ContentLength = size
	}
	req.Header.Set("Origin", ts.URL)
	req.AddCookie(cookie)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/gzip")
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		return importTestResult{err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return importTestResult{status: resp.StatusCode, protocol: resp.ProtoMajor, body: string(data), err: err}
}

func waitBackupImportStaging(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		files, err := filepath.Glob(filepath.Join(s.backupDir(), ".xport-import-*.tmp"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("backup did not enter upload staging")
}

func assertNoBackupImports(t *testing.T, s *Server) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(s.backupDir(), "*xport-import-*"))
	if err != nil || len(files) != 0 {
		t.Fatalf("import files left after unsuccessful request: %v, %v", files, err)
	}
}

func TestBackupImportReadDeadlineAndMaintenanceIsolation(t *testing.T) {
	for _, tc := range []struct {
		name string
		h2   bool
		want int
	}{{"HTTP1", false, 1}, {"HTTP2", true, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			s, ts, cookie, archive := backupImportFixture(t, tc.h2, false)
			r, w := io.Pipe()
			defer w.Close()
			defer r.Close()
			ok := make(chan importTestResult, 1)
			go func() {
				ok <- backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups/import", r, int64(len(archive)))
			}()
			if _, err := w.Write(archive[:len(archive)/2]); err != nil {
				t.Fatal(err)
			}
			waitBackupImportStaging(t, s)

			// While the first import is paused, the maintenance-protected
			// backup create remains usable, but a second import must wait.
			if got := backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups", nil, 0); got.err != nil || got.status != http.StatusCreated {
				t.Fatalf("maintenance while import is staged: %+v", got)
			}
			got := backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups/import", bytes.NewReader(archive), int64(len(archive)))
			if got.err != nil || got.status != http.StatusConflict || !strings.Contains(got.body, "another backup import") {
				t.Fatalf("concurrent import: %+v", got)
			}
			time.Sleep(500 * time.Millisecond) // beyond both server-wide deadlines
			if _, err := w.Write(archive[len(archive)/2:]); err != nil {
				t.Fatal(err)
			}
			_ = w.Close()
			if got := <-ok; got.err != nil || got.status != http.StatusCreated || got.protocol != tc.want || !strings.Contains(got.body, "xport-import-") {
				t.Fatalf("slow genuine import: %+v", got)
			}
			tmp, err := filepath.Glob(filepath.Join(s.backupDir(), ".xport-import-*.tmp"))
			if err != nil || len(tmp) != 0 {
				t.Fatalf("temporary upload left after success: %v, %v", tmp, err)
			}
		})
	}
}

func TestBackupImportDeadlineReturnsUsefulTimeout(t *testing.T) {
	for _, tc := range []struct {
		name string
		h2   bool
		want int
	}{{"HTTP1", false, 1}, {"HTTP2", true, 2}} {
		t.Run(tc.name, func(t *testing.T) {
			s, ts, cookie, archive := backupImportFixture(t, tc.h2, true)
			r, w := io.Pipe()
			defer w.Close()
			defer r.Close()
			result := make(chan importTestResult, 1)
			go func() {
				result <- backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups/import", r, int64(len(archive)))
			}()
			if _, err := w.Write(archive[:len(archive)/2]); err != nil {
				t.Fatal(err)
			}
			if got := <-result; got.err != nil || got.status != http.StatusRequestTimeout || got.protocol != tc.want || !strings.Contains(got.body, "backup upload timed out") {
				t.Fatalf("backup deadline response: %+v", got)
			}
			assertNoBackupImports(t, s)
			if got := backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups/import", bytes.NewReader(archive), int64(len(archive))); got.err != nil || got.status != http.StatusCreated {
				t.Fatalf("retry after timeout: %+v", got)
			}
		})
	}
}

func TestBackupImportSessionRevocationDuringUpload(t *testing.T) {
	s, ts, cookie, archive := backupImportFixture(t, false, false)
	r, w := io.Pipe()
	defer w.Close()
	defer r.Close()
	result := make(chan importTestResult, 1)
	go func() {
		result <- backupImportTestRequest(ts, cookie, http.MethodPost, "/api/backups/import", r, int64(len(archive)))
	}()
	if _, err := w.Write(archive[:len(archive)/2]); err != nil {
		t.Fatal(err)
	}
	waitBackupImportStaging(t, s)
	if got := backupImportTestRequest(ts, cookie, http.MethodPost, "/api/logout", nil, 0); got.err != nil || got.status != http.StatusOK {
		t.Fatalf("logout during upload: %+v", got)
	}
	if _, err := w.Write(archive[len(archive)/2:]); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	if got := <-result; got.err != nil || got.status != http.StatusUnauthorized {
		t.Fatalf("import after session revocation: %+v", got)
	}
	assertNoBackupImports(t, s)
}

type importLimitTestReader struct {
	remaining int64
}

func (r *importLimitTestReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), r.remaining))
	r.remaining -= int64(n)
	return n, nil
}

func TestBackupImportLimitWithAndWithoutDeclaredLength(t *testing.T) {
	s, h := newSecurityTestServer(t)
	s.dataDir = t.TempDir()
	cookie := loginSecurityTest(t, h)
	for _, contentLen := range []int64{backup.MaxArchiveBytes + 1, -1} {
		req := httptest.NewRequest(http.MethodPost, "http://panel/api/backups/import", &importLimitTestReader{remaining: backup.MaxArchiveBytes + 1})
		req.AddCookie(cookie)
		req.ContentLength = contentLen
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "64 MiB limit") {
			t.Fatalf("content length %d: got %d %s", contentLen, rec.Code, rec.Body.String())
		}
		assertNoBackupImports(t, s)
	}
}

package backup

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kerberos255/X-port/internal/store"
)

func TestLoadValidatesGzipTrailerAndSingleJSON(t *testing.T) {
	dir := t.TempDir()
	info, err := Create(dir, store.Snapshot{Version: 1, Admins: fixtureAdmins(t), Settings: map[string]string{"fixture": "value"}})
	if err != nil {
		t.Fatal(err)
	}
	valid, err := os.ReadFile(filepath.Join(dir, info.Name))
	if err != nil {
		t.Fatal(err)
	}
	badChecksum := bytes.Clone(valid)
	badChecksum[len(badChecksum)-8] ^= 1
	gz, err := gzip.NewReader(bytes.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	_ = gz.Close()

	withSuffix := func(suffix string) []byte {
		var out bytes.Buffer
		gz := gzip.NewWriter(&out)
		if _, err := gz.Write(append(bytes.Clone(plain), suffix...)); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return out.Bytes()
	}

	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"valid", valid, nil},
		{"truncated", valid[:len(valid)-8], io.ErrUnexpectedEOF},
		{"checksum", badChecksum, gzip.ErrChecksum},
		{"whitespace", withSuffix(strings.Repeat(" \r\t\n", 2048)), nil},
		{"second-json", withSuffix("\n{}"), errors.New("unexpected data after backup JSON")},
		{"trailing-garbage", withSuffix("\n\u00a0"), errors.New("unexpected data after backup JSON")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := tc.name + ".json.gz"
			if err := os.WriteFile(filepath.Join(dir, name), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(dir, name)
			if tc.want == nil {
				if err != nil || got.Settings["fixture"] != "value" {
					t.Fatalf("valid archive not read: %v", err)
				}
				return
			}
			if err == nil || (!errors.Is(err, tc.want) && err.Error() != tc.want.Error()) {
				t.Fatalf("got %v, wanted %v", err, tc.want)
			}
		})
	}
}

func TestReadArchiveJSONSizeBoundary(t *testing.T) {
	exact := "{}" + strings.Repeat(" ", 8190)
	if _, err := readArchiveJSON(strings.NewReader(exact), int64(len(exact))); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{exact + "\n", `{"format":"` + strings.Repeat("x", 8192) + `"}`} {
		if _, err := readArchiveJSON(strings.NewReader(input), int64(len(exact))); err == nil ||
			!strings.Contains(err.Error(), "exceeds size limit") {
			t.Fatalf("expected size limit error, got %v", err)
		}
	}
}

func TestReadRejectsOversizedCompressedFile(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "large-*.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(MaxArchiveBytes + 1); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(f); err == nil || !strings.Contains(err.Error(), "compressed size") {
		t.Fatalf("expected compressed size error, got %v", err)
	}
}

func TestCreateRejectsEitherSizeLimitWithoutPublishing(t *testing.T) {
	snapshot := store.Snapshot{Version: 1, Settings: map[string]string{"fixture": strings.Repeat("x", 8192)}}
	for _, tc := range []struct {
		name                    string
		maxCompressed, maxPlain int64
		want                    error
	}{
		{"compressed", 32, MaxArchiveBytes, errCompressedLimit},
		{"uncompressed", MaxArchiveBytes, 4096, errPlainLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if _, err := create(dir, snapshot, tc.maxCompressed, tc.maxPlain); !errors.Is(err, tc.want) {
				t.Fatalf("wanted %v, got %v", tc.want, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Fatalf("failed backup left files: %v (%v)", entries, err)
			}
		})
	}
}

package backup

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/store"
)

const MaxArchiveBytes = 64 << 20

type Info struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
}

func Create(dir string, snapshot store.Snapshot) (Info, error) {
	return create(dir, snapshot, MaxArchiveBytes, MaxArchiveBytes)
}

func create(dir string, snapshot store.Snapshot, maxCompressed, maxPlain int64) (Info, error) {
	encoded, err := encodeSnapshot(snapshot)
	if err != nil {
		return Info{}, err
	}
	if err := os.MkdirAll(dir, 0750); err != nil {
		return Info{}, err
	}
	f, err := os.CreateTemp(dir, ".xport-backup-*.tmp")
	if err != nil {
		return Info{}, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	now := time.Now()
	compressed := &archiveSizeWriter{w: f, remaining: maxCompressed, err: errCompressedLimit}
	gz := gzip.NewWriter(compressed)
	plain := &archiveSizeWriter{w: gz, remaining: maxPlain, err: errPlainLimit}
	enc := json.NewEncoder(plain)
	enc.SetEscapeHTML(false)
	format := archiveFormat
	if len(snapshot.ArchivedTraffic) > 0 {
		format = archiveFormatWithRollup
	}
	writeErr := enc.Encode(archiveFile{Format: format, CreatedAt: now.UnixMilli(), Snapshot: encoded})
	if err := errors.Join(writeErr, gz.Close()); err != nil {
		return Info{}, err
	}
	if err := f.Sync(); err != nil {
		return Info{}, err
	}
	if err := f.Close(); err != nil {
		return Info{}, err
	}
	name := "xport-" + now.Format("20060102-150405.000") + ".json.gz"
	// Publish only a complete file, and do not replace a previous backup.
	if err := os.Link(f.Name(), filepath.Join(dir, name)); err != nil {
		return Info{}, err
	}
	return Info{Name: name, Size: maxCompressed - compressed.remaining, CreatedAt: now.UnixMilli()}, nil
}

var (
	errPlainLimit      = errors.New("uncompressed backup exceeds size limit")
	errCompressedLimit = errors.New("compressed backup exceeds 64 MiB")
)

type archiveSizeWriter struct {
	w         io.Writer
	remaining int64
	err       error
}

func (w *archiveSizeWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		return 0, w.err
	}
	n, err := w.w.Write(p)
	w.remaining -= int64(n)
	return n, err
}

func List(dir string) ([]Info, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json.gz") {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{Name: e.Name(), Size: st.Size(), CreatedAt: st.ModTime().UnixMilli()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out, nil
}
func Load(dir, name string) (store.Snapshot, error) {
	path, err := safePath(dir, name)
	if err != nil {
		return store.Snapshot{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return store.Snapshot{}, err
	}
	defer f.Close()
	return Read(f)
}

// Read validates an archive from the current file position before returning it.
func Read(f *os.File) (store.Snapshot, error) {
	st, err := f.Stat()
	if err != nil {
		return store.Snapshot{}, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxArchiveBytes {
		return store.Snapshot{}, errors.New("invalid backup file or compressed size exceeds 64 MiB")
	}
	compressed := &io.LimitedReader{R: f, N: MaxArchiveBytes + 1}
	gz, err := gzip.NewReader(compressed)
	if err != nil {
		return store.Snapshot{}, err
	}
	defer gz.Close()
	payload, err := readArchiveJSON(gz, MaxArchiveBytes)
	if err != nil {
		return store.Snapshot{}, err
	}
	if compressed.N == 0 {
		return store.Snapshot{}, errCompressedLimit
	}
	return payload.decodeSnapshot()
}

func readArchiveJSON(r io.Reader, maxBytes int64) (payload archiveFile, err error) {
	limited := &io.LimitedReader{R: r, N: maxBytes + 1}
	dec := json.NewDecoder(limited)
	err = dec.Decode(&payload)
	if limited.N == 0 {
		return archiveFile{}, errPlainLimit
	}
	if err != nil {
		return archiveFile{}, err
	}

	// Read through gzip EOF, where the checksum and trailer are verified.
	// Only JSON whitespace may follow the single archive object.
	rest := io.MultiReader(dec.Buffered(), limited)
	var buf [4096]byte
	for {
		n, err := rest.Read(buf[:])
		if limited.N == 0 {
			return archiveFile{}, errPlainLimit
		}
		if len(bytes.Trim(buf[:n], " \t\r\n")) != 0 {
			return archiveFile{}, errors.New("unexpected data after backup JSON")
		}
		if err == io.EOF {
			return payload, nil
		}
		if err != nil {
			return archiveFile{}, err
		}
	}
}
func Delete(dir, name string) error {
	path, err := safePath(dir, name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}
func Open(dir, name string) (*os.File, Info, error) {
	path, err := safePath(dir, name)
	if err != nil {
		return nil, Info{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, Info{}, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, Info{}, err
	}
	return f, Info{Name: name, Size: st.Size(), CreatedAt: st.ModTime().UnixMilli()}, nil
}
func safePath(dir, name string) (string, error) {
	if name == "" || filepath.Base(name) != name || !strings.HasSuffix(name, ".json.gz") || strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid backup name")
	}
	return filepath.Join(dir, name), nil
}

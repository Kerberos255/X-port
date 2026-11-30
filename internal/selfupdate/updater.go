package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Kerberos255/X-port/internal/releaseversion"
)

const defaultRepo = "Kerberos255/X-port"

type Asset struct {
	Name   string `json:"name"`
	APIURL string `json:"url"`
	WebURL string `json:"browser_download_url"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

type release struct {
	Tag        string  `json:"tag_name"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []Asset `json:"assets"`
}

type Info struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Asset     string `json:"asset"`
	AuthMode  string `json:"authMode"`
}

type Updater struct {
	CurrentVersion string
	BinaryPath     string
	Repo           string
	Token          string
	Client         *http.Client
	ReleasesURL    string
}

func (u *Updater) Check(ctx context.Context) (Info, Asset, error) {
	rel, asset, err := u.latest(ctx)
	if err != nil { return Info{}, Asset{}, err }
	current := normalize(u.CurrentVersion)
	latest := normalize(rel.Tag)
	available, err := releaseversion.NewerStable(current, latest)
	if err != nil { return Info{}, Asset{}, err }
	mode := "public"
	if strings.TrimSpace(u.Token) != "" { mode = "token" }
	return Info{Current: current, Latest: latest, Available: available, Asset: asset.Name, AuthMode: mode}, asset, nil
}

// PreparedUpdate is private staging beside the executable, on the same filesystem.
type PreparedUpdate struct {
	Binary string
	Candidate string
}

func (p *PreparedUpdate) Discard() { _ = os.RemoveAll(filepath.Dir(p.Candidate)) }

// Arm is the handoff commit point. Only the independent supervisor consumes
// .ready, so an interrupted request before this rename cannot activate anything.
func (p *PreparedUpdate) Arm() error { return os.Rename(p.Candidate, p.Candidate+".ready") }

func (u *Updater) Prepare(ctx context.Context) (Info, *PreparedUpdate, error) {
 return u.PrepareExpected(ctx, "")
}

func (u *Updater) PrepareExpected(ctx context.Context, expected string) (Info, *PreparedUpdate, error) {
	info, asset, err := u.Check(ctx)
	if err != nil { return Info{}, nil, err }
 if err := releaseversion.RequireExpected(expected, info.Latest); err != nil { return Info{}, nil, err }

	if !info.Available { return info, nil, nil }
	if asset.Size <= 0 || asset.Size > 64<<20 { return Info{}, nil, fmt.Errorf("unexpected X-port asset size %d", asset.Size) }
	if strings.TrimSpace(u.BinaryPath) == "" { return Info{}, nil, errors.New("X-port binary path is not configured") }

	tmpDir, err := os.MkdirTemp("", "xport-self-update-*")
	if err != nil { return Info{}, nil, err }
	defer os.RemoveAll(tmpDir)
	candidate := filepath.Join(tmpDir, "xport")
	if err := u.download(ctx, asset, candidate); err != nil { return Info{}, nil, err }
	if err := os.Chmod(candidate, 0755); err != nil { return Info{}, nil, err }
	candidateVersion, err := executableVersion(candidate)
	if err != nil { return Info{}, nil, fmt.Errorf("candidate X-port binary check failed: %w", err) }
	if normalize(candidateVersion) != info.Latest { return Info{}, nil, fmt.Errorf("candidate version %q does not match release %q", candidateVersion, info.Latest) }

	binary := u.BinaryPath
	if resolved, err := filepath.EvalSymlinks(binary); err == nil { binary = resolved }
	if err := os.MkdirAll(filepath.Dir(binary), 0755); err != nil { return Info{}, nil, err }
	if err := ctx.Err(); err != nil { return Info{}, nil, err }
	dir, err := os.MkdirTemp(filepath.Dir(binary), ".xport-stage-")
	if err != nil { return Info{}, nil, err }
	p := &PreparedUpdate{Binary: binary, Candidate: filepath.Join(dir, "candidate")}
	if err := writeCandidate(candidate, p.Candidate); err != nil { p.Discard(); return Info{}, nil, err }
	if err := os.Link(binary, filepath.Join(dir, "expected")); err != nil {
		p.Discard()
		return Info{}, nil, fmt.Errorf("preserve current X-port: %w", err)
	}
	info.Current = candidateVersion
	info.Available = false
	return info, p, nil
}

// Stage installs directly when no running service needs a handoff.
func (u *Updater) Stage(ctx context.Context) (Info, string, error) {
	info, p, err := u.Prepare(ctx)
	if err != nil || p == nil { return info, "", err }
	defer p.Discard()
	backup := p.Binary+".previous"
	if err := installCandidate(p.Candidate, p.Binary, backup); err != nil { return Info{}, "", err }
	return info, backup, nil
}

func (u *Updater) Restore(backup string) error {
	if backup == "" { return errors.New("backup path is empty") }
	binary := u.BinaryPath
	if resolved, err := filepath.EvalSymlinks(binary); err == nil { binary = resolved }
	if _, err := os.Stat(backup); err != nil { return err }
	return os.Rename(backup, binary)
}

func (u *Updater) latest(ctx context.Context) (release, Asset, error) {
	endpoint := u.ReleasesURL
	if endpoint == "" {
		repo := strings.TrimSpace(u.Repo); if repo == "" { repo = defaultRepo }
		endpoint = "https://api.github.com/repos/" + repo + "/releases?per_page=10"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	u.headers(req, false)
	resp, err := u.client().Do(req)
	if err != nil { return release{}, Asset{}, err }
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound && strings.TrimSpace(u.Token) == "" {
		return release{}, Asset{}, errors.New("X-port release unavailable; private repository requires XPORT_GITHUB_TOKEN")
	}
	if resp.StatusCode != http.StatusOK { return release{}, Asset{}, fmt.Errorf("X-port releases: HTTP %d", resp.StatusCode) }
	var releases []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&releases); err != nil { return release{}, Asset{}, err }
	name, err := assetName(); if err != nil { return release{}, Asset{}, err }
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease { continue }
		for _, a := range rel.Assets { if a.Name == name { return rel, a, nil } }
	}
	return release{}, Asset{}, fmt.Errorf("no stable %s release asset found", name)
}

func (u *Updater) download(ctx context.Context, asset Asset, dst string) error {
	url := asset.APIURL
	apiMode := url != ""
	if url == "" { url = asset.WebURL }
	if url == "" { return errors.New("release asset has no download URL") }
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	u.headers(req, apiMode)
	resp, err := u.client().Do(req)
	if err != nil { return err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK { return fmt.Errorf("download X-port: HTTP %d", resp.StatusCode) }
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil { return err }
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 64<<20+1))
	closeErr := f.Close()
	if copyErr != nil { return copyErr }; if closeErr != nil { return closeErr }
	if n > 64<<20 { return errors.New("X-port release exceeds download limit") }
	if !strings.HasPrefix(asset.Digest, "sha256:") { return errors.New("X-port release asset has no SHA-256 digest") }
	want := strings.TrimPrefix(asset.Digest, "sha256:")
	if !strings.EqualFold(want, hex.EncodeToString(h.Sum(nil))) { return errors.New("X-port release SHA-256 mismatch") }
	return nil
}

func (u *Updater) headers(req *http.Request, binary bool) {
	req.Header.Set("User-Agent", "X-port/0.1")
	if binary { req.Header.Set("Accept", "application/octet-stream") } else { req.Header.Set("Accept", "application/vnd.github+json") }
	if token := strings.TrimSpace(u.Token); token != "" { req.Header.Set("Authorization", "Bearer "+token) }
}
func (u *Updater) client() *http.Client { if u.Client != nil { return u.Client }; return &http.Client{Timeout:30*time.Second} }
func assetName()(string,error){switch runtime.GOARCH{case "amd64":return "xport-linux-amd64",nil;case "arm64":return "xport-linux-arm64",nil;default:return "",fmt.Errorf("unsupported architecture %s",runtime.GOARCH)}}
func executableVersion(path string)(string,error){ctx,c:=context.WithTimeout(context.Background(),5*time.Second);defer c();out,err:=exec.CommandContext(ctx,path,"version").CombinedOutput();if ctx.Err()!=nil{return "",ctx.Err()};if err!=nil{return "",fmt.Errorf("%w: %s",err,strings.TrimSpace(string(out)))};v:=strings.TrimSpace(strings.SplitN(string(out),"\n",2)[0]);if v==""{return "",errors.New("empty version output")};return v,nil}
func normalize(v string)string{return strings.TrimPrefix(strings.TrimSpace(v),"v")}
// installCandidate holds the old inode under .previous before publishing the
// final executable. The service path always points to a complete binary.
func installCandidate(src, binary, backup string) error {
	parent := filepath.Dir(binary)
	tmp, err := os.MkdirTemp(parent, ".xport-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	candidate := filepath.Join(tmp, "candidate")
	if err := writeCandidate(src, candidate); err != nil {
		return err
	}
	preserved := filepath.Join(tmp, "previous")
	if err := os.Link(binary, preserved); err != nil {
		return fmt.Errorf("preserve current X-port: %w", err)
	}
	if err := os.Rename(preserved, backup); err != nil {
		return fmt.Errorf("publish X-port rollback binary: %w", err)
	}
	if err := syncParent(parent); err != nil {
		return fmt.Errorf("sync X-port rollback binary: %w", err)
	}
	if err := os.Rename(candidate, binary); err != nil {
		return fmt.Errorf("publish candidate X-port: %w", err)
	}
	if err := syncParent(parent); err != nil {
		rollbackErr := os.Rename(backup, binary)
		if rollbackErr == nil {
			rollbackErr = syncParent(parent)
		}
		return errors.Join(fmt.Errorf("sync X-port activation: %w", err), rollbackErr)
	}
	return nil
}

func writeCandidate(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}

func syncParent(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

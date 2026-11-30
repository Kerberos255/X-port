package xray

import (
	"archive/zip"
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

const (
	releasesURL      = "https://api.github.com/repos/XTLS/Xray-core/releases?per_page=10"
	latestReleaseURL = "https://api.github.com/repos/XTLS/Xray-core/releases/latest"
)

type ReleaseAsset struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
}

type Release struct {
	Tag         string         `json:"tag_name"`
	Draft       bool           `json:"draft"`
	Prerelease  bool           `json:"prerelease"`
	PublishedAt time.Time      `json:"published_at"`
	Assets      []ReleaseAsset `json:"assets"`
}

type UpdateInfo struct {
	Current     string    `json:"current"`
	Latest      string    `json:"latest"`
	Available   bool      `json:"available"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"publishedAt"`
	Asset       string    `json:"asset"`
}

type Updater struct {
	BinaryPath       string
	ConfigPath       string
	Service          string
	Client           *http.Client
	ReleasesURL      string
	LatestReleaseURL string
	// BeforeActivation is called once, after staging and before modifying the
	// live core or rules. It is not called for checks or no-op updates.
	BeforeActivation func()
}

func (u *Updater) beforeActivation() {
	if u.Service != "" && u.BeforeActivation != nil {
		u.BeforeActivation()
	}
}

func (u *Updater) Check(ctx context.Context) (UpdateInfo, ReleaseAsset, error) {
	rel, asset, err := u.latest(ctx)
	if err != nil {
		return UpdateInfo{}, ReleaseAsset{}, err
	}
	current := binaryVersion(u.BinaryPath)
	latest := strings.TrimPrefix(rel.Tag, "v")
	available, err := releaseversion.NewerStable(current, latest)
	if err != nil {
		return UpdateInfo{}, ReleaseAsset{}, err
	}
	return UpdateInfo{
		Current:     current,
		Latest:      latest,
		Available:   available,
		Prerelease:  rel.Prerelease,
		PublishedAt: rel.PublishedAt,
		Asset:       asset.Name,
	}, asset, nil
}

var geodataNames = []string{"geoip.dat", "geosite.dat"}

func missingGeodata(assetDir string) ([]string, error) {
	var missing []string
	for _, name := range geodataNames {
		path := filepath.Join(assetDir, name)
		st, err := os.Stat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = append(missing, name)
		case err != nil:
			return nil, fmt.Errorf("inspect %s: %w", path, err)
		case !st.Mode().IsRegular():
			return nil, fmt.Errorf("%s is not a regular file", path)
		case st.Size() == 0:
			missing = append(missing, name)
		}
	}
	return missing, nil
}

// validationAssets exposes the same rules that will be present after the
// update: preserve installed assets (including custom files), use the
// verified archive only for missing or empty built-in GeoData.
func validationAssets(dir, installed, bundled string, missing []string) error {
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(installed)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fallback := make(map[string]bool, len(missing))
	for _, name := range missing {
		fallback[name] = true
	}
	for _, entry := range entries {
		name := entry.Name()
		if !fallback[name] {
			if err := os.Symlink(filepath.Join(installed, name), filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	for _, name := range missing {
		if err := os.Symlink(filepath.Join(bundled, name), filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func validateCoreConfig(binary, config, assets string) error {
	if config == "" {
		return nil
	}
	if _, err := os.Stat(config); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "run", "-test", "-config", config)
	env := cmd.Environ()
	clean := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, "XRAY_LOCATION_ASSET=") && !strings.HasPrefix(kv, "xray.location.asset=") {
			clean = append(clean, kv)
		}
	}
	cmd.Env = append(clean, "XRAY_LOCATION_ASSET="+assets)
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (u *Updater) Update(ctx context.Context) (UpdateInfo, error) {
	return u.UpdateExpected(ctx, "")
}

func (u *Updater) UpdateExpected(ctx context.Context, expected string) (UpdateInfo, error) {
	files, _, err := u.openMaintenance(true)
	if err != nil {
		return UpdateInfo{}, err
	}
	defer files.close()
	info, asset, err := u.Check(ctx)
	if err != nil {
		return UpdateInfo{}, err
	}

	if err := releaseversion.RequireExpected(expected, info.Latest); err != nil {
		return UpdateInfo{}, err
	}

	assetDir, err := filepath.Abs(filepath.Dir(u.BinaryPath))
	if err != nil {
		return UpdateInfo{}, err
	}
	missingGeo, err := missingGeodata(assetDir)
	if err != nil {
		return UpdateInfo{}, err
	}
	if !info.Available && len(missingGeo) == 0 {
		return info, nil
	}
	if asset.Size <= 0 || asset.Size > 128<<20 {
		return UpdateInfo{}, fmt.Errorf("unexpected release asset size %d", asset.Size)
	}

	tmpDir, err := os.MkdirTemp("", "xport-xray-update-*")
	if err != nil {
		return UpdateInfo{}, err
	}
	defer os.RemoveAll(tmpDir)

	zipPath := filepath.Join(tmpDir, "xray.zip")
	if err := u.downloadAsset(ctx, asset, zipPath); err != nil {
		return UpdateInfo{}, err
	}

	candidateDir := filepath.Join(tmpDir, "candidate")
	if err := os.Mkdir(candidateDir, 0700); err != nil {
		return UpdateInfo{}, err
	}
	if err := extractSelected(zipPath, candidateDir); err != nil {
		return UpdateInfo{}, err
	}
	candidate := filepath.Join(candidateDir, "xray")
	if err := os.Chmod(candidate, 0755); err != nil {
		return UpdateInfo{}, err
	}
	if out, err := run(8*time.Second, candidate, "version"); err != nil {
		return UpdateInfo{}, fmt.Errorf("new Xray binary check failed: %v: %s", err, out)
	}

	for _, name := range missingGeo {
		st, err := os.Stat(filepath.Join(candidateDir, name))
		if err != nil || st.Size() == 0 {
			return UpdateInfo{}, fmt.Errorf("%s missing from Xray release", name)
		}
	}
	if info.Available && u.ConfigPath != "" {
		assets := filepath.Join(tmpDir, "validation-assets")
		if err := validationAssets(assets, assetDir, candidateDir, missingGeo); err != nil {
			return UpdateInfo{}, fmt.Errorf("stage Xray validation assets: %w", err)
		}
		if err := validateCoreConfig(candidate, u.ConfigPath, assets); err != nil {
			return UpdateInfo{}, fmt.Errorf("new Xray rejected current config with installed rules: %w", err)
		}
	}
	if err := files.start(); err != nil {
		return UpdateInfo{}, err
	}
	if info.Available {
		u.beforeActivation()
	}
	for _, name := range missingGeo {
		if err := files.replace(filepath.Join(candidateDir, name), filepath.Join(assetDir, name), 0644); err != nil {
			return UpdateInfo{}, files.recover(err, u.Service, false)
		}
	}
	if info.Available {
		if err := files.replace(candidate, u.BinaryPath, 0755); err != nil {
			return UpdateInfo{}, files.recover(err, u.Service, false)
		}
		if u.Service != "" {
			if err := restartAndVerify(u.Service); err != nil {
				if files.backupFor(u.BinaryPath) == "" {
					return UpdateInfo{}, files.recover(fmt.Errorf("Xray start failed; no previous core is available: %w", err), u.Service, false)
				}
				return UpdateInfo{}, files.recover(fmt.Errorf("Xray update failed: %w", err), u.Service, true)
			}
		}
		if err := files.keepPrevious(u.BinaryPath); err != nil {
			return UpdateInfo{}, files.recover(fmt.Errorf("save previous Xray binary: %w", err), u.Service, u.Service != "")
		}
	}
	if err := files.finish(); err != nil {
		return UpdateInfo{}, fmt.Errorf("Xray maintenance commit not confirmed: %w", err)
	}
	info.Current = binaryVersion(u.BinaryPath)
	info.Available = false
	return info, nil
}

func (u *Updater) latest(ctx context.Context) (Release, ReleaseAsset, error) {
	assetName, err := linuxAssetName()
	if err != nil {
		return Release{}, ReleaseAsset{}, err
	}

	endpoint := u.ReleasesURL
	if endpoint == "" {
		endpoint = releasesURL
	}
	var releases []Release
	if err := u.getJSON(ctx, endpoint, &releases); err != nil {
		return Release{}, ReleaseAsset{}, err
	}
	if rel, asset, ok := findStableAsset(releases, assetName); ok {
		return rel, asset, nil
	}

	// Xray sometimes publishes enough prereleases to push the newest stable
	// release beyond the first page. Fall back to GitHub's canonical latest
	// stable endpoint instead of assuming the first page always contains one.
	latestEndpoint := u.LatestReleaseURL
	if latestEndpoint == "" {
		if u.ReleasesURL != "" {
			return Release{}, ReleaseAsset{}, fmt.Errorf("no stable %s asset found", assetName)
		}
		latestEndpoint = latestReleaseURL
	}
	var rel Release
	if err := u.getJSON(ctx, latestEndpoint, &rel); err != nil {
		return Release{}, ReleaseAsset{}, err
	}
	if rel.Draft || rel.Prerelease {
		return Release{}, ReleaseAsset{}, fmt.Errorf("latest release endpoint returned a non-stable release %s", rel.Tag)
	}
	for _, asset := range rel.Assets {
		if asset.Name == assetName {
			return rel, asset, nil
		}
	}
	return Release{}, ReleaseAsset{}, fmt.Errorf("no stable %s asset found", assetName)
}

func findStableAsset(releases []Release, assetName string) (Release, ReleaseAsset, bool) {
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease {
			continue
		}
		for _, asset := range rel.Assets {
			if asset.Name == assetName {
				return rel, asset, true
			}
		}
	}
	return Release{}, ReleaseAsset{}, false
}

func (u *Updater) getJSON(ctx context.Context, endpoint string, dst any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("User-Agent", "X-port/0.1")
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := u.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub releases: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst)
}

func (u *Updater) client() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func linuxAssetName() (string, error) {
	switch runtime.GOARCH {
	case "amd64":
		return "Xray-linux-64.zip", nil
	case "arm64":
		return "Xray-linux-arm64-v8a.zip", nil
	default:
		return "", fmt.Errorf("unsupported architecture %s", runtime.GOARCH)
	}
}

func verifyDigest(digest string, sum []byte) error {
	if !strings.HasPrefix(digest, "sha256:") {
		return errors.New("release asset has no SHA-256 digest")
	}
	want := strings.TrimPrefix(digest, "sha256:")
	if !strings.EqualFold(want, hex.EncodeToString(sum)) {
		return errors.New("Xray release SHA-256 mismatch")
	}
	return nil
}

func extractSelected(zipPath, dest string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()
	wanted := map[string]os.FileMode{"xray": 0755, "geoip.dat": 0644, "geosite.dat": 0644}
	found := false
	for _, z := range r.File {
		name := filepath.Base(z.Name)
		mode, ok := wanted[name]
		if !ok {
			continue
		}
		if z.UncompressedSize64 > 80<<20 {
			return fmt.Errorf("archive entry too large: %s", name)
		}
		rc, err := z.Open()
		if err != nil {
			return err
		}
		dst := filepath.Join(dest, name)
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err == nil {
			_, err = io.Copy(f, io.LimitReader(rc, 80<<20+1))
			_ = f.Close()
		}
		_ = rc.Close()
		if err != nil {
			return err
		}
		if name == "xray" {
			found = true
		}
	}
	if !found {
		return errors.New("xray executable missing from release archive")
	}
	return nil
}

func copyFile(src, dst string, mode os.FileMode) error {
	return copyFileIn(src, dst, mode, filepath.Dir(dst))
}

func copyFileIn(src, dst string, mode os.FileMode, stageDir string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(stageDir, ".xport-install-")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(mode)
	}
	if err == nil {
		err = out.Sync()
	}
	closeErr := out.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return err
	}
	return os.Rename(out.Name(), dst)
}

func binaryVersion(path string) string {
	if path == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	line = strings.TrimPrefix(line, "Xray ")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func normalizeVersion(v string) string {
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

func (u *Updater) downloadAsset(ctx context.Context, asset ReleaseAsset, dst string) error {
	client := u.client()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "X-port/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download Xray asset: HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, 128<<20+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > 128<<20 {
		return errors.New("Xray release exceeds download limit")
	}
	if err := verifyDigest(asset.Digest, h.Sum(nil)); err != nil {
		return err
	}
	return nil
}

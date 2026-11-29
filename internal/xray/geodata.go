package xray

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kerberos255/X-port/internal/releaseversion"
)

type GeodataInfo struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Asset     string `json:"asset"`
}

func (u *Updater) CheckGeodata(ctx context.Context) (GeodataInfo, ReleaseAsset, error) {
	rel, asset, err := u.latest(ctx)
	if err != nil {
		return GeodataInfo{}, ReleaseAsset{}, err
	}
	latest := strings.TrimSpace(rel.Tag)
	current := ""
	if b, err := os.ReadFile(u.geodataMarker()); err == nil {
		current = strings.TrimSpace(string(b))
	}
	available, err := releaseversion.NewerStable(current, latest)
	if err != nil { return GeodataInfo{}, ReleaseAsset{}, err }
	return GeodataInfo{Current: current, Latest: latest, Available: available, Asset: asset.Name}, asset, nil
}

func (u *Updater) UpdateGeodata(ctx context.Context) (GeodataInfo, error) {
	files, _, err := u.openMaintenance(true)
	if err != nil {
		return GeodataInfo{}, err
	}
	defer files.close()
	info, asset, err := u.CheckGeodata(ctx)
	if err != nil {
		return GeodataInfo{}, err
	}
	if !info.Available {
		return info, nil
	}
	if asset.Size <= 0 || asset.Size > 128<<20 {
		return GeodataInfo{}, fmt.Errorf("unexpected release asset size %d", asset.Size)
	}
	tmpDir, err := os.MkdirTemp("", "xport-geodata-update-*")
	if err != nil {
		return GeodataInfo{}, err
	}
	defer os.RemoveAll(tmpDir)
	zipPath := filepath.Join(tmpDir, "xray.zip")
	if err := u.downloadAsset(ctx, asset, zipPath); err != nil {
		return GeodataInfo{}, err
	}
	candidateDir := filepath.Join(tmpDir, "candidate")
	if err := os.Mkdir(candidateDir, 0700); err != nil {
		return GeodataInfo{}, err
	}
	if err := extractSelected(zipPath, candidateDir); err != nil {
		return GeodataInfo{}, err
	}
	for _, name := range geodataNames {
		if st, err := os.Stat(filepath.Join(candidateDir, name)); err != nil || st.Size() == 0 {
			return GeodataInfo{}, fmt.Errorf("%s missing from Xray release", name)
		}
	}

	assetDir := files.assetDir
	// Prepare the version marker before switching any live assets.
	marker := filepath.Join(tmpDir, "geodata-version")
	if err := os.WriteFile(marker, []byte(info.Latest+"\n"), 0644); err != nil {
		return GeodataInfo{}, err
	}
	u.beforeActivation()
	if err := files.start(); err != nil {
		return GeodataInfo{}, err
	}
	for _, name := range geodataNames {
		if err := files.replace(filepath.Join(candidateDir, name), filepath.Join(assetDir, name), 0644); err != nil {
			return GeodataInfo{}, files.recover(err, u.Service, false)
		}
	}
	if u.Service != "" {
		if err := restartAndVerify(u.Service); err != nil {
			return GeodataInfo{}, files.recover(fmt.Errorf("GeoData update failed: %w", err), u.Service, true)
		}
	}
	if err := files.replace(marker, u.geodataMarker(), 0644); err != nil {
		return GeodataInfo{}, files.recover(err, u.Service, u.Service != "")
	}
	if err := files.finish(); err != nil {
		return GeodataInfo{}, fmt.Errorf("Xray maintenance commit not confirmed: %w", err)
	}
	info.Current = info.Latest
	info.Available = false
	return info, nil
}

func (u *Updater) geodataMarker() string {
	return filepath.Join(filepath.Dir(u.BinaryPath), ".xport-geodata-version")
}

func (u *Updater) downloadAsset(ctx context.Context, asset ReleaseAsset, dst string) error {
	client := u.client()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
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

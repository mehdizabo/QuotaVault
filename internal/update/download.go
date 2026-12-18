package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const maxMacAssetSize int64 = 512 * 1024 * 1024

// SelectMacAsset picks the macOS update asset from a release. A .zip is
// preferred over a .dmg; the asset must carry a verifiable SHA-256 digest, a
// sane size and an allowlisted download URL.
func SelectMacAsset(release Release) (Asset, bool) {
	var dmg Asset
	foundDMG := false
	for _, asset := range release.Assets {
		if !isMacAssetCandidate(asset.Name) {
			continue
		}
		if _, valid := ParseSHA256Digest(asset.Digest); !valid {
			continue
		}
		if asset.Size <= 0 || asset.Size > maxMacAssetSize {
			continue
		}
		if !securityURLAllowed(asset.BrowserDownloadURL) {
			continue
		}
		if strings.HasSuffix(strings.ToLower(asset.Name), ".zip") {
			return asset, true
		}
		if !foundDMG {
			dmg = asset
			foundDMG = true
		}
	}
	if foundDMG {
		return dmg, true
	}
	return Asset{}, false
}

// DownloadRelease downloads and verifies a macOS update asset into destDir.
// When destDir is empty the file lands in ~/Downloads. It returns the final
// path only after the SHA-256 digest matches the release digest.
func DownloadRelease(ctx context.Context, client *http.Client, asset Asset, destDir string, report func(Progress)) (string, error) {
	expected, err := validateMacAsset(asset)
	if err != nil {
		return "", err
	}
	if destDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate home directory: %w", err)
		}
		destDir = filepath.Join(home, "Downloads")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", fmt.Errorf("create download directory: %w", err)
	}
	temporary, err := os.CreateTemp(destDir, ".quotavault-download-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create update download: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		_ = os.Remove(temporaryPath)
	}()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.BrowserDownloadURL, nil)
	if err != nil {
		return "", fmt.Errorf("create update download request: %w", err)
	}
	request.Header.Set("Accept", "application/octet-stream")
	request.Header.Set("User-Agent", "QuotaVault")
	response, err := updateHTTPClient(client).Do(request)
	if err != nil {
		return "", fmt.Errorf("download update: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("update download returned HTTP %d", response.StatusCode)
	}
	if response.ContentLength != asset.Size {
		return "", fmt.Errorf("update download length %d does not match asset size %d", response.ContentLength, asset.Size)
	}

	reportProgress(report, Progress{Stage: StageDownloading, Percent: 0})
	writer := &downloadProgressWriter{writer: temporary, size: asset.Size, report: report, lastPercent: -1}
	maximum := asset.Size + 64*1024
	written, err := io.Copy(writer, io.LimitReader(response.Body, maximum+1))
	if err != nil {
		return "", fmt.Errorf("write update download: %w", err)
	}
	if written != asset.Size {
		return "", fmt.Errorf("received %d update bytes, expected %d", written, asset.Size)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("close update download: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	reportProgress(report, Progress{Stage: StageVerifying, Percent: 100})
	if err := verifyDownloadedHash(temporaryPath, expected); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	finalPath := filepath.Join(destDir, asset.Name)
	if err := os.Remove(finalPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("replace previous update: %w", err)
	}
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		return "", fmt.Errorf("finalize update download: %w", err)
	}
	return finalPath, nil
}

func validateMacAsset(asset Asset) (string, error) {
	if !isSafeMacAssetName(asset.Name) {
		return "", errors.New("release asset is not a macOS archive")
	}
	expected, valid := ParseSHA256Digest(asset.Digest)
	if !valid {
		return "", errors.New("release asset has no valid SHA-256 digest")
	}
	if asset.Size <= 0 {
		return "", errors.New("release asset size is invalid")
	}
	if asset.Size > maxMacAssetSize {
		return "", fmt.Errorf("release asset size exceeds %d bytes", maxMacAssetSize)
	}
	if !securityURLAllowed(asset.BrowserDownloadURL) {
		return "", errors.New("release asset URL is not allowed")
	}
	return expected, nil
}

func isSafeMacAssetName(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
		return false
	}
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".dmg")
}

func isMacAssetCandidate(name string) bool {
	if !isSafeMacAssetName(name) {
		return false
	}
	lower := strings.ToLower(name)
	if !strings.Contains(lower, "quotavault") {
		return false
	}
	return strings.Contains(lower, "macos") || strings.Contains(lower, "mac")
}

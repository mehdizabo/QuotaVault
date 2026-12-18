package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const allowedMacAssetURL = "https://github.com/mehdizabo/QuotaVault/releases/download/v1.1.0/"

func TestSelectMacAsset(t *testing.T) {
	validDigest := "sha256:" + strings.Repeat("a", 64)
	zipAsset := Asset{
		Name:               "QuotaVault-v1.1.0-macos.zip",
		BrowserDownloadURL: allowedMacAssetURL + "QuotaVault-v1.1.0-macos.zip",
		Digest:             validDigest,
		Size:               1024,
	}
	dmgAsset := Asset{
		Name:               "QuotaVault-v1.1.0-macos.dmg",
		BrowserDownloadURL: allowedMacAssetURL + "QuotaVault-v1.1.0-macos.dmg",
		Digest:             validDigest,
		Size:               2048,
	}

	t.Run("valid zip", func(t *testing.T) {
		got, ok := SelectMacAsset(Release{Assets: []Asset{zipAsset}})
		if !ok || got.Name != zipAsset.Name {
			t.Fatalf("selection = %+v, %v", got, ok)
		}
	})

	t.Run("dmg fallback", func(t *testing.T) {
		got, ok := SelectMacAsset(Release{Assets: []Asset{dmgAsset}})
		if !ok || got.Name != dmgAsset.Name {
			t.Fatalf("selection = %+v, %v", got, ok)
		}
	})

	t.Run("zip preferred over dmg", func(t *testing.T) {
		got, ok := SelectMacAsset(Release{Assets: []Asset{dmgAsset, zipAsset}})
		if !ok || got.Name != zipAsset.Name {
			t.Fatalf("selection = %+v, %v", got, ok)
		}
	})

	t.Run("missing digest", func(t *testing.T) {
		asset := zipAsset
		asset.Digest = ""
		if _, ok := SelectMacAsset(Release{Assets: []Asset{asset}}); ok {
			t.Fatal("asset without digest was selected")
		}
	})

	t.Run("non mac name", func(t *testing.T) {
		asset := zipAsset
		asset.Name = "QuotaVault-v1.1.0-windows.zip"
		if _, ok := SelectMacAsset(Release{Assets: []Asset{asset}}); ok {
			t.Fatal("non-mac asset was selected")
		}
	})

	t.Run("unsafe name", func(t *testing.T) {
		asset := zipAsset
		asset.Name = "../QuotaVault-macos.zip"
		if _, ok := SelectMacAsset(Release{Assets: []Asset{asset}}); ok {
			t.Fatal("path-traversal asset was selected")
		}
	})

	t.Run("invalid size", func(t *testing.T) {
		asset := zipAsset
		asset.Size = maxMacAssetSize + 1
		if _, ok := SelectMacAsset(Release{Assets: []Asset{asset}}); ok {
			t.Fatal("oversized asset was selected")
		}
	})

	t.Run("disallowed url", func(t *testing.T) {
		asset := zipAsset
		asset.BrowserDownloadURL = "http://127.0.0.1/QuotaVault-macos.zip"
		if _, ok := SelectMacAsset(Release{Assets: []Asset{asset}}); ok {
			t.Fatal("asset with a disallowed URL was selected")
		}
	})
}

func macAssetForPayload(name string, payload []byte) Asset {
	digest := sha256.Sum256(payload)
	return Asset{
		Name:               name,
		BrowserDownloadURL: allowedMacAssetURL + name,
		Digest:             "sha256:" + hex.EncodeToString(digest[:]),
		Size:               int64(len(payload)),
	}
}

func downloadResponse(request *http.Request, status int, payload []byte, contentLength int64) *http.Response {
	return &http.Response{
		StatusCode:    status,
		Body:          io.NopCloser(bytes.NewReader(payload)),
		ContentLength: contentLength,
		Header:        make(http.Header),
		Request:       request,
	}
}

func TestDownloadReleaseWritesVerifiedFile(t *testing.T) {
	payload := []byte("fake verified macOS update archive")
	name := "QuotaVault-v1.1.0-macos.zip"
	asset := macAssetForPayload(name, payload)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "" {
			t.Fatal("download request carried Authorization")
		}
		if request.Header.Get("User-Agent") != "QuotaVault" {
			t.Fatalf("user agent = %q", request.Header.Get("User-Agent"))
		}
		return downloadResponse(request, http.StatusOK, payload, asset.Size), nil
	})}
	directory := t.TempDir()
	// A previous download in the same folder must be replaced.
	previous := filepath.Join(directory, name)
	if err := os.WriteFile(previous, []byte("stale update"), 0o600); err != nil {
		t.Fatal(err)
	}

	var progress []Progress
	path, err := DownloadRelease(context.Background(), client, asset, directory, func(p Progress) {
		progress = append(progress, p)
	})
	if err != nil {
		t.Fatalf("DownloadRelease error = %v", err)
	}
	if path != filepath.Join(directory, name) {
		t.Fatalf("path = %q, want %q", path, previous)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(content, payload) {
		t.Fatalf("downloaded content = %q, want %q", content, payload)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Fatalf("directory entries = %v, want only %s", entries, name)
	}
	sawDownloading := false
	sawVerifying := false
	sawProgress := false
	for _, p := range progress {
		switch p.Stage {
		case StageDownloading:
			sawDownloading = true
			if p.Percent > 0 {
				sawProgress = true
			}
		case StageVerifying:
			sawVerifying = true
		}
	}
	if !sawDownloading || !sawProgress || !sawVerifying {
		t.Fatalf("progress = %+v", progress)
	}
}

func TestDownloadReleaseDefaultsToDownloads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	payload := []byte("macOS archive")
	name := "QuotaVault-v1.1.0-macos.dmg"
	asset := macAssetForPayload(name, payload)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return downloadResponse(request, http.StatusOK, payload, asset.Size), nil
	})}
	path, err := DownloadRelease(context.Background(), client, asset, "", nil)
	if err != nil {
		t.Fatalf("DownloadRelease error = %v", err)
	}
	want := filepath.Join(home, "Downloads", name)
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}
}

func TestDownloadReleaseHashMismatchCleansUp(t *testing.T) {
	payload := []byte("tampered archive")
	asset := macAssetForPayload("QuotaVault-v1.1.0-macos.zip", payload)
	asset.Digest = "sha256:" + strings.Repeat("0", sha256.Size*2)
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return downloadResponse(request, http.StatusOK, payload, asset.Size), nil
	})}
	directory := t.TempDir()
	if _, err := DownloadRelease(context.Background(), client, asset, directory, nil); !errors.Is(err, ErrHashMismatch) {
		t.Fatalf("error = %v, want ErrHashMismatch", err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("hash mismatch left files: %v", entries)
	}
}

func TestDownloadReleaseFailuresCleanUp(t *testing.T) {
	payload := []byte("macOS archive payload")
	asset := macAssetForPayload("QuotaVault-v1.1.0-macos.zip", payload)

	tests := []struct {
		name    string
		status  int
		length  int64
		body    []byte
		wantErr string
	}{
		{name: "non-200", status: http.StatusNotFound, length: asset.Size, body: payload, wantErr: "HTTP 404"},
		{name: "size mismatch", status: http.StatusOK, length: asset.Size + 10, body: payload, wantErr: "does not match asset size"},
		{name: "short body", status: http.StatusOK, length: asset.Size, body: payload[:4], wantErr: "received 4 update bytes"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				return downloadResponse(request, test.status, test.body, test.length), nil
			})}
			directory := t.TempDir()
			_, err := DownloadRelease(context.Background(), client, asset, directory, nil)
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, test.wantErr)
			}
			entries, readErr := os.ReadDir(directory)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Fatalf("failed download left files: %v", entries)
			}
		})
	}
}

func TestDownloadReleaseRejectsUnsafeAssetsBeforeNetwork(t *testing.T) {
	payload := []byte("macOS archive payload")
	base := macAssetForPayload("QuotaVault-v1.1.0-macos.zip", payload)

	tests := []struct {
		name   string
		mutate func(*Asset)
	}{
		{name: "traversal name", mutate: func(a *Asset) { a.Name = "../QuotaVault-macos.zip" }},
		{name: "wrong extension", mutate: func(a *Asset) { a.Name = "QuotaVault-macos.exe" }},
		{name: "missing digest", mutate: func(a *Asset) { a.Digest = "" }},
		{name: "zero size", mutate: func(a *Asset) { a.Size = 0 }},
		{name: "oversized", mutate: func(a *Asset) { a.Size = maxMacAssetSize + 1 }},
		{name: "disallowed url", mutate: func(a *Asset) { a.BrowserDownloadURL = "http://127.0.0.1/QuotaVault-macos.zip" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			asset := base
			test.mutate(&asset)
			called := false
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				called = true
				return downloadResponse(request, http.StatusOK, payload, asset.Size), nil
			})}
			directory := t.TempDir()
			if _, err := DownloadRelease(context.Background(), client, asset, directory, nil); err == nil {
				t.Fatal("unsafe asset was accepted")
			}
			if called {
				t.Fatal("network was contacted for an unsafe asset")
			}
			entries, err := os.ReadDir(directory)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("unsafe download left files: %v", entries)
			}
		})
	}
}

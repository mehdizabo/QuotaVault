package update

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/security"
)

// testdata/latest-release.json is a verbatim capture of the GitHub API response
// for the published v0.7.10 release. It guards the parser against the real
// payload shape rather than a hand-written mock: field names, the "sha256:"
// digest format, and asset naming all come from GitHub itself. Refresh it with
//
//	gh api repos/mehdizabo/QuotaVault/releases/latest > testdata/latest-release.json
func loadLiveRelease(t *testing.T) Release {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "latest-release.json"))
	if err != nil {
		t.Fatalf("read live release fixture: %v", err)
	}
	var release Release
	if err := security.DecodeJSONLimited(bytes.NewReader(raw), security.DefaultMaxJSONSize, &release); err != nil {
		t.Fatalf("decode live release fixture: %v", err)
	}
	return release
}

func TestLiveReleasePayloadParses(t *testing.T) {
	release := loadLiveRelease(t)
	if _, ok := parseVersion(release.TagName); !ok {
		t.Fatalf("live tag %q did not parse as a version", release.TagName)
	}
	if release.Draft || release.Prerelease {
		t.Fatalf("published release reported draft=%v prerelease=%v", release.Draft, release.Prerelease)
	}
	if !security.IsAllowedExternalURL(release.HTMLURL) {
		t.Fatalf("release page URL %q is not an allowed external URL", release.HTMLURL)
	}
	if len(release.Assets) == 0 {
		t.Fatal("live release carried no assets")
	}
}

func TestLiveReleaseAssetsAreMacVerifiable(t *testing.T) {
	release := loadLiveRelease(t)

	if asset, ok := SelectMacAsset(release); ok {
		if asset.Size <= 0 {
			t.Fatalf("selected asset size=%d", asset.Size)
		}
		if !security.IsAllowedUpdateURL(asset.BrowserDownloadURL) {
			t.Fatalf("download URL %q is not an allowed update URL", asset.BrowserDownloadURL)
		}
		digest, valid := ParseSHA256Digest(asset.Digest)
		if !valid {
			t.Fatalf("live asset digest %q did not parse", asset.Digest)
		}
		if len(digest) != 64 {
			t.Fatalf("parsed digest length=%d", len(digest))
		}
		return
	}

	// The captured payload predates the macOS release, so it only carries
	// Windows assets: none of them may ever be offered to the macOS updater.
	for _, asset := range release.Assets {
		if isMacAssetCandidate(asset.Name) {
			t.Fatalf("macOS-shaped asset %q was not selected", asset.Name)
		}
	}
}

func TestLiveReleaseDrivesCheckerDecisions(t *testing.T) {
	release := loadLiveRelease(t)
	fetcher := fakeReleaseFetcher{release: release}
	live, ok := parseVersion(release.TagName)
	if !ok {
		t.Fatalf("live tag %q did not parse", release.TagName)
	}
	format := func(v [3]int) string {
		return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
	}

	// The live patch number is >= 10, so a current version one patch behind is
	// the case a lexicographic comparison gets wrong (0.7.9 vs 0.7.10).
	if live[2] < 10 {
		t.Skipf("live version %s no longer exercises the two-digit patch case", format(live))
	}
	behind := live
	behind[2]--
	ahead := live
	ahead[1]++

	tests := []struct {
		current string
		want    CheckStatus
	}{
		{format(behind), CheckAvailable},
		{format(live), CheckUpToDate},
		{format(ahead), CheckUpToDate},
	}
	for _, test := range tests {
		result := Checker{Fetcher: fetcher, CurrentVersion: test.current}.Check(t.Context())
		if result.Status != test.want {
			t.Fatalf("current=%s live=%s status=%v, want %v", test.current, format(live), result.Status, test.want)
		}
	}
}

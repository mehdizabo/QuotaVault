package update

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeReleaseFetcher struct {
	release Release
	err     error
}

func (f fakeReleaseFetcher) Latest(context.Context) (Release, error) {
	return f.release, f.err
}

func TestVersionComparison(t *testing.T) {
	tests := []struct {
		candidate string
		current   string
		newer     bool
		valid     bool
	}{
		{"0.7.10", "0.7.9", true, true},
		{"0.8.0", "0.7.10", true, true},
		{"0.7.10", "0.7.10", false, true},
		{"v0.7.10", "0.7.9", true, true},
		{"0.7.x", "0.7.9", false, false},
		{"0.7", "0.7.9", false, false},
	}
	for _, test := range tests {
		newer, valid := versionIsNewer(test.candidate, test.current)
		if newer != test.newer || valid != test.valid {
			t.Errorf("versionIsNewer(%q, %q) = %v, %v; want %v, %v", test.candidate, test.current, newer, valid, test.newer, test.valid)
		}
	}
	checker := Checker{
		Fetcher:        fakeReleaseFetcher{release: Release{TagName: "v0.7.10"}},
		CurrentVersion: "0.7.9",
	}
	if result := checker.Check(context.Background()); result.Status != CheckAvailable {
		t.Fatalf("injected release fetcher status = %v, want available", result.Status)
	}
}

func TestDigestParsing(t *testing.T) {
	valid := strings.Repeat("aB", 32)
	if got, ok := ParseSHA256Digest("SHA256:" + valid); !ok || got != strings.ToLower(valid) {
		t.Fatalf("valid digest = %q, %v", got, ok)
	}
	for _, digest := range []string{
		"md5:" + strings.Repeat("a", 64),
		"sha256:" + strings.Repeat("a", 63),
		"sha256:" + strings.Repeat("z", 64),
	} {
		if _, ok := ParseSHA256Digest(digest); ok {
			t.Errorf("invalid digest accepted: %q", digest)
		}
	}
}

func TestAssetSelection(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	setup := Asset{Name: "QuotaVault-0.7.10-win-x64-Setup.exe", Digest: digest}
	portable := Asset{Name: "QuotaVault-0.7.10-win-x64-Portable.exe", Digest: digest}
	if got, ok := SelectInstallAsset(Release{Assets: []Asset{portable, setup}}); !ok || got.Name != setup.Name {
		t.Fatalf("setup selection = %+v, %v", got, ok)
	}
	portableOnly := Release{Assets: []Asset{portable}}
	if _, ok := SelectInstallAsset(portableOnly); ok || !HasPortableAsset(portableOnly) {
		t.Fatal("portable-only release was selected for automatic installation")
	}
	setup.Digest = ""
	if _, ok := SelectInstallAsset(Release{Assets: []Asset{setup}}); ok {
		t.Fatal("digest-less setup was selected for automatic installation")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestCheckFailuresAreUnavailable(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		err    error
	}{
		{name: "404", status: http.StatusNotFound},
		{name: "403", status: http.StatusForbidden},
		{name: "timeout", err: context.DeadlineExceeded},
		{name: "invalid JSON", status: http.StatusOK, body: "{not-json"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if request.Header.Get("Authorization") != "" {
					t.Fatal("update request carried Authorization")
				}
				if request.Header.Get("Accept") != "application/vnd.github+json" || request.Header.Get("User-Agent") != "QuotaVault/0.7.9" {
					t.Fatalf("unexpected update headers: %v", request.Header)
				}
				if test.err != nil {
					return nil, test.err
				}
				return &http.Response{
					StatusCode: test.status,
					Body:       io.NopCloser(strings.NewReader(test.body)),
					Header:     make(http.Header),
					Request:    request,
				}, nil
			})}
			checker := Checker{Fetcher: NewHTTPReleaseFetcher("0.7.9", client), CurrentVersion: "0.7.9"}
			if result := checker.Check(context.Background()); result.Status != CheckUnavailable {
				t.Fatalf("failure status = %v, want unavailable", result.Status)
			}
		})
	}
}

type fakeInstallRunner struct {
	calls int
}

func (f *fakeInstallRunner) Install(context.Context, Asset, func(Progress)) error {
	f.calls++
	return nil
}

func TestPortableFlowOpensReleasePageWithoutInstalling(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	release := Release{
		HTMLURL: "https://github.com/mehdizabo/QuotaVault/releases/tag/v0.7.10",
		Assets: []Asset{{
			Name:   "QuotaVault-0.7.10-win-x64-Setup.exe",
			Digest: digest,
		}},
	}
	runner := &fakeInstallRunner{}
	opened := ""
	flow := Flow{
		Portable:  true,
		Installer: runner,
		OpenRelease: func(raw string) error {
			opened = raw
			return nil
		},
	}
	result, err := flow.Apply(context.Background(), release, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result != ReleasePageOpened || runner.calls != 0 || opened != release.HTMLURL {
		t.Fatalf("portable result=%v installer calls=%d opened=%q", result, runner.calls, opened)
	}
}

//go:build windows

package webview

import "testing"

// fetchScript is part of the Windows session implementation.
func TestFetchScriptTargetsTheRequestedURL(t *testing.T) {
	script := fetchScript("https://claude.ai/api/organizations")
	for _, want := range []string{"https://claude.ai/api/organizations", "credentials", "postMessage", "status:r.status", `cf:r.headers.get("cf-mitigated")||""`, "value:t"} {
		if !contains(script, want) {
			t.Fatalf("fetch script missing %q", want)
		}
	}
}

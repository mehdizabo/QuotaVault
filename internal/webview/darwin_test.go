//go:build darwin

package webview

import (
	"context"
	"strings"
	"testing"
)

func TestDetectRuntimeDarwin(t *testing.T) {
	got := DetectRuntime()
	if !got.Present {
		t.Fatalf("DetectRuntime() = %+v, want Present=true on macOS", got)
	}
	if !strings.Contains(got.Version, "WKWebView") {
		t.Fatalf("DetectRuntime().Version = %q, want WKWebView prefix", got.Version)
	}
}

func TestProfileUUIDIsDeterministicAndDistinct(t *testing.T) {
	a1 := profileUUID("/tmp/quotavault/webview")
	a2 := profileUUID("/tmp/quotavault/webview/")
	b := profileUUID("/tmp/quotavault/webview-claude-3")
	c := profileUUID("/tmp/quotavault/webview-opendesign")
	if a1 != a2 {
		t.Fatalf("cleaned paths produced different UUIDs: %q vs %q", a1, a2)
	}
	if a1 == b || a1 == c || b == c {
		t.Fatalf("distinct profiles collided: a=%q b=%q c=%q", a1, b, c)
	}
	if len(a1) != 36 || a1[14] != '5' {
		t.Fatalf("profileUUID(%q) does not look like RFC 4122 UUIDv5", a1)
	}
}

func TestFetchScriptDarwinIncludesHeadersAndBridge(t *testing.T) {
	script := fetchScriptDarwin(FetchRequest{
		URL:     "https://amr-api.open-design.ai/api/v1/workspaces/ws_1/billing/snapshot",
		Headers: map[string]string{"x-vela-workspace-id": "ws_1"},
	})
	for _, want := range []string{
		`"https://amr-api.open-design.ai/api/v1/workspaces/ws_1/billing/snapshot"`,
		`"Accept":"application/json"`,
		`"x-vela-workspace-id":"ws_1"`,
		`window.webkit.messageHandlers.quotavault.postMessage`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("fetchScriptDarwin missing %s in %s", want, script)
		}
	}
}

func TestFetchRequestsRejectsDisallowedOriginAndURL(t *testing.T) {
	session := NewSession(t.TempDir())
	if _, err := session.FetchRequests(context.Background(), FetchOptions{StartURL: "https://evil.invalid/"}, func(i int, _ string) (FetchRequest, bool) {
		if i == 0 {
			return FetchRequest{URL: "https://amr-api.open-design.ai/api/v1/workspaces"}, true
		}
		return FetchRequest{}, false
	}); err == nil {
		t.Fatal("expected disallowed StartURL to be rejected")
	}
	if _, err := session.FetchRequests(context.Background(), FetchOptions{StartURL: "https://open-design.ai/cloud/"}, func(i int, _ string) (FetchRequest, bool) {
		if i == 0 {
			return FetchRequest{URL: "https://evil.invalid/api"}, true
		}
		return FetchRequest{}, false
	}); err == nil {
		t.Fatal("expected disallowed fetch URL to be rejected")
	}
}

package webview

import "testing"

func TestOnlyWellFormedMessagesAreAccepted(t *testing.T) {
	if url, ok := decodeURLMessage(`{"kind":"url","value":"https://claude.ai/login"}`); !ok || url != "https://claude.ai/login" {
		t.Fatalf("url message = %q ok=%t", url, ok)
	}
	// The page can post anything; nothing is trusted by shape alone.
	for _, raw := range []string{"", "not json", `{"kind":"url"}`, `{"kind":"body","value":"x"}`, `["url"]`} {
		if _, ok := decodeURLMessage(raw); ok {
			t.Fatalf("accepted a bad url message: %q", raw)
		}
	}
	kind, value, ok := decodeResultMessage(`{"kind":"body","value":"{}"}`)
	if !ok || kind != "body" || value.Body != "{}" || value.Status != 0 || value.CF != "" {
		t.Fatalf("result message = %q/%+v ok=%t", kind, value, ok)
	}
	if _, _, ok := decodeResultMessage(`{"kind":"url","value":"x"}`); ok {
		t.Fatal("a url message was accepted as a fetch result")
	}
}

func TestFetchMessagePreservesHTTPMetadata(t *testing.T) {
	kind, result, ok := decodeResultMessage(`{"kind":"body","status":403,"cf":"challenge","value":"<html>challenge</html>"}`)
	if !ok || kind != "body" || result.Status != 403 || result.CF != "challenge" || result.Body != "<html>challenge</html>" {
		t.Fatal("HTTP metadata was not preserved")
	}
	for _, raw := range []string{`{"kind":"body","status":"403","value":"x"}`, `{"kind":"body","cf":42}`, `[]`, `broken`} {
		if _, _, ok := decodeResultMessage(raw); ok {
			t.Fatal("malformed result was accepted")
		}
	}
	kind, result, ok = decodeResultMessage(`{"kind":"error","value":"network failed"}`)
	if !ok || kind != "error" || result.Body != "network failed" || result.Status != 0 {
		t.Fatal("legacy script-error message changed")
	}
}

func TestOriginIsReducedForTheHiddenWindow(t *testing.T) {
	if got := originOf("https://claude.ai/api/organizations"); got != "https://claude.ai/" {
		t.Fatalf("origin = %q", got)
	}
}

// Only the signed-in application counts, so a redirect that merely passes
// through the host does not end the sign-in window early.
func TestSignedInDetectionIsConservative(t *testing.T) {
	for _, raw := range []string{"https://claude.ai/", "https://claude.ai/new", "https://claude.ai/chat/abc"} {
		if !SignedInAt(raw) {
			t.Fatalf("signed-in page not detected: %s", raw)
		}
	}
	for _, raw := range []string{"https://claude.ai/login", "https://auth.anthropic.com/oauth", "https://claude.ai/magic-link", "https://evil.invalid/"} {
		if SignedInAt(raw) {
			t.Fatalf("wrongly treated as signed in: %s", raw)
		}
	}
}

func TestOpenDesignSignedInDetectionIsConservative(t *testing.T) {
	for _, raw := range []string{
		"https://open-design.ai/cloud/dashboard",
		"https://open-design.ai/cloud/dashboard?workspaceId=ws_1",
		"https://open-design.ai/cloud/wallet",
		"https://open-design.ai/cloud/api-keys",
		"https://open-design.ai/cloud/usage-records",
	} {
		if !OpenDesignSignedInAt(raw) {
			t.Fatalf("signed-in OpenDesign page not detected: %s", raw)
		}
	}
	for _, raw := range []string{
		"https://open-design.ai/",
		"https://open-design.ai/cloud",
		"https://open-design.ai/cloud/login",
		"https://open-design.ai/cloud/auth/callback",
		"https://accounts.google.com/o/oauth2/v2/auth",
		"https://evil.invalid/cloud/dashboard",
	} {
		if OpenDesignSignedInAt(raw) {
			t.Fatalf("wrongly treated as OpenDesign signed in: %s", raw)
		}
	}
}

func TestMergedFetchHeadersAlwaysIncludesAccept(t *testing.T) {
	got := mergedFetchHeaders(map[string]string{"x-vela-workspace-id": "ws_123"})
	if !contains(got, `"Accept":"application/json"`) || !contains(got, `"x-vela-workspace-id":"ws_123"`) {
		t.Fatalf("mergedFetchHeaders = %s", got)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

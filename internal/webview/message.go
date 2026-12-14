package webview

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/security"
)

// IsAllowedNavigation gates where the sign-in window may go. It delegates to
// the security package so the allowlist has one home.
func IsAllowedNavigation(raw string) bool { return security.IsAllowedAuthWebNavigationURL(raw) }

// IsAllowedFetch gates the in-session request. It is deliberately narrower
// than navigation: this is the call that carries the session.
func IsAllowedFetch(raw string) bool { return security.IsAllowedAuthWebFetchURL(raw) }

type webMessage struct {
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Status int    `json:"status"`
	CF     string `json:"cf"`
}

// FetchResult preserves HTTP metadata so callers can distinguish an expired
// session from a transient service failure without logging response bodies.
// Status zero denotes a legacy message with no HTTP metadata.
type FetchResult struct {
	Body   string
	Status int
	CF     string
}

// FetchRequest describes one credentialed GET executed inside the embedded
// browser, optionally carrying extra request headers (for example a workspace
// scope header).
type FetchRequest struct {
	URL     string
	Headers map[string]string
}

// FetchOptions configures the hidden page context used to execute a fetch chain.
type FetchOptions struct {
	// StartURL overrides the initial origin page loaded before the first fetch.
	// Useful when the API lives on a sibling subdomain whose CORS policy expects
	// the main web app origin (for example open-design.ai -> amr-api.open-design.ai).
	StartURL string
}

// nextRequest asks the caller for the address to request after a response and
// reports whether it may be requested at all.
func nextRequest(next func(index int, previous string) (string, bool), index int, previous string) (address string, more, allowed bool) {
	if next == nil {
		return "", false, false
	}
	address, more = next(index, previous)
	if !more {
		return "", false, false
	}
	return address, true, IsAllowedFetch(address)
}

// nextFetchRequest asks a structured chain for the next request and checks its
// URL against the exact-host fetch allowlist.
func nextFetchRequest(next func(index int, previous string) (FetchRequest, bool), index int, previous string) (req FetchRequest, more, allowed bool) {
	if next == nil {
		return FetchRequest{}, false, false
	}
	req, more = next(index, previous)
	if !more {
		return FetchRequest{}, false, false
	}
	return req, true, IsAllowedFetch(req.URL)
}

// mergedFetchHeaders builds the JSON headers object for an in-page fetch call,
// always preserving Accept: application/json.
func mergedFetchHeaders(extra map[string]string) string {
	headers := map[string]string{"Accept": "application/json"}
	for key, value := range extra {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		headers[key] = value
	}
	encoded, _ := json.Marshal(headers)
	return string(encoded)
}

// decodeURLMessage extracts a navigation report. Anything else is ignored:
// the page can post arbitrary messages, so nothing is trusted by shape alone.
func decodeURLMessage(raw string) (string, bool) {
	var message webMessage
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		return "", false
	}
	if message.Kind != "url" || message.Value == "" {
		return "", false
	}
	return message.Value, true
}

// decodeResultMessage extracts a fetch outcome.
func decodeResultMessage(raw string) (kind string, result FetchResult, ok bool) {
	var message webMessage
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		return "", FetchResult{}, false
	}
	switch message.Kind {
	case "body", "error":
		return message.Kind, FetchResult{Body: message.Value, Status: message.Status, CF: message.CF}, true
	}
	return "", FetchResult{}, false
}

// originOf reduces a request address to its scheme and host, which is the page
// the hidden window loads before running a same-origin request.
func originOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return raw
	}
	return parsed.Scheme + "://" + parsed.Host + "/"
}

// A sign-in window that ends without reaching a signed-in page reports one of
// these, so the caller can tell a closed window from a blocked navigation.
var (
	ErrSignInCancelled = errors.New("sign-in was cancelled")
	ErrSignInBlocked   = errors.New("sign-in left the allowed sites")
)

// SignedInAt reports whether a URL looks like the signed-in application rather
// than the login flow. It is deliberately conservative: only a known
// application path counts, so a redirect that merely passes through the host
// does not end the sign-in window early.
func SignedInAt(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	path := strings.TrimSuffix(parsed.Path, "/")
	if host != "claude.ai" && host != "www.claude.ai" {
		return false
	}
	switch {
	case path == "", path == "/new", path == "/chats", path == "/recents":
		return true
	case strings.HasPrefix(path, "/chat/"), strings.HasPrefix(path, "/project"):
		return true
	}
	return false
}

// OpenDesignSignedInAt reports whether a URL looks like the signed-in
// OpenDesign Cloud console rather than the login or OAuth redirect flow.
func OpenDesignSignedInAt(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "open-design.ai" && host != "www.open-design.ai" {
		return false
	}
	path := strings.TrimSuffix(strings.ToLower(parsed.Path), "/")
	for _, prefix := range []string{
		"/cloud/dashboard",
		"/cloud/wallet",
		"/cloud/api-keys",
		"/cloud/usage-records",
		"/cloud/billing-records",
		"/cloud/members",
		"/cloud/workspace-settings",
		"/cloud/models-pricing",
		"/cloud/usage-guide",
	} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func sleepShort() { time.Sleep(25 * time.Millisecond) }
func sleepLong()  { time.Sleep(400 * time.Millisecond) }

// Package webview hosts QuotaVault's embedded browser auth infrastructure.
//
// The visible sign-in surface and the hidden usage fetch both run inside the
// platform's embedded webview (WKWebView on macOS) so the browser session —
// cookies included — stays owned by the OS. QuotaVault never reads the cookie
// store: the session lives only in the webview's per-profile data folder, and
// account responses are never logged.
//
// This file is platform-agnostic. The macOS implementation lives in
// runtime_darwin.go and session_darwin.go; other platforms get inert stubs so
// the desktop entry point keeps building.
package webview

// Availability reports whether the embedded browser can run on this machine.
// It is a value, not a live handle, so callers can decide up front whether to
// offer the Auth connection method or fall back to CLI-only quietly.
type Availability struct {
	// Present is true when the embedded webview is available.
	Present bool
	// Version is the detected runtime version string, empty when absent.
	Version string
}

// DefaultUserDataDir is the per-user folder the embedded webview keeps the
// browser session in. It sits beside the diagnostics logs, never inside the
// repo or settings.
const DefaultUserDataDir = "webview"

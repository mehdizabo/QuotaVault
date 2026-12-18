//go:build darwin

package webview

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit -framework Foundation

#include <stdlib.h>
#include "webview_darwin.h"
*/
import "C"

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/mehdizabo/QuotaVault/internal/security"
)

// Session runs QuotaVault's visible sign-in and hidden usage fetches inside
// macOS WKWebView windows backed by a persistent, per-profile WKWebsiteDataStore.
type Session struct {
	userDataDir string
	mu          sync.Mutex
}

// NewSession creates a session scoped to userDataDir. Each distinct directory
// maps deterministically to its own persistent WKWebsiteDataStore UUID so
// multiple accounts remain signed in independently.
func NewSession(userDataDir string) *Session {
	return &Session{userDataDir: userDataDir}
}

// Close satisfies the cross-platform Session contract. Windows are torn down
// at the end of every SignIn or Fetch call.
func (*Session) Close() error { return nil }

// darwinNSUUIDNamespace is a fixed RFC 4122 UUIDv5 namespace for QuotaVault
// WKWebsiteDataStore profile identifiers.
var darwinNSUUIDNamespace = [16]byte{
	0x6b, 0xa7, 0xb8, 0x10, 0x9d, 0xad, 0x11, 0xd1,
	0x80, 0xb4, 0x00, 0xc0, 0x4f, 0xd4, 0x30, 0xc8,
}

// profileUUID derives a deterministic RFC 4122 version-5 UUID string from
// userDataDir so WebKit persists cookies per account slot across launches.
func profileUUID(userDataDir string) string {
	clean := filepath.Clean(userDataDir)
	h := sha1.New()
	h.Write(darwinNSUUIDNamespace[:])
	h.Write([]byte("quotavault:webview:" + clean))
	sum := h.Sum(nil)
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

// ClearProfile erases the saved browser session behind one profile directory:
// cookies, storage and caches in its WKWebsiteDataStore, plus the directory
// itself. Other account slots keep their own store and stay signed in.
func ClearProfile(userDataDir string) error {
	if userDataDir == "" {
		return nil
	}
	if DetectRuntime().Present {
		uuid := C.CString(profileUUID(userDataDir))
		C.qv_wv_clear_data(uuid)
		C.free(unsafe.Pointer(uuid))
	}
	return os.RemoveAll(userDataDir)
}

type darwinCallbacks struct {
	onURL     func(string)
	onBlocked func(string)
	onLoaded  func(string)
	onFailed  func(string)
	onMessage func(string)
	onClosed  func()
}

var (
	darwinTokenSeq  atomic.Uintptr
	darwinHandlesMu sync.RWMutex
	darwinHandles   = map[uintptr]*darwinCallbacks{}
)

func registerDarwinHandle(cb *darwinCallbacks) uintptr {
	token := darwinTokenSeq.Add(1)
	darwinHandlesMu.Lock()
	darwinHandles[token] = cb
	darwinHandlesMu.Unlock()
	return token
}

func unregisterDarwinHandle(token uintptr) {
	darwinHandlesMu.Lock()
	delete(darwinHandles, token)
	darwinHandlesMu.Unlock()
}

func lookupDarwinHandle(token uintptr) *darwinCallbacks {
	darwinHandlesMu.RLock()
	cb := darwinHandles[token]
	darwinHandlesMu.RUnlock()
	return cb
}

//export qdWebviewAllowNavigation
func qdWebviewAllowNavigation(_ C.uintptr_t, raw *C.char) C.int {
	if raw == nil {
		return 0
	}
	if IsAllowedNavigation(C.GoString(raw)) {
		return 1
	}
	return 0
}

// sharedSignInProfile names the store that remembers Google accounts between
// sign-in windows. It is not any service's profile.
const sharedSignInProfile = "quotavault/shared-google-sign-in"

//export qdWebviewShareCookie
func qdWebviewShareCookie(domain *C.char) C.int {
	if domain != nil && security.IsSharedSignInCookieDomain(C.GoString(domain)) {
		return 1
	}
	return 0
}

// Counts only: a cookie's name or value never reaches the log.
//
//export qdWebviewSharedCookies
func qdWebviewSharedCookies(incoming, count C.int) {
	slog.Info("webview.shared_cookies", "incoming", incoming == 1, "count", int(count))
}

//export qdWebviewURLEvent
func qdWebviewURLEvent(token C.uintptr_t, raw *C.char) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onURL == nil || raw == nil {
		return
	}
	cb.onURL(C.GoString(raw))
}

//export qdWebviewNavigationBlocked
func qdWebviewNavigationBlocked(token C.uintptr_t, raw *C.char) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onBlocked == nil || raw == nil {
		return
	}
	cb.onBlocked(C.GoString(raw))
}

//export qdWebviewPageLoaded
func qdWebviewPageLoaded(token C.uintptr_t, raw *C.char) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onLoaded == nil || raw == nil {
		return
	}
	cb.onLoaded(C.GoString(raw))
}

//export qdWebviewPageFailed
func qdWebviewPageFailed(token C.uintptr_t, raw *C.char) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onFailed == nil || raw == nil {
		return
	}
	cb.onFailed(C.GoString(raw))
}

//export qdWebviewScriptMessage
func qdWebviewScriptMessage(token C.uintptr_t, raw *C.char) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onMessage == nil || raw == nil {
		return
	}
	cb.onMessage(C.GoString(raw))
}

//export qdWebviewWindowClosed
func qdWebviewWindowClosed(token C.uintptr_t) {
	cb := lookupDarwinHandle(uintptr(token))
	if cb == nil || cb.onClosed == nil {
		return
	}
	cb.onClosed()
}

func openDarwinWindow(token uintptr, uuidStr, startURL, title string, width, height int, visible, enforceAllowlist bool) {
	cUUID := C.CString(uuidStr)
	cURL := C.CString(startURL)
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cUUID))
	defer C.free(unsafe.Pointer(cURL))
	defer C.free(unsafe.Pointer(cTitle))
	vis := C.int(0)
	if visible {
		vis = 1
	}
	enf := C.int(0)
	if enforceAllowlist {
		enf = 1
	}
	// Only a window the user sees takes part in the shared Google sign-in.
	var cShared *C.char
	if visible {
		cShared = C.CString(profileUUID(sharedSignInProfile))
		defer C.free(unsafe.Pointer(cShared))
	}
	C.qv_wv_open(C.uintptr_t(token), cUUID, cURL, cTitle, C.int(width), C.int(height), vis, enf, cShared)
}

func evalDarwinScript(token uintptr, script string) {
	cScript := C.CString(script)
	defer C.free(unsafe.Pointer(cScript))
	C.qv_wv_eval(C.uintptr_t(token), cScript)
}

func closeDarwinWindow(token uintptr) {
	C.qv_wv_close(C.uintptr_t(token))
}

// SignIn opens a visible WKWebView window at startURL and waits until ready(url)
// returns true, the user closes the window, navigation leaves the allowlist, or
// ctx is cancelled.
func (s *Session) SignIn(ctx context.Context, startURL string, ready func(string) bool) error {
	if !IsAllowedNavigation(startURL) {
		return errors.New("sign-in address is not allowed")
	}
	if !DetectRuntime().Present {
		return errors.New("WKWebView runtime is not available")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	resultCh := make(chan error, 1)
	finish := func(err error) {
		select {
		case resultCh <- err:
		default:
		}
	}

	cb := &darwinCallbacks{
		onURL: func(raw string) {
			if ready != nil && ready(raw) {
				finish(nil)
			}
		},
		onBlocked: func(raw string) {
			host := ""
			if parsed, err := url.Parse(raw); err == nil {
				host = parsed.Hostname()
			}
			slog.Warn("webview.navigation_blocked", "host", host)
			finish(ErrSignInBlocked)
		},
		onClosed: func() {
			finish(ErrSignInCancelled)
		},
	}
	token := registerDarwinHandle(cb)
	defer func() {
		unregisterDarwinHandle(token)
		closeDarwinWindow(token)
	}()

	openDarwinWindow(token, profileUUID(s.userDataDir), startURL, "QuotaVault — Sign In", 520, 720, true, true)

	select {
	case err := <-resultCh:
		if err == nil && s.userDataDir != "" {
			_ = os.MkdirAll(s.userDataDir, 0o700)
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Fetch runs a sequential chain of credentialed GET requests inside a single
// hidden WKWebView window using this session's persistent cookie store.
func (s *Session) Fetch(ctx context.Context, next func(index int, previous string) (string, bool)) ([]FetchResult, error) {
	if next == nil {
		return nil, errors.New("no request was described")
	}
	return s.FetchRequests(ctx, FetchOptions{}, func(index int, previous string) (FetchRequest, bool) {
		addr, more := next(index, previous)
		if !more {
			return FetchRequest{}, false
		}
		return FetchRequest{URL: addr}, true
	})
}

// FetchRequests runs a sequential chain of credentialed GET requests with
// optional origin override and extra request headers inside a hidden WKWebView.
func (s *Session) FetchRequests(ctx context.Context, opts FetchOptions, next func(index int, previous string) (FetchRequest, bool)) ([]FetchResult, error) {
	if next == nil {
		return nil, errors.New("no request was described")
	}
	first, more, allowed := nextFetchRequest(next, 0, "")
	if !more {
		return nil, nil
	}
	if !allowed {
		return nil, errors.New("request address is not allowed")
	}
	startURL := opts.StartURL
	if startURL == "" {
		startURL = originOf(first.URL)
	}
	if !IsAllowedNavigation(startURL) {
		return nil, errors.New("origin address is not allowed")
	}
	if !DetectRuntime().Present {
		return nil, errors.New("WKWebView runtime is not available")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	type outcome struct {
		results []FetchResult
		err     error
	}
	resultCh := make(chan outcome, 1)
	finish := func(results []FetchResult, err error) {
		select {
		case resultCh <- outcome{results: results, err: err}:
		default:
		}
	}

	started := time.Now()
	var (
		stateMu      sync.Mutex
		startedFetch bool
		navMillis    int64
		pending      = first
		results      []FetchResult
		token        uintptr
	)

	cb := &darwinCallbacks{
		onLoaded: func(_ string) {
			stateMu.Lock()
			if startedFetch {
				stateMu.Unlock()
				return
			}
			startedFetch = true
			navMillis = time.Since(started).Milliseconds()
			req := pending
			tok := token
			stateMu.Unlock()
			evalDarwinScript(tok, fetchScriptDarwin(req))
		},
		onFailed: func(msg string) {
			stateMu.Lock()
			alreadyStarted := startedFetch
			stateMu.Unlock()
			if alreadyStarted {
				return
			}
			finish(nil, fmt.Errorf("fetch window failed: %s", msg))
		},
		onClosed: func() {
			finish(nil, errors.New("the request did not complete"))
		},
		onMessage: func(raw string) {
			kind, value, ok := decodeResultMessage(raw)
			if !ok {
				return
			}
			switch kind {
			case "body":
				stateMu.Lock()
				results = append(results, value)
				nextIdx := len(results)
				snapshot := append([]FetchResult(nil), results...)
				stateMu.Unlock()

				if value.Status != 0 && (value.Status < 200 || value.Status >= 300) {
					finish(snapshot, nil)
					return
				}
				nextReq, hasMore, nextAllowed := nextFetchRequest(next, nextIdx, value.Body)
				if hasMore {
					if !nextAllowed {
						finish(nil, errors.New("request address is not allowed"))
						return
					}
					stateMu.Lock()
					pending = nextReq
					tok := token
					stateMu.Unlock()
					evalDarwinScript(tok, fetchScriptDarwin(nextReq))
					return
				}
				finish(snapshot, nil)
			case "error":
				finish(nil, errors.New("the request did not complete"))
			}
		},
	}
	token = registerDarwinHandle(cb)
	defer func() {
		unregisterDarwinHandle(token)
		closeDarwinWindow(token)
	}()

	openDarwinWindow(token, profileUUID(s.userDataDir), startURL, "QuotaVault", 480, 360, false, false)

	select {
	case out := <-resultCh:
		if out.err != nil {
			logFetchDarwin("failed", navMillis, started, 0)
			return nil, out.err
		}
		total := 0
		for _, item := range out.results {
			total += len(item.Body)
		}
		logFetchDarwin("", navMillis, started, total)
		return out.results, nil
	case <-ctx.Done():
		logFetchDarwin("deadline", navMillis, started, 0)
		return nil, ctx.Err()
	}
}

const slowFetchDarwin = 4 * time.Second

func logFetchDarwin(reason string, navMillis int64, started time.Time, size int) {
	elapsed := time.Since(started)
	if reason == "" && elapsed < slowFetchDarwin {
		return
	}
	slog.Info("web.fetch",
		"ok", reason == "",
		"err", reason,
		"nav_ms", navMillis,
		"ms", elapsed.Milliseconds(),
		"bytes", size,
	)
}

func fetchScriptDarwin(req FetchRequest) string {
	quotedURL, _ := json.Marshal(req.URL)
	headersJSON := mergedFetchHeaders(req.Headers)
	return `(function(){fetch(` + string(quotedURL) + `,{credentials:"include",headers:` + headersJSON + `})` +
		`.then(function(r){return r.text().then(function(t){window.webkit.messageHandlers.quotavault.postMessage(JSON.stringify({kind:"body",status:r.status,cf:r.headers.get("cf-mitigated")||"",value:t}));});})` +
		`.catch(function(e){window.webkit.messageHandlers.quotavault.postMessage(JSON.stringify({kind:"error",value:String(e)}));});return 0;})();`
}

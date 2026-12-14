//go:build !windows && !darwin

package webview

import (
	"context"
	"errors"
	"os"
)

// Session keeps the desktop entry point buildable on platforms without an
// embedded auth browser implementation.
type Session struct{ userDataDir string }

func NewSession(userDataDir string) *Session { return &Session{userDataDir: userDataDir} }

// ClearProfile erases the saved browser session behind one profile directory.
func ClearProfile(userDataDir string) error {
	if userDataDir == "" {
		return nil
	}
	return os.RemoveAll(userDataDir)
}

var errUnsupported = errors.New("the embedded sign-in browser is not available on this platform")

func (*Session) SignIn(context.Context, string, func(string) bool) error { return errUnsupported }
func (*Session) Fetch(context.Context, func(int, string) (string, bool)) ([]FetchResult, error) {
	return nil, errUnsupported
}
func (*Session) FetchRequests(context.Context, FetchOptions, func(int, string) (FetchRequest, bool)) ([]FetchResult, error) {
	return nil, errUnsupported
}
func (*Session) Close() error { return nil }

//go:build windows

package antigravity

import "testing"

// validateProcessIdentity compares Windows paths and executable names, so the
// expectations only hold on Windows.
func TestAntigravityProcessIdentity(t *testing.T) {
	if validateProcessIdentity(`C:\\Other\\language_server_windows_x64.exe`, "") {
		t.Fatal("non-Antigravity executable path was accepted")
	}
	if !validateProcessIdentity(`C:\\Programs\\Antigravity IDE\\language_server_windows_x64.exe`, "") {
		t.Fatal("Antigravity executable path was rejected")
	}
	if !validateProcessIdentity(`C:\\Users\\test\\AppData\\Local\\Programs\\Antigravity\\resources\\bin\\language_server.exe`, "") {
		t.Fatal("current Antigravity language server path was rejected")
	}
	if validateProcessIdentity(`C:\\Users\\test\\AppData\\Local\\Programs\\Antigravity\\resources\\bin-malicious\\language_server.exe`, "") {
		t.Fatal("sibling path resembling Antigravity language server was accepted")
	}
}

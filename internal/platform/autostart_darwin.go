//go:build darwin

package platform

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var errUnsupportedPlatform = errors.New("Windows desktop integration is unavailable on this platform")

const (
	launchAgentLabel = "com.mehdizabo.quotavault"
	launchAgentFile  = launchAgentLabel + ".plist"
	launchctlPath    = "/bin/launchctl"
)

type RunKey interface {
	Get(name string) (string, error)
	Set(name, value string) error
	Delete(name string) error
}

// AutoStartManager registers QuotaVault as a per-user LaunchAgent, the macOS
// equivalent of the per-user Run registry key. The plist is the source of
// truth: launchctl is asked to load it for the current session, but a failure
// there only delays activation until the next login.
type AutoStartManager struct {
	AppName, Executable string
	Portable            bool
}

func NewAutoStartManager(appName, executable string, portable bool) *AutoStartManager {
	return &AutoStartManager{AppName: appName, Executable: executable, Portable: portable}
}

// NewAutoStartManagerWithKey exists for parity with the Windows constructor.
// A RunKey abstraction does not apply to a plist-backed agent, so the key is
// accepted and ignored; the plist path is the storage.
func NewAutoStartManagerWithKey(appName, executable string, portable bool, _ RunKey) *AutoStartManager {
	return NewAutoStartManager(appName, executable, portable)
}

func (m *AutoStartManager) plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchAgentFile), nil
}

func xmlEscape(value string) string {
	var builder strings.Builder
	_ = xml.EscapeText(&builder, []byte(value))
	return builder.String()
}

func (m *AutoStartManager) plistContent(startMinimized bool) string {
	arguments := []string{m.Executable}
	if startMinimized {
		arguments = append(arguments, "--hidden")
	}
	var list strings.Builder
	for _, argument := range arguments {
		fmt.Fprintf(&list, "\t\t<string>%s</string>\n", xmlEscape(argument))
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
%s	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<false/>
	<key>ProcessType</key>
	<string>Interactive</string>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`, launchAgentLabel, list.String())
}

func (m *AutoStartManager) sessionDomain() string {
	return "gui/" + strconv.Itoa(os.Getuid())
}

func (m *AutoStartManager) loadAgent(path string) {
	_ = exec.Command(launchctlPath, "bootstrap", m.sessionDomain(), path).Run()
}

func (m *AutoStartManager) unloadAgent() {
	_ = exec.Command(launchctlPath, "bootout", m.sessionDomain()+"/"+launchAgentLabel).Run()
}

// Enable writes the plist, adding --hidden only when the user asked to start in
// the tray. Rewriting on a changed choice keeps the agent in step with the
// setting, and the agent is reloaded so the new arguments take effect now.
func (m *AutoStartManager) Enable(startMinimized bool) error {
	if m.Portable {
		return ErrPortableAutoStart
	}
	path, err := m.plistPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create LaunchAgents directory: %w", err)
	}
	content := m.plistContent(startMinimized)
	current, readErr := os.ReadFile(path)
	if readErr == nil && string(current) == content {
		m.loadAgent(path)
		return nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write launch agent: %w", err)
	}
	m.unloadAgent()
	m.loadAgent(path)
	return nil
}

func (m *AutoStartManager) Disable() error {
	m.unloadAgent()
	path, err := m.plistPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove launch agent: %w", err)
	}
	return nil
}

// Enabled reports whether an agent for this executable exists at all, not
// whether it matches one flag combination — a stale entry must still count as
// on so reconciliation can rewrite it.
func (m *AutoStartManager) Enabled() (bool, error) {
	if m.Portable {
		return false, ErrPortableAutoStart
	}
	path, err := m.plistPath()
	if err != nil {
		return false, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.Contains(string(content), "<string>"+xmlEscape(m.Executable)+"</string>"), nil
}

// StartsMinimized reports whether the stored agent passes --hidden.
func (m *AutoStartManager) StartsMinimized() (bool, error) {
	path, err := m.plistPath()
	if err != nil {
		return false, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.Contains(string(content), "<string>--hidden</string>"), nil
}

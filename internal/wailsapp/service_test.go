package wailsapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/provider"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

func testCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	catalog, err := i18n.Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	return catalog
}

// newPersistentService returns a service that writes into a temp settings file
// but never constructs a provider, so every mutation is observable on disk.
func newPersistentService(t *testing.T) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	config := settings.Default()
	if err := settings.Save(path, config); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         config,
		SettingsPath:   path,
		Version:        "9.9.9",
		Platform:       "darwin",
		UpdateCheck: func(context.Context) UpdateStatusDTO {
			return UpdateStatusDTO{Available: true, LatestVersion: "9.9.10", ReleaseURL: "https://github.com/mehdizabo/QuotaVault/releases/latest"}
		},
		Now: func() time.Time { return time.Date(2026, time.July, 24, 12, 33, 0, 0, time.UTC) },
	})
	return service, path
}

// newDemoService returns a service rendering the fixed visual-review fixture.
func newDemoService(t *testing.T) *Service {
	t.Helper()
	service, _ := newPersistentService(t)
	service.demo = true
	service.demoState = DemoViewState()
	service.config = DemoConfig(settings.Default())
	return service
}

func loadStored(t *testing.T, path string) settings.Config {
	t.Helper()
	config, err := settings.Load(path)
	if err != nil {
		t.Fatalf("load settings: %v", err)
	}
	return config
}

func TestSnapshotJSONContract(t *testing.T) {
	service := newDemoService(t)
	snapshot := service.GetSnapshot()

	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}

	for _, key := range []string{
		"lanes", "lastRefresh", "lastRefreshLabel", "config", "strings",
		"languages", "effectiveLanguage", "appVersion", "demoMode",
		"firstRun", "webAuthAvailable", "platform",
	} {
		if _, ok := payload[key]; !ok {
			t.Errorf("snapshot is missing %q", key)
		}
	}

	lanes, ok := payload["lanes"].([]any)
	if !ok || len(lanes) == 0 {
		t.Fatalf("lanes must be a non-empty array, got %T", payload["lanes"])
	}
	lane, ok := lanes[0].(map[string]any)
	if !ok {
		t.Fatalf("lane must be an object, got %T", lanes[0])
	}
	for _, key := range []string{
		"provider", "name", "displayName", "plan", "status", "error",
		"errorKey", "errorText", "cliPath", "cliVersion", "source",
		"fetchedAt", "staleFor", "visible", "colorKey", "iconKind",
		"rows", "connection",
	} {
		if _, ok := lane[key]; !ok {
			t.Errorf("lane is missing %q", key)
		}
	}

	rows, ok := lane["rows"].([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("lane rows must be a non-empty array")
	}
	row, ok := rows[0].(map[string]any)
	if !ok {
		t.Fatalf("row must be an object")
	}
	for _, key := range []string{
		"label", "displayLabel", "percent", "displayPercent", "usageUnknown",
		"resetsAt", "windowMinutes", "countdown", "resetTimeText",
		"remainingTimePercent", "severity", "group", "colorKey", "iconKind",
		"nanoSlot",
	} {
		if _, ok := row[key]; !ok {
			t.Errorf("row is missing %q", key)
		}
	}

	connection, ok := lane["connection"].(map[string]any)
	if !ok {
		t.Fatalf("connection must be an object")
	}
	for _, key := range []string{
		"provider", "supportedMethods", "activeMethod", "signInCommand",
		"installCommand", "searchPaths", "docsURL", "helpTitle", "helpBody",
		"helpRetry", "supportsSignIn",
	} {
		if _, ok := connection[key]; !ok {
			t.Errorf("connection is missing %q", key)
		}
	}

	config, ok := payload["config"].(map[string]any)
	if !ok {
		t.Fatalf("config must be an object")
	}
	for _, key := range []string{"schemaVersion", "language", "warningPercent", "dangerPercent", "providerColors", "laneOrder"} {
		if _, ok := config[key]; !ok {
			t.Errorf("config is missing %q", key)
		}
	}

	var round AppSnapshot
	if err := json.Unmarshal(data, &round); err != nil {
		t.Fatalf("round-trip snapshot: %v", err)
	}
	if len(round.Lanes) != len(snapshot.Lanes) {
		t.Fatalf("round trip lost lanes: %d != %d", len(round.Lanes), len(snapshot.Lanes))
	}
	if round.AppVersion != "9.9.9" || !round.DemoMode || round.Platform != "darwin" {
		t.Fatalf("round trip lost metadata: %+v", round)
	}
}

func TestDemoSnapshotContent(t *testing.T) {
	service := newDemoService(t)
	snapshot := service.GetSnapshot()

	if !snapshot.DemoMode {
		t.Fatal("demo snapshot must report demo mode")
	}
	if snapshot.EffectiveLanguage != string(i18n.Korean) {
		t.Fatalf("demo language = %q, want Korean", snapshot.EffectiveLanguage)
	}
	if len(snapshot.Languages) != len(i18n.Supported) {
		t.Fatalf("language options = %d, want %d", len(snapshot.Languages), len(i18n.Supported))
	}
	if len(snapshot.Strings) < 150 {
		t.Fatalf("strings map has %d keys, want the whole catalog", len(snapshot.Strings))
	}
	if snapshot.Strings["tray.quit"] == "" || snapshot.Strings["tray.quit"] == "tray.quit" {
		t.Fatalf("strings map is not translated: %q", snapshot.Strings["tray.quit"])
	}

	byProvider := map[string]LaneDTO{}
	for _, lane := range snapshot.Lanes {
		byProvider[lane.Provider] = lane
	}
	for _, id := range []string{"claude", "codex", "antigravity", "opencode", "tokenharbor"} {
		lane, ok := byProvider[id]
		if !ok {
			t.Fatalf("demo snapshot is missing lane %q", id)
		}
		if lane.Status != string(model.StatusConnected) {
			t.Errorf("%s status = %q, want connected", id, lane.Status)
		}
		if !lane.Visible {
			t.Errorf("%s should be visible in the demo config", id)
		}
		if len(lane.Rows) == 0 {
			t.Fatalf("%s has no rows", id)
		}
		if lane.ColorKey == "" || lane.IconKind == "" {
			t.Errorf("%s is missing colour/icon keys", id)
		}
		for _, row := range lane.Rows {
			if row.Countdown == "" || row.ResetTimeText == "" {
				t.Errorf("%s row %q is missing countdown/reset text", id, row.Label)
			}
			switch row.Severity {
			case "normal", "warning", "danger":
			default:
				t.Errorf("%s row %q severity = %q", id, row.Label, row.Severity)
			}
			switch row.NanoSlot {
			case "session", "weekly", "monthly", "other":
			default:
				t.Errorf("%s row %q nanoSlot = %q", id, row.Label, row.NanoSlot)
			}
			if row.DisplayPercent < 0 || row.DisplayPercent > 100 {
				t.Errorf("%s row %q displayPercent = %v", id, row.Label, row.DisplayPercent)
			}
			if row.RemainingTimePercent < 0 || row.RemainingTimePercent > 100 {
				t.Errorf("%s row %q remainingTimePercent = %v", id, row.Label, row.RemainingTimePercent)
			}
		}
	}

	if got := len(byProvider["antigravity"].Rows); got != 4 {
		t.Fatalf("antigravity rows = %d, want 4", got)
	}
	var sawGemini, sawClaude bool
	for _, row := range byProvider["antigravity"].Rows {
		switch row.Group {
		case "gemini":
			sawGemini = true
			if row.IconKind != string(ProviderIconGemini) {
				t.Errorf("gemini row icon = %q", row.IconKind)
			}
		case "claude":
			sawClaude = true
			if row.IconKind != string(ProviderIconAGClaude) {
				t.Errorf("claude row icon = %q", row.IconKind)
			}
		default:
			t.Errorf("antigravity row %q group = %q", row.Label, row.Group)
		}
	}
	if !sawGemini || !sawClaude {
		t.Fatalf("antigravity must keep both model groups: gemini=%t claude=%t", sawGemini, sawClaude)
	}

	opencode := byProvider["opencode"]
	if len(opencode.Rows) != 3 {
		t.Fatalf("opencode rows = %d, want 3", len(opencode.Rows))
	}
	if opencode.Rows[2].NanoSlot != "monthly" {
		t.Errorf("opencode monthly row nanoSlot = %q", opencode.Rows[2].NanoSlot)
	}
	if opencode.Rows[0].NanoSlot != "session" || opencode.Rows[1].NanoSlot != "weekly" {
		t.Errorf("opencode session/weekly slot mismatch: %q %q", opencode.Rows[0].NanoSlot, opencode.Rows[1].NanoSlot)
	}

	// 91% used crosses the demo danger threshold of 90.
	danger := false
	for _, row := range byProvider["antigravity"].Rows {
		if row.Percent == 91 && row.Severity == "danger" {
			danger = true
		}
	}
	if !danger {
		t.Fatal("the 91% antigravity row must be classified danger")
	}

	if byProvider["codex"].Credits == nil || !byProvider["codex"].Credits.Show {
		t.Fatalf("codex credits must be reported and shown")
	}
	if byProvider["claude"].Credits != nil {
		t.Fatalf("claude must not invent a credit balance")
	}
}

func TestDemoSnapshotOmitsHiddenLanes(t *testing.T) {
	service := newDemoService(t)
	config := service.configValue()
	config.ShowOpencode = false
	config.ShowAGGemini = false
	config.ShowAGClaude = false
	if _, err := service.UpdateConfig(config); err != nil {
		t.Fatalf("update config: %v", err)
	}
	snapshot := service.GetSnapshot()
	for _, lane := range snapshot.Lanes {
		switch lane.Provider {
		case "opencode", "antigravity":
			if lane.Visible {
				t.Errorf("%s must not be visible", lane.Provider)
			}
		}
	}
}

func TestConfigMutationsPersist(t *testing.T) {
	service, path := newPersistentService(t)

	config := service.configValue()
	config.WarningPercent = 70
	config.DangerPercent = 88
	if _, err := service.UpdateConfig(config); err != nil {
		t.Fatalf("update config: %v", err)
	}
	if stored := loadStored(t, path); stored.WarningPercent != 70 || stored.DangerPercent != 88 {
		t.Fatalf("stored thresholds = %v/%v", stored.WarningPercent, stored.DangerPercent)
	}

	snapshot, err := service.SetDisplayMode("compact")
	if err != nil {
		t.Fatalf("set display mode: %v", err)
	}
	if snapshot.Config.DisplayMode != settings.ModeCompact {
		t.Fatalf("snapshot display mode = %q", snapshot.Config.DisplayMode)
	}
	if stored := loadStored(t, path); stored.DisplayMode != settings.ModeCompact {
		t.Fatalf("stored display mode = %q", stored.DisplayMode)
	}

	snapshot, err = service.CycleDisplayMode()
	if err != nil {
		t.Fatalf("cycle display mode: %v", err)
	}
	if snapshot.Config.DisplayMode != settings.ModeNano {
		t.Fatalf("cycled display mode = %q, want nano", snapshot.Config.DisplayMode)
	}
	snapshot, err = service.CycleDisplayMode()
	if err != nil {
		t.Fatalf("cycle display mode: %v", err)
	}
	if snapshot.Config.DisplayMode != settings.ModeNormal {
		t.Fatalf("cycled display mode = %q, want normal", snapshot.Config.DisplayMode)
	}

	snapshot, err = service.ToggleNanoVertical()
	if err != nil {
		t.Fatalf("toggle nano vertical: %v", err)
	}
	if !snapshot.Config.NanoVertical {
		t.Fatal("nano vertical must be on after the toggle")
	}
	if stored := loadStored(t, path); !stored.NanoVertical {
		t.Fatal("nano vertical was not persisted")
	}

	snapshot, err = service.ReorderLanes([]string{"opencode", "claude", "opencode", "not-a-provider"})
	if err != nil {
		t.Fatalf("reorder lanes: %v", err)
	}
	order := snapshot.Config.LaneOrder
	if len(order) != len(settings.DefaultLaneOrder()) {
		t.Fatalf("lane order length = %d, want %d", len(order), len(settings.DefaultLaneOrder()))
	}
	if order[0] != "opencode" || order[1] != "claude" {
		t.Fatalf("lane order head = %v", order[:2])
	}
	for _, id := range order {
		if id == "not-a-provider" {
			t.Fatal("unknown lane ids must be dropped")
		}
	}
	if stored := loadStored(t, path); stored.LaneOrder[0] != "opencode" {
		t.Fatalf("stored lane order head = %q", stored.LaneOrder[0])
	}

	snapshot, err = service.SetConnectionMethod("claude", settings.ConnectionMethodAuth)
	if err != nil {
		t.Fatalf("set connection method: %v", err)
	}
	if snapshot.Config.ConnectionMethods["claude"] != settings.ConnectionMethodAuth {
		t.Fatalf("snapshot connection method = %q", snapshot.Config.ConnectionMethods["claude"])
	}
	if stored := loadStored(t, path); stored.ConnectionMethods["claude"] != settings.ConnectionMethodAuth {
		t.Fatal("connection method was not persisted")
	}
	for _, lane := range snapshot.Lanes {
		if lane.Provider == "claude" && lane.Connection.ActiveMethod != settings.ConnectionMethodAuth {
			t.Fatalf("lane active method = %q", lane.Connection.ActiveMethod)
		}
	}
}

func TestConfigMutationErrors(t *testing.T) {
	service, _ := newPersistentService(t)

	if _, err := service.SetDisplayMode("wide"); err == nil {
		t.Fatal("an unknown display mode must be refused")
	}
	if _, err := service.SetConnectionMethod("nope", settings.ConnectionMethodCLI); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown provider error = %v", err)
	}
	if _, err := service.SetConnectionMethod("claude", "carrier-pigeon"); !errors.Is(err, ErrUnsupportedMethod) {
		t.Fatalf("unknown method error = %v", err)
	}
	if _, err := service.SetConnectionMethod("claude", settings.ConnectionMethodIDE); !errors.Is(err, ErrUnsupportedMethod) {
		t.Fatalf("claude must not offer the IDE route: %v", err)
	}

	// A second Claude account cannot share the single CLI sign-in.
	config := service.configValue()
	config.ClaudeAccounts = 2
	config.ConnectionMethods = map[string]string{"claude": settings.ConnectionMethodCLI}
	if _, err := service.UpdateConfig(config); err != nil {
		t.Fatalf("update config: %v", err)
	}
	if _, err := service.SetConnectionMethod("claude-auth", settings.ConnectionMethodCLI); !errors.Is(err, ErrMethodInUse) {
		t.Fatalf("occupied CLI error = %v", err)
	}
	// Antigravity routes itself; a call is accepted and changes nothing.
	if _, err := service.SetConnectionMethod("antigravity", settings.ConnectionMethodCLI); err != nil {
		t.Fatalf("antigravity method call: %v", err)
	}
}

func TestConnectionInfoMetadata(t *testing.T) {
	service := newDemoService(t)
	snapshot := service.GetSnapshot()
	byProvider := map[string]LaneDTO{}
	for _, lane := range snapshot.Lanes {
		byProvider[lane.Provider] = lane
	}

	claude := byProvider["claude"].Connection
	if len(claude.SupportedMethods) != 3 {
		t.Fatalf("claude methods = %v", claude.SupportedMethods)
	}
	if claude.SignInCommand != "claude auth login" {
		t.Errorf("claude sign-in command = %q", claude.SignInCommand)
	}
	if claude.InstallCommand != "npm install -g @anthropic-ai/claude-code" {
		t.Errorf("claude install command = %q", claude.InstallCommand)
	}
	if claude.DocsURL != "https://code.claude.com/docs/en/quickstart" {
		t.Errorf("claude docs = %q", claude.DocsURL)
	}
	if claude.HelpTitle == "" || claude.HelpBody == "" || claude.HelpRetry == "" {
		t.Error("claude help text is incomplete")
	}
	if claude.SupportsSignIn {
		t.Error("claude sign-in needs the embedded webview, so it must report unsupported here")
	}

	antigravity := byProvider["antigravity"].Connection
	if antigravity.ActiveMethod != settings.ConnectionMethodIDE {
		t.Errorf("antigravity active method = %q", antigravity.ActiveMethod)
	}
	if len(antigravity.SupportedMethods) != 2 {
		t.Errorf("antigravity methods = %v", antigravity.SupportedMethods)
	}
	// The IDE holds the session: the card must not advertise a CLI install or
	// a sign-in command (it used to fall back to the Codex ones).
	if antigravity.InstallCommand != "" || antigravity.SignInCommand != "" {
		t.Errorf("antigravity install/sign-in = %q/%q, want empty", antigravity.InstallCommand, antigravity.SignInCommand)
	}

	codex := byProvider["codex"].Connection
	if !codex.SupportsSignIn {
		t.Error("codex must support the browser sign-in")
	}
	if codex.SignInCommand != "codex login" {
		t.Errorf("codex sign-in command = %q", codex.SignInCommand)
	}

	opencode := byProvider["opencode"].Connection
	if opencode.DocsURL != "https://opencode.ai/docs/" {
		t.Errorf("opencode docs = %q", opencode.DocsURL)
	}
	if opencode.SignInCommand != "opencode auth login" {
		t.Errorf("opencode sign-in command = %q", opencode.SignInCommand)
	}
	if opencode.SupportsSignIn {
		t.Error("opencode has no in-app sign-in")
	}

	tokenharbor := byProvider["tokenharbor"].Connection
	if tokenharbor.DocsURL != "https://tokenharbor.ai/docs/" {
		t.Errorf("tokenharbor docs = %q", tokenharbor.DocsURL)
	}
	if tokenharbor.SignInCommand != "tokenharbor auth login" {
		t.Errorf("tokenharbor sign-in command = %q", tokenharbor.SignInCommand)
	}
	if tokenharbor.SupportsSignIn {
		t.Error("tokenharbor has no in-app sign-in")
	}

	opendesign := byProvider["opendesign"].Connection
	if len(opendesign.SupportedMethods) != 1 || opendesign.SupportedMethods[0] != settings.ConnectionMethodAuth {
		t.Errorf("opendesign methods = %v, want [auth]", opendesign.SupportedMethods)
	}
	if opendesign.DocsURL != "https://open-design.ai/cloud/" {
		t.Errorf("opendesign docs = %q", opendesign.DocsURL)
	}
	if opendesign.SignInCommand != "" || opendesign.InstallCommand != "" {
		t.Errorf("opendesign commands = %q/%q, want empty", opendesign.InstallCommand, opendesign.SignInCommand)
	}
	if opendesign.HelpTitle == "" || opendesign.HelpBody == "" || opendesign.HelpRetry == "" {
		t.Error("opendesign help text is incomplete")
	}
	if opendesign.SupportsSignIn {
		t.Error("opendesign sign-in needs the embedded webview, so it must report unsupported when webAuthAvailable is false")
	}
}

func TestGetProviderSVGs(t *testing.T) {
	service := newDemoService(t)
	svgs := service.GetProviderSVGs()
	for _, key := range []string{
		"claude", "codex", "antigravity-gemini", "antigravity-claude",
		"grok", "opencode", "tokenharbor", "sideren", "opendesign", "claude-color", "gemini-color",
	} {
		svg, ok := svgs[key]
		if !ok {
			t.Errorf("missing svg %q", key)
			continue
		}
		if len(svg) < 40 {
			t.Errorf("svg %q looks empty (%d bytes)", key, len(svg))
		}
		if !strings.Contains(strings.ToLower(svg), "<svg") {
			t.Errorf("svg %q is not SVG markup", key)
		}
	}
}

func TestOpenURLAllowlist(t *testing.T) {
	service, _ := newPersistentService(t)
	var opened []string
	service.setHooks(ServiceHooks{
		OpenURL: func(raw string) error {
			opened = append(opened, raw)
			return nil
		},
	})

	for _, bad := range []string{
		"https://evil.example.com/steal",
		"http://opencode.ai/docs/",
		"file:///etc/passwd",
		"https://opencode.ai.evil.example.com/",
		"javascript:alert(1)",
	} {
		if err := service.OpenURL(bad); !errors.Is(err, ErrURLNotAllowed) {
			t.Errorf("OpenURL(%q) error = %v, want ErrURLNotAllowed", bad, err)
		}
	}
	if len(opened) != 0 {
		t.Fatalf("a refused URL was still opened: %v", opened)
	}

	for _, good := range []string{
		"https://opencode.ai/docs/",
		"https://tokenharbor.ai/docs/",
		"https://code.claude.com/docs/en/quickstart",
		"https://github.com/mehdizabo/QuotaVault/releases/latest",
	} {
		if err := service.OpenURL(good); err != nil {
			t.Fatalf("OpenURL(%q) error = %v", good, err)
		}
	}
	if len(opened) != 4 {
		t.Fatalf("opened = %v", opened)
	}
}

func TestCheckUpdate(t *testing.T) {
	service, _ := newPersistentService(t)
	status := service.CheckUpdate()
	if !status.Available || status.LatestVersion != "9.9.10" {
		t.Fatalf("update status = %+v", status)
	}
	if status.Checking {
		t.Fatal("a finished check must not report checking")
	}
	if status.ReleaseURL != "https://github.com/mehdizabo/QuotaVault/releases/latest" {
		t.Fatalf("release url = %q", status.ReleaseURL)
	}
	snapshot := service.GetSnapshot()
	if snapshot.UpdateStatus == nil || !snapshot.UpdateStatus.Available {
		t.Fatal("the snapshot must carry the last update status")
	}
}

func TestCheckUpdateFailureIsLocalized(t *testing.T) {
	service, _ := newPersistentService(t)
	service.updateCheck = func(context.Context) UpdateStatusDTO {
		return UpdateStatusDTO{Error: i18n.KeyUpdateCheckFailed}
	}
	status := service.CheckUpdate()
	if status.Error == "" || status.Error == i18n.KeyUpdateCheckFailed {
		t.Fatalf("update error was not translated: %q", status.Error)
	}
}

func TestDownloadUpdatePublishesProgressAndFinalStatus(t *testing.T) {
	service, _ := newPersistentService(t)
	var published []UpdateStatusDTO
	service.setHooks(ServiceHooks{
		Emit: func(name string, payload any) {
			if name != StateEvent {
				return
			}
			snapshot, ok := payload.(AppSnapshot)
			if !ok || snapshot.UpdateStatus == nil {
				return
			}
			published = append(published, *snapshot.UpdateStatus)
		},
	})
	var sawIntermediate bool
	service.updateDownload = func(ctx context.Context, report func(UpdateStatusDTO)) UpdateStatusDTO {
		if err := ctx.Err(); err != nil {
			t.Fatalf("download context already done: %v", err)
		}
		report(UpdateStatusDTO{
			Available:     true,
			LatestVersion: "9.9.10",
			ReleaseURL:    "https://github.com/mehdizabo/QuotaVault/releases/latest",
			Downloading:   true,
			Progress:      42,
		})
		snapshot := service.GetSnapshot()
		if snapshot.UpdateStatus == nil || !snapshot.UpdateStatus.Downloading ||
			snapshot.UpdateStatus.Progress != 42 || snapshot.UpdateStatus.Checking {
			t.Fatalf("intermediate snapshot status = %+v", snapshot.UpdateStatus)
		}
		sawIntermediate = true
		return UpdateStatusDTO{
			Available:     true,
			LatestVersion: "9.9.10",
			ReleaseURL:    "https://github.com/mehdizabo/QuotaVault/releases/latest",
			Downloaded:    true,
			FileName:      "QuotaVault-9.9.10-macos.zip",
			Progress:      100,
			Downloading:   true,
		}
	}

	status := service.DownloadUpdate()
	if !sawIntermediate {
		t.Fatal("the injected download did not run")
	}
	if status.Checking || status.Downloading {
		t.Fatalf("final status still in progress: %+v", status)
	}
	if !status.Downloaded || status.FileName != "QuotaVault-9.9.10-macos.zip" || status.Progress != 100 {
		t.Fatalf("final status = %+v", status)
	}
	snapshot := service.GetSnapshot()
	if snapshot.UpdateStatus == nil || !snapshot.UpdateStatus.Downloaded ||
		snapshot.UpdateStatus.FileName != "QuotaVault-9.9.10-macos.zip" {
		t.Fatalf("snapshot update status = %+v", snapshot.UpdateStatus)
	}
	if len(published) < 3 {
		t.Fatalf("published statuses = %d, want initial, progress and final", len(published))
	}
	if !published[0].Checking {
		t.Fatalf("first published status = %+v, want checking", published[0])
	}
	if !published[1].Downloading || published[1].Progress != 42 || published[1].Checking {
		t.Fatalf("progress published status = %+v", published[1])
	}
	last := published[len(published)-1]
	if last.Checking || last.Downloading || !last.Downloaded {
		t.Fatalf("last published status = %+v", last)
	}
}

func TestDownloadUpdateFailureIsLocalized(t *testing.T) {
	service, _ := newPersistentService(t)
	service.updateDownload = func(context.Context, func(UpdateStatusDTO)) UpdateStatusDTO {
		return UpdateStatusDTO{Error: i18n.KeyUpdateHashMismatch}
	}
	status := service.DownloadUpdate()
	if status.Error == "" || status.Error == i18n.KeyUpdateHashMismatch {
		t.Fatalf("download error was not translated: %q", status.Error)
	}
	snapshot := service.GetSnapshot()
	if snapshot.UpdateStatus == nil || snapshot.UpdateStatus.Error != status.Error {
		t.Fatalf("snapshot did not carry the localized error: %+v", snapshot.UpdateStatus)
	}
}

func TestResizeWindowClamps(t *testing.T) {
	service := newDemoService(t)
	service.ResizeWindow(10, 5000)
	if service.windowWidth != minWindowWidth || service.windowHeight != maxWindowHeight {
		t.Fatalf("clamped size = %dx%d", service.windowWidth, service.windowHeight)
	}
	service.ResizeWindow(640, 400)
	if service.windowWidth != 640 || service.windowHeight != 400 {
		t.Fatalf("size = %dx%d", service.windowWidth, service.windowHeight)
	}
	service.ResizeWindow(2000, 10)
	if service.windowWidth != maxWindowWidth || service.windowHeight != minWindowHeight {
		t.Fatalf("clamped size = %dx%d", service.windowWidth, service.windowHeight)
	}
}

func TestHumanCountdown(t *testing.T) {
	cases := []struct {
		left time.Duration
		want string
	}{
		{0, "<1m"},
		{30 * time.Second, "<1m"},
		{59 * time.Second, "<1m"},
		{time.Minute, "1m"},
		{45 * time.Minute, "45m"},
		{2*time.Hour + 27*time.Minute, "2h 27m"},
		{6*24*time.Hour + 12*time.Hour, "6d 12h"},
		{23*time.Hour + 59*time.Minute, "23h 59m"},
	}
	for _, testCase := range cases {
		if got := humanCountdown(testCase.left); got != testCase.want {
			t.Errorf("humanCountdown(%v) = %q, want %q", testCase.left, got, testCase.want)
		}
	}
}

func TestSeverityHonoursSettings(t *testing.T) {
	config := settings.Default()
	config.WarningsEnabled = true
	config.WarningPercent = 80
	config.DangerPercent = 90
	if got := severityFor(10, config); got != model.AlertNormal {
		t.Errorf("10%% = %q", got)
	}
	if got := severityFor(80, config); got != model.AlertWarning {
		t.Errorf("80%% = %q", got)
	}
	if got := severityFor(95, config); got != model.AlertDanger {
		t.Errorf("95%% = %q", got)
	}
	config.WarningsEnabled = false
	if got := severityFor(95, config); got != model.AlertNormal {
		t.Errorf("warnings off = %q", got)
	}
}

func TestBuildTrayTooltip(t *testing.T) {
	config := DemoConfig(settings.Default())
	tooltip := BuildTrayTooltip(DemoViewState(), config, i18n.Korean, time.Now())
	if tooltip == "" {
		t.Fatal("tooltip is empty")
	}
	if !strings.Contains(tooltip, "Claude") {
		t.Errorf("tooltip = %q", tooltip)
	}
	// Claude's highest demo row is 68%, quoted without the display-mode flip.
	if !strings.Contains(tooltip, "68%") {
		t.Errorf("tooltip must quote the highest row: %q", tooltip)
	}
	if strings.Count(tooltip, "\n") > len(DemoViewState().Lanes) {
		t.Errorf("tooltip has too many lines: %q", tooltip)
	}

	// Nothing connected and nothing shown: the app name is the fallback.
	quiet := settings.Default()
	quiet.ShowClaude = false
	quiet.ShowCodex = false
	quiet.ShowAGGemini = false
	quiet.ShowAGClaude = false
	quiet.ShowOpencode = false
	if got := BuildTrayTooltip(ViewState{}, quiet, i18n.English, time.Now()); got != "QuotaVault" {
		t.Errorf("empty tooltip = %q", got)
	}
}

func TestParseRunArgs(t *testing.T) {
	flags := parseRunArgs([]string{"--demo", "--portable"})
	if !flags.demo || !flags.portable || flags.hidden {
		t.Fatalf("flags = %+v", flags)
	}
	flags = parseRunArgs([]string{"--hidden", "extra"})
	if flags.demo || flags.portable || !flags.hidden {
		t.Fatalf("flags = %+v", flags)
	}
	flags = parseRunArgs([]string{"--popover", "--dev-dir=/tmp/repo"})
	if !flags.popover || flags.devDir != "/tmp/repo" {
		t.Fatalf("popover/dev-dir flags = %+v", flags)
	}
	flags = parseRunArgs([]string{"--dev-dir", "/tmp/repo2"})
	if flags.devDir != "/tmp/repo2" {
		t.Fatalf("split dev-dir = %+v", flags)
	}
	if flags := parseRunArgs(nil); flags != (runFlags{}) {
		t.Fatalf("empty flags = %+v", flags)
	}
}

func TestTranslationStringsCoverCatalog(t *testing.T) {
	catalog := testCatalog(t)
	stringsEN := TranslationStrings(catalog, i18n.English, i18n.English)
	for _, key := range i18n.RequiredKeys {
		if stringsEN[key] == "" {
			t.Errorf("missing translation for %q", key)
		}
	}
	if stringsEN[i18n.KeyAppTitle] == i18n.KeyAppTitle {
		t.Errorf("app title was not translated")
	}
	korean := TranslationStrings(catalog, i18n.Korean, i18n.English)
	if korean[i18n.KeyTrayQuit] == stringsEN[i18n.KeyTrayQuit] {
		t.Errorf("korean catalog matches english for %q", i18n.KeyTrayQuit)
	}
}

func TestPackageHasNoFyneDependencies(t *testing.T) {
	forbidden := []string{
		"fyne.io/",
		"github.com/mehdizabo/QuotaVault/internal/ui\"",
		"github.com/mehdizabo/QuotaVault/internal/platform/windows",
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	importPattern := regexp.MustCompile(`"(fyne\.io/[^"]+|github\.com/mehdizabo/QuotaVault/internal/(ui|platform/windows))"`)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if match := importPattern.FindString(string(source)); match != "" {
			t.Errorf("%s imports %s", name, match)
		}
		for _, needle := range forbidden {
			if strings.Contains(string(source), "import \""+needle) {
				t.Errorf("%s imports %q", name, needle)
			}
		}
	}
}

// fakeProvider drives the controller without touching a CLI or a network.
type fakeProvider struct {
	state     model.ConnectionState
	snapshot  model.UsageSnapshot
	err       error
	refreshes atomic.Int32
}

func (f *fakeProvider) Inspect(context.Context) model.ConnectionState { return f.state }
func (f *fakeProvider) Refresh(context.Context) (model.UsageSnapshot, error) {
	f.refreshes.Add(1)
	return f.snapshot, f.err
}
func (f *fakeProvider) Reconnect(ctx context.Context) (model.UsageSnapshot, error) {
	return f.Refresh(ctx)
}
func (f *fakeProvider) Close() error { return nil }

type fakeCoordinator struct {
	providers map[model.ProviderID]*fakeProvider
}

func (f *fakeCoordinator) Provider(id model.ProviderID) model.Provider {
	if provider, ok := f.providers[id]; ok {
		return provider
	}
	return nil
}

func (f *fakeCoordinator) RefreshAll(ctx context.Context) map[model.ProviderID]provider.Outcome {
	out := make(map[model.ProviderID]provider.Outcome, len(f.providers))
	for id, implementation := range f.providers {
		snapshot, err := implementation.Refresh(ctx)
		out[id] = provider.Outcome{Snapshot: snapshot, Err: err}
	}
	return out
}

func (f *fakeCoordinator) Close() error { return nil }

func newFakeController(t *testing.T) (*Controller, *fakeProvider, time.Time) {
	t.Helper()
	// The grace period is measured against the wall clock, so the fixture has
	// to be recent rather than a fixed date.
	fetched := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	implementation := &fakeProvider{
		state: model.ConnectionState{Status: model.StatusConnected, CLIPath: "/usr/local/bin/claude", CLIVersion: "2.1.215"},
		snapshot: model.UsageSnapshot{
			Provider:  model.ProviderClaude,
			Plan:      model.Plan("MAX 20X"),
			FetchedAt: fetched,
			Limits: []model.UsageLimit{
				{Label: "Session", UsedPercent: 42, WindowMinutes: 300, ResetsAt: fetched.Add(2 * time.Hour)},
				{Label: "Weekly", UsedPercent: 68, WindowMinutes: 10080, ResetsAt: fetched.Add(72 * time.Hour)},
			},
		},
	}
	config := settings.Default()
	controller := NewController(&fakeCoordinator{providers: map[model.ProviderID]*fakeProvider{model.ProviderClaude: implementation}}, config)
	return controller, implementation, fetched
}

func TestControllerRefreshSortsAndLabelsRows(t *testing.T) {
	controller, _, _ := newFakeController(t)
	state := controller.Refresh(context.Background())

	var claude *LaneState
	for i := range state.Lanes {
		if state.Lanes[i].Provider == model.ProviderClaude {
			claude = &state.Lanes[i]
		}
	}
	if claude == nil {
		t.Fatal("claude lane missing")
	}
	if claude.Status != model.StatusConnected {
		t.Fatalf("status = %q", claude.Status)
	}
	if len(claude.Rows) != 2 {
		t.Fatalf("rows = %d", len(claude.Rows))
	}
	// The shorter window sorts first.
	if claude.Rows[0].WindowMinutes != 300 || claude.Rows[1].WindowMinutes != 10080 {
		t.Fatalf("row order = %d, %d", claude.Rows[0].WindowMinutes, claude.Rows[1].WindowMinutes)
	}
	for _, row := range claude.Rows {
		if row.DisplayLabel == "" {
			t.Errorf("row %q has no display label", row.Label)
		}
	}
	if state.LastRefresh.IsZero() {
		t.Fatal("last refresh must be set")
	}
}

func TestControllerKeepsLastReadingThroughTransientFailure(t *testing.T) {
	controller, implementation, fetched := newFakeController(t)
	controller.Refresh(context.Background())

	implementation.err = model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	implementation.state = model.ConnectionState{Status: model.StatusConnected}
	state := controller.Refresh(context.Background())

	for _, lane := range state.Lanes {
		if lane.Provider != model.ProviderClaude {
			continue
		}
		if len(lane.Rows) != 2 {
			t.Fatalf("a transient failure dropped the rows: %d", len(lane.Rows))
		}
		if lane.Status != model.StatusConnected {
			t.Fatalf("status = %q, want connected", lane.Status)
		}
		if lane.StaleFor != 1 {
			t.Fatalf("staleFor = %d, want 1", lane.StaleFor)
		}
		if lane.Error != model.ErrTimeout {
			t.Fatalf("error = %q, want timeout", lane.Error)
		}
		if !lane.FetchedAt.Equal(fetched) {
			t.Fatalf("the kept reading lost its timestamp: %v", lane.FetchedAt)
		}
	}
}

func TestControllerDropsReadingOnceGraceExpires(t *testing.T) {
	controller, implementation, _ := newFakeController(t)
	// Seed a reading that is already older than the grace period, so the
	// failure below has nothing fresh enough to keep showing.
	implementation.snapshot.FetchedAt = time.Now().UTC().Add(-10 * time.Minute)
	controller.Refresh(context.Background())

	implementation.err = model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	state := controller.Refresh(context.Background())
	for _, lane := range state.Lanes {
		if lane.Provider != model.ProviderClaude {
			continue
		}
		if len(lane.Rows) != 0 {
			t.Fatalf("an expired reading must be dropped, rows = %d", len(lane.Rows))
		}
		if lane.StaleFor != 0 {
			t.Fatalf("staleFor = %d, want 0", lane.StaleFor)
		}
	}
}

func TestControllerDoesNotHideNeedsUserFailures(t *testing.T) {
	controller, implementation, _ := newFakeController(t)
	controller.Refresh(context.Background())

	implementation.err = model.SafeError{Code: model.ErrCLINotInstalled, Key: "error.cli_not_installed"}
	implementation.state = model.ConnectionState{Status: model.StatusUnavailable, Error: model.ErrCLINotInstalled, ErrorKey: "error.cli_not_installed"}
	state := controller.Refresh(context.Background())
	for _, lane := range state.Lanes {
		if lane.Provider != model.ProviderClaude {
			continue
		}
		if len(lane.Rows) != 0 {
			t.Fatalf("a missing CLI must not keep stale rows: %d", len(lane.Rows))
		}
		if lane.Error != model.ErrCLINotInstalled {
			t.Fatalf("error = %q", lane.Error)
		}
	}
}

func TestControllerInspectAndReconnect(t *testing.T) {
	controller, _, _ := newFakeController(t)
	state := controller.InspectOne(context.Background(), model.ProviderClaude)
	if len(state.Lanes) != len(defaultViewState().Lanes) {
		t.Fatalf("inspect returned %d lanes", len(state.Lanes))
	}
	state = controller.ReconnectOne(context.Background(), model.ProviderClaude)
	for _, lane := range state.Lanes {
		if lane.Provider == model.ProviderClaude && lane.Status != model.StatusConnected {
			t.Fatalf("reconnect status = %q", lane.Status)
		}
	}
	if err := controller.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestServiceInspectWithoutProviders(t *testing.T) {
	service, _ := newPersistentService(t)
	snapshot := service.InspectProvider("claude")
	if snapshot.Config.SchemaVersion != settings.CurrentSchemaVersion {
		t.Fatalf("snapshot config was not validated")
	}
	if len(snapshot.Lanes) != len(defaultViewState().Lanes) {
		t.Fatalf("lanes = %d", len(snapshot.Lanes))
	}
	if snapshot := service.ReconnectProvider("codex"); len(snapshot.Lanes) == 0 {
		t.Fatal("reconnect must still return the lane set")
	}
}

// TestWalletLaneFollowsTheSavedEntries checks the lane wiring: no saved key
// means no lane, one saved key draws it with its own name and mark.
func TestWalletLaneFollowsTheSavedEntries(t *testing.T) {
	if laneIsVisible(model.ProviderWallet, settings.Default(), false) {
		t.Fatal("an empty wallet must not draw a lane")
	}
	config := settings.Default()
	config.WalletEntries = []wallet.Entry{{ID: "prova", Label: "Prova", Endpoint: "https://example.com"}}
	if !laneIsVisible(model.ProviderWallet, config, false) {
		t.Fatal("a saved key must draw the wallet lane")
	}
	dto := buildLane(
		LaneState{Provider: model.ProviderWallet, Status: model.StatusConnected},
		config, testCatalog(t), i18n.English, i18n.English, time.Now(), false, false, SnapshotMeta{},
	)
	if dto.Name != "Wallet" || dto.IconKind != "wallet" {
		t.Fatalf("lane = %+v", dto)
	}
}

func TestWalletRowKeepsAmountAndShare(t *testing.T) {
	config := settings.Default()
	config.UsageMode = settings.UsageRemaining
	state := LaneState{Provider: model.ProviderWallet, Status: model.StatusConnected}
	rows := []UsageRowState{
		{Label: "Local Test $37.50", Percent: 100},
		{Label: "Nous Portal", Percent: 0},
	}
	assignUniqueDisplayLabels(model.ProviderWallet, rows)
	dto := buildRow(state, rows[0], config, i18n.English, i18n.English, time.Now())
	if dto.DisplayLabel != "Local Test $37.50" {
		t.Fatalf("display label = %q, want the full amount", dto.DisplayLabel)
	}
	if dto.DisplayPercent != 100 {
		t.Fatalf("display percent = %v, want the 100%% share", dto.DisplayPercent)
	}
	if dto.Severity != string(model.AlertNormal) {
		t.Fatalf("severity = %q, want normal", dto.Severity)
	}
}

// TestClearAccountSessionWipesOneSlot checks that clearing an account erases
// only that slot's browser profile, works for OpenDesign, and that an id
// outside the app-owned sessions is refused (it becomes a path component).
func TestClearAccountSessionWipesOneSlot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	service, _ := newPersistentService(t)

	dataDir := filepath.Join(home, "Library", "Caches", "QuotaVault")
	slot := webviewProfileDir(dataDir, model.ProviderClaude3)
	other := webviewProfileDir(dataDir, model.ProviderClaude4)
	design := webviewProfileDir(dataDir, model.ProviderOpenDesign)
	for _, dir := range []string{slot, other, design} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("seed %s: %v", dir, err)
		}
	}

	if err := service.ClearAccountSession(string(model.ProviderClaude3)); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := os.Stat(slot); !os.IsNotExist(err) {
		t.Fatalf("cleared slot still present: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another slot was touched: %v", err)
	}
	if err := service.ClearAccountSession(string(model.ProviderOpenDesign)); err != nil {
		t.Fatalf("clear opendesign: %v", err)
	}
	if _, err := os.Stat(design); !os.IsNotExist(err) {
		t.Fatalf("opendesign session still present: %v", err)
	}
	for _, refused := range []string{string(model.ProviderCodex), "../../etc"} {
		if err := service.ClearAccountSession(refused); err == nil {
			t.Fatalf("%s must be refused", refused)
		}
	}
}

// TestWalletEntriesStoreSecretsOutsideTheSettingsFile checks the split: the
// keychain keeps the secret, the settings file keeps only its preview.
func TestWalletEntriesStoreSecretsOutsideTheSettingsFile(t *testing.T) {
	store := wallet.NewMemoryStore()
	settingsPath := filepath.Join(t.TempDir(), "settings.json")
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   settingsPath,
		WalletStore:    store,
	})

	snapshot, err := service.SaveWalletEntry("OpenRouter", "https://openrouter.ai/api/v1", "sk-or-abcdefgh1234")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	entries := snapshot.Config.WalletEntries
	if len(entries) != 1 || entries[0].ID != "openrouter" || entries[0].Preview != "sk••••1234" {
		t.Fatalf("entries = %+v", entries)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if strings.Contains(string(raw), "abcdefgh1234") {
		t.Fatal("the secret leaked into the settings file")
	}
	if secret, err := store.Load("openrouter"); err != nil || secret != "sk-or-abcdefgh1234" {
		t.Fatalf("stored secret = %q, %v", secret, err)
	}
	if _, err := service.SaveWalletEntry("OpenRouter", "https://other.example", "another"); !errors.Is(err, wallet.ErrDuplicate) {
		t.Fatalf("duplicate err = %v", err)
	}
	snapshot, err = service.DeleteWalletEntry("openrouter")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(snapshot.Config.WalletEntries) != 0 {
		t.Fatalf("entries after delete = %+v", snapshot.Config.WalletEntries)
	}
	if _, err := store.Load("openrouter"); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("secret after delete = %v", err)
	}
}

func TestUpdateWalletEntryEditsEndpointAndKeepsSecret(t *testing.T) {
	store := wallet.NewMemoryStore()
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
	})
	if _, err := service.SaveWalletEntry("OpenRouter", "https://openrouter.ai/api/v1", "sk-or-...1234"); err != nil {
		t.Fatalf("save: %v", err)
	}
	snapshot, err := service.UpdateWalletEntry("openrouter", "OpenRouter", "https://openrouter.ai/api/v2/", "")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	entries := snapshot.Config.WalletEntries
	if len(entries) != 1 || entries[0].ID != "openrouter" || entries[0].Label != "OpenRouter" || entries[0].Endpoint != "https://openrouter.ai/api/v2" || entries[0].Preview != "sk••••1234" {
		t.Fatalf("entries = %+v", entries)
	}
	if secret, err := store.Load("openrouter"); err != nil || secret != "sk-or-...1234" {
		t.Fatalf("stored secret = %q, %v", secret, err)
	}
}

func TestUpdateWalletEntryReplacesSecretAndPreview(t *testing.T) {
	store := wallet.NewMemoryStore()
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
	})
	if _, err := service.SaveWalletEntry("OpenRouter", "https://openrouter.ai/api/v1", "sk-or-...1234"); err != nil {
		t.Fatalf("save: %v", err)
	}
	snapshot, err := service.UpdateWalletEntry("openrouter", "OpenRouter", "https://openrouter.ai/api/v1", "  sk-or-...9999  ")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	entries := snapshot.Config.WalletEntries
	if len(entries) != 1 || entries[0].Preview != "sk••••9999" {
		t.Fatalf("entries = %+v", entries)
	}
	if secret, err := store.Load("openrouter"); err != nil || secret != "sk-or-...9999" {
		t.Fatalf("stored secret = %q, %v", secret, err)
	}
	if _, err := service.UpdateWalletEntry("openrouter", "OpenRouter", "https://openrouter.ai/api/v1", strings.Repeat("x", wallet.MaxSecretRunes+1)); !errors.Is(err, wallet.ErrSecretTooLong) {
		t.Fatalf("too long err = %v", err)
	}
}

func TestUpdateWalletEntryRenamesAndMigratesSecret(t *testing.T) {
	store := wallet.NewMemoryStore()
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
	})
	if _, err := service.SaveWalletEntry("OpenRouter", "https://openrouter.ai/api/v1", "sk-or-...1234"); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := service.SaveWalletEntry("DeepSeek", "https://api.deepseek.com", "sk-ds-...5678"); err != nil {
		t.Fatalf("save second: %v", err)
	}
	snapshot, err := service.UpdateWalletEntry("openrouter", "Open Router Backup", "https://openrouter.ai/api/v1", "")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	entries := snapshot.Config.WalletEntries
	if len(entries) != 2 || entries[0].ID != "open-router-backup" || entries[0].Label != "Open Router Backup" || entries[1].ID != "deepseek" {
		t.Fatalf("entries after rename = %+v", entries)
	}
	if _, err := store.Load("openrouter"); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("old secret after rename = %v", err)
	}
	if secret, err := store.Load("open-router-backup"); err != nil || secret != "sk-or-...1234" {
		t.Fatalf("moved secret = %q, %v", secret, err)
	}
	snapshot, err = service.UpdateWalletEntry("open-router-backup", "Open Router", "https://openrouter.ai/api/v1", "sk-or-...4321")
	if err != nil {
		t.Fatalf("rename with new secret: %v", err)
	}
	entries = snapshot.Config.WalletEntries
	if len(entries) != 2 || entries[0].ID != "open-router" || entries[0].Preview != "sk••••4321" {
		t.Fatalf("entries after second rename = %+v", entries)
	}
	if _, err := store.Load("open-router-backup"); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("previous secret after rename = %v", err)
	}
	if secret, err := store.Load("open-router"); err != nil || secret != "sk-or-...4321" {
		t.Fatalf("new secret = %q, %v", secret, err)
	}
}

func TestUpdateWalletEntryRejectsDuplicateAndUnknown(t *testing.T) {
	store := wallet.NewMemoryStore()
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
	})
	if _, err := service.SaveWalletEntry("OpenRouter", "https://openrouter.ai/api/v1", "sk-or-...1234"); err != nil {
		t.Fatalf("save first: %v", err)
	}
	if _, err := service.SaveWalletEntry("DeepSeek", "https://api.deepseek.com", "sk-ds-...5678"); err != nil {
		t.Fatalf("save second: %v", err)
	}
	if _, err := service.UpdateWalletEntry("deepseek", "OpenRouter", "https://api.deepseek.com", ""); !errors.Is(err, wallet.ErrDuplicate) {
		t.Fatalf("duplicate err = %v", err)
	}
	if _, err := service.UpdateWalletEntry("ghost", "Ghost", "https://example.com", ""); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("unknown id err = %v", err)
	}
	if _, err := service.UpdateWalletEntry("deepseek", "", "https://api.deepseek.com", ""); !errors.Is(err, wallet.ErrLabelRequired) {
		t.Fatalf("empty label err = %v", err)
	}
	if _, err := service.UpdateWalletEntry("deepseek", "DeepSeek", "not a url", ""); !errors.Is(err, wallet.ErrEndpointInvalid) {
		t.Fatalf("bad endpoint err = %v", err)
	}
	if secret, err := store.Load("deepseek"); err != nil || secret != "sk-ds-...5678" {
		t.Fatalf("secret must stay untouched: %q, %v", secret, err)
	}
	if len(service.GetSnapshot().Config.WalletEntries) != 2 {
		t.Fatal("failed updates must not change the entries")
	}
}

func TestCheckWalletEntryRecordsTheBalanceInTheSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/credits" {
			_, _ = w.Write([]byte(`{"data":{"total_credits":22,"total_usage":4.5}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer rejecting.Close()

	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
		WalletBalances: source,
	})
	if _, err := service.SaveWalletEntry("OpenRouter", server.URL+"/api/v1", "sk-test-secret"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := service.SaveWalletEntry("Bad Key", rejecting.URL, "sk-bad-secret"); err != nil {
		t.Fatalf("save second: %v", err)
	}
	text, err := service.CheckWalletEntry("openrouter")
	if err != nil || text != "$17.50" {
		t.Fatalf("check = %q, %v", text, err)
	}
	if _, err := service.CheckWalletEntry("bad-key"); !errors.Is(err, wallet.ErrInvalidKey) {
		t.Fatalf("bad key check err = %v", err)
	}
	snapshot := service.GetSnapshot()
	balance, ok := snapshot.WalletBalances["openrouter"]
	if !ok || balance.Text != "$17.50" || balance.Amount != 17.5 || balance.Currency != "USD" || balance.Error != "" || balance.CheckedAt == "" {
		t.Fatalf("balance = %+v (ok=%v)", balance, ok)
	}
	failed := snapshot.WalletBalances["bad-key"]
	if failed.Error != "invalid key" || failed.Text != "" {
		t.Fatalf("failed balance = %+v", failed)
	}
}

func TestSaveWalletEntryRefreshesTheWalletLane(t *testing.T) {
	walletLane := &fakeProvider{
		state:    model.ConnectionState{Status: model.StatusConnected},
		snapshot: model.UsageSnapshot{Provider: model.ProviderWallet, FetchedAt: time.Now().UTC(), Limits: []model.UsageLimit{{Label: "Test $5.00", UsedPercent: 100}}},
	}
	controller := NewController(&fakeCoordinator{providers: map[model.ProviderID]*fakeProvider{
		model.ProviderWallet: walletLane,
	}}, settings.Default())
	service := NewService(ServiceOptions{
		Controller:     controller,
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    wallet.NewMemoryStore(),
	})
	if _, err := service.SaveWalletEntry("Test", "https://example.com", "sk-test-secret"); err != nil {
		t.Fatalf("save: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		for _, lane := range controller.State().Lanes {
			if lane.Provider == model.ProviderWallet && len(lane.Rows) == 1 && lane.Rows[0].Label == "Test $5.00" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("saving a key did not refresh the wallet lane")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestControllerRefreshOneReplacesOnlyItsLane(t *testing.T) {
	claude := &fakeProvider{
		state:    model.ConnectionState{Status: model.StatusConnected},
		snapshot: model.UsageSnapshot{Provider: model.ProviderClaude, FetchedAt: time.Now().UTC(), Limits: []model.UsageLimit{{Label: "Session", UsedPercent: 10, WindowMinutes: 300}}},
	}
	walletLane := &fakeProvider{
		state:    model.ConnectionState{Status: model.StatusConnected},
		snapshot: model.UsageSnapshot{Provider: model.ProviderWallet, FetchedAt: time.Now().UTC(), Limits: []model.UsageLimit{{Label: "OpenRouter $10.00", UsedPercent: 100}}},
	}
	controller := NewController(&fakeCoordinator{providers: map[model.ProviderID]*fakeProvider{
		model.ProviderClaude: claude,
		model.ProviderWallet: walletLane,
	}}, settings.Default())
	controller.Refresh(context.Background())
	claudeCalls := claude.refreshes.Load()
	walletCalls := walletLane.refreshes.Load()
	walletLane.snapshot.Limits = []model.UsageLimit{{Label: "OpenRouter $12.50", UsedPercent: 100}}
	claude.snapshot.Limits = []model.UsageLimit{{Label: "Stale", UsedPercent: 99, WindowMinutes: 300}}
	state := controller.RefreshOne(context.Background(), model.ProviderWallet)
	if claude.refreshes.Load() != claudeCalls {
		t.Fatal("refresh one touched another provider")
	}
	if walletLane.refreshes.Load() != walletCalls+1 {
		t.Fatal("the target provider was not refreshed")
	}
	var walletRow, claudeLabel string
	for _, lane := range state.Lanes {
		switch lane.Provider {
		case model.ProviderWallet:
			if len(lane.Rows) == 1 {
				walletRow = lane.Rows[0].Label
			}
		case model.ProviderClaude:
			if len(lane.Rows) == 1 {
				claudeLabel = lane.Rows[0].Label
			}
		}
	}
	if walletRow != "OpenRouter $12.50" {
		t.Fatalf("wallet row = %q", walletRow)
	}
	if claudeLabel != "Session" {
		t.Fatalf("another lane changed: %q", claudeLabel)
	}
}

func TestDetachedSize(t *testing.T) {
	for _, tc := range []struct {
		count int
		w, h  int
	}{
		{0, 116, 132},
		{1, 116, 132},
		{2, 196, 100},
		{3, 288, 100},
		{8, 748, 100},
	} {
		w, h := DetachedSize(tc.count)
		if w != tc.w || h != tc.h {
			t.Errorf("DetachedSize(%d) = (%d,%d), want (%d,%d)", tc.count, w, h, tc.w, tc.h)
		}
	}
}

type resizeCall struct{ width, height int }

func TestDetachProviderAndWallet(t *testing.T) {
	service := newDemoService(t)
	service.mu.Lock()
	service.config.WalletEntries = []wallet.Entry{{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"}}
	service.mu.Unlock()
	shows, hides := 0, 0
	var resizes []resizeCall
	service.setHooks(ServiceHooks{
		ShowDetached: func() { shows++ },
		HideDetached: func() { hides++ },
		ResizeDetached: func(width, height int) {
			resizes = append(resizes, resizeCall{width, height})
		},
	})

	snapshot, err := service.Detach("provider", "claude")
	if err != nil {
		t.Fatalf("detach provider: %v", err)
	}
	if len(snapshot.Detached) != 1 || snapshot.Detached[0].Kind != "provider" || snapshot.Detached[0].ID != "claude" {
		t.Fatalf("provider detached = %+v", snapshot.Detached)
	}
	if shows != 1 || hides != 0 {
		t.Fatalf("hooks show=%d hide=%d", shows, hides)
	}
	if len(resizes) != 1 || resizes[0] != (resizeCall{116, 132}) {
		t.Fatalf("resize after single detach = %+v", resizes)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	var wire map[string]any
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}
	detached, ok := wire["detached"].([]any)
	if !ok || len(detached) != 1 {
		t.Fatalf("snapshot JSON detached = %v", wire["detached"])
	}
	first, ok := detached[0].(map[string]any)
	if !ok || first["kind"] != "provider" || first["id"] != "claude" {
		t.Fatalf("snapshot JSON detached[0] = %v", detached[0])
	}

	// A second target appends: no hide in between, one more show, rack width.
	snapshot, err = service.Detach("wallet", "openrouter")
	if err != nil {
		t.Fatalf("detach wallet: %v", err)
	}
	if len(snapshot.Detached) != 2 ||
		snapshot.Detached[0] != (DetachedTargetDTO{Kind: "provider", ID: "claude"}) ||
		snapshot.Detached[1] != (DetachedTargetDTO{Kind: "wallet", ID: "openrouter"}) {
		t.Fatalf("rack detached = %+v", snapshot.Detached)
	}
	if shows != 2 || hides != 0 {
		t.Fatalf("append hooks show=%d hide=%d", shows, hides)
	}
	if len(resizes) != 2 || resizes[1] != (resizeCall{196, 100}) {
		t.Fatalf("resize after second detach = %+v", resizes)
	}
	if got := service.GetSnapshot().Detached; len(got) != 2 || got[1].Kind != "wallet" || got[1].ID != "openrouter" {
		t.Fatalf("stored targets = %+v", got)
	}

	closed, err := service.CloseDetached()
	if err != nil {
		t.Fatalf("close detached: %v", err)
	}
	if len(closed.Detached) != 0 {
		t.Fatalf("closed snapshot still detached: %+v", closed.Detached)
	}
	if hides != 1 {
		t.Fatalf("close hooks show=%d hide=%d", shows, hides)
	}
	data, err = json.Marshal(closed)
	if err != nil {
		t.Fatalf("marshal closed snapshot: %v", err)
	}
	if strings.Contains(string(data), `"detached"`) {
		t.Fatal("closed snapshot JSON must omit detached")
	}
}

func TestDetachDuplicateIsNoOp(t *testing.T) {
	service := newDemoService(t)
	shows, emits := 0, 0
	var resizes []resizeCall
	service.setHooks(ServiceHooks{
		ShowDetached:   func() { shows++ },
		ResizeDetached: func(width, height int) { resizes = append(resizes, resizeCall{width, height}) },
		Emit:           func(string, any) { emits++ },
	})
	if _, err := service.Detach("provider", "claude"); err != nil {
		t.Fatalf("seed detach: %v", err)
	}
	shows, emits, resizes = 0, 0, nil
	snapshot, err := service.Detach("provider", "claude")
	if err != nil {
		t.Fatalf("duplicate detach: %v", err)
	}
	if len(snapshot.Detached) != 1 {
		t.Fatalf("duplicate detach produced %d targets", len(snapshot.Detached))
	}
	if shows != 0 || emits != 0 || len(resizes) != 0 {
		t.Fatalf("duplicate detach side effects show=%d emit=%d resizes=%+v", shows, emits, resizes)
	}
}

func TestDetachRackFull(t *testing.T) {
	service := newDemoService(t)
	shows := 0
	service.setHooks(ServiceHooks{ShowDetached: func() { shows++ }})
	ids := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	for _, id := range ids {
		if _, err := service.Detach("provider", id); err != nil {
			t.Fatalf("detach %q: %v", id, err)
		}
	}
	shows = 0
	snapshot, err := service.Detach("provider", "overflow")
	if !errors.Is(err, ErrRackFull) {
		t.Fatalf("Detach over capacity err = %v, want ErrRackFull", err)
	}
	if len(snapshot.Detached) != maxRackSlots {
		t.Fatalf("rack length = %d, want %d", len(snapshot.Detached), maxRackSlots)
	}
	if shows != 0 {
		t.Fatalf("rejected detach called ShowDetached %d times", shows)
	}
}

func TestRemoveDetached(t *testing.T) {
	service := newDemoService(t)
	service.mu.Lock()
	service.config.WalletEntries = []wallet.Entry{{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"}}
	service.mu.Unlock()
	shows, hides := 0, 0
	var resizes []resizeCall
	service.setHooks(ServiceHooks{
		ShowDetached:   func() { shows++ },
		HideDetached:   func() { hides++ },
		ResizeDetached: func(width, height int) { resizes = append(resizes, resizeCall{width, height}) },
	})
	for _, target := range []struct{ kind, id string }{
		{"provider", "claude"},
		{"wallet", "openrouter"},
		{"provider", "codex"},
	} {
		if _, err := service.Detach(target.kind, target.id); err != nil {
			t.Fatalf("seed detach %v: %v", target, err)
		}
	}
	resizes = nil

	snapshot, err := service.RemoveDetached("wallet", "openrouter")
	if err != nil {
		t.Fatalf("remove middle: %v", err)
	}
	if len(snapshot.Detached) != 2 ||
		snapshot.Detached[0].ID != "claude" ||
		snapshot.Detached[1].ID != "codex" {
		t.Fatalf("rack after removing middle = %+v", snapshot.Detached)
	}
	if len(resizes) != 1 || resizes[0] != (resizeCall{196, 100}) {
		t.Fatalf("resize after removing middle = %+v", resizes)
	}
	if hides != 0 {
		t.Fatalf("remove middle hid the window")
	}

	snapshot, err = service.RemoveDetached("provider", "claude")
	if err != nil {
		t.Fatalf("remove to one: %v", err)
	}
	if len(snapshot.Detached) != 1 || snapshot.Detached[0].ID != "codex" {
		t.Fatalf("rack after removing to one = %+v", snapshot.Detached)
	}
	if len(resizes) != 2 || resizes[1] != (resizeCall{116, 132}) {
		t.Fatalf("resize after leaving one = %+v", resizes)
	}

	snapshot, err = service.RemoveDetached("provider", "codex")
	if err != nil {
		t.Fatalf("remove last: %v", err)
	}
	if len(snapshot.Detached) != 0 {
		t.Fatalf("rack after removing last = %+v", snapshot.Detached)
	}
	if hides != 1 || shows != 3 {
		t.Fatalf("remove last hooks show=%d hide=%d", shows, hides)
	}

	if _, err := service.RemoveDetached("provider", "missing"); !errors.Is(err, ErrDetachedTarget) {
		t.Fatalf("missing remove err = %v, want ErrDetachedTarget", err)
	}
	if _, err := service.RemoveDetached("other", "claude"); !errors.Is(err, ErrDetachedTarget) {
		t.Fatalf("bad kind remove err = %v, want ErrDetachedTarget", err)
	}
}

func TestReorderDetached(t *testing.T) {
	service := newDemoService(t)
	service.mu.Lock()
	service.config.WalletEntries = []wallet.Entry{{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"}}
	service.mu.Unlock()
	for _, target := range []struct{ kind, id string }{
		{"provider", "claude"},
		{"wallet", "openrouter"},
		{"provider", "codex"},
	} {
		if _, err := service.Detach(target.kind, target.id); err != nil {
			t.Fatalf("seed detach %v: %v", target, err)
		}
	}

	snapshot, err := service.ReorderDetached([]string{"provider:codex", "provider:claude", "wallet:openrouter"})
	if err != nil {
		t.Fatalf("reorder: %v", err)
	}
	want := []string{"codex", "claude", "openrouter"}
	if len(snapshot.Detached) != len(want) {
		t.Fatalf("reordered rack = %+v", snapshot.Detached)
	}
	for i, id := range want {
		if snapshot.Detached[i].ID != id {
			t.Fatalf("reordered rack = %+v, want ids %v", snapshot.Detached, want)
		}
	}

	bad := [][]string{
		{"provider:claude", "provider:claude", "wallet:openrouter"},
		{"provider:claude", "wallet:openrouter"},
		{"provider:claude", "wallet:openrouter", "provider:missing"},
		{"provider:claude", "wallet:openrouter", "other:codex"},
		{"provider:claude", "wallet:openrouter", "codex"},
		{"provider:claude", "wallet:openrouter", "provider:"},
	}
	for _, order := range bad {
		if _, err := service.ReorderDetached(order); !errors.Is(err, ErrDetachedTarget) {
			t.Errorf("ReorderDetached(%v) err = %v, want ErrDetachedTarget", order, err)
		}
	}
	if got := service.GetSnapshot().Detached; len(got) != 3 || got[0].ID != "codex" || got[1].ID != "claude" {
		t.Fatalf("invalid reorder changed state: %+v", got)
	}
}

func TestDetachRejectsInvalidTargets(t *testing.T) {
	service := newDemoService(t)
	service.mu.Lock()
	service.config.WalletEntries = []wallet.Entry{{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"}}
	service.mu.Unlock()
	shows := 0
	service.setHooks(ServiceHooks{ShowDetached: func() { shows++ }})
	if _, err := service.Detach("provider", "claude"); err != nil {
		t.Fatalf("seed detach: %v", err)
	}
	shows = 0

	cases := []struct {
		kind, id string
	}{
		{"wallet", "missing"},
		{"other", "claude"},
		{"provider", ""},
		{"wallet", ""},
		{"", "claude"},
		{"provider", strings.Repeat("x", 121)},
	}
	for _, tc := range cases {
		if _, err := service.Detach(tc.kind, tc.id); !errors.Is(err, ErrDetachedTarget) {
			t.Errorf("Detach(%q, %q) err = %v, want ErrDetachedTarget", tc.kind, tc.id, err)
		}
	}
	if shows != 0 {
		t.Fatalf("invalid detach called ShowDetached %d times", shows)
	}
	if got := service.GetSnapshot().Detached; len(got) != 1 || got[0].Kind != "provider" || got[0].ID != "claude" {
		t.Fatalf("invalid detach changed state: %+v", got)
	}
}

func TestDetachedCustomSizePersistsAndSurvivesRackEdits(t *testing.T) {
	service, path := newPersistentService(t)
	var resizes []resizeCall
	service.setHooks(ServiceHooks{
		ResizeDetached: func(width, height int) {
			resizes = append(resizes, resizeCall{width, height})
		},
	})

	if _, err := service.Detach("provider", "claude"); err != nil {
		t.Fatalf("initial detach: %v", err)
	}
	if len(resizes) != 1 || resizes[0] != (resizeCall{116, 132}) {
		t.Fatalf("initial auto resize = %+v", resizes)
	}

	// Simulate the user dragging a corner of the detached rack and moving it.
	service.persistDetachedSize(240, 220)
	service.persistDetachedPosition(42, 680)
	resizes = nil

	// Adding and removing items must preserve the user's chosen dimensions.
	if _, err := service.Detach("provider", "codex"); err != nil {
		t.Fatalf("second detach: %v", err)
	}
	if _, err := service.RemoveDetached("provider", "codex"); err != nil {
		t.Fatalf("remove detached: %v", err)
	}
	if len(resizes) != 0 {
		t.Fatalf("rack edit overwrote custom size with %+v", resizes)
	}

	// Updating unrelated settings must keep detached geometry intact.
	next := settings.Default()
	next.AlwaysOnTop = true
	if _, err := service.UpdateConfig(next); err != nil {
		t.Fatalf("update config: %v", err)
	}

	// Reload from disk to verify persistence across restarts.
	loaded, err := settings.Load(path)
	if err != nil {
		t.Fatalf("load saved settings: %v", err)
	}
	if loaded.DetachedWidth != 240 || loaded.DetachedHeight != 220 {
		t.Fatalf("saved detached size = %dx%d, want 240x220", loaded.DetachedWidth, loaded.DetachedHeight)
	}
	if !loaded.DetachedPositioned || loaded.DetachedX != 42 || loaded.DetachedY != 680 {
		t.Fatalf("saved detached position = (%d,%d,%v), want (42,680,true)",
			loaded.DetachedX, loaded.DetachedY, loaded.DetachedPositioned)
	}

	// Closing and reopening restores the saved custom dimensions on open.
	if _, err := service.CloseDetached(); err != nil {
		t.Fatalf("close detached: %v", err)
	}
	if _, err := service.Detach("provider", "claude"); err != nil {
		t.Fatalf("reopen detached: %v", err)
	}
	if len(resizes) != 1 || resizes[0] != (resizeCall{240, 220}) {
		t.Fatalf("reopen resize = %+v, want [{240 220}]", resizes)
	}
}

// TestBoundMethodSurface pins the exact method set the frontend calls through
// Call.ByName. A renamed or newly exported method would silently break the
// bridge, so the surface is asserted rather than assumed.
func TestBoundMethodSurface(t *testing.T) {
	type shape struct {
		in     int
		out    int
		errors bool
	}
	want := map[string]shape{
		"GetSnapshot":           {in: 0, out: 1},
		"Refresh":               {in: 0, out: 1},
		"UpdateConfig":          {in: 1, out: 2, errors: true},
		"SetDisplayMode":        {in: 1, out: 2, errors: true},
		"CycleDisplayMode":      {in: 0, out: 2, errors: true},
		"ToggleNanoVertical":    {in: 0, out: 2, errors: true},
		"ReorderLanes":          {in: 1, out: 2, errors: true},
		"InspectProvider":       {in: 1, out: 1},
		"ReconnectProvider":     {in: 1, out: 1},
		"SignInProvider":        {in: 1, out: 1, errors: true},
		"CancelSignIn":          {in: 1, out: 0},
		"SetConnectionMethod":   {in: 2, out: 2, errors: true},
		"OpenURL":               {in: 1, out: 1, errors: true},
		"CheckUpdate":           {in: 0, out: 1},
		"DownloadUpdate":        {in: 0, out: 1},
		"ResizeWindow":          {in: 2, out: 0},
		"MinimizeWindow":        {in: 0, out: 0},
		"HideWindow":            {in: 0, out: 0},
		"OpenMainWindow":        {in: 0, out: 0},
		"ResizePopover":         {in: 2, out: 0},
		"ReloadFrontend":        {in: 0, out: 0},
		"RebuildAndRelaunch":    {in: 0, out: 1, errors: true},
		"QuitApp":               {in: 0, out: 0},
		"GetProviderSVGs":       {in: 0, out: 1},
		"ClearAccountSession":   {in: 1, out: 1, errors: true},
		"OpenSettings":          {in: 0, out: 0},
		"SaveWalletEntry":       {in: 3, out: 2, errors: true},
		"UpdateWalletEntry":     {in: 4, out: 2, errors: true},
		"DeleteWalletEntry":     {in: 1, out: 2, errors: true},
		"CopyWalletEntryKey":    {in: 1, out: 1, errors: true},
		"CheckWalletEntry":      {in: 1, out: 2, errors: true},
		"SignInWallet":          {in: 1, out: 1, errors: true},
		"Detach":                {in: 2, out: 2, errors: true},
		"RemoveDetached":        {in: 2, out: 2, errors: true},
		"ReorderDetached":       {in: 1, out: 2, errors: true},
		"CloseDetached":         {in: 0, out: 2, errors: true},
		"GetWebAccess":          {in: 0, out: 1},
		"GetTailscaleSetup":           {in: 0, out: 1},
		"InstallTailscale":            {in: 0, out: 1},
		"ConnectTailscale":            {in: 0, out: 1},
		"EnableTailscaleFunnel":       {in: 0, out: 1},
		"RestartTailscaleSetup":       {in: 0, out: 1},
		"GetAIStatus":                 {in: 0, out: 1},
		"ListAIModels":                {in: 2, out: 2, errors: true},
		"PreviewAISanitize":           {in: 1, out: 1},
		"ExtractWalletBalanceWithAI":   {in: 2, out: 2, errors: true},
		"SaveConfirmedWalletBalance":   {in: 3, out: 2, errors: true},
		"ClearConfirmedWalletBalance":  {in: 1, out: 2, errors: true},
		"DismissWalletBalanceProposal": {in: 1, out: 2, errors: true},
		"GetCloudConnections":          {in: 0, out: 1},
		"StartCloudLogin":              {in: 1, out: 2, errors: true},
	}

	serviceType := reflect.TypeOf(&Service{})
	errorType := reflect.TypeOf((*error)(nil)).Elem()
	seen := map[string]bool{}
	for i := 0; i < serviceType.NumMethod(); i++ {
		method := serviceType.Method(i)
		expected, ok := want[method.Name]
		if !ok {
			t.Errorf("unexpected exported method %q: the bound surface must stay at 51", method.Name)
			continue
		}
		seen[method.Name] = true
		// Reflect counts the receiver, which Wails does not.
		if got := method.Type.NumIn() - 1; got != expected.in {
			t.Errorf("%s takes %d arguments, want %d", method.Name, got, expected.in)
		}
		if got := method.Type.NumOut(); got != expected.out {
			t.Errorf("%s returns %d values, want %d", method.Name, got, expected.out)
		}
		if expected.errors {
			last := method.Type.Out(method.Type.NumOut() - 1)
			if last != errorType {
				t.Errorf("%s must return an error last, got %s", method.Name, last)
			}
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("bound method %q is missing", name)
		}
	}
	if len(want) != 51 {
		t.Fatalf("the contract is 51 methods, the test knows %d", len(want))
	}
}

func TestWalletAIRepairProposalFlow(t *testing.T) {
	controller, _, _ := newFakeController(t)
	store := wallet.NewMemoryStore()
	if err := store.Save("bedrock", "sk-test-1234567890"); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	source := wallet.NewSource(store)
	entries := []wallet.Entry{{ID: "bedrock", Label: "Bedrock", Endpoint: "https://bedrock-runtime.us-east-1.amazonaws.com"}}
	source.Set(entries)

	calls := 0
	repair := wallet.NewRepairManager(func(_ context.Context, rawText string) (wallet.BalanceProposal, bool, error) {
		calls++
		return wallet.BalanceProposal{
			Amount:     42.50,
			Currency:   "USD",
			Confidence: "high",
			Note:       "budget remaining",
			ModelUsed:  "gemini-2.5-flash",
			SourceUsed: "vertex",
		}, true, nil
	})
	proposal, ok := repair.Attempt(context.Background(), "bedrock", "web-layout-changed", []byte(`{"balance_text":"$42.50"}`))
	if !ok || proposal == nil {
		t.Fatalf("expected proposal, got ok=%v proposal=%v", ok, proposal)
	}
	source.RecordBalance("bedrock", wallet.BalanceState{
		Error:    "no balance API",
		Proposal: proposal,
	})

	cfg := settings.Default()
	cfg.WalletEntries = entries
	service := NewService(ServiceOptions{
		Controller:     controller,
		WalletStore:    store,
		WalletBalances: source,
		WalletRepair:   repair,
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         cfg,
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		Version:        "9.9.9",
		Platform:       "darwin",
	})

	snap := service.GetSnapshot()
	gotProp := snap.WalletBalances["bedrock"].Proposal
	if gotProp == nil || gotProp.Amount != 42.50 || gotProp.Text != "$42.50" || gotProp.Reason != "web-layout-changed" {
		t.Fatalf("snapshot missing expected proposal: %+v", snap.WalletBalances["bedrock"])
	}

	// Dismissing clears the proposal and keeps the same body suppressed during cooldown.
	afterDismiss, err := service.DismissWalletBalanceProposal("bedrock")
	if err != nil {
		t.Fatalf("DismissWalletBalanceProposal: %v", err)
	}
	if afterDismiss.WalletBalances["bedrock"].Proposal != nil {
		t.Fatalf("expected proposal cleared after dismiss, got %+v", afterDismiss.WalletBalances["bedrock"].Proposal)
	}
	if p2, ok2 := repair.Attempt(context.Background(), "bedrock", "web-layout-changed", []byte(`{"balance_text":"$42.50"}`)); ok2 || p2 != nil {
		t.Fatalf("dismissed body must stay suppressed during cooldown, got ok=%v p=%+v", ok2, p2)
	}
	if calls != 1 {
		t.Fatalf("expected 1 extractor call (suppressed after dismiss), got %d", calls)
	}

	// Saving a confirmed balance persists ai-verified fallback and clears repair memory.
	afterSave, err := service.SaveConfirmedWalletBalance("bedrock", 42.50, "USD")
	if err != nil {
		t.Fatalf("SaveConfirmedWalletBalance: %v", err)
	}
	if afterSave.WalletBalances["bedrock"].Source != "ai-verified" || afterSave.WalletBalances["bedrock"].Amount != 42.50 {
		t.Fatalf("expected ai-verified balance saved, got %+v", afterSave.WalletBalances["bedrock"])
	}
}

// TestServiceSnapshotFromController exercises the full path: a live provider
// graph, a controller refresh, and the wire payload built from it.
func TestServiceSnapshotFromController(t *testing.T) {
	controller, _, _ := newFakeController(t)
	service := NewService(ServiceOptions{
		Controller:     controller,
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		Version:        "9.9.9",
		Platform:       "darwin",
		UpdateCheck:    func(context.Context) UpdateStatusDTO { return UpdateStatusDTO{} },
	})

	snapshot := service.Refresh()
	if snapshot.DemoMode {
		t.Fatal("a controller-backed service is not demo mode")
	}
	if len(snapshot.Lanes) != len(defaultViewState().Lanes) {
		t.Fatalf("lanes = %d, want %d", len(snapshot.Lanes), len(defaultViewState().Lanes))
	}
	if snapshot.LastRefresh == "" || snapshot.LastRefreshLabel == "" {
		t.Fatal("a refresh must stamp the snapshot")
	}
	if snapshot.Strings[i18n.KeyTrayShow] == "" {
		t.Fatal("strings must be populated")
	}
	if snapshot.EffectiveLanguage != string(i18n.English) {
		t.Fatalf("effective language = %q", snapshot.EffectiveLanguage)
	}

	var claude LaneDTO
	var grok LaneDTO
	for _, lane := range snapshot.Lanes {
		switch lane.Provider {
		case "claude":
			claude = lane
		case "grok":
			grok = lane
		}
	}
	if claude.Status != string(model.StatusConnected) {
		t.Fatalf("claude status = %q", claude.Status)
	}
	if !claude.Visible {
		t.Fatal("claude must be visible with the shipped settings")
	}
	if len(claude.Rows) != 2 {
		t.Fatalf("claude rows = %d", len(claude.Rows))
	}
	if claude.Rows[0].Countdown == "" || claude.Rows[0].ResetTimeText == "" {
		t.Fatal("live rows must carry countdown and reset text")
	}
	if claude.Rows[0].NanoSlot != "session" || claude.Rows[1].NanoSlot != "weekly" {
		t.Fatalf("nano slots = %q %q", claude.Rows[0].NanoSlot, claude.Rows[1].NanoSlot)
	}
	if claude.CLIVersion != "2.1.215" || claude.CLIPath == "" {
		t.Fatalf("cli details = %+v", claude)
	}
	// Grok ships hidden, so it is reported but not drawn.
	if grok.Visible {
		t.Fatal("grok must stay hidden by default")
	}
	if len(grok.Rows) != 0 {
		t.Fatalf("grok has no provider behind it, rows = %d", len(grok.Rows))
	}
}

func TestPopoverAndDevModeHooks(t *testing.T) {
	service := NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		Demo:           true,
		DevMode:        true,
		DevRepoDir:     "/tmp/fake-repo",
		UpdateCheck:    func(context.Context) UpdateStatusDTO { return UpdateStatusDTO{} },
	})

	snap := service.GetSnapshot()
	if !snap.DevMode || snap.DevRepoDir != "/tmp/fake-repo" {
		t.Fatalf("snapshot dev fields = %v / %q", snap.DevMode, snap.DevRepoDir)
	}

	var gotW, gotH int
	var openedMain, reloaded, rebuilt bool
	service.setHooks(ServiceHooks{
		OpenMainWindow: func() { openedMain = true },
		ResizePopover:  func(w, h int) { gotW, gotH = w, h },
		ReloadFrontend: func() { reloaded = true },
		RebuildAndRelaunch: func(done func()) error {
			rebuilt = true
			done()
			return nil
		},
	})

	service.OpenMainWindow()
	if !openedMain {
		t.Fatal("OpenMainWindow hook not invoked")
	}
	service.ResizePopover(50, 9999)
	if gotW != minPopoverWidth || gotH != maxPopoverHeight {
		t.Fatalf("clamped popover size = %dx%d", gotW, gotH)
	}
	service.ReloadFrontend()
	if !reloaded {
		t.Fatal("ReloadFrontend hook not invoked")
	}
	if err := service.RebuildAndRelaunch(); err != nil || !rebuilt {
		t.Fatalf("RebuildAndRelaunch = %v (rebuilt=%v)", err, rebuilt)
	}

	nonDev := newDemoService(t)
	if err := nonDev.RebuildAndRelaunch(); !errors.Is(err, ErrDevModeDisabled) {
		t.Fatalf("non-dev rebuild err = %v, want ErrDevModeDisabled", err)
	}
	nonDevReloaded := false
	nonDev.setHooks(ServiceHooks{ReloadFrontend: func() { nonDevReloaded = true }})
	nonDev.ReloadFrontend()
	if nonDevReloaded {
		t.Fatal("non-dev ReloadFrontend must not invoke the hook")
	}
}

func TestDevRepoResolutionAndNoCache(t *testing.T) {
	dir := t.TempDir()
	if got := resolveDevRepoDir(dir); got != "" {
		t.Fatalf("invalid repo resolved to %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "frontend"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frontend", "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveDevRepoDir(dir); got != filepath.Clean(dir) {
		t.Fatalf("valid repo resolved to %q, want %q", got, filepath.Clean(dir))
	}
	prevRelease := releaseBuild
	releaseBuild = "true"
	t.Cleanup(func() { releaseBuild = prevRelease })
	if got := resolveDevRepoDir(dir); got != "" {
		t.Fatalf("release build must ignore dev repo %q, got %q", dir, got)
	}
	releaseBuild = prevRelease
	if got := appBundlePath("/Users/test/Applications/QuotaVault.app/Contents/MacOS/QuotaVault"); got != "/Users/test/Applications/QuotaVault.app" {
		t.Fatalf("appBundlePath = %q", got)
	}
	if got := appBundlePath("/tmp/quotavault"); got != "" {
		t.Fatalf("plain binary appBundlePath = %q", got)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	noCacheHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})).ServeHTTP(rec, req)
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestLookPathInResolvesPnpm(t *testing.T) {
	path, err := lookPathIn("pnpm", rebuildPathEnv(os.Environ()))
	if err != nil {
		t.Skipf("pnpm is not installed on this machine: %v", err)
	}
	if !strings.HasSuffix(path, "pnpm") {
		t.Fatalf("resolved %q, want the pnpm executable", path)
	}
	if _, err := lookPathIn("definitely-not-a-real-binary", rebuildPathEnv(os.Environ())); err == nil {
		t.Fatal("an unknown binary must not resolve")
	}
}

type fakeWebSignIn struct {
	started chan model.ProviderID
	block   chan struct{}
	result  error
}

func (f *fakeWebSignIn) SignIn(ctx context.Context, id model.ProviderID) error {
	f.started <- id
	select {
	case <-f.block:
		return f.result
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestWebAuthSignInAndCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	web := &fakeWebSignIn{
		started: make(chan model.ProviderID, 2),
		block:   make(chan struct{}),
	}
	service := NewService(ServiceOptions{
		WebSignIn:        web,
		WebAuthAvailable: true,
		Catalog:          testCatalog(t),
		SystemLanguage:   i18n.English,
		Config:           settings.Default(),
		SettingsPath:     path,
		Platform:         "darwin",
	})

	snapshot := service.GetSnapshot()
	if !snapshot.WebAuthAvailable {
		t.Fatal("expected WebAuthAvailable=true in snapshot")
	}
	for _, lane := range snapshot.Lanes {
		if lane.Provider == string(model.ProviderClaude) && !lane.Connection.SupportsSignIn {
			t.Fatal("claude must report SupportsSignIn when webAuthAvailable is true")
		}
	}

	if err := service.SignInProvider(string(model.ProviderClaudeAuth)); err != nil {
		t.Fatalf("SignInProvider(claude-auth): %v", err)
	}
	select {
	case id := <-web.started:
		if id != model.ProviderClaudeAuth {
			t.Fatalf("started id = %q, want claude-auth", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("web sign-in did not start")
	}

	if err := service.SignInProvider(string(model.ProviderClaude)); !errors.Is(err, ErrSignInInProgress) {
		t.Fatalf("concurrent SignInProvider err = %v, want ErrSignInInProgress", err)
	}

	service.CancelSignIn(string(model.ProviderClaudeAuth))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		service.signInMu.Lock()
		busy := service.signingIn
		service.signInMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// OpenDesign also dispatches through WebSignIn when the webview runtime is available.
	if err := service.SignInProvider(string(model.ProviderOpenDesign)); err != nil {
		t.Fatalf("SignInProvider(opendesign): %v", err)
	}
	select {
	case id := <-web.started:
		if id != model.ProviderOpenDesign {
			t.Fatalf("started id = %q, want opendesign", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("opendesign sign-in did not start")
	}

	// Finish the OpenDesign sign-in and wait for the slot to clear before
	// starting the Claude sign-in.
	close(web.block)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		service.signInMu.Lock()
		busy := service.signingIn
		service.signInMu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Signing into claude (account #1) switches it to Auth on success.
	if err := service.SignInProvider(string(model.ProviderClaude)); err != nil {
		t.Fatalf("SignInProvider(claude): %v", err)
	}
	select {
	case id := <-web.started:
		if id != model.ProviderClaude {
			t.Fatalf("started id = %q, want claude", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("claude sign-in did not start")
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if SelectedConnectionMethod(service.configValue(), model.ProviderClaude) == settings.ConnectionMethodAuth {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("claude method after browser sign-in = %q, want auth", SelectedConnectionMethod(service.configValue(), model.ProviderClaude))
}

func TestWebviewProfileDirsAreDisjoint(t *testing.T) {
	base := t.TempDir()
	ids := append([]model.ProviderID{}, model.ClaudeAccountIDs()...)
	ids = append(ids, model.ProviderOpenDesign)
	dirs := make([]string, 0, len(ids))
	for _, id := range ids {
		dir := webviewProfileDir(base, id)
		if dir == "" {
			t.Fatalf("empty profile dir for %q", id)
		}
		for _, other := range dirs {
			if dir == other || strings.HasPrefix(dir, other+string(os.PathSeparator)) || strings.HasPrefix(other, dir+string(os.PathSeparator)) {
				t.Fatalf("profile dirs overlap: %q vs %q", dir, other)
			}
		}
		dirs = append(dirs, dir)
	}
}

func TestCloudConnectionBoundMethods(t *testing.T) {
	service := newDemoService(t)
	connections := service.GetCloudConnections()
	if len(connections) != 2 {
		t.Fatalf("expected 2 cloud connections, got %d", len(connections))
	}
	if connections[0].Provider != "bedrock" || connections[1].Provider != "vertex" {
		t.Fatalf("unexpected cloud provider order: %+v", connections)
	}
	if _, err := service.StartCloudLogin("azure"); err == nil {
		t.Fatalf("expected unsupported cloud provider to return an error")
	}
}

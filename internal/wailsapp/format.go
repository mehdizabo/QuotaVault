package wailsapp

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf16"

	qdatetime "github.com/mehdizabo/QuotaVault/internal/datetime"
	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/settings"
)

// extraTranslationKeys are shipped in every locale file but have no exported
// i18n key constant. They are still part of the catalog the frontend needs.
var extraTranslationKeys = []string{
	"error.process_exited",
	"error.codex_api_key_no_limits",
	"settings.language_korean",
	"settings.language_english",
}

// catalogKeys are the remaining keys that exist as constants but are absent
// from i18n.RequiredKeys, which is a minimum-viable subset rather than the
// full catalog.
var catalogKeys = []string{
	i18n.KeyCredits,
	i18n.KeyCreditsUnlimited,
	i18n.KeyCreditsToggle,
}

// EffectiveLanguage resolves a stored language choice against the OS locale.
func EffectiveLanguage(config settings.Config, systemLanguage i18n.Language) i18n.Language {
	language := i18n.Language(config.Language)
	if language == i18n.System {
		language = systemLanguage
	}
	if !i18n.IsSupported(language) {
		language = i18n.English
	}
	return language
}

// TranslationStrings returns every catalog key in the effective language. The
// frontend never ships a copy of its own translations: this map is the only
// source of UI text, so a new key needs no frontend change to appear.
func TranslationStrings(catalog *i18n.Catalog, language, systemLanguage i18n.Language) map[string]string {
	if catalog == nil {
		return map[string]string{}
	}
	keys := make([]string, 0, len(i18n.RequiredKeys)+len(catalogKeys)+len(extraTranslationKeys))
	keys = append(keys, i18n.RequiredKeys...)
	keys = append(keys, catalogKeys...)
	keys = append(keys, extraTranslationKeys...)
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = catalog.Text(language, systemLanguage, key)
	}
	return out
}

// LanguageOptions lists the supported languages, each named in its own script.
func LanguageOptions() []LanguageOption {
	out := make([]LanguageOption, 0, len(i18n.Supported))
	for _, language := range i18n.Supported {
		out = append(out, LanguageOption{Code: string(language), Endonym: i18n.Endonym(language)})
	}
	return out
}

// FormatTimestamp renders a UTC instant through the shared date/time setting,
// matching the reset times on the usage rows so no surface bypasses the format
// the user picked.
func FormatTimestamp(value time.Time, config settings.Config, language i18n.Language) string {
	if value.IsZero() {
		return "—"
	}
	formatted, err := qdatetime.FormatUnix(value.Unix(), time.Local, language, qdatetime.Format(config.DateTimeFormat))
	if err != nil {
		return value.Local().Format("15:04")
	}
	return formatted
}

// BuildSnapshot turns controller state and settings into the wire payload.
func BuildSnapshot(state ViewState, config settings.Config, catalog *i18n.Catalog, systemLanguage i18n.Language, now time.Time, meta SnapshotMeta) AppSnapshot {
	config = config.Validated()
	language := EffectiveLanguage(config, systemLanguage)

	byProvider := make(map[model.ProviderID]LaneState, len(state.Lanes))
	for _, lane := range state.Lanes {
		byProvider[lane.Provider] = lane
	}
	shownClaude, severalClaude := claudeAccountsShown(byProvider, config)

	lanes := make([]LaneDTO, 0, len(state.Lanes))
	seen := make(map[model.ProviderID]bool, len(state.Lanes))
	for _, entry := range settings.NormalizeLaneOrder(config.LaneOrder) {
		id := model.ProviderID(entry)
		lane, ok := byProvider[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		lanes = append(lanes, buildLane(lane, config, catalog, language, systemLanguage, now, shownClaude[id], severalClaude, meta))
	}
	// A lane the order does not name (a provider added later) must still reach
	// the frontend rather than disappear silently.
	for _, lane := range state.Lanes {
		if seen[lane.Provider] {
			continue
		}
		seen[lane.Provider] = true
		lanes = append(lanes, buildLane(lane, config, catalog, language, systemLanguage, now, shownClaude[lane.Provider], severalClaude, meta))
	}

	lastRefresh := ""
	if !state.LastRefresh.IsZero() {
		lastRefresh = state.LastRefresh.UTC().Format(time.RFC3339)
	}
	lastRefreshLabel := fmt.Sprintf(
		catalogText(catalog, language, systemLanguage, i18n.KeyLastRefresh),
		FormatTimestamp(state.LastRefresh, config, language),
	)

	return AppSnapshot{
		Lanes:             lanes,
		LastRefresh:       lastRefresh,
		LastRefreshLabel:  lastRefreshLabel,
		Config:            config,
		Strings:           TranslationStrings(catalog, language, systemLanguage),
		Languages:         LanguageOptions(),
		EffectiveLanguage: string(language),
		AppVersion:        meta.AppVersion,
		DemoMode:          meta.DemoMode,
		FirstRun:          meta.FirstRun,
		WebAuthAvailable:  meta.WebAuthAvailable,
		Platform:          meta.Platform,
		DevMode:           meta.DevMode,
		DevRepoDir:        meta.DevRepoDir,
		UpdateStatus:      meta.UpdateStatus,
	}
}

func catalogText(catalog *i18n.Catalog, language, systemLanguage i18n.Language, key string) string {
	if catalog == nil {
		return key
	}
	return catalog.Text(language, systemLanguage, key)
}

func buildLane(lane LaneState, config settings.Config, catalog *i18n.Catalog, language, systemLanguage i18n.Language, now time.Time, claudeShown, severalClaude bool, meta SnapshotMeta) LaneDTO {
	rows := lane.Rows
	if lane.Provider == model.ProviderAntigravity {
		rows = antigravityRowsFor(lane, config).Rows
	}

	dto := LaneDTO{
		Provider:    string(lane.Provider),
		Name:        laneBaseName(lane),
		DisplayName: laneDisplayName(lane, config, severalClaude),
		Plan:        string(lane.Plan),
		Status:      string(lane.Status),
		Error:       string(lane.Error),
		ErrorKey:    lane.ErrorKey,
		ErrorText:   "",
		CLIPath:     lane.CLIPath,
		CLIVersion:  lane.CLIVersion,
		Source:      lane.Source,
		StaleFor:    lane.StaleFor,
		Visible:     laneIsVisible(lane.Provider, config, claudeShown),
		ColorKey:    providerColorKey(lane.Provider, UsageRowState{}),
		IconKind:    string(laneIconKind(lane)),
		Rows:        make([]UsageRowDTO, 0, len(rows)),
	}
	if !lane.FetchedAt.IsZero() {
		dto.FetchedAt = lane.FetchedAt.UTC().Format(time.RFC3339)
	}
	if lane.ErrorKey != "" {
		dto.ErrorText = catalogText(catalog, language, systemLanguage, lane.ErrorKey)
	}
	dto.Credits = creditsDTO(lane, config, language)
	dto.Connection = connectionInfo(lane.Provider, config, catalog, language, systemLanguage, meta.WebAuthAvailable)

	for _, row := range rows {
		dto.Rows = append(dto.Rows, buildRow(lane, row, config, language, systemLanguage, now))
	}
	return dto
}

func buildRow(lane LaneState, row UsageRowState, config settings.Config, language, systemLanguage i18n.Language, now time.Time) UsageRowDTO {
	countdown, resetAt := resetStrings(row, now, config, systemLanguage)
	displayPercent := displayPercent(row, config)
	severity := severityFor(row.Percent, config)
	if lane.Provider == model.ProviderWallet {
		// A wallet row's meter is the service's share of the wallet, so it is
		// neither a usage window to invert nor a quota that can alarm.
		displayPercent = row.Percent
		severity = model.AlertNormal
	}
	if row.UsageUnknown {
		// No consumption figure: a full bar in remaining mode would claim a
		// measurement the provider never made.
		displayPercent = 0
	}
	pace := computePace(lane, row, language, now)
	return UsageRowDTO{
		Label:                row.Label,
		DisplayLabel:         rowDisplayLabel(lane, row, language),
		Percent:              model.ClampPercent(row.Percent),
		DisplayPercent:       roundPercent(displayPercent),
		UsageUnknown:         row.UsageUnknown,
		ResetsAt:             formatInstant(row.ResetsAt),
		WindowMinutes:        row.WindowMinutes,
		Countdown:            countdown,
		ResetTimeText:        resetAt,
		RemainingTimePercent: roundPercent(remainingTimePercent(row, now)),
		Severity:             string(severity),
		Group:                rowGroup(lane.Provider, row),
		ColorKey:             providerColorKey(lane.Provider, row),
		IconKind:             string(providerIconKind(lane.Provider, row)),
		NanoSlot:             nanoSlot(row.WindowMinutes),
		PaceStatus:           pace.Status,
		PaceText:             pace.Text,
		ProjectedPercent:     pace.ProjectedPercent,
	}
}

func formatInstant(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func roundPercent(value float64) float64 {
	return math.Round(model.ClampPercent(value)*100) / 100
}

// displayPercent is what the row's meter and number show: consumption or the
// remaining share, according to the user's display method.
func displayPercent(row UsageRowState, config settings.Config) float64 {
	if config.UsageMode == settings.UsageRemaining {
		return 100 - row.Percent
	}
	return row.Percent
}

func resetProgress(row UsageRowState, now time.Time) float64 {
	if row.DisplayOverride {
		return 100 - model.ClampPercent(row.DisplayRemainingPercent)
	}
	if row.ResetsAt.IsZero() || row.WindowMinutes <= 0 {
		return 0
	}
	remaining := row.ResetsAt.Sub(now).Minutes()
	return 100 - model.ClampPercent(remaining/float64(row.WindowMinutes)*100)
}

// remainingTimePercent drives the reset-time bar: it always shows the
// remaining share of the window, draining toward the reset moment, regardless
// of the Used/Remaining display method. A full bar means the window just
// reset; an empty bar means the reset is due.
func remainingTimePercent(row UsageRowState, now time.Time) float64 {
	return 100 - resetProgress(row, now)
}

// severityFor classifies a row exactly as the desktop meters do.
func severityFor(usedPercent float64, config settings.Config) model.AlertLevel {
	if !config.WarningsEnabled {
		return model.AlertNormal
	}
	return model.ClassifyUsage(usedPercent, config.WarningPercent, config.DangerPercent)
}

func nanoSlot(windowMinutes int) string {
	switch {
	case windowMinutes <= 0:
		return "other"
	case windowMinutes <= 360:
		return "session"
	case windowMinutes <= 10080:
		return "weekly"
	default:
		return "monthly"
	}
}

// rowGroup names the model family a row belongs to, for the grouped
// Antigravity card. Codex model-scoped rows are grouped by their label, which
// the wire contract leaves empty.
func rowGroup(providerID model.ProviderID, row UsageRowState) string {
	if providerID != model.ProviderAntigravity {
		return ""
	}
	if antigravityRowIsGemini(row) {
		return "gemini"
	}
	return "claude"
}

func antigravityRowIsGemini(row UsageRowState) bool {
	return strings.Contains(strings.ToLower(row.Label), "gemini")
}

// antigravityRowsFor keeps only the readings whose half of the Antigravity
// lane the user still shows.
func antigravityRowsFor(lane LaneState, config settings.Config) LaneState {
	filtered := lane
	filtered.Rows = nil
	for _, row := range lane.Rows {
		gemini := antigravityRowIsGemini(row)
		if gemini && config.ShowAGGemini || !gemini && config.ShowAGClaude {
			filtered.Rows = append(filtered.Rows, row)
		}
	}
	return filtered
}

// claudeAccountCount is how many Claude accounts a config asks for, read the
// way validation resolves it: the count, raised to two by the older flag.
func claudeAccountCount(config settings.Config) int {
	count := max(1, config.ClaudeAccounts)
	if config.ShowClaudeAuth && count < 2 {
		count = 2
	}
	return min(settings.MaxClaudeAccounts, count)
}

// accountCount is the number of accounts of a family the config asks for.
func accountCount(config settings.Config, id model.ProviderID) int {
	if model.IsCodexAccount(id) {
		return max(1, min(settings.MaxCodexAccounts, config.CodexAccounts))
	}
	if model.IsClaudeAccount(id) {
		return claudeAccountCount(config)
	}
	return 1
}

// claudeAccountsShown reports which Claude accounts are drawn and whether more
// than one is, which is what decides between the plain "Claude" label and the
// per-account names. An account is drawn when it exists, Claude is shown, and
// it is within the configured count. The first account is the one exception:
// its Auto fallback shares the second account's browser profile, so that
// duplicate is hidden. Explicit Auth uses its own profile.
func claudeAccountsShown(lanes map[model.ProviderID]LaneState, config settings.Config) (shown map[model.ProviderID]bool, several bool) {
	shown = make(map[model.ProviderID]bool, settings.MaxClaudeAccounts)
	count := 0
	for _, id := range model.ClaudeAccountIDs() {
		lane, present := lanes[id]
		if !present || !config.ShowClaude || model.ClaudeAccountIndex(id) > claudeAccountCount(config) {
			continue
		}
		if id == model.ProviderClaude && claudeAccountCount(config) >= 2 && lane.Source == model.SourceWebSignIn && config.ConnectionMethods[string(id)] != settings.ConnectionMethodAuth {
			continue
		}
		shown[id] = true
		count++
	}
	return shown, count >= 2
}

func claudeAccountDisplayName(config settings.Config, id model.ProviderID, dual bool) string {
	if !dual {
		return "Claude"
	}
	if label := config.AccountLabels[string(id)]; label != "" {
		return label
	}
	// The first two keep the names they have always had; later accounts are
	// numbered until the user names them.
	switch index := model.ClaudeAccountIndex(id); {
	case id == model.ProviderClaudeAuth:
		return "Claude Auth"
	case index >= 3:
		return fmt.Sprintf("Claude %d", index)
	}
	return "Claude CLI"
}

func accountLabelsVisible(config settings.Config, id model.ProviderID) bool {
	return accountCount(config, id) >= 2 && ((model.IsClaudeAccount(id) && config.ShowClaude) || (model.IsCodexAccount(id) && config.ShowCodex))
}

func accountDisplayName(config settings.Config, id model.ProviderID) string {
	if model.IsClaudeAccount(id) {
		return claudeAccountDisplayName(config, id, accountLabelsVisible(config, id))
	}
	if !model.IsCodexAccount(id) {
		return string(id)
	}
	if accountCount(config, id) == 1 {
		return "Codex"
	}
	if label := config.AccountLabels[string(id)]; label != "" {
		return label
	}
	if id == model.ProviderCodex {
		return "Codex CLI"
	}
	return fmt.Sprintf("Codex %d", model.CodexAccountIndex(id))
}

// laneBaseName is the provider's own name, before account labels apply.
func laneBaseName(lane LaneState) string {
	if lane.Name != "" {
		return lane.Name
	}
	switch lane.Provider {
	case model.ProviderClaude:
		return "Claude"
	case model.ProviderCodex:
		return "Codex"
	case model.ProviderAntigravity:
		return "Antigravity"
	case model.ProviderGrok:
		return "Grok"
	case model.ProviderOpencode:
		return "OpenCode"
	case model.ProviderTokenHarbor:
		return "Token Harbor"
	case model.ProviderSideren:
		return "Sideren"
	case model.ProviderOpenDesign:
		return "OpenDesign"
	case model.ProviderWallet:
		return "Wallet"
	}
	return string(lane.Provider)
}

// laneDisplayName is the header label for a lane: the plain provider name
// until a second account of the same family exists.
func laneDisplayName(lane LaneState, config settings.Config, severalClaude bool) string {
	switch {
	case model.IsClaudeAccount(lane.Provider):
		return claudeAccountDisplayName(config, lane.Provider, severalClaude)
	case model.IsCodexAccount(lane.Provider):
		return accountDisplayName(config, lane.Provider)
	case lane.Name != "":
		return lane.Name
	case lane.Provider == model.ProviderAntigravity:
		return "Antigravity"
	case lane.Provider == model.ProviderGrok:
		return "Grok"
	case lane.Provider == model.ProviderOpencode:
		return "OpenCode"
	case lane.Provider == model.ProviderTokenHarbor:
		return "Token Harbor"
	case lane.Provider == model.ProviderSideren:
		return "Sideren"
	case lane.Provider == model.ProviderOpenDesign:
		return "OpenDesign"
	}
	return string(lane.Provider)
}

// laneIsVisible reports whether the lane is drawn under the current settings.
func laneIsVisible(id model.ProviderID, config settings.Config, claudeShown bool) bool {
	switch id {
	case model.ProviderClaude, model.ProviderClaudeAuth, model.ProviderClaude3, model.ProviderClaude4, model.ProviderClaude5:
		return claudeShown
	case model.ProviderCodex, model.ProviderCodex2, model.ProviderCodex3, model.ProviderCodex4, model.ProviderCodex5:
		return config.ShowCodex && model.CodexAccountIndex(id) <= accountCount(config, id)
	case model.ProviderAntigravity:
		return config.ShowAGGemini || config.ShowAGClaude
	case model.ProviderGrok:
		return config.ShowGrok
	case model.ProviderOpencode:
		return config.ShowOpencode
	case model.ProviderTokenHarbor:
		return config.ShowTokenHarbor
	case model.ProviderSideren:
		return config.ShowSideren
	case model.ProviderOpenDesign:
		return config.ShowOpenDesign
	case model.ProviderWallet:
		return len(config.WalletEntries) > 0
	}
	return false
}

// providerColorKey names the settings entry that colours a row, which is also
// the palette key the frontend uses.
func providerColorKey(id model.ProviderID, row UsageRowState) string {
	if model.IsClaudeAccount(id) {
		return string(id)
	}
	if model.IsCodexAccount(id) {
		return string(id)
	}
	if id == model.ProviderGrok {
		return "grok"
	}
	if id == model.ProviderOpencode {
		return "opencode"
	}
	if id == model.ProviderTokenHarbor {
		return "tokenharbor"
	}
	if id == model.ProviderSideren {
		return "sideren"
	}
	if id == model.ProviderOpenDesign {
		return "opendesign"
	}
	if id == model.ProviderWallet {
		return "wallet"
	}
	if id == model.ProviderAntigravity && antigravityRowIsGemini(row) {
		return "antigravity-gemini"
	}
	if id == model.ProviderAntigravity {
		return "antigravity"
	}
	return string(id)
}

// ProviderIconKind names the shipped SVG a lane or row draws.
type ProviderIconKind string

const (
	ProviderIconClaude   ProviderIconKind = "claude"
	ProviderIconCodex    ProviderIconKind = "codex"
	ProviderIconGemini   ProviderIconKind = "antigravity-gemini"
	ProviderIconAGClaude ProviderIconKind = "antigravity-claude"
	ProviderIconGrok     ProviderIconKind = "grok"
	ProviderIconOpencode ProviderIconKind = "opencode"
	// ProviderIconTokenHarbor is the lighthouse mark Token Harbor draws.
	ProviderIconTokenHarbor ProviderIconKind = "tokenharbor"
	// ProviderIconSideren is the Sideren glyph.
	ProviderIconSideren ProviderIconKind = "sideren"
	// ProviderIconOpenDesign is the OpenDesign Cloud mark.
	ProviderIconOpenDesign ProviderIconKind = "opendesign"
	// ProviderIconWallet is the wallet lane mark.
	ProviderIconWallet ProviderIconKind = "wallet"
)

func providerIconKind(id model.ProviderID, row UsageRowState) ProviderIconKind {
	switch id {
	case model.ProviderClaude, model.ProviderClaudeAuth, model.ProviderClaude3, model.ProviderClaude4, model.ProviderClaude5:
		return ProviderIconClaude
	case model.ProviderCodex, model.ProviderCodex2, model.ProviderCodex3, model.ProviderCodex4, model.ProviderCodex5:
		return ProviderIconCodex
	case model.ProviderAntigravity:
		if antigravityRowIsGemini(row) {
			return ProviderIconGemini
		}
		return ProviderIconAGClaude
	case model.ProviderGrok:
		return ProviderIconGrok
	case model.ProviderOpencode:
		return ProviderIconOpencode
	case model.ProviderTokenHarbor:
		return ProviderIconTokenHarbor
	case model.ProviderSideren:
		return ProviderIconSideren
	case model.ProviderOpenDesign:
		return ProviderIconOpenDesign
	case model.ProviderWallet:
		return ProviderIconWallet
	}
	return ProviderIconClaude
}

// laneIconKind picks the mark for a whole provider group. Antigravity is the
// only lane that draws two different logos across its rows, so its header
// follows the first row it actually shows.
func laneIconKind(lane LaneState) ProviderIconKind {
	if len(lane.Rows) > 0 {
		return providerIconKind(lane.Provider, lane.Rows[0])
	}
	return providerIconKind(lane.Provider, UsageRowState{})
}

// creditsWorthShowing keeps the surface quiet for accounts that never bought
// credits: they report a zero balance with the feature off, and "Credits 0" is
// noise, not data. A server-side HasCredits flag still shows a spent-down zero
// balance, and a positive balance shows even on older CLI responses that omit
// the flag entirely.
func creditsWorthShowing(credits *model.Credits) bool {
	if credits == nil {
		return false
	}
	return credits.Unlimited || credits.Spend != nil || credits.HasCredits ||
		credits.Balance > 0 || credits.ResetCredits > 0
}

// laneCreditsVisible combines "the provider reported credits" with the
// per-provider visibility toggle from Settings.
func laneCreditsVisible(id model.ProviderID, credits *model.Credits, config settings.Config) bool {
	if !creditsWorthShowing(credits) {
		return false
	}
	switch {
	case model.IsClaudeAccount(id):
		return config.ShowClaudeCredits
	case model.IsCodexAccount(id):
		return config.ShowCodexCredits
	}
	return true
}

func creditsDTO(lane LaneState, config settings.Config, language i18n.Language) *CreditsDTO {
	if lane.Credits == nil {
		return nil
	}
	balanceText := i18n.FormatDecimal(language, lane.Credits.Balance)
	if lane.Credits.Currency == "USD" {
		// Two cents is too coarse for a wallet: a sub-cent balance keeps four
		// decimals instead of rounding to $0.
		decimals := 2
		if lane.Credits.Balance > 0 && lane.Credits.Balance < 0.01 {
			decimals = 4
		}
		balanceText = "$" + i18n.FixedDecimal(language, lane.Credits.Balance, decimals)
	}
	return &CreditsDTO{
		Balance:         lane.Credits.Balance,
		BalanceText:     balanceText,
		ResetCredits:    lane.Credits.ResetCredits,
		HasResetCredits: lane.Credits.ResetCredits > 0,
		Show:            laneCreditsVisible(lane.Provider, lane.Credits, config),
	}
}

// connectionMethods are the sign-in routes a provider offers, in the order the
// connection card lists them.
const (
	connectionMethodCLI   = settings.ConnectionMethodCLI
	connectionMethodAuth  = settings.ConnectionMethodAuth
	connectionMethodIDE   = settings.ConnectionMethodIDE
	connectionMethodOther = settings.ConnectionMethodOther
)

func connectionMethodsFor(id model.ProviderID) []string {
	switch model.AccountFamily(id) {
	case model.ProviderClaude:
		return []string{connectionMethodCLI, connectionMethodAuth, connectionMethodOther}
	case model.ProviderCodex:
		return []string{connectionMethodCLI, connectionMethodAuth}
	}
	switch id {
	case model.ProviderAntigravity:
		// Both routes are listed so the card can show which one is serving the
		// lane. The provider picks between them itself.
		return []string{connectionMethodCLI, connectionMethodIDE}
	case model.ProviderGrok, model.ProviderOpencode, model.ProviderTokenHarbor, model.ProviderSideren:
		return []string{connectionMethodCLI}
	case model.ProviderOpenDesign:
		return []string{connectionMethodAuth}
	}
	return nil
}

// defaultConnectionMethod is what a provider uses when the user has not chosen
// anything. Configs written before the selector shipped land here unchanged.
func defaultConnectionMethod(id model.ProviderID) string {
	if model.AccountFamily(id) != "" && model.AccountIndex(id) >= 2 {
		return connectionMethodAuth
	}
	// Antigravity stored "ide" before its card listed both routes.
	if id == model.ProviderAntigravity {
		return connectionMethodIDE
	}
	methods := connectionMethodsFor(id)
	if len(methods) == 0 {
		return connectionMethodCLI
	}
	return methods[0]
}

// SelectedConnectionMethod resolves the stored choice against what the
// provider actually offers. A stored method the provider no longer supports
// falls back to the default rather than leaving the row with nothing active.
func SelectedConnectionMethod(config settings.Config, id model.ProviderID) string {
	stored, ok := config.ConnectionMethods[string(id)]
	if !ok {
		return defaultConnectionMethod(id)
	}
	for _, method := range connectionMethodsFor(id) {
		if method == stored {
			return stored
		}
	}
	return defaultConnectionMethod(id)
}

// connectionSignInCommand is the official CLI's own sign-in command. The bare
// program name would start an interactive session instead, which tells the
// user nothing about signing in.
func connectionSignInCommand(id model.ProviderID) string {
	if id == model.ProviderAntigravity {
		// The IDE holds the session; there is no CLI sign-in to print.
		return ""
	}
	if model.IsClaudeAccount(id) {
		return "claude auth login"
	}
	if id == model.ProviderGrok {
		return "grok login"
	}
	if id == model.ProviderOpencode {
		return "opencode auth login"
	}
	if id == model.ProviderTokenHarbor {
		return "tokenharbor auth login"
	}
	if id == model.ProviderSideren {
		// The key is created in the dashboard; there is no CLI sign-in to print.
		return ""
	}
	if id == model.ProviderOpenDesign {
		// OpenDesign signs in through the embedded browser (Google SSO / web).
		return ""
	}
	return "codex login"
}

const (
	claudeInstallURL     = "https://code.claude.com/docs/en/quickstart"
	codexInstallURL      = "https://developers.openai.com/codex/cli/"
	claudeInstallCommand = "npm install -g @anthropic-ai/claude-code"
	codexInstallCommand  = "npm install -g @openai/codex"
	claudeSearchPaths    = `PATH · %USERPROFILE%\.local\bin · %LOCALAPPDATA%\Programs\Claude`
	codexSearchPaths     = `PATH · %LOCALAPPDATA%\Programs\OpenAI\Codex\bin`
	grokInstallURL       = "https://docs.x.ai/docs/grok-build"
	grokInstallCommand   = "winget install xAI.GrokBuild"
	// Grok is read from the CLI credential file rather than a located
	// executable, so the search hint names the file the app actually reads.
	grokSearchPaths        = `%USERPROFILE%\.grok\auth.json`
	opencodeInstallURL     = "https://opencode.ai/docs/"
	opencodeInstallCommand = "npm install -g opencode-ai"
	// OpenCode is read from the CLI credential database rather than a located
	// executable, so the search hint names the store the app actually reads.
	opencodeSearchPaths       = `%USERPROFILE%\.local\share\opencode\opencode.db`
	tokenharborInstallURL     = "https://tokenharbor.ai/docs/"
	tokenharborInstallCommand = "npm install -g tokenharbor"
	// Token Harbor is read from the CLI key store rather than a located
	// executable, so the search hint names the file the app actually reads.
	tokenharborSearchPaths = `%USERPROFILE%\.tokenharbor\config.json`
	// Sideren is read from the key stored for opencode, not from a CLI.
	siderenInstallURL  = "https://docs.sideren.io/"
	siderenSearchPaths = `~/.config/opencode/opencode.json · SIDEREN_API_KEY`
	// OpenDesign reads its billing snapshot from the signed-in Cloud session.
	opendesignInstallURL  = "https://open-design.ai/cloud/"
	opendesignSearchPaths = `OpenDesign Cloud (Google / Web sign-in)`
)

func connectionInstallDetails(id model.ProviderID) (name, installCommand, signIn, verify, searchPaths string) {
	switch {
	case model.IsClaudeAccount(id):
		return "Claude CLI", claudeInstallCommand, "claude auth login", "claude --version", claudeSearchPaths
	case id == model.ProviderAntigravity:
		// Antigravity is an IDE integration: nothing to install, the app only
		// talks to it (on macOS through the local LSP, since the agy CLI
		// route exists on Windows only).
		return "Antigravity IDE", "", "", "agy --version", "PATH · ~/.local/bin/agy · Antigravity.app"
	case id == model.ProviderGrok:
		return "Grok CLI", grokInstallCommand, "grok login", "grok --version", grokSearchPaths
	case id == model.ProviderOpencode:
		return "OpenCode CLI", opencodeInstallCommand, "opencode auth login", "opencode --version", opencodeSearchPaths
	case id == model.ProviderTokenHarbor:
		return "Token Harbor CLI", tokenharborInstallCommand, "tokenharbor auth login", "tokenharbor --version", tokenharborSearchPaths
	case id == model.ProviderSideren:
		// The key is issued by the dashboard: nothing to install.
		return "Sideren", "", "", "", siderenSearchPaths
	case id == model.ProviderOpenDesign:
		// Signed in through the embedded browser; no CLI to install.
		return "OpenDesign", "", "", "", opendesignSearchPaths
	}
	return "Codex CLI", codexInstallCommand, "codex login", "codex --version", codexSearchPaths
}

func connectionInstallURL(id model.ProviderID) string {
	switch {
	case model.IsClaudeAccount(id):
		return claudeInstallURL
	case id == model.ProviderAntigravity:
		return ""
	case id == model.ProviderGrok:
		return grokInstallURL
	case id == model.ProviderOpencode:
		return opencodeInstallURL
	case id == model.ProviderTokenHarbor:
		return tokenharborInstallURL
	case id == model.ProviderSideren:
		return siderenInstallURL
	case id == model.ProviderOpenDesign:
		return opendesignInstallURL
	}
	return codexInstallURL
}

func connectionHelpKeys(id model.ProviderID) (string, string, string) {
	switch {
	case model.IsCodexAccount(id):
		return i18n.KeyHelpCodexTitle, i18n.KeyHelpCodex, i18n.KeyHelpCodexRetry
	case id == model.ProviderAntigravity:
		return i18n.KeyHelpAntigravityTitle, i18n.KeyHelpAntigravity, i18n.KeyHelpAntigravityRetry
	case id == model.ProviderGrok:
		return i18n.KeyHelpGrokTitle, i18n.KeyHelpGrok, i18n.KeyHelpGrokRetry
	case id == model.ProviderOpencode:
		return i18n.KeyHelpOpencodeTitle, i18n.KeyHelpOpencode, i18n.KeyHelpOpencodeRetry
	case id == model.ProviderTokenHarbor:
		return i18n.KeyHelpTokenHarborTitle, i18n.KeyHelpTokenHarbor, i18n.KeyHelpTokenHarborRetry
	case id == model.ProviderSideren:
		return i18n.KeyHelpSiderenTitle, i18n.KeyHelpSideren, i18n.KeyHelpSiderenRetry
	case id == model.ProviderOpenDesign:
		return i18n.KeyHelpOpenDesignTitle, i18n.KeyHelpOpenDesign, i18n.KeyHelpOpenDesignRetry
	}
	return i18n.KeyHelpClaudeTitle, i18n.KeyHelpClaude, i18n.KeyHelpClaudeRetry
}

// supportsSignIn reports whether SignInProvider can actually start a sign-in
// for this provider in this build. Codex has its own browser flow; Claude and
// OpenDesign use the embedded auth webview, which only exists when available.
func supportsSignIn(id model.ProviderID, webAuthAvailable bool) bool {
	if model.IsCodexAccount(id) {
		return true
	}
	return (model.IsClaudeAccount(id) || id == model.ProviderOpenDesign) && webAuthAvailable
}

func connectionInfo(id model.ProviderID, config settings.Config, catalog *i18n.Catalog, language, systemLanguage i18n.Language, webAuthAvailable bool) ConnectionInfoDTO {
	_, installCommand, _, _, searchPaths := connectionInstallDetails(id)
	titleKey, bodyKey, retryKey := connectionHelpKeys(id)
	return ConnectionInfoDTO{
		Provider:         string(id),
		SupportedMethods: connectionMethodsFor(id),
		ActiveMethod:     SelectedConnectionMethod(config, id),
		SignInCommand:    connectionSignInCommand(id),
		InstallCommand:   installCommand,
		SearchPaths:      searchPaths,
		DocsURL:          connectionInstallURL(id),
		HelpTitle:        catalogText(catalog, language, systemLanguage, titleKey),
		HelpBody:         catalogText(catalog, language, systemLanguage, bodyKey),
		HelpRetry:        catalogText(catalog, language, systemLanguage, retryKey),
		SupportsSignIn:   supportsSignIn(id, webAuthAvailable),
	}
}

// rowDisplayLabel is the localized label a usage row shows.
func rowDisplayLabel(lane LaneState, row UsageRowState, language i18n.Language) string {
	if language == i18n.Korean {
		return koreanUsageLabel(lane, row)
	}
	return englishUsageLabel(lane, row)
}

func koreanUsageLabel(lane LaneState, row UsageRowState) string {
	if model.IsClaudeAccount(lane.Provider) && strings.Contains(strings.ToLower(row.Label), "fable") {
		return "Fable 주간"
	}
	if lane.Provider == model.ProviderAntigravity {
		group := "Claude"
		if antigravityRowIsGemini(row) {
			group = "Gemini"
		}
		if period := koreanUsagePeriodLabel(row.WindowMinutes); period != "" {
			return group + " " + period
		}
		return group
	}
	if model.IsCodexAccount(lane.Provider) {
		// A model-scoped limit names its group ("Spark 세션"); the account-wide
		// limit keeps the bare period, as the lane header already says Codex.
		if group := codexRowGroup(row); group != "" {
			if period := koreanUsagePeriodLabel(row.WindowMinutes); period != "" {
				return group + " " + period
			}
			return group
		}
	}
	if row.DisplayLabel != "" {
		localized := koreanDisplayLabel(row.DisplayLabel)
		if localized != row.DisplayLabel || strings.Contains(row.DisplayLabel, " · ") || strings.Contains(row.DisplayLabel, " (") {
			return localized
		}
	}
	if period := koreanUsagePeriodLabel(row.WindowMinutes); period != "" {
		return period
	}
	if row.DisplayLabel != "" {
		return row.DisplayLabel
	}
	return usageLabel(row, false)
}

func koreanDisplayLabel(label string) string {
	for _, base := range []string{"Weekly", "주간"} {
		if strings.HasPrefix(label, base+" · ") || strings.HasPrefix(label, base+" (") || label == base {
			return "주간" + strings.TrimPrefix(label, base)
		}
	}
	for _, base := range []string{"Session", "세션"} {
		if strings.HasPrefix(label, base+" · ") || strings.HasPrefix(label, base+" (") || label == base {
			return "세션" + strings.TrimPrefix(label, base)
		}
	}
	return label
}

func koreanUsagePeriodLabel(minutes int) string {
	switch {
	case minutes == 300:
		return "세션"
	case minutes >= 43200:
		return "월간"
	case minutes >= 10080:
		return "주간"
	default:
		return ""
	}
}

func englishUsageLabel(lane LaneState, row UsageRowState) string {
	if model.IsClaudeAccount(lane.Provider) && strings.Contains(strings.ToLower(row.Label), "fable") {
		return "Fable Weekly"
	}
	if lane.Provider == model.ProviderAntigravity {
		group := "Claude"
		if antigravityRowIsGemini(row) {
			group = "Gemini"
		}
		if period := usagePeriodLabel(row.WindowMinutes); period != "" {
			return group + " " + period
		}
		return group
	}
	if model.IsCodexAccount(lane.Provider) {
		// Mirrors the Korean path: model-scoped rows say which model, the
		// account-wide row says only the period.
		if group := codexRowGroup(row); group != "" {
			if period := usagePeriodLabel(row.WindowMinutes); period != "" {
				return group + " " + period
			}
			return group
		}
	}
	if strings.Contains(row.DisplayLabel, " · ") || strings.Contains(row.DisplayLabel, "(") {
		return row.DisplayLabel
	}
	if period := usagePeriodLabel(row.WindowMinutes); period != "" {
		return period
	}
	if row.DisplayLabel != "" {
		return row.DisplayLabel
	}
	return usageLabel(row, false)
}

func usagePeriodLabel(minutes int) string {
	switch {
	case minutes == 300:
		return "Session"
	case minutes >= 43200:
		return "Monthly"
	case minutes >= 10080:
		return "Weekly"
	default:
		return ""
	}
}

// usageLabel is the canonical, language-neutral row label the controller
// de-duplicates across a lane, before the display language is applied.
func usageLabel(row UsageRowState, compact bool) string {
	if !compact && row.DisplayLabel != "" {
		return row.DisplayLabel
	}
	value := row.Label
	if compact {
		switch value {
		case "Claude and GPT models", "Claude/GPT Models":
			return "AG Claude"
		case "Gemini Models":
			return "AG Gemini"
		}
	} else {
		suffix := ""
		switch {
		case row.WindowMinutes == 300:
			suffix = " 5H"
		case row.WindowMinutes >= 43200:
			suffix = " 30D"
		case row.WindowMinutes >= 10080:
			suffix = " 7D"
		}
		switch value {
		case "Claude and GPT models", "Claude/GPT Models":
			return "Claude/GPT" + suffix
		case "Gemini Models":
			return "Gemini" + suffix
		}
	}
	if len([]rune(value)) > 14 {
		return string([]rune(value)[:14])
	}
	return value
}

// resetStrings renders the countdown and the absolute reset time for a row.
func resetStrings(row UsageRowState, now time.Time, config settings.Config, systemLanguage i18n.Language) (string, string) {
	if row.DisplayOverride {
		return row.DisplayRemaining, row.DisplayReset
	}
	if row.ResetsAt.IsZero() {
		return "", ""
	}
	d := row.ResetsAt.Sub(now)
	if d < 0 {
		d = 0
	}
	until := humanCountdown(d)
	language := i18n.Language(config.Language)
	if language == i18n.System {
		language = systemLanguage
	}
	if !i18n.IsSupported(language) {
		language = i18n.English
	}
	at, err := qdatetime.FormatUnix(row.ResetsAt.Unix(), time.Local, language, qdatetime.Format(config.DateTimeFormat))
	if err != nil {
		at = row.ResetsAt.Local().Format("15:04")
	}
	return until, at
}

// humanCountdown renders a reset distance the way the widget always has:
// "6d 12h", "2h 27m", "45m", and "<1m" for the final minute.
func humanCountdown(d time.Duration) string {
	if d < time.Minute {
		return "<1m"
	}
	totalMinutes := int(d / time.Minute)
	days := totalMinutes / (24 * 60)
	hours := (totalMinutes % (24 * 60)) / 60
	minutes := totalMinutes % 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

// BuildTrayTooltip returns the tray hover summary for the current state. It
// deliberately accepts only view state and non-secret display settings, so
// credentials, account identifiers, and provider source details cannot enter
// the tooltip.
func BuildTrayTooltip(state ViewState, config settings.Config, systemLanguage i18n.Language, now time.Time) string {
	config = config.Validated()
	byProvider := make(map[model.ProviderID]LaneState, len(state.Lanes))
	for _, lane := range state.Lanes {
		byProvider[lane.Provider] = lane
	}
	shown, several := claudeAccountsShown(byProvider, config)
	lines := make([]string, 0, len(state.Lanes))
	for _, lane := range trayTooltipLanes(state, config) {
		if lane.Status != model.StatusConnected {
			continue
		}
		if model.IsClaudeAccount(lane.Provider) && !shown[lane.Provider] {
			continue
		}
		row, ok := highestVisibleUsageRow(lane, config)
		if !ok {
			continue
		}
		if model.IsCodexAccount(lane.Provider) {
			if model.CodexAccountIndex(lane.Provider) > accountCount(config, lane.Provider) {
				continue
			}
			if accountCount(config, lane.Provider) > 1 {
				lane.Name = accountDisplayName(config, lane.Provider)
			}
		}
		if model.IsClaudeAccount(lane.Provider) {
			lane.Name = claudeAccountDisplayName(config, lane.Provider, several)
		}
		until, _ := resetStrings(row, now, config, systemLanguage)
		countdown := strings.ReplaceAll(until, " ", "")
		if row.UsageUnknown {
			// No consumption figure to quote, so the line carries the reset
			// countdown alone rather than an invented percentage.
			lines = append(lines, fmt.Sprintf("%s · %s", lane.Name, countdown))
			continue
		}
		lines = append(lines, fmt.Sprintf("%s %s%% · %s", lane.Name, formatUsagePercent(row.Percent), countdown))
	}
	return combineTrayTooltip(trayTooltipAppName, lines)
}

const (
	trayTooltipAppName       = "QuotaVault"
	trayTooltipMaxUTF16Units = 127
)

// trayTooltipLanes walks the lanes in the order the user arranged them, so the
// tooltip reads top to bottom the way the window does. A lane the order does
// not name is dropped here rather than appended: the tooltip only ever lists
// providers this build knows, and NormalizeLaneOrder names all of them.
func trayTooltipLanes(state ViewState, config settings.Config) []LaneState {
	lanes := make(map[model.ProviderID]LaneState, len(state.Lanes))
	for _, lane := range state.Lanes {
		lanes[lane.Provider] = lane
	}
	ordered := make([]LaneState, 0, len(state.Lanes))
	for _, entry := range settings.NormalizeLaneOrder(config.LaneOrder) {
		if lane, ok := lanes[model.ProviderID(entry)]; ok {
			ordered = append(ordered, lane)
		}
	}
	return ordered
}

func highestVisibleUsageRow(lane LaneState, config settings.Config) (UsageRowState, bool) {
	switch {
	case model.IsClaudeAccount(lane.Provider):
		// Which Claude accounts show is decided once, by claudeAccountsShown;
		// the caller has already applied it, so every account that reaches
		// here is drawn.
		if !config.ShowClaude {
			return UsageRowState{}, false
		}
	case model.IsCodexAccount(lane.Provider):
		if !config.ShowCodex {
			return UsageRowState{}, false
		}
	case lane.Provider == model.ProviderAntigravity:
		if !config.ShowAGGemini && !config.ShowAGClaude {
			return UsageRowState{}, false
		}
	case lane.Provider == model.ProviderGrok:
		if !config.ShowGrok {
			return UsageRowState{}, false
		}
	case lane.Provider == model.ProviderOpencode:
		if !config.ShowOpencode {
			return UsageRowState{}, false
		}
	case lane.Provider == model.ProviderTokenHarbor:
		if !config.ShowTokenHarbor {
			return UsageRowState{}, false
		}
	case lane.Provider == model.ProviderSideren:
		if !config.ShowSideren {
			return UsageRowState{}, false
		}
	default:
		return UsageRowState{}, false
	}

	var selected UsageRowState
	found := false
	for _, row := range lane.Rows {
		if lane.Provider == model.ProviderAntigravity {
			gemini := antigravityRowIsGemini(row)
			if gemini && !config.ShowAGGemini || !gemini && !config.ShowAGClaude {
				continue
			}
		}
		if !found || row.Percent > selected.Percent {
			selected = row
			found = true
		}
	}
	return selected, found
}

// combineTrayTooltip is pure so the Windows UTF-16 boundary can be verified
// without creating a desktop application or registering a tray icon. Whole
// trailing lines are omitted instead of allowing Windows to truncate a line in
// the middle.
func combineTrayTooltip(appName string, lines []string) string {
	tooltip := ""
	for _, line := range lines {
		if line == "" {
			continue
		}
		candidate := line
		if tooltip != "" {
			candidate = tooltip + "\n" + line
		}
		if utf16CodeUnits(candidate) > trayTooltipMaxUTF16Units {
			break
		}
		tooltip = candidate
	}
	if tooltip != "" {
		return tooltip
	}
	return truncateUTF16(appName, trayTooltipMaxUTF16Units)
}

func utf16CodeUnits(value string) int {
	return len(utf16.Encode([]rune(value)))
}

func truncateUTF16(value string, maximum int) string {
	if maximum <= 0 {
		return ""
	}
	var output strings.Builder
	used := 0
	for _, valueRune := range value {
		units := 1
		if valueRune > 0xffff {
			units = 2
		}
		if used+units > maximum {
			break
		}
		output.WriteRune(valueRune)
		used += units
	}
	return output.String()
}

func formatUsagePercent(percent float64) string {
	return fmt.Sprintf("%.0f", percent)
}

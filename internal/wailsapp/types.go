// Package wailsapp is QuotaVault's Wails v3 backend. It owns the JSON wire
// contract served to the React frontend, the provider controller that is kept
// free of any GUI toolkit, and the native window/tray wiring.
//
// Nothing in this package may import fyne.io/fyne, internal/ui or
// internal/platform/windows: the Wails build carries zero Fyne code.
package wailsapp

import "github.com/mehdizabo/QuotaVault/internal/settings"

// AppSnapshot is the single payload the frontend renders from. Every field
// name is part of the bridge contract mirrored by frontend/src/types/quotavault.ts.
type AppSnapshot struct {
	Lanes             []LaneDTO                   `json:"lanes"`
	LastRefresh       string                      `json:"lastRefresh"`
	LastRefreshLabel  string                      `json:"lastRefreshLabel"`
	Config            settings.Config             `json:"config"`
	Strings           map[string]string           `json:"strings"`
	Languages         []LanguageOption            `json:"languages"`
	EffectiveLanguage string                      `json:"effectiveLanguage"`
	AppVersion        string                      `json:"appVersion"`
	DemoMode          bool                        `json:"demoMode"`
	FirstRun          bool                        `json:"firstRun"`
	WebAuthAvailable  bool                        `json:"webAuthAvailable"`
	Platform          string                      `json:"platform"`
	DevMode           bool                        `json:"devMode"`
	DevRepoDir        string                      `json:"devRepoDir,omitempty"`
	UpdateStatus      *UpdateStatusDTO            `json:"updateStatus,omitempty"`
	WalletBalances    map[string]WalletBalanceDTO `json:"walletBalances,omitempty"`
	Detached          []DetachedTargetDTO         `json:"detached,omitempty"`
}

// DetachedTargetDTO names one quota ring or wallet entry shown in the pinned
// rack window: Kind is "provider" or "wallet" and ID the provider id or wallet
// entry id.
type DetachedTargetDTO struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// BalanceProposalDTO carries an AI-extracted balance proposed after a
// provider's deterministic parser broke. The frontend presents it for manual
// confirmation and never saves it silently.
type BalanceProposalDTO struct {
	Amount     float64 `json:"amount"`
	Currency   string  `json:"currency"`
	Text       string  `json:"text"`
	Confidence string  `json:"confidence"`
	Note       string  `json:"note,omitempty"`
	ModelUsed  string  `json:"modelUsed,omitempty"`
	SourceUsed string  `json:"sourceUsed,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	ProposedAt string  `json:"proposedAt,omitempty"`
}

// WalletBalanceDTO is the last known balance (or failure reason) for one
// saved wallet key. Only the formatted figure crosses the bridge, never the
// secret behind it.
type WalletBalanceDTO struct {
	Text      string  `json:"text"`
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency,omitempty"`
	Source    string  `json:"source,omitempty"`
	CheckedAt string  `json:"checkedAt,omitempty"`
	Error     string  `json:"error,omitempty"`
	// SignIn asks the user to sign in to the service before it can be read.
	SignIn bool `json:"signIn,omitempty"`
	// Proposal is populated when a parser broke and the user's local AI found a
	// candidate balance awaiting confirmation.
	Proposal *BalanceProposalDTO `json:"proposal,omitempty"`
}

// LanguageOption is one selectable UI language, named in its own script.
type LanguageOption struct {
	Code    string `json:"code"`
	Endonym string `json:"endonym"`
}

// LaneDTO is one provider group: its header, its connection details and every
// usage row that belongs to it.
type LaneDTO struct {
	Provider    string            `json:"provider"`
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Plan        string            `json:"plan"`
	Status      string            `json:"status"`
	Error       string            `json:"error"`
	ErrorKey    string            `json:"errorKey"`
	ErrorText   string            `json:"errorText"`
	CLIPath     string            `json:"cliPath"`
	CLIVersion  string            `json:"cliVersion"`
	Source      string            `json:"source"`
	FetchedAt   string            `json:"fetchedAt"`
	StaleFor    int               `json:"staleFor"`
	Visible     bool              `json:"visible"`
	ColorKey    string            `json:"colorKey"`
	IconKind    string            `json:"iconKind"`
	Credits     *CreditsDTO       `json:"credits,omitempty"`
	Rows        []UsageRowDTO     `json:"rows"`
	Connection  ConnectionInfoDTO `json:"connection"`
}

// CreditsDTO is the paid extra-usage balance a lane reports, when it reports one.
type CreditsDTO struct {
	Balance         float64 `json:"balance"`
	BalanceText     string  `json:"balanceText"`
	ResetCredits    int     `json:"resetCredits"`
	HasResetCredits bool    `json:"hasResetCredits"`
	Show            bool    `json:"show"`
}

// UsageRowDTO is one usage window: what it costs, when it resets, and how the
// row should be coloured.
type UsageRowDTO struct {
	Label                string  `json:"label"`
	DisplayLabel         string  `json:"displayLabel"`
	Percent              float64 `json:"percent"`
	DisplayPercent       float64 `json:"displayPercent"`
	UsageUnknown         bool    `json:"usageUnknown"`
	ResetsAt             string  `json:"resetsAt"`
	WindowMinutes        int     `json:"windowMinutes"`
	Countdown            string  `json:"countdown"`
	ResetTimeText        string  `json:"resetTimeText"`
	RemainingTimePercent float64 `json:"remainingTimePercent"`
	Severity             string  `json:"severity"`
	Group                string  `json:"group"`
	ColorKey             string  `json:"colorKey"`
	IconKind             string  `json:"iconKind"`
	NanoSlot             string  `json:"nanoSlot"`
	PaceStatus           string  `json:"paceStatus,omitempty"`
	PaceText             string  `json:"paceText,omitempty"`
	ProjectedPercent     float64 `json:"projectedPercent,omitempty"`
}

// ConnectionInfoDTO carries everything the connection card and its help popup
// need, without exposing credentials or account identifiers.
type ConnectionInfoDTO struct {
	Provider         string   `json:"provider"`
	SupportedMethods []string `json:"supportedMethods"`
	ActiveMethod     string   `json:"activeMethod"`
	SignInCommand    string   `json:"signInCommand"`
	InstallCommand   string   `json:"installCommand"`
	SearchPaths      string   `json:"searchPaths"`
	DocsURL          string   `json:"docsURL"`
	HelpTitle        string   `json:"helpTitle"`
	HelpBody         string   `json:"helpBody"`
	HelpRetry        string   `json:"helpRetry"`
	SupportsSignIn   bool     `json:"supportsSignIn"`
}

// UpdateStatusDTO is the outcome of the most recent release check or download.
type UpdateStatusDTO struct {
	Checking      bool   `json:"checking"`
	Available     bool   `json:"available"`
	LatestVersion string `json:"latestVersion"`
	ReleaseURL    string `json:"releaseURL"`
	Error         string `json:"error"`
	Downloading   bool   `json:"downloading,omitempty"`
	Progress      int    `json:"progress,omitempty"`
	Downloaded    bool   `json:"downloaded,omitempty"`
	FileName      string `json:"fileName,omitempty"`
}

// RebuildStatusDTO reports live progress during a dev-mode rebuild and relaunch.
type RebuildStatusDTO struct {
	Running bool   `json:"running"`
	Phase   string `json:"phase"`
	Message string `json:"message"`
	Error   string `json:"error,omitempty"`
}

// WebAccessDTO describes the embedded mobile web server and how to reach it.
// URL is the public Tailscale HTTPS address when detectable, LocalURL the
// loopback address the server listens on, Key the persistent access key and
// Port the bound port.
type WebAccessDTO struct {
	URL      string `json:"url"`
	LocalURL string `json:"localURL"`
	Key      string `json:"key"`
	Port     int    `json:"port"`
}

// SnapshotMeta is the request-scoped context a snapshot needs that does not
// come from provider state: build identity and one-off flags.
type SnapshotMeta struct {
	AppVersion       string
	DemoMode         bool
	FirstRun         bool
	WebAuthAvailable bool
	Platform         string
	DevMode          bool
	DevRepoDir       string
	UpdateStatus     *UpdateStatusDTO
	Detached         []DetachedTargetDTO
}

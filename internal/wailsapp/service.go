package wailsapp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mehdizabo/QuotaVault/assets/providers"
	"github.com/mehdizabo/QuotaVault/internal/aiassistant"
	"github.com/mehdizabo/QuotaVault/internal/clipboard"
	"github.com/mehdizabo/QuotaVault/internal/diagnostics"
	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/security"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	updater "github.com/mehdizabo/QuotaVault/internal/update"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
	"github.com/mehdizabo/QuotaVault/internal/webview"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// StateEvent carries a full AppSnapshot after any change.
	StateEvent = "quotavault:state"
	// SettingsEvent asks the frontend to open the settings surface.
	SettingsEvent = "quotavault:open-settings"
	// ToggleSettingsEvent asks the frontend to flip the settings surface, so
	// the same shortcut opens and closes it.
	ToggleSettingsEvent = "quotavault:toggle-settings"
	// RebuildStatusEvent reports dev-mode rebuild progress to all webviews.
	RebuildStatusEvent = "quotavault:rebuild-status"

	refreshTimeout        = 12 * time.Second
	actionTimeout         = 30 * time.Second
	signInTimeout         = 5 * time.Minute
	updateTimeout         = 20 * time.Second
	updateDownloadTimeout = 120 * time.Second

	minWindowWidth   = 220
	maxWindowWidth   = 760
	minWindowHeight  = 68
	maxWindowHeight  = 900
	minPopoverWidth  = 240
	maxPopoverWidth  = 560
	minPopoverHeight = 140
	maxPopoverHeight = 760
)

var (
	// ErrUnknownProvider is returned for a provider id this build does not serve.
	ErrUnknownProvider = errors.New("unknown provider")
	// ErrUnsupportedMethod is returned when a provider does not offer a route.
	ErrUnsupportedMethod = errors.New("unsupported connection method")
	// ErrMethodInUse is returned when another account already holds the route.
	ErrMethodInUse = errors.New("connection method is already in use")
	// ErrSignInUnsupported is returned when a provider cannot start a sign-in.
	ErrSignInUnsupported = errors.New("sign-in is not available for this provider")
	// ErrSignInInProgress is returned while another sign-in is still open.
	ErrSignInInProgress = errors.New("a sign-in is already in progress")
	// ErrURLNotAllowed is returned for a URL outside the external allowlist.
	ErrURLNotAllowed = errors.New("URL is not allowed")
	// ErrDevModeDisabled is returned when a dev-only action runs outside dev mode.
	ErrDevModeDisabled = errors.New("dev mode is not active")
	// ErrRebuildInProgress is returned while a rebuild is already running.
	ErrRebuildInProgress = errors.New("a rebuild is already in progress")
	// ErrWalletUnavailable is returned when no secret store was wired in.
	ErrWalletUnavailable = errors.New("wallet storage is unavailable")
	// ErrDetachedTarget is returned when a detach request names an unknown kind or id.
	ErrDetachedTarget = errors.New("unknown detached target")
	// ErrRackFull is returned when the detached rack already holds its maximum slots.
	ErrRackFull = errors.New("detached rack is full")
)

const (
	maxRackSlots         = 8
	detachedSingleWidth  = 116
	detachedSingleHeight = 132
	detachedSlotWidth    = 92
	detachedRackHeight   = 100
	detachedRackPadding  = 12
)

// DetachedSize returns the pinned window size for count detached elements:
// a single element keeps the classic square bubble, two or more become a
// horizontal rack.
func DetachedSize(count int) (int, int) {
	if count <= 1 {
		return detachedSingleWidth, detachedSingleHeight
	}
	return count*detachedSlotWidth + detachedRackPadding, detachedRackHeight
}

// CodexSignIn is the browser sign-in surface the Codex account manager offers.
// *codexprovider.Accounts satisfies it.
type CodexSignIn interface {
	SignIn(ctx context.Context, id model.ProviderID, open func(string) error) error
	CancelSignIn(id model.ProviderID)
}

// WebSignIn is the embedded-browser sign-in surface for web-authenticated
// providers (Claude browser accounts and OpenDesign). Cancelling ctx closes
// the sign-in window.
type WebSignIn interface {
	SignIn(ctx context.Context, id model.ProviderID) error
}

// UpdateCheckFunc performs one release check. It returns the wire status so
// tests never touch the network.
type UpdateCheckFunc func(ctx context.Context) UpdateStatusDTO

// UpdateDownloadFunc downloads the macOS release asset and reports progress as
// partial wire statuses. It returns the final status so tests never touch the
// network.
type UpdateDownloadFunc func(ctx context.Context, report func(UpdateStatusDTO)) UpdateStatusDTO

// ServiceHooks are the native effects a configuration change or a refresh has.
// They are nil when the service runs without a GUI (unit tests), which keeps
// the service itself free of any toolkit dependency.
type ServiceHooks struct {
	// ApplyWindow pushes always-on-top and window chrome changes.
	ApplyWindow func(settings.Config)
	// ApplyAutostart registers or removes the login item.
	ApplyAutostart func(settings.Config)
	// SyncTray rebuilds the localized tray menu and its tooltip.
	SyncTray func(settings.Config)
	// ApplySchedule restarts the background refresh ticker.
	ApplySchedule func(settings.Config)
	// ApplyWallet hands the saved wallet entries to the wallet lane.
	ApplyWallet func([]wallet.Entry)
	// UpdateTooltip sets the live tray hover text.
	UpdateTooltip func(string)
	// Emit publishes a frontend event. name is StateEvent or SettingsEvent.
	Emit func(name string, payload any)
	// OpenURL opens an allowlisted external URL in the system browser.
	OpenURL func(string) error
	// ShowWindow brings the widget back on screen.
	ShowWindow func()
	// OpenMainWindow hides the tray popover and shows the main widget.
	OpenMainWindow func()
	// OpenSettings shows the main widget with the settings surface open.
	OpenSettings func()
	// ShowDetached shows the pinned window for the current detached targets.
	ShowDetached func()
	// HideDetached hides the pinned window after the rack was cleared.
	HideDetached func()
	// ResizeDetached resizes the pinned window to fit the current rack count.
	ResizeDetached func(width, height int)
	// ResizePopover updates the tray popover dimensions and re-anchors it.
	ResizePopover func(width, height int)
	// ReloadFrontend reloads the webview(s) from disk in live-dev mode.
	ReloadFrontend func()
	// RebuildAndRelaunch compiles frontend+Go from DevRepoDir and restarts.
	RebuildAndRelaunch func(done func()) error
	// Quit terminates the application.
	Quit func()
}

// WalletBalanceStore keeps the last known balance for each saved wallet key.
// *wallet.Source satisfies it.
type WalletBalanceStore interface {
	RecordBalance(id string, state wallet.BalanceState)
	Balances() map[string]wallet.BalanceState
	ClearProposal(id string)
}

// ServiceOptions assembles a Service. Only Controller, Catalog and Config are
// required; everything else has a safe zero behaviour.
type ServiceOptions struct {
	Controller       *Controller
	CodexSignIn      CodexSignIn
	WebSignIn        WebSignIn
	WalletStore      wallet.Store
	WalletBalances   WalletBalanceStore
	WalletWeb        WalletWeb
	WalletRepair     *wallet.RepairManager
	AIClient         *aiassistant.Client
	Catalog          *i18n.Catalog
	SystemLanguage   i18n.Language
	Config           settings.Config
	SettingsPath     string
	Demo             bool
	DemoState        *ViewState
	FirstRun         bool
	Version          string
	Platform         string
	DevMode          bool
	DevRepoDir       string
	WebAuthAvailable bool
	UpdateCheck      UpdateCheckFunc
	UpdateDownload   UpdateDownloadFunc
	Now              func() time.Time
}

// Service is the object Wails binds. Every exported method below is callable
// from the frontend by name; the wiring helpers stay unexported on purpose.
type Service struct {
	mu             sync.RWMutex
	controller     *Controller
	codexSignIn    CodexSignIn
	webSignIn      WebSignIn
	walletStore    wallet.Store
	walletBalances WalletBalanceStore
	walletWeb      WalletWeb
	walletRepair   *wallet.RepairManager
	aiClient       *aiassistant.Client
	walletMu       sync.Mutex
	catalog        *i18n.Catalog
	systemLanguage i18n.Language
	config         settings.Config
	settingsPath   string
	demo           bool
	demoState      ViewState
	firstRun       bool
	version        string
	platform       string
	devMode        bool
	devRepoDir     string
	webAuth        bool
	updateCheck    UpdateCheckFunc
	updateDownload UpdateDownloadFunc
	updateStatus   *UpdateStatusDTO
	detached       []DetachedTargetDTO
	now            func() time.Time
	hooks          ServiceHooks
	tailscale      *tailscaleSetup

	refreshMu  sync.Mutex
	refreshing bool

	walletRefreshMu      sync.Mutex
	walletRefreshRunning bool
	walletRefreshPending bool

	signInMu     sync.Mutex
	signingIn    bool
	signInCancel context.CancelFunc

	rebuilding atomic.Bool

	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray

	windowWidth   int
	windowHeight  int
	popoverWidth  int
	popoverHeight int
}

// NewService builds the bound service.
func NewService(options ServiceOptions) *Service {
	service := &Service{
		controller:     options.Controller,
		codexSignIn:    options.CodexSignIn,
		webSignIn:      options.WebSignIn,
		walletStore:    options.WalletStore,
		walletBalances: options.WalletBalances,
		walletWeb:      options.WalletWeb,
		walletRepair:   options.WalletRepair,
		aiClient:       options.AIClient,
		catalog:        options.Catalog,
		systemLanguage: options.SystemLanguage,
		config:         options.Config.Validated(),
		settingsPath:   options.SettingsPath,
		demo:           options.Demo,
		firstRun:       options.FirstRun,
		version:        options.Version,
		platform:       options.Platform,
		devMode:        options.DevMode,
		devRepoDir:     options.DevRepoDir,
		webAuth:        options.WebAuthAvailable,
		updateCheck:    options.UpdateCheck,
		updateDownload: options.UpdateDownload,
		now:            options.Now,
		windowWidth:    460,
		windowHeight:   540,
		popoverWidth:   340,
		popoverHeight:  300,
	}
	if service.demoState.Lanes == nil {
		service.demoState = DemoViewState()
	}
	if options.DemoState != nil {
		service.demoState = *options.DemoState
	}
	if service.now == nil {
		service.now = time.Now
	}
	if service.catalog == nil {
		// A missing catalog must not take the window down: every key then
		// renders as its own id, which is ugly but readable.
		service.catalog, _ = i18n.Load()
	}
	if service.systemLanguage == "" {
		service.systemLanguage = i18n.MatchSystemLanguage(systemLocale())
	}
	if service.platform == "" {
		service.platform = runtime.GOOS
	}
	if service.updateCheck == nil {
		service.updateCheck = defaultUpdateCheck(service.version)
	}
	if service.updateDownload == nil {
		service.updateDownload = defaultUpdateDownload(service.version, service.openAllowedURL)
	}
	return service
}

// attach wires the native objects a configuration change has to touch.
func (s *Service) attach(app *application.App, window *application.WebviewWindow, tray *application.SystemTray) {
	s.mu.Lock()
	s.app, s.window, s.tray = app, window, tray
	s.mu.Unlock()
}

// setHooks installs the native side effects.
func (s *Service) setHooks(hooks ServiceHooks) {
	s.mu.Lock()
	s.hooks = hooks
	s.mu.Unlock()
}

func (s *Service) hooksValue() ServiceHooks {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hooks
}

func (s *Service) configValue() settings.Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *Service) stateValue() ViewState {
	s.mu.RLock()
	demo, demoState, controller := s.demo, s.demoState, s.controller
	s.mu.RUnlock()
	if demo {
		return cloneState(demoState)
	}
	if controller == nil {
		return defaultViewState()
	}
	return controller.State()
}

func (s *Service) setUpdateStatus(status *UpdateStatusDTO) {
	s.mu.Lock()
	s.updateStatus = status
	s.mu.Unlock()
}

func (s *Service) meta() SnapshotMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var status *UpdateStatusDTO
	if s.updateStatus != nil {
		copied := *s.updateStatus
		status = &copied
	}
	var detached []DetachedTargetDTO
	if len(s.detached) > 0 {
		detached = append([]DetachedTargetDTO(nil), s.detached...)
	}
	return SnapshotMeta{
		AppVersion:       s.version,
		DemoMode:         s.demo,
		FirstRun:         s.firstRun,
		WebAuthAvailable: s.webAuth,
		Platform:         s.platform,
		DevMode:          s.devMode,
		DevRepoDir:       s.devRepoDir,
		UpdateStatus:     status,
		Detached:         detached,
	}
}

// snapshot builds the payload without publishing it.
func (s *Service) snapshot() AppSnapshot {
	config := s.configValue()
	meta := s.meta()
	snapshot := BuildSnapshot(s.stateValue(), config, s.catalog, s.systemLanguage, s.now(), meta)
	snapshot.WalletBalances = s.walletBalancesSnapshot()
	snapshot.Detached = meta.Detached
	return snapshot
}

// publish builds the payload, pushes it to the frontend and refreshes the tray
// tooltip, so every mutation reports itself exactly once.
func (s *Service) publish() AppSnapshot {
	config := s.configValue()
	state := s.stateValue()
	now := s.now()
	meta := s.meta()
	snapshot := BuildSnapshot(state, config, s.catalog, s.systemLanguage, now, meta)
	snapshot.WalletBalances = s.walletBalancesSnapshot()
	snapshot.Detached = meta.Detached
	hooks := s.hooksValue()
	if hooks.Emit != nil {
		hooks.Emit(StateEvent, snapshot)
	}
	if hooks.UpdateTooltip != nil {
		hooks.UpdateTooltip(BuildTrayTooltip(state, config, s.systemLanguage, now))
	}
	return snapshot
}

// walletBalancesSnapshot turns the cached wallet readings into the wire map.
func (s *Service) walletBalancesSnapshot() map[string]WalletBalanceDTO {
	if s.walletBalances == nil {
		return nil
	}
	states := s.walletBalances.Balances()
	if len(states) == 0 {
		return nil
	}
	output := make(map[string]WalletBalanceDTO, len(states))
	for id, state := range states {
		dto := WalletBalanceDTO{
			Text:     state.Text,
			Amount:   state.Amount,
			Currency: state.Currency,
			Source:   state.Source,
			Error:    state.Error,
			SignIn:   state.SignIn,
		}
		if !state.CheckedAt.IsZero() {
			dto.CheckedAt = state.CheckedAt.UTC().Format(time.RFC3339)
		}
		if state.Proposal != nil {
			dto.Proposal = &BalanceProposalDTO{
				Amount:     state.Proposal.Amount,
				Currency:   state.Proposal.Currency,
				Text:       wallet.FormatMoney(state.Proposal.Amount, state.Proposal.Currency),
				Confidence: state.Proposal.Confidence,
				Note:       state.Proposal.Note,
				ModelUsed:  state.Proposal.ModelUsed,
				SourceUsed: state.Proposal.SourceUsed,
				Reason:     state.Proposal.Reason,
				ProposedAt: state.Proposal.ProposedAt,
			}
		}
		output[id] = dto
	}
	return output
}

// refreshWalletLane re-measures just the wallet lane in the background, so a
// new or checked key reaches Settings and the widget without waiting for the
// periodic refresh. Repeated requests coalesce into one pending pass.
func (s *Service) refreshWalletLane() {
	if s.demo || s.controller == nil || !s.controller.HasProvider(model.ProviderWallet) {
		return
	}
	s.walletRefreshMu.Lock()
	if s.walletRefreshRunning {
		s.walletRefreshPending = true
		s.walletRefreshMu.Unlock()
		return
	}
	s.walletRefreshRunning = true
	s.walletRefreshMu.Unlock()
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
			s.controller.RefreshOne(ctx, model.ProviderWallet)
			cancel()
			s.publish()
			s.walletRefreshMu.Lock()
			if !s.walletRefreshPending {
				s.walletRefreshRunning = false
				s.walletRefreshMu.Unlock()
				return
			}
			s.walletRefreshPending = false
			s.walletRefreshMu.Unlock()
		}
	}()
}

// GetSnapshot returns the current state without contacting any provider.
func (s *Service) GetSnapshot() AppSnapshot {
	return s.snapshot()
}

// Refresh measures every provider, then publishes the result.
func (s *Service) Refresh() AppSnapshot {
	s.refreshMu.Lock()
	if s.refreshing {
		s.refreshMu.Unlock()
		return s.snapshot()
	}
	s.refreshing = true
	s.refreshMu.Unlock()

	defer func() {
		s.refreshMu.Lock()
		s.refreshing = false
		s.refreshMu.Unlock()
	}()

	controller := s.controller
	if controller != nil && !s.demo {
		ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
		controller.Refresh(ctx)
		cancel()
	}
	return s.publish()
}

// UpdateConfig validates, persists and applies a whole configuration.
func (s *Service) UpdateConfig(config settings.Config) (AppSnapshot, error) {
	if err := s.applyConfig(config.Validated()); err != nil {
		return s.snapshot(), err
	}
	return s.publish(), nil
}

func (s *Service) applyConfig(config settings.Config) error {
	s.mu.Lock()
	previous := s.config
	if config.DetachedWidth == 0 && config.DetachedHeight == 0 && previous.DetachedWidth > 0 && previous.DetachedHeight > 0 {
		config.DetachedWidth = previous.DetachedWidth
		config.DetachedHeight = previous.DetachedHeight
	}
	if !config.DetachedPositioned && previous.DetachedPositioned {
		config.DetachedX = previous.DetachedX
		config.DetachedY = previous.DetachedY
		config.DetachedPositioned = true
	}
	s.config = config
	path, demo := s.settingsPath, s.demo
	s.mu.Unlock()

	if s.controller != nil {
		s.controller.SetConfig(config)
	}
	if !demo && path != "" {
		if err := settings.Save(path, config); err != nil {
			return err
		}
	}
	hooks := s.hooksValue()
	if hooks.ApplyWindow != nil {
		hooks.ApplyWindow(config)
	}
	if hooks.ApplyAutostart != nil && config.AutoStart != previous.AutoStart {
		hooks.ApplyAutostart(config)
	}
	if hooks.ApplySchedule != nil {
		hooks.ApplySchedule(config)
	}
	if hooks.SyncTray != nil {
		hooks.SyncTray(config)
	}
	if hooks.ApplyWallet != nil {
		hooks.ApplyWallet(config.WalletEntries)
	}
	if manualAware, ok := s.walletBalances.(interface {
		SetManualBalances(map[string]wallet.ManualBalance)
	}); ok {
		manualAware.SetManualBalances(config.WalletManualBalances)
	}
	return nil
}

// persistPosition records the window position without republishing state, so a
// drag does not flood the frontend with snapshots.
func (s *Service) persistPosition(x, y int) {
	s.mu.Lock()
	config := s.config
	config.WindowX, config.WindowY, config.WindowPositioned = x, y, true
	s.config = config
	path, demo := s.settingsPath, s.demo
	s.mu.Unlock()
	if demo || path == "" {
		return
	}
	if err := settings.Save(path, config.Validated()); err != nil {
		slog.Warn("window position save failed", "error", err)
	}
}

// persistDetachedSize records a user-dragged detached rack size without
// republishing state, so a live resize gesture never floods the frontend.
func (s *Service) persistDetachedSize(width, height int) {
	width = clampInt(width, settings.MinDetachedWidth, settings.MaxDetachedWidth)
	height = clampInt(height, settings.MinDetachedHeight, settings.MaxDetachedHeight)
	s.mu.Lock()
	if s.config.DetachedWidth == width && s.config.DetachedHeight == height {
		s.mu.Unlock()
		return
	}
	config := s.config
	config.DetachedWidth = width
	config.DetachedHeight = height
	s.config = config
	path, demo := s.settingsPath, s.demo
	s.mu.Unlock()
	if demo || path == "" {
		return
	}
	if err := settings.Save(path, config.Validated()); err != nil {
		slog.Warn("detached window size save failed", "error", err)
	}
}

// persistDetachedPosition records where the user parked the detached rack
// without republishing state.
func (s *Service) persistDetachedPosition(x, y int) {
	s.mu.Lock()
	if s.config.DetachedPositioned && s.config.DetachedX == x && s.config.DetachedY == y {
		s.mu.Unlock()
		return
	}
	config := s.config
	config.DetachedX, config.DetachedY, config.DetachedPositioned = x, y, true
	s.config = config
	path, demo := s.settingsPath, s.demo
	s.mu.Unlock()
	if demo || path == "" {
		return
	}
	if err := settings.Save(path, config.Validated()); err != nil {
		slog.Warn("detached window position save failed", "error", err)
	}
}

// SetDisplayMode switches between normal, compact and nano.
func (s *Service) SetDisplayMode(mode string) (AppSnapshot, error) {
	switch settings.DisplayMode(mode) {
	case settings.ModeNormal, settings.ModeCompact, settings.ModeNano:
	default:
		return s.snapshot(), fmt.Errorf("unknown display mode %q", mode)
	}
	config := s.configValue()
	config.DisplayMode = settings.DisplayMode(mode)
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	return s.publish(), nil
}

// CycleDisplayMode advances normal -> compact -> nano -> normal.
func (s *Service) CycleDisplayMode() (AppSnapshot, error) {
	config := s.configValue()
	config.DisplayMode = settings.NextDisplayMode(config.DisplayMode)
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	return s.publish(), nil
}

// ToggleNanoVertical turns the nano readout on its side.
func (s *Service) ToggleNanoVertical() (AppSnapshot, error) {
	config := s.configValue()
	config.NanoVertical = !config.NanoVertical
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	return s.publish(), nil
}

// ReorderLanes stores the user's top-to-bottom provider order. Unknown and
// repeated ids are dropped and anything missing is completed from the shipped
// order, so the stored list is always complete.
func (s *Service) ReorderLanes(order []string) (AppSnapshot, error) {
	config := s.configValue()
	config.LaneOrder = settings.NormalizeLaneOrder(order)
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	return s.publish(), nil
}

// InspectProvider re-reads one provider's connection state.
func (s *Service) InspectProvider(providerID string) AppSnapshot {
	id := model.ProviderID(providerID)
	if s.demo || s.controller == nil {
		return s.publish()
	}
	if !s.controller.HasProvider(id) {
		return s.snapshot()
	}
	ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
	defer cancel()
	s.controller.InspectOne(ctx, id)
	return s.publish()
}

// ReconnectProvider re-establishes one provider's session.
func (s *Service) ReconnectProvider(providerID string) AppSnapshot {
	id := model.ProviderID(providerID)
	if s.demo || s.controller == nil {
		return s.publish()
	}
	if !s.controller.HasProvider(id) {
		return s.snapshot()
	}
	ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
	defer cancel()
	s.controller.ReconnectOne(ctx, id)
	return s.publish()
}

// SignInProvider starts the browser sign-in for Codex (system browser) or
// for web-authenticated providers such as Claude accounts and OpenDesign
// (embedded WebView).
func (s *Service) SignInProvider(providerID string) error {
	id := model.ProviderID(providerID)
	isCodex := model.IsCodexAccount(id)
	isWeb := !isCodex && supportsSignIn(id, s.webAuth)
	if !isCodex && !isWeb {
		return fmt.Errorf("%w: %s", ErrSignInUnsupported, providerID)
	}
	if s.demo {
		return nil
	}
	s.signInMu.Lock()
	if s.signingIn {
		s.signInMu.Unlock()
		return ErrSignInInProgress
	}
	var runSignIn func(context.Context) error
	if isCodex {
		signIn := s.codexSignIn
		if signIn == nil {
			s.signInMu.Unlock()
			return fmt.Errorf("%w: %s", ErrSignInUnsupported, providerID)
		}
		runSignIn = func(ctx context.Context) error {
			return signIn.SignIn(ctx, id, func(raw string) error { return s.openAllowedURL(raw) })
		}
	} else {
		webSignIn := s.webSignIn
		if webSignIn == nil {
			s.signInMu.Unlock()
			return fmt.Errorf("%w: %s", ErrSignInUnsupported, providerID)
		}
		runSignIn = func(ctx context.Context) error {
			return webSignIn.SignIn(ctx, id)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	s.signInCancel = cancel
	s.signingIn = true
	s.signInMu.Unlock()

	controller := s.controller
	if controller != nil {
		controller.ForgetAccount(id)
	}
	s.publish()

	go func() {
		defer func() {
			cancel()
			s.signInMu.Lock()
			s.signingIn = false
			s.signInCancel = nil
			s.signInMu.Unlock()
		}()
		err := runSignIn(ctx)
		userCanceled := errors.Is(ctx.Err(), context.Canceled)
		slog.Info("web.signin", "provider", string(id), "ok", err == nil, "canceled", userCanceled)
		if err == nil && isWeb && id == model.ProviderClaude && SelectedConnectionMethod(s.configValue(), id) != settings.ConnectionMethodAuth {
			_, _ = s.SetConnectionMethod(string(id), settings.ConnectionMethodAuth)
		}
		if controller != nil {
			controller.ForgetAccount(id)
		}
		if err != nil && !userCanceled {
			slog.Warn("web.signin failed", "provider", string(id), "error", err)
		}
		// The window can end without the provider noticing that the session
		// was established, so reading usage right away settles it either way.
		s.Refresh()
	}()
	return nil
}

// CancelSignIn stops a sign-in that is waiting on the user.
func (s *Service) CancelSignIn(providerID string) {
	id := model.ProviderID(providerID)
	s.signInMu.Lock()
	cancel := s.signInCancel
	s.signInMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s.codexSignIn != nil && model.IsCodexAccount(id) {
		s.codexSignIn.CancelSignIn(id)
	}
}

// ClearAccountSession erases the saved browser login of one account slot, so
// the slot can be signed in with a different account. Only ids whose session is
// owned by the app are accepted: the id is a path component under the data
// directory, and the Codex accounts keep their own credential store.
func (s *Service) ClearAccountSession(providerID string) error {
	id := model.ProviderID(providerID)
	if !model.IsClaudeAccount(id) && id != model.ProviderOpenDesign {
		return fmt.Errorf("%w: %s", ErrUnknownProvider, providerID)
	}
	dataDir, err := diagnostics.LocalDataDirectory()
	if err != nil {
		return err
	}
	if s.controller != nil {
		s.controller.ForgetAccount(id)
	}
	return webview.ClearProfile(webviewProfileDir(dataDir, id))
}

// SaveWalletEntry stores a new API key: the secret goes to the system
// keychain, while the label and endpoint stay in the settings file. The label
// is the identifier, so a second key for the same endpoint only needs a
// different one.
func (s *Service) SaveWalletEntry(label, endpoint, secret string) (AppSnapshot, error) {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()
	entry, err := wallet.Prepare(label, endpoint, secret)
	if err != nil {
		return s.snapshot(), err
	}
	if s.walletStore == nil {
		return s.snapshot(), ErrWalletUnavailable
	}
	config := s.configValue().Validated()
	for _, existing := range config.WalletEntries {
		if existing.ID == entry.ID {
			return s.snapshot(), wallet.ErrDuplicate
		}
	}
	if len(config.WalletEntries) >= wallet.MaxEntries {
		return s.snapshot(), wallet.ErrTooMany
	}
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret != "" {
		if err := s.walletStore.Save(entry.ID, trimmedSecret); err != nil {
			return s.snapshot(), err
		}
	}
	config.WalletEntries = append(config.WalletEntries, entry)
	if err := s.applyConfig(config); err != nil {
		// Do not leave a secret behind that no entry points at.
		if trimmedSecret != "" {
			_ = s.walletStore.Delete(entry.ID)
		}
		return s.snapshot(), err
	}
	snapshot := s.publish()
	s.refreshWalletLane()
	return snapshot, nil
}

// DeleteWalletEntry removes one entry and the secret saved for it.
func (s *Service) DeleteWalletEntry(id string) (AppSnapshot, error) {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()
	config := s.configValue().Validated()
	kept := make([]wallet.Entry, 0, len(config.WalletEntries))
	found := false
	for _, entry := range config.WalletEntries {
		if entry.ID == id {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	if !found {
		return s.snapshot(), wallet.ErrNotFound
	}
	if s.walletStore == nil {
		return s.snapshot(), ErrWalletUnavailable
	}
	if err := s.walletStore.Delete(id); err != nil {
		return s.snapshot(), err
	}
	if len(kept) == 0 {
		kept = nil
	}
	before := config.WalletEntries
	config.WalletEntries = kept
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	s.forgetUnusedWalletSessions(before, kept)
	snapshot := s.publish()
	s.refreshWalletLane()
	return snapshot, nil
}

// UpdateWalletEntry edits one saved key. A renamed label gets a new ID and
// its secret is moved across the store; an empty secret keeps the saved one,
// so the user can change the identifier or endpoint without re-pasting the key.
func (s *Service) UpdateWalletEntry(id, label, endpoint, secret string) (AppSnapshot, error) {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()
	config := s.configValue().Validated()
	index := -1
	for i, existing := range config.WalletEntries {
		if existing.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return s.snapshot(), wallet.ErrNotFound
	}
	entry := config.WalletEntries[index]
	normalizedLabel := wallet.NormalizeLabel(label)
	if normalizedLabel == "" {
		return s.snapshot(), wallet.ErrLabelRequired
	}
	normalizedEndpoint := wallet.NormalizeEndpoint(endpoint)
	if normalizedEndpoint == "" {
		return s.snapshot(), wallet.ErrEndpointInvalid
	}
	newID := wallet.Slug(normalizedLabel)
	if newID == "" {
		return s.snapshot(), wallet.ErrLabelRequired
	}
	for i, existing := range config.WalletEntries {
		if i != index && existing.ID == newID {
			return s.snapshot(), wallet.ErrDuplicate
		}
	}
	trimmedSecret := strings.TrimSpace(secret)
	if len([]rune(trimmedSecret)) > wallet.MaxSecretRunes {
		return s.snapshot(), wallet.ErrSecretTooLong
	}
	if s.walletStore == nil {
		return s.snapshot(), ErrWalletUnavailable
	}
	oldSecret, oldErr := s.walletStore.Load(id)
	secretValue := trimmedSecret
	keylessCloud := false
	if trimmedSecret == "" {
		if oldErr != nil {
			if errors.Is(oldErr, wallet.ErrNotFound) && wallet.IsCloudBillingEndpoint(normalizedEndpoint) {
				keylessCloud = true
			} else {
				return s.snapshot(), oldErr
			}
		} else {
			secretValue = oldSecret
		}
	}
	preview := entry.Preview
	if trimmedSecret != "" {
		preview = wallet.Preview(trimmedSecret)
	} else if keylessCloud && preview == "" {
		preview = "CLI / Billing"
	}
	if newID != id {
		if !keylessCloud {
			if err := s.walletStore.Save(newID, secretValue); err != nil {
				return s.snapshot(), err
			}
			if err := s.walletStore.Delete(id); err != nil {
				_ = s.walletStore.Delete(newID)
				return s.snapshot(), err
			}
		}
	} else if trimmedSecret != "" {
		if err := s.walletStore.Save(id, secretValue); err != nil {
			return s.snapshot(), err
		}
	}
	before := slices.Clone(config.WalletEntries)
	config.WalletEntries[index] = wallet.Entry{
		ID:       newID,
		Label:    normalizedLabel,
		Endpoint: normalizedEndpoint,
		Preview:  preview,
	}
	if err := s.applyConfig(config); err != nil {
		// Put the store back the way it was before returning the error.
		if newID != id {
			if oldErr == nil {
				_ = s.walletStore.Save(id, oldSecret)
			}
			_ = s.walletStore.Delete(newID)
		} else if trimmedSecret != "" {
			if oldErr == nil {
				_ = s.walletStore.Save(id, oldSecret)
			} else {
				_ = s.walletStore.Delete(id)
			}
		}
		return s.snapshot(), err
	}
	s.forgetUnusedWalletSessions(before, config.WalletEntries)
	snapshot := s.publish()
	s.refreshWalletLane()
	return snapshot, nil
}

// CopyWalletEntryKey puts the saved secret on the clipboard without returning
// it to the frontend: a key that never crosses the bridge cannot be logged.
func (s *Service) CopyWalletEntryKey(id string) error {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()
	if s.walletStore == nil {
		return ErrWalletUnavailable
	}
	secret, err := s.walletStore.Load(id)
	if err != nil {
		return err
	}
	return clipboard.Write(secret)
}

// CheckWalletEntry asks the service behind one saved key for its balance and
// returns the formatted figure. The key stays in this process: only the
// balance text crosses the bridge.
func (s *Service) CheckWalletEntry(id string) (string, error) {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()
	if s.walletStore == nil {
		return "", ErrWalletUnavailable
	}
	entry, found := wallet.Entry{}, false
	for _, candidate := range s.configValue().Validated().WalletEntries {
		if candidate.ID == id {
			entry, found = candidate, true
			break
		}
	}
	if !found {
		return "", wallet.ErrNotFound
	}
	secret, err := s.walletStore.Load(id)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
	defer cancel()
	var prober wallet.Prober
	if s.walletWeb != nil {
		prober.Web = s.walletWeb.Read
	}
	balance, err := prober.Probe(ctx, entry.Endpoint, secret)
	if s.walletBalances != nil {
		state := wallet.BalanceState{CheckedAt: time.Now().UTC()}
		if err != nil {
			state.Error = wallet.DescribeBalanceError(err)
			state.SignIn = errors.Is(err, wallet.ErrSignInRequired)
		} else {
			state.Amount, state.Currency, state.Text, state.Source = balance.Amount, balance.Currency, balance.Text, balance.Source
		}
		s.walletBalances.RecordBalance(id, state)
		s.publish()
	}
	if err != nil {
		return "", err
	}
	s.refreshWalletLane()
	return balance.Text, nil
}

// Detach appends one quota ring (kind "provider") or wallet entry (kind
// "wallet") to the pinned rack. Duplicates are ignored without side effects;
// the rack holds at most maxRackSlots elements.
func (s *Service) Detach(kind, id string) (AppSnapshot, error) {
	kind = strings.TrimSpace(kind)
	id = strings.TrimSpace(id)
	switch kind {
	case "provider":
		if id == "" || len([]rune(id)) > 120 {
			return s.snapshot(), fmt.Errorf("%w: provider id %q", ErrDetachedTarget, id)
		}
	case "wallet":
		if id == "" {
			return s.snapshot(), fmt.Errorf("%w: empty wallet id", ErrDetachedTarget)
		}
		found := false
		for _, entry := range s.configValue().Validated().WalletEntries {
			if entry.ID == id {
				found = true
				break
			}
		}
		if !found {
			return s.snapshot(), fmt.Errorf("%w: wallet %q", ErrDetachedTarget, id)
		}
	default:
		return s.snapshot(), fmt.Errorf("%w: kind %q", ErrDetachedTarget, kind)
	}

	target := DetachedTargetDTO{Kind: kind, ID: id}
	s.mu.Lock()
	for _, existing := range s.detached {
		if existing == target {
			s.mu.Unlock()
			return s.snapshot(), nil
		}
	}
	if len(s.detached) >= maxRackSlots {
		s.mu.Unlock()
		return s.snapshot(), ErrRackFull
	}
	wasEmpty := len(s.detached) == 0
	s.detached = append(s.detached, target)
	count := len(s.detached)
	customWidth, customHeight := s.config.DetachedWidth, s.config.DetachedHeight
	hooks := s.hooks
	s.mu.Unlock()
	if hooks.ResizeDetached != nil {
		if customWidth > 0 && customHeight > 0 {
			if wasEmpty {
				hooks.ResizeDetached(customWidth, customHeight)
			}
		} else {
			width, height := DetachedSize(count)
			hooks.ResizeDetached(width, height)
		}
	}
	if hooks.ShowDetached != nil {
		hooks.ShowDetached()
	}
	return s.publish(), nil
}

// RemoveDetached drops one target from the pinned rack, hiding the window when
// the rack becomes empty.
func (s *Service) RemoveDetached(kind, id string) (AppSnapshot, error) {
	kind = strings.TrimSpace(kind)
	id = strings.TrimSpace(id)
	if id == "" || !validDetachedKind(kind) {
		return s.snapshot(), fmt.Errorf("%w: %s:%s", ErrDetachedTarget, kind, id)
	}
	s.mu.Lock()
	index := -1
	for i, existing := range s.detached {
		if existing.Kind == kind && existing.ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		s.mu.Unlock()
		return s.snapshot(), fmt.Errorf("%w: %s:%s", ErrDetachedTarget, kind, id)
	}
	s.detached = append(s.detached[:index], s.detached[index+1:]...)
	count := len(s.detached)
	hasCustomSize := s.config.DetachedWidth > 0 && s.config.DetachedHeight > 0
	hooks := s.hooks
	s.mu.Unlock()
	if count == 0 {
		if hooks.HideDetached != nil {
			hooks.HideDetached()
		}
	} else if hooks.ResizeDetached != nil && !hasCustomSize {
		width, height := DetachedSize(count)
		hooks.ResizeDetached(width, height)
	}
	return s.publish(), nil
}

// ReorderDetached reorders the rack by "kind:id" tokens. The order must be an
// exact permutation of the current targets.
func (s *Service) ReorderDetached(order []string) (AppSnapshot, error) {
	parsed := make([]DetachedTargetDTO, 0, len(order))
	for _, token := range order {
		kind, id, ok := strings.Cut(token, ":")
		kind = strings.TrimSpace(kind)
		id = strings.TrimSpace(id)
		if !ok || id == "" || !validDetachedKind(kind) {
			return s.snapshot(), fmt.Errorf("%w: token %q", ErrDetachedTarget, token)
		}
		parsed = append(parsed, DetachedTargetDTO{Kind: kind, ID: id})
	}
	s.mu.Lock()
	if len(parsed) != len(s.detached) {
		s.mu.Unlock()
		return s.snapshot(), fmt.Errorf("%w: order length %d, rack %d", ErrDetachedTarget, len(parsed), len(s.detached))
	}
	remaining := make(map[DetachedTargetDTO]bool, len(s.detached))
	for _, existing := range s.detached {
		remaining[existing] = true
	}
	for _, target := range parsed {
		if !remaining[target] {
			s.mu.Unlock()
			return s.snapshot(), fmt.Errorf("%w: %s:%s not in rack", ErrDetachedTarget, target.Kind, target.ID)
		}
		delete(remaining, target)
	}
	s.detached = parsed
	s.mu.Unlock()
	return s.publish(), nil
}

// CloseDetached hides the pinned window and clears the whole rack.
func (s *Service) CloseDetached() (AppSnapshot, error) {
	s.mu.Lock()
	s.detached = nil
	hooks := s.hooks
	s.mu.Unlock()
	if hooks.HideDetached != nil {
		hooks.HideDetached()
	}
	return s.publish(), nil
}

func validDetachedKind(kind string) bool {
	return kind == "provider" || kind == "wallet"
}

// SetConnectionMethod records which sign-in route an account uses.
func (s *Service) SetConnectionMethod(providerID, method string) (AppSnapshot, error) {
	id := model.ProviderID(providerID)
	methods := connectionMethodsFor(id)
	if len(methods) == 0 {
		return s.snapshot(), fmt.Errorf("%w: %s", ErrUnknownProvider, providerID)
	}
	if !settings.IsConnectionMethodID(method) {
		return s.snapshot(), fmt.Errorf("%w: %s", ErrUnsupportedMethod, method)
	}
	available := false
	for _, candidate := range methods {
		if candidate == method {
			available = true
			break
		}
	}
	if !available {
		return s.snapshot(), fmt.Errorf("%w: %s does not offer %q", ErrUnsupportedMethod, providerID, method)
	}
	// Antigravity routes itself; its chips have nothing to store.
	if id == model.ProviderAntigravity {
		return s.publish(), nil
	}
	config := s.configValue()
	if method != connectionMethodCLI || model.AccountFamily(id) != "" {
		if methodOccupiedByOther(config, id, method) {
			return s.snapshot(), fmt.Errorf("%w: %s", ErrMethodInUse, method)
		}
	}
	methodsCopy := make(map[string]string, len(config.ConnectionMethods)+1)
	for provider, value := range config.ConnectionMethods {
		methodsCopy[provider] = value
	}
	methodsCopy[string(id)] = method
	config.ConnectionMethods = methodsCopy
	if err := s.applyConfig(config); err != nil {
		return s.snapshot(), err
	}
	// A second or later account is a separate profile: its old reading belongs
	// to the identity that just stopped serving it.
	if model.AccountIndex(id) >= 2 && s.controller != nil && !s.demo {
		s.controller.ResetAccount(id)
		go s.Refresh()
	}
	return s.publish(), nil
}

// methodOccupiedByOther reports whether another shown account in the same
// family already holds the exclusive CLI route.
func methodOccupiedByOther(config settings.Config, id model.ProviderID, method string) bool {
	// Only the CLI is exclusive: it keeps one sign-in. The browser sign-in has
	// a profile per account, and the token variable may serve any number of
	// accounts the user cares to point at it.
	if method != connectionMethodCLI {
		return false
	}
	family := model.AccountFamily(id)
	if family == "" {
		return false
	}
	var ids []model.ProviderID
	switch family {
	case model.ProviderClaude:
		ids = model.ClaudeAccountIDs()
	case model.ProviderCodex:
		ids = model.CodexAccountIDs()
	}
	for _, other := range ids {
		if other == id || model.AccountIndex(other) > accountCount(config, other) {
			continue
		}
		if SelectedConnectionMethod(config, other) == method {
			return true
		}
	}
	return false
}

func (s *Service) openAllowedURL(rawURL string) error {
	if !security.IsAllowedExternalURL(rawURL) {
		return fmt.Errorf("%w: %s", ErrURLNotAllowed, rawURL)
	}
	hooks := s.hooksValue()
	if hooks.OpenURL != nil {
		return hooks.OpenURL(rawURL)
	}
	s.mu.RLock()
	app := s.app
	s.mu.RUnlock()
	if app == nil {
		return errors.New("no browser available")
	}
	return app.Browser.OpenURL(rawURL)
}

// OpenURL opens an external documentation or release page. Everything outside
// the shipped allowlist is refused.
func (s *Service) OpenURL(rawURL string) error {
	return s.openAllowedURL(rawURL)
}

// CheckUpdate runs one release check and returns its status.
func (s *Service) CheckUpdate() UpdateStatusDTO {
	s.setUpdateStatus(&UpdateStatusDTO{Checking: true})
	s.publish()

	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	status := s.updateCheck(ctx)
	cancel()

	status.Checking = false
	status = s.localizeUpdateStatus(status)
	s.setUpdateStatus(&status)
	s.publish()
	return status
}

// DownloadUpdate downloads and verifies the latest macOS update asset. Progress
// is published as partial snapshots while the download runs.
func (s *Service) DownloadUpdate() UpdateStatusDTO {
	s.setUpdateStatus(&UpdateStatusDTO{Checking: true})
	s.publish()

	download := s.updateDownload
	if download == nil {
		download = defaultUpdateDownload(s.version, s.openAllowedURL)
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateDownloadTimeout)
	status := download(ctx, func(partial UpdateStatusDTO) {
		partial.Checking = false
		s.setUpdateStatus(&partial)
		s.publish()
	})
	cancel()

	status.Checking = false
	status.Downloading = false
	status = s.localizeUpdateStatus(status)
	s.setUpdateStatus(&status)
	s.publish()
	return status
}

func (s *Service) localizeUpdateStatus(status UpdateStatusDTO) UpdateStatusDTO {
	if status.Error != "" {
		config := s.configValue()
		language := EffectiveLanguage(config, s.systemLanguage)
		status.Error = catalogText(s.catalog, language, s.systemLanguage, status.Error)
	}
	return status
}

// ResizeWindow asks the shell for a new size, clamped to what the widget can
// actually lay out.
func (s *Service) ResizeWindow(width, height int) {
	width = clampInt(width, minWindowWidth, maxWindowWidth)
	height = clampInt(height, minWindowHeight, maxWindowHeight)
	s.mu.Lock()
	s.windowWidth, s.windowHeight = width, height
	window := s.window
	s.mu.Unlock()
	if window != nil {
		window.SetSize(width, height)
	}
}

// MinimizeWindow sends the widget to the dock/taskbar.
func (s *Service) MinimizeWindow() {
	s.mu.RLock()
	window := s.window
	s.mu.RUnlock()
	if window != nil {
		window.Minimise()
	}
}

// HideWindow hides the widget without touching the tray icon.
func (s *Service) HideWindow() {
	s.mu.RLock()
	window := s.window
	s.mu.RUnlock()
	if window != nil {
		window.Hide()
	}
}

// OpenMainWindow hides the menu bar popover and surfaces the main widget.
func (s *Service) OpenMainWindow() {
	hooks := s.hooksValue()
	if hooks.OpenMainWindow != nil {
		hooks.OpenMainWindow()
		return
	}
	if hooks.ShowWindow != nil {
		hooks.ShowWindow()
	}
}

// OpenSettings surfaces the main widget with the settings surface open. The
// tray popover has no settings of its own, so it asks the main window.
func (s *Service) OpenSettings() {
	hooks := s.hooksValue()
	if hooks.OpenSettings != nil {
		hooks.OpenSettings()
		return
	}
	if hooks.ShowWindow != nil {
		hooks.ShowWindow()
	}
}

// ResizePopover adjusts the menu bar popover to fit its content.
func (s *Service) ResizePopover(width, height int) {
	width = clampInt(width, minPopoverWidth, maxPopoverWidth)
	height = clampInt(height, minPopoverHeight, maxPopoverHeight)
	s.mu.Lock()
	s.popoverWidth, s.popoverHeight = width, height
	s.mu.Unlock()
	if hooks := s.hooksValue(); hooks.ResizePopover != nil {
		hooks.ResizePopover(width, height)
	}
}

// ReloadFrontend reloads the webview(s) from disk so UI edits appear instantly.
func (s *Service) ReloadFrontend() {
	if !s.devMode {
		return
	}
	if hooks := s.hooksValue(); hooks.ReloadFrontend != nil {
		hooks.ReloadFrontend()
	}
}

// RebuildAndRelaunch compiles frontend + Go from the linked dev repo and
// restarts the app bundle in place.
func (s *Service) RebuildAndRelaunch() error {
	if !s.devMode || s.devRepoDir == "" {
		return ErrDevModeDisabled
	}
	if !s.rebuilding.CompareAndSwap(false, true) {
		return ErrRebuildInProgress
	}
	hooks := s.hooksValue()
	if hooks.RebuildAndRelaunch == nil {
		s.rebuilding.Store(false)
		return ErrDevModeDisabled
	}
	if err := hooks.RebuildAndRelaunch(func() { s.rebuilding.Store(false) }); err != nil {
		s.rebuilding.Store(false)
		return err
	}
	return nil
}

// QuitApp ends the process, bypassing the close-to-tray intercept.
func (s *Service) QuitApp() {
	if hooks := s.hooksValue(); hooks.Quit != nil {
		hooks.Quit()
	}
}

// providerSVGNames maps an icon kind to the embedded file that draws it.
var providerSVGNames = map[string]string{
	"claude":             "claude.svg",
	"codex":              "openai.svg",
	"antigravity-gemini": "gemini.svg",
	"antigravity-claude": "claude.svg",
	"grok":               "grok.svg",
	"opencode":           "opencode.svg",
	"tokenharbor":        "tokenharbor.svg",
	"sideren":            "sideren.svg",
	"opendesign":         "opendesign.svg",
	"claude-color":       "claude-color.svg",
	"gemini-color":       "gemini-color.svg",
}

// GetProviderSVGs returns the embedded brand marks, keyed by icon kind.
func (s *Service) GetProviderSVGs() map[string]string {
	out := make(map[string]string, len(providerSVGNames))
	for key, name := range providerSVGNames {
		data, err := providers.Read(name)
		if err != nil {
			slog.Warn("provider svg missing", "name", name, "error", err)
			continue
		}
		if len(data) == 0 {
			continue
		}
		out[key] = string(data)
	}
	return out
}

func clampInt(value, minimum, maximum int) int {
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

// defaultUpdateCheck is the real release check, wired only when the caller does
// not inject one.
func defaultUpdateCheck(version string) UpdateCheckFunc {
	checker := updater.Checker{
		Fetcher:        updater.NewHTTPReleaseFetcher(version, nil),
		CurrentVersion: version,
	}
	return func(ctx context.Context) UpdateStatusDTO {
		result := checker.Check(ctx)
		switch result.Status {
		case updater.CheckAvailable:
			return UpdateStatusDTO{
				Available:     true,
				LatestVersion: updater.DisplayVersion(result.Release.TagName),
				ReleaseURL:    result.Release.HTMLURL,
			}
		case updater.CheckUpToDate:
			return UpdateStatusDTO{}
		default:
			return UpdateStatusDTO{Error: i18n.KeyUpdateCheckFailed}
		}
	}
}

// defaultUpdateDownload is the real macOS asset download, wired only when the
// caller does not inject one. Without a valid macOS asset it falls back to
// opening the release page.
func defaultUpdateDownload(version string, openURL func(string) error) UpdateDownloadFunc {
	checker := updater.Checker{
		Fetcher:        updater.NewHTTPReleaseFetcher(version, nil),
		CurrentVersion: version,
	}
	return func(ctx context.Context, report func(UpdateStatusDTO)) UpdateStatusDTO {
		result := checker.Check(ctx)
		switch result.Status {
		case updater.CheckUpToDate:
			return UpdateStatusDTO{}
		case updater.CheckUnavailable:
			return UpdateStatusDTO{Error: i18n.KeyUpdateCheckFailed}
		}
		release := result.Release
		base := UpdateStatusDTO{
			Available:     true,
			LatestVersion: updater.DisplayVersion(release.TagName),
			ReleaseURL:    release.HTMLURL,
		}
		asset, ok := updater.SelectMacAsset(release)
		if !ok {
			if openURL != nil {
				if err := openURL(release.HTMLURL); err != nil {
					base.Error = i18n.KeyUpdateCheckFailed
				}
			}
			return base
		}
		path, err := updater.DownloadRelease(ctx, &http.Client{Timeout: updateDownloadTimeout}, asset, "", func(progress updater.Progress) {
			if report == nil {
				return
			}
			partial := base
			partial.Downloading = progress.Stage == updater.StageDownloading
			partial.Progress = progress.Percent
			report(partial)
		})
		if err != nil {
			base.Downloading = false
			if errors.Is(err, updater.ErrHashMismatch) {
				base.Error = i18n.KeyUpdateHashMismatch
			} else {
				base.Error = i18n.KeyUpdateCheckFailed
			}
			return base
		}
		return UpdateStatusDTO{
			Available:     true,
			LatestVersion: base.LatestVersion,
			ReleaseURL:    base.ReleaseURL,
			Downloaded:    true,
			FileName:      filepath.Base(path),
			Progress:      100,
		}
	}
}

// platformName is the runtime the snapshot reports to the frontend.
func platformName() string { return runtime.GOOS }

// systemLocale reads the OS locale from the environment. QuotaVault only needs
// the language tag, never a formatting locale, so the raw environment value is
// enough and needs no platform call.
func systemLocale() string {
	for _, name := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		value := strings.TrimSpace(os.Getenv(name))
		if value == "" {
			continue
		}
		if index := strings.IndexAny(value, "."); index >= 0 {
			value = value[:index]
		}
		return value
	}
	return "en"
}

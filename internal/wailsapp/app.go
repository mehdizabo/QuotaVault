package wailsapp

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	appmetadata "github.com/mehdizabo/QuotaVault"
	"github.com/mehdizabo/QuotaVault/internal/diagnostics"
	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/provider"
	agprovider "github.com/mehdizabo/QuotaVault/internal/provider/antigravity"
	claudeprovider "github.com/mehdizabo/QuotaVault/internal/provider/claude"
	codexprovider "github.com/mehdizabo/QuotaVault/internal/provider/codex"
	grokprovider "github.com/mehdizabo/QuotaVault/internal/provider/grok"
	opencodeprovider "github.com/mehdizabo/QuotaVault/internal/provider/opencode"
	opendesignprovider "github.com/mehdizabo/QuotaVault/internal/provider/opendesign"
	siderenprovider "github.com/mehdizabo/QuotaVault/internal/provider/sideren"
	tokenharborprovider "github.com/mehdizabo/QuotaVault/internal/provider/tokenharbor"
	walletprovider "github.com/mehdizabo/QuotaVault/internal/provider/wallet"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
	"github.com/mehdizabo/QuotaVault/internal/webview"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const (
	appName              = "QuotaVault"
	appID                = "com.mehdizabo.quotavault"
	defaultWidth         = 460
	defaultHeight        = 540
	defaultPopoverWidth  = 340
	defaultPopoverHeight = 320
	popoverOffset        = 6
	popoverToggleGuard   = 250 * time.Millisecond
	windowMoveDebounce   = 400 * time.Millisecond
	// providerWarmupRefresh delays the post-startup second measurement so a
	// background CLI probe (Antigravity's agy) has time to publish.
	providerWarmupRefresh = 12 * time.Second
)

// RunOptions is everything the host supplies that the backend cannot know: the
// embedded frontend bundle, the icons, and the command line.
type RunOptions struct {
	// Args are the process arguments after the program name.
	Args []string
	// Assets is the built frontend bundle served by the asset server.
	Assets fs.FS
	// AppIconPNG is the bundle/dock icon.
	AppIconPNG []byte
	// TrayIconPNG is the menu bar icon.
	TrayIconPNG []byte
	// Version is the build version; empty falls back to the embedded metadata.
	Version string
}

// Run creates the Wails application and blocks until it exits.
func Run(opts RunOptions) error {
	ensureUserPath()
	flags := parseRunArgs(opts.Args)
	if opts.Version == "" {
		opts.Version = appmetadata.Version()
	}
	devRepoDir := resolveDevRepoDir(flags.devDir)
	devMode := devRepoDir != ""
	var assetHandler http.Handler
	if devMode && os.Getenv("FRONTEND_DEVSERVER_URL") == "" {
		diskDist := filepath.Join(devRepoDir, "frontend", "dist")
		if fileExists(filepath.Join(diskDist, "index.html")) {
			opts.Assets = os.DirFS(diskDist)
			assetHandler = noCacheHandler(application.AssetFileServerFS(opts.Assets))
		}
	}
	if opts.Assets == nil {
		opts.Assets = os.DirFS(filepath.Join("frontend", "dist"))
	}
	if _, err := fs.Stat(opts.Assets, "index.html"); err != nil {
		return fmt.Errorf("frontend assets are missing: build frontend/dist first: %w", err)
	}
	if assetHandler == nil {
		assetHandler = application.AssetFileServerFS(opts.Assets)
	}

	settingsPath, err := defaultSettingsPath()
	if err != nil {
		return err
	}
	firstRun := !fileExists(settingsPath)
	config, err := loadSettings(settingsPath, flags.demo)
	if err != nil {
		return err
	}
	if flags.demo {
		config = DemoConfig(config)
	}

	catalog, err := i18n.Load()
	if err != nil {
		return err
	}
	systemLanguage := i18n.MatchSystemLanguage(systemLocale())

	// In demo mode no provider is ever constructed: the fixture is the only
	// source of data, so a review run cannot touch a real account.
	webAuthAvailable := webview.DetectRuntime().Present
	var (
		controller  *Controller
		codexSignIn CodexSignIn
		webSignIn   WebSignIn
		providerSet Coordinator
	)
	walletStore := wallet.Store(wallet.NewMemoryStore())
	if !flags.demo {
		walletLanguage := string(config.Language)
		if walletLanguage == "" || walletLanguage == "system" {
			walletLanguage = string(systemLanguage)
		}
		walletStore = openWalletStore(config.WalletEntries, walletLanguage)
	}
	walletSource := wallet.NewSource(walletStore)
	walletSource.Set(config.WalletEntries)
	walletSource.SetManualBalances(config.WalletManualBalances)
	walletWeb := newWalletWeb()
	var repairService atomic.Pointer[Service]
	walletRepair := wallet.NewRepairManager(func(ctx context.Context, rawText string) (wallet.BalanceProposal, bool, error) {
		svc := repairService.Load()
		if svc == nil {
			return wallet.BalanceProposal{}, false, nil
		}
		return svc.extractForRepair(ctx, rawText)
	})
	if !flags.demo {
		providerSet, codexSignIn, webSignIn, err = buildProviders(config, walletSource, walletWeb, walletRepair)
		if err != nil {
			return err
		}
		controller = NewController(providerSet, config)
	}

	service := NewService(ServiceOptions{
		Controller:       controller,
		CodexSignIn:      codexSignIn,
		WebSignIn:        webSignIn,
		WalletStore:      walletSource.Store(),
		WalletBalances:   walletSource,
		WalletWeb:        walletWeb,
		WalletRepair:     walletRepair,
		Catalog:          catalog,
		SystemLanguage:   systemLanguage,
		Config:           config,
		SettingsPath:     settingsPath,
		Demo:             flags.demo,
		FirstRun:         firstRun,
		Version:          opts.Version,
		Platform:         platformName(),
		DevMode:          devMode,
		DevRepoDir:       devRepoDir,
		WebAuthAvailable: webAuthAvailable,
	})
	repairService.Store(service)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if !flags.demo {
		closeMobileWeb := startMobileWeb(service)
		defer closeMobileWeb()
	}

	var quitting atomic.Bool
	var popoverHiddenAt atomic.Int64
	var window *application.WebviewWindow
	var popover *application.WebviewWindow
	var detachedWindow *application.WebviewWindow
	var scheduler provider.Scheduler
	// Providers must be released exactly once: a tray quit and a normal exit
	// can both reach this path.
	var closeProvidersOnce sync.Once
	closeProviders := func() {
		closeProvidersOnce.Do(func() {
			if controller != nil {
				_ = controller.Close()
			}
		})
	}

	hidePopover := func() {
		if popover != nil && popover.IsVisible() {
			popoverHiddenAt.Store(time.Now().UnixNano())
			popover.Hide()
		}
	}
	showWindow := func() {
		if window == nil {
			return
		}
		application.InvokeAsync(func() {
			if a := application.Get(); a != nil {
				a.Show()
			}
			window.UnMinimise()
			window.Show()
			window.Focus()
		})
	}
	hideWindow := func() {
		if window != nil {
			application.InvokeAsync(func() {
				window.Hide()
			})
		}
	}
	openMainFromPopover := func() {
		application.InvokeAsync(func() {
			if a := application.Get(); a != nil {
				a.Show()
			}
			if window != nil {
				window.UnMinimise()
				window.Show()
				window.Focus()
			}
			hidePopover()
		})
	}

	app := application.New(application.Options{
		Name:        appName,
		Description: "QuotaVault provider usage widget",
		Icon:        opts.AppIconPNG,
		Mac: application.MacOptions{
			// Closing the window parks the widget in the menu bar; it must not
			// take the process down with it.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
			ActivationPolicy: activationPolicy(config),
		},
		Services: []application.Service{application.NewService(service)},
		Assets: application.AssetOptions{
			Handler: assetHandler,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: appID,
			ExitCode: 0,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				// A second launch must surface the widget that is already
				// running instead of starting a rival copy.
				showWindow()
			},
		},
		ErrorHandler: func(err error) {
			slog.Error("wails", "error", err)
		},
		OnShutdown: func() {
			quitting.Store(true)
		},
	})

	windowOptions := application.WebviewWindowOptions{
		Name:             "main",
		Title:            appName,
		Width:            defaultWidth,
		Height:           defaultHeight,
		Frameless:        true,
		AlwaysOnTop:      config.AlwaysOnTop,
		DisableResize:    true,
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		Hidden:           flags.hidden || flags.popover,
		InitialPosition:  application.WindowCentered,
		Mac: application.MacWindow{
			Backdrop:                application.MacBackdropTranslucent,
			CornerType:              application.MacWindowCornerTypeRounded,
			CornerRadius:            14,
			InvisibleTitleBarHeight: 36,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary,
		},
	}
	// A saved position wins over centring, so the widget reappears where the
	// user parked it.
	if config.WindowPositioned {
		windowOptions.InitialPosition = application.WindowXY
		windowOptions.X = config.WindowX
		windowOptions.Y = config.WindowY
	}
	window = app.Window.NewWithOptions(windowOptions)

	popoverOptions := application.WebviewWindowOptions{
		Name:             "popover",
		Title:            appName,
		URL:              "/#popover",
		Width:            defaultPopoverWidth,
		Height:           defaultPopoverHeight,
		Frameless:        true,
		AlwaysOnTop:      true,
		DisableResize:    true,
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		Hidden:           !flags.popover,
		InitialPosition:  application.WindowCentered,
		Mac: application.MacWindow{
			Backdrop:     application.MacBackdropTranslucent,
			CornerType:   application.MacWindowCornerTypeRounded,
			CornerRadius: 16,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary,
		},
	}
	popover = app.Window.NewWithOptions(popoverOptions)

	detachedWidth, detachedHeight := detachedSingleWidth, detachedSingleHeight
	if config.DetachedWidth > 0 && config.DetachedHeight > 0 {
		detachedWidth, detachedHeight = config.DetachedWidth, config.DetachedHeight
	}
	detachedOptions := application.WebviewWindowOptions{
		Name:             "detached",
		Title:            appName,
		URL:              "/#pin",
		Width:            detachedWidth,
		Height:           detachedHeight,
		MinWidth:         settings.MinDetachedWidth,
		MinHeight:        settings.MinDetachedHeight,
		MaxWidth:         settings.MaxDetachedWidth,
		MaxHeight:        settings.MaxDetachedHeight,
		Frameless:        true,
		AlwaysOnTop:      true,
		DisableResize:    false,
		BackgroundType:   application.BackgroundTypeTranslucent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
		Hidden:           true,
		InitialPosition:  application.WindowCentered,
		Mac: application.MacWindow{
			// Leave CornerRadius at 0 with MacWindowCornerTypeRounded so Wails
			// retains AppKit's native frameless rounded frame (with hidden
			// traffic lights), which provides native edge/corner resizing.
			Backdrop:   application.MacBackdropTranslucent,
			CornerType: application.MacWindowCornerTypeRounded,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary,
		},
	}
	if config.DetachedPositioned {
		detachedOptions.InitialPosition = application.WindowXY
		detachedOptions.X = config.DetachedX
		detachedOptions.Y = config.DetachedY
	}
	detachedWindow = app.Window.NewWithOptions(detachedOptions)
	go watchDetachedPointer(detachedWindow)
	service.attach(app, window, nil)

	tray := app.SystemTray.New()
	if len(opts.TrayIconPNG) > 0 {
		tray.SetIcon(opts.TrayIconPNG)
	}
	tray.SetTooltip(BuildTrayTooltip(service.stateValue(), config, systemLanguage, time.Now()))
	tray.AttachWindow(popover).WindowOffset(popoverOffset)
	tray.OnClick(func() {
		if popover == nil {
			return
		}
		if popover.IsVisible() {
			hidePopover()
			return
		}
		if hiddenAt := popoverHiddenAt.Load(); hiddenAt > 0 && time.Since(time.Unix(0, hiddenAt)) < popoverToggleGuard {
			return
		}
		_ = tray.PositionWindow(popover, popoverOffset)
		popover.Show().Focus()
	})
	tray.OnRightClick(func() {
		hidePopover()
		tray.OpenMenu()
	})
	service.attach(app, window, tray)

	reloadFrontend := func() {
		application.InvokeAsync(func() {
			if window != nil {
				window.ForceReload()
			}
			if popover != nil {
				popover.ForceReload()
			}
		})
	}
	startRebuild := func(done func()) error {
		go func() {
			defer done()
			_ = rebuildAndRelaunch(
				ctx,
				devRepoDir,
				func(status RebuildStatusDTO) { app.Event.Emit(RebuildStatusEvent, status) },
				func() { quitApplication(app, &quitting, cancel, &scheduler, closeProviders) },
			)
		}()
		return nil
	}

	syncTray := func(cfg settings.Config) {
		tray.SetMenu(buildTrayMenu(app, cfg, systemLanguage, catalog, trayActions{
			Show:     showWindow,
			Hide:     hideWindow,
			Settings: func() { emitSettings(app); showWindow() },
			SetMode: func(mode settings.DisplayMode) {
				if _, err := service.SetDisplayMode(string(mode)); err != nil {
					slog.Warn("display mode was not applied", "mode", string(mode), "error", err)
				}
			},
			Refresh:  func() { go service.Refresh() },
			DevMode:  devMode,
			ReloadUI: reloadFrontend,
			Rebuild:  func() { _ = service.RebuildAndRelaunch() },
			Quit:     func() { quitApplication(app, &quitting, cancel, &scheduler, closeProviders) },
		}))
		tray.SetTooltip(BuildTrayTooltip(service.stateValue(), cfg, systemLanguage, time.Now()))
	}

	// Cmd+, is the macOS Settings shortcut: it toggles the settings surface in
	// the main window from whichever QuotaVault window has focus.
	app.KeyBinding.Add("cmd+,", func(application.Window) {
		app.Event.Emit(ToggleSettingsEvent)
		showWindow()
	})

	syncAutostart := func(cfg settings.Config) {
		if flags.demo || flags.portable {
			return
		}
		enabled, err := app.Autostart.IsEnabled()
		if err != nil {
			slog.Debug("automatic start could not be read", "error", err)
			return
		}
		switch {
		case cfg.AutoStart && !enabled:
			if err := app.Autostart.Enable(); err != nil {
				slog.Warn("automatic start was not enabled", "error", err)
			}
		case !cfg.AutoStart && enabled:
			if err := app.Autostart.Disable(); err != nil {
				slog.Warn("automatic start was not disabled", "error", err)
			}
		}
	}

	scheduledRefresh := func(settings.Config) {
		if flags.demo {
			scheduler.Stop()
			return
		}
		scheduler.Stop()
		scheduler.Start(ctx, time.Duration(service.configValue().RefreshSeconds)*time.Second, func(context.Context) {
			service.Refresh()
		})
	}

	var detachedResizeMu sync.Mutex
	var programmaticDetachedWidth, programmaticDetachedHeight int
	var programmaticDetachedUntil time.Time

	service.setHooks(ServiceHooks{
		ApplyWindow: func(cfg settings.Config) {
			if window != nil {
				window.SetAlwaysOnTop(cfg.AlwaysOnTop)
			}
			// The Dock icon reacts immediately; Wails would only read the
			// activation policy at launch.
			application.InvokeAsync(func() { setDockVisible(cfg.ShowInTaskbar) })
		},
		ApplyAutostart: syncAutostart,
		SyncTray:       syncTray,
		ApplySchedule:  scheduledRefresh,
		ApplyWallet:    walletSource.Set,
		UpdateTooltip: func(tooltip string) {
			tray.SetTooltip(tooltip)
		},
		Emit: func(name string, payload any) {
			app.Event.Emit(name, payload)
		},
		OpenURL: func(raw string) error {
			return app.Browser.OpenURL(raw)
		},
		ShowWindow:     showWindow,
		OpenMainWindow: openMainFromPopover,
		OpenSettings: func() {
			emitSettings(app)
			showWindow()
			hidePopover()
		},
		ResizePopover: func(width, height int) {
			if popover == nil {
				return
			}
			popover.SetSize(width, height)
			if popover.IsVisible() && !flags.popover {
				_ = tray.PositionWindow(popover, popoverOffset)
			}
		},
		ReloadFrontend:     reloadFrontend,
		RebuildAndRelaunch: startRebuild,
		Quit:               func() { quitApplication(app, &quitting, cancel, &scheduler, closeProviders) },
		ShowDetached: func() {
			if detachedWindow != nil {
				detachedWindow.Show()
			}
		},
		HideDetached: func() {
			if detachedWindow != nil {
				detachedWindow.Hide()
			}
		},
		ResizeDetached: func(width, height int) {
			if detachedWindow != nil {
				detachedResizeMu.Lock()
				programmaticDetachedWidth = width
				programmaticDetachedHeight = height
				programmaticDetachedUntil = time.Now().Add(windowMoveDebounce + 600*time.Millisecond)
				detachedResizeMu.Unlock()
				detachedWindow.SetSize(width, height)
			}
		},
	})

	registerDetachedMenu(app, config, systemLanguage, catalog, detachedMenuActions{
		Refresh:  func() { go service.Refresh() },
		Open:     func() { showWindow(); hidePopover() },
		Settings: func() { emitSettings(app); showWindow(); hidePopover() },
		RemoveToken: func(token string) {
			kind, id, ok := strings.Cut(token, ":")
			if !ok {
				return
			}
			kind = strings.TrimSpace(kind)
			id = strings.TrimSpace(id)
			if kind == "" || id == "" {
				return
			}
			if _, err := service.RemoveDetached(kind, id); err != nil {
				slog.Warn("detached target was not removed", "kind", kind, "id", id, "error", err)
			}
		},
		RemoveDetached: func() {
			if _, err := service.CloseDetached(); err != nil {
				slog.Warn("detached window was not closed", "error", err)
			}
		},
		Quit: func() { quitApplication(app, &quitting, cancel, &scheduler, closeProviders) },
	})

	if detachedWindow != nil {
		detachedWindow.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
			if quitting.Load() {
				return
			}
			event.Cancel()
			detachedWindow.Hide()
		})

		var detachedResizeTimer *time.Timer
		detachedWindow.OnWindowEvent(events.Common.WindowDidResize, func(*application.WindowEvent) {
			detachedResizeMu.Lock()
			defer detachedResizeMu.Unlock()
			if detachedResizeTimer != nil {
				detachedResizeTimer.Stop()
			}
			detachedResizeTimer = time.AfterFunc(windowMoveDebounce, func() {
				if quitting.Load() || detachedWindow == nil || !detachedWindow.IsVisible() {
					return
				}
				w, h := detachedWindow.Size()
				if w <= 0 || h <= 0 {
					return
				}
				detachedResizeMu.Lock()
				dw := w - programmaticDetachedWidth
				if dw < 0 {
					dw = -dw
				}
				dh := h - programmaticDetachedHeight
				if dh < 0 {
					dh = -dh
				}
				isProgrammatic := time.Now().Before(programmaticDetachedUntil) && dw <= 2 && dh <= 2
				if isProgrammatic {
					programmaticDetachedUntil = time.Time{}
				}
				detachedResizeMu.Unlock()
				if isProgrammatic {
					return
				}
				service.persistDetachedSize(w, h)
			})
		})

		var detachedMoveMu sync.Mutex
		var detachedMoveTimer *time.Timer
		detachedWindow.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
			detachedMoveMu.Lock()
			defer detachedMoveMu.Unlock()
			if detachedMoveTimer != nil {
				detachedMoveTimer.Stop()
			}
			detachedMoveTimer = time.AfterFunc(windowMoveDebounce, func() {
				if quitting.Load() || detachedWindow == nil || !detachedWindow.IsVisible() {
					return
				}
				x, y := detachedWindow.Position()
				service.persistDetachedPosition(x, y)
			})
		})
	}

	// Closing the window hides it to the tray instead of ending the process.
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		event.Cancel()
		hideWindow()
	})
	popover.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		event.Cancel()
		hidePopover()
	})
	if !flags.popover {
		popover.OnWindowEvent(events.Common.WindowLostFocus, func(*application.WindowEvent) {
			hidePopover()
		})
	}

	// Position changes are written back debounced: a drag fires continuously
	// and every snapshot save would rewrite settings.json mid-gesture.
	var moveMu sync.Mutex
	var moveTimer *time.Timer
	window.OnWindowEvent(events.Common.WindowDidMove, func(*application.WindowEvent) {
		moveMu.Lock()
		defer moveMu.Unlock()
		if moveTimer != nil {
			moveTimer.Stop()
		}
		moveTimer = time.AfterFunc(windowMoveDebounce, func() {
			if quitting.Load() || window == nil {
				return
			}
			x, y := window.Position()
			service.persistPosition(x, y)
		})
	})

	syncTray(config)
	syncAutostart(config)
	scheduledRefresh(config)

	// The first measurement happens once the shell is up, so its event has a
	// window to reach.
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if !flags.demo {
			go service.Refresh()
			// Providers that warm up asynchronously (the Antigravity agy
			// probe publishes only when its process finishes) miss the first
			// pass. One extra pass a few seconds later lands their reading
			// without a manual rescan and without waiting a whole interval.
			go func() {
				select {
				case <-time.After(providerWarmupRefresh):
				case <-ctx.Done():
					return
				}
				service.Refresh()
			}()
		}
	})
	if flags.demo {
		service.publish()
	}

	if flags.popover {
		popover.Show().Focus()
	} else if !flags.hidden {
		showWindow()
	}

	err = app.Run()
	closeProviders()
	return err
}

// quitApplication shuts the process down without tripping the close intercept.
func quitApplication(app *application.App, quitting *atomic.Bool, cancel context.CancelFunc, scheduler *provider.Scheduler, closeProviders func()) {
	quitting.Store(true)
	scheduler.Stop()
	cancel()
	closeProviders()
	app.Quit()
}

// trayActions are the callbacks the tray menu needs, kept as a struct so the
// menu builder stays pure and testable.
type trayActions struct {
	Show     func()
	Hide     func()
	Settings func()
	SetMode  func(settings.DisplayMode)
	Refresh  func()
	DevMode  bool
	ReloadUI func()
	Rebuild  func()
	Quit     func()
}

// buildTrayMenu renders the menu bar menu in the effective language.
func buildTrayMenu(app *application.App, config settings.Config, systemLanguage i18n.Language, catalog *i18n.Catalog, actions trayActions) *application.Menu {
	language := i18n.Language(config.Language)
	text := func(key string) string { return catalogText(catalog, language, systemLanguage, key) }

	menu := app.NewMenu()
	menu.Add(text(i18n.KeyTrayShow)).OnClick(func(*application.Context) {
		if actions.Show != nil {
			actions.Show()
		}
	})
	menu.Add(text(i18n.KeyClose)).OnClick(func(*application.Context) {
		if actions.Hide != nil {
			actions.Hide()
		}
	})
	menu.Add(text(i18n.KeyTraySettings)).OnClick(func(*application.Context) {
		if actions.Settings != nil {
			actions.Settings()
		}
	})
	menu.AddSeparator()

	modes := []struct {
		key  string
		mode settings.DisplayMode
	}{
		{i18n.KeyTrayNormal, settings.ModeNormal},
		{i18n.KeyTrayCompact, settings.ModeCompact},
		{i18n.KeyTrayNano, settings.ModeNano},
	}
	for _, entry := range modes {
		mode := entry.mode
		item := menu.AddRadio(text(entry.key), config.DisplayMode == mode)
		item.OnClick(func(*application.Context) {
			if actions.SetMode != nil {
				actions.SetMode(mode)
			}
		})
	}
	menu.AddSeparator()
	menu.Add(text(i18n.KeyRefresh)).OnClick(func(*application.Context) {
		if actions.Refresh != nil {
			actions.Refresh()
		}
	})
	if actions.DevMode {
		menu.AddSeparator()
		menu.Add("Reload UI").OnClick(func(*application.Context) {
			if actions.ReloadUI != nil {
				actions.ReloadUI()
			}
		})
		menu.Add("Rebuild & Restart").OnClick(func(*application.Context) {
			if actions.Rebuild != nil {
				actions.Rebuild()
			}
		})
	}
	menu.AddSeparator()
	menu.Add(text(i18n.KeyTrayQuit)).OnClick(func(*application.Context) {
		if actions.Quit != nil {
			actions.Quit()
		}
	})
	return menu
}

func emitSettings(app *application.App) {
	if app == nil {
		return
	}
	app.Event.Emit(SettingsEvent)
}

// activationPolicy hides the dock tile when the user asked for no taskbar
// presence. It can only be chosen at launch; changing it needs a relaunch.
func activationPolicy(config settings.Config) application.ActivationPolicy {
	if config.ShowInTaskbar {
		return application.ActivationPolicyRegular
	}
	return application.ActivationPolicyAccessory
}

type webSignInRouter map[model.ProviderID]func(context.Context) error

func (r webSignInRouter) SignIn(ctx context.Context, id model.ProviderID) error {
	fn, ok := r[id]
	if !ok || fn == nil {
		return fmt.Errorf("%w: %s", ErrSignInUnsupported, id)
	}
	return fn(ctx)
}

func webviewProfileDir(dataDir string, id model.ProviderID) string {
	if dataDir == "" {
		return ""
	}
	// Keep the original second-account folder so existing browser sessions stay
	// signed in. Every other lane gets its own disjoint sibling folder so
	// os.Stat(dir) never confuses one account's profile with another.
	if id == model.ProviderClaudeAuth {
		return filepath.Join(dataDir, webview.DefaultUserDataDir)
	}
	return filepath.Join(dataDir, "webview-accounts", string(id))
}

// buildProviders constructs the provider families and their browser sign-in hooks.
func buildProviders(config settings.Config, walletSource *wallet.Source, walletWeb WalletWeb, walletRepair *wallet.RepairManager) (Coordinator, CodexSignIn, WebSignIn, error) {
	// Provider stdout/stderr can contain response bodies, account data, and
	// absolute CLI paths. Structured provider events are the safe record.
	processLog := func(string) {}

	dataDir := ""
	if resolved, err := diagnostics.LocalDataDirectory(); err == nil {
		dataDir = resolved
	}

	webSignIns := make(webSignInRouter)
	claudeProvider := claudeprovider.New(claudeprovider.NewCLIClient(processLog), claudeprovider.MinimumCLIVersion)
	claudeProvider.SetSourceMode(config.ConnectionMethods[string(model.ProviderClaude)])
	if webview.DetectRuntime().Present && dataDir != "" {
		claude2 := claudeprovider.NewWebAuthFetcher(webviewProfileDir(dataDir, model.ProviderClaudeAuth))
		claudeProvider.SetWebAuth(claude2)
		webSignIns[model.ProviderClaudeAuth] = claude2.SignIn

		for _, id := range []model.ProviderID{model.ProviderClaude, model.ProviderClaude3, model.ProviderClaude4, model.ProviderClaude5} {
			fetcher := claudeprovider.NewWebAuthFetcher(webviewProfileDir(dataDir, id))
			claudeProvider.SetAccountWebAuth(id, fetcher)
			webSignIns[id] = fetcher.SignIn
		}
	}

	codexRoot := ""
	if dataDir != "" {
		codexRoot = filepath.Join(dataDir, "codex-accounts")
	}
	codexAccounts := codexprovider.NewAccounts(codexRoot, processLog)
	for _, id := range model.CodexAccountIDs() {
		codexAccounts.SetSourceMode(id, config.ConnectionMethods[string(id)])
	}

	openDesignDir := ""
	if dataDir != "" {
		openDesignDir = webviewProfileDir(dataDir, model.ProviderOpenDesign)
	}
	openDesignProvider := opendesignprovider.New(openDesignDir)
	if webview.DetectRuntime().Present && openDesignDir != "" {
		webSignIns[model.ProviderOpenDesign] = openDesignProvider.SignIn
	}

	walletProvider := walletprovider.New(walletSource)
	if walletWeb != nil {
		walletProvider.SetWebReader(walletWeb.Read)
	}
	if walletRepair != nil {
		walletProvider.SetRepairManager(walletRepair)
	}

	coordinator := provider.Coordinator{Providers: map[model.ProviderID]model.Provider{
		model.ProviderClaude:      claudeProvider,
		model.ProviderCodex:       codexAccounts,
		model.ProviderAntigravity: agprovider.New(agprovider.NewLocalClient()),
		model.ProviderGrok:        grokprovider.New(nil, ""),
		model.ProviderOpencode:    opencodeprovider.New(nil),
		model.ProviderTokenHarbor: tokenharborprovider.New(nil),
		model.ProviderSideren:     siderenprovider.New(nil),
		model.ProviderOpenDesign:  openDesignProvider,
		model.ProviderWallet:      walletProvider,
	}}
	var webSignIn WebSignIn
	if len(webSignIns) > 0 {
		webSignIn = webSignIns
	}
	return coordinator, codexAccounts, webSignIn, nil
}

type runFlags struct {
	demo     bool
	hidden   bool
	portable bool
	popover  bool
	devDir   string
}

func parseRunArgs(args []string) runFlags {
	var flags runFlags
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--demo":
			flags.demo = true
		case arg == "--hidden":
			flags.hidden = true
		case arg == "--portable":
			flags.portable = true
		case arg == "--popover":
			flags.popover = true
		case strings.HasPrefix(arg, "--dev-dir="):
			flags.devDir = strings.TrimPrefix(arg, "--dev-dir=")
		case arg == "--dev-dir" && i+1 < len(args):
			i++
			flags.devDir = args[i]
		}
	}
	return flags
}

func defaultSettingsPath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config: %w", err)
	}
	return filepath.Join(configDir, "QuotaVault", "settings.json"), nil
}

// loadSettings reads the stored configuration, writing the shipped default on
// first run so the file the user later edits already exists.
func loadSettings(path string, persist bool) (settings.Config, error) {
	config, err := settings.Load(path)
	if err == nil {
		if _, statErr := os.Stat(path); statErr == nil {
			return config, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("settings could not be read, using defaults", "error", err)
	}
	config = settings.Default()
	if persist {
		if saveErr := settings.Save(path, config); saveErr != nil {
			slog.Warn("default settings could not be saved", "error", saveErr)
		}
	}
	return config, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

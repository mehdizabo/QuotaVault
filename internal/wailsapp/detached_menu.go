package wailsapp

import (
	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// detachedMenuActions are the callbacks the detached-window context menu needs.
type detachedMenuActions struct {
	Refresh        func()
	Open           func()
	Settings       func()
	RemoveToken    func(token string)
	RemoveDetached func()
	Quit           func()
}

// registerDetachedMenu builds and registers the native context menu used by
// the detached pin window. The frontend opens it with
// `--custom-contextmenu: detached`.
func registerDetachedMenu(app *application.App, config settings.Config, systemLanguage i18n.Language, catalog *i18n.Catalog, actions detachedMenuActions) {
	if app == nil {
		return
	}
	language := i18n.Language(config.Language)
	text := func(key, fallback string) string {
		label := catalogText(catalog, language, systemLanguage, key)
		if label == "" || label == key {
			return fallback
		}
		return label
	}

	menu := app.ContextMenu.New()
	menu.Add(text(i18n.KeyRefresh, "Refresh")).OnClick(func(*application.Context) {
		if actions.Refresh != nil {
			actions.Refresh()
		}
	})
	menu.Add(text(i18n.KeyTrayShow, "Show app")).OnClick(func(*application.Context) {
		if actions.Open != nil {
			actions.Open()
		}
	})
	menu.Add(text(i18n.KeyTraySettings, "Settings")).OnClick(func(*application.Context) {
		if actions.Settings != nil {
			actions.Settings()
		}
	})
	menu.AddSeparator()
	menu.Add(text("action.remove_from_rack", "Remove from rack")).OnClick(func(data *application.Context) {
		if actions.RemoveToken != nil && data != nil {
			actions.RemoveToken(data.ContextMenuData())
		}
	})
	menu.AddSeparator()
	menu.Add(text("action.remove_detach", "Remove detached")).OnClick(func(*application.Context) {
		if actions.RemoveDetached != nil {
			actions.RemoveDetached()
		}
	})
	menu.AddSeparator()
	menu.Add(text(i18n.KeyTrayQuit, "Quit")).OnClick(func(*application.Context) {
		if actions.Quit != nil {
			actions.Quit()
		}
	})
	app.ContextMenu.Add("detached", menu)
}

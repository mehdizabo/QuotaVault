// Package assets embeds application and tray icons shipped with QuotaVault.
package assets

import _ "embed"

//go:embed icon-256.png
var AppIconPNG []byte

//go:embed icon-64.png
var TrayIconPNG []byte

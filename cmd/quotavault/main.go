package main

import (
	"os"

	appmetadata "github.com/mehdizabo/QuotaVault"
	"github.com/mehdizabo/QuotaVault/assets"
	"github.com/mehdizabo/QuotaVault/frontend"
	"github.com/mehdizabo/QuotaVault/internal/diagnostics"
	"github.com/mehdizabo/QuotaVault/internal/wailsapp"
)

var version string

func init() {
	if version == "" {
		version = appmetadata.Version()
	}
}

func main() {
	diagnosticRuntime, err := diagnostics.NewDefault(version)
	if err != nil {
		os.Exit(1)
	}
	restoreDiagnostics := diagnosticRuntime.Install()
	defer diagnosticRuntime.Close()
	defer restoreDiagnostics()
	defer diagnostics.Recover("main")

	frontendAssets, err := frontend.Assets()
	if err != nil {
		_ = diagnosticRuntime.RecordFailure("main", err)
		os.Exit(1)
	}

	if err := wailsapp.Run(wailsapp.RunOptions{
		Args:        os.Args[1:],
		Assets:      frontendAssets,
		AppIconPNG:  assets.AppIconPNG,
		TrayIconPNG: assets.TrayIconPNG,
		Version:     version,
	}); err != nil {
		_ = diagnosticRuntime.RecordFailure("main", err)
		os.Exit(1)
	}
}

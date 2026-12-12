package main

import (
	"os"

	appmetadata "github.com/jungdosa/QuotaDock"
	"github.com/jungdosa/QuotaDock/assets"
	"github.com/jungdosa/QuotaDock/frontend"
	"github.com/jungdosa/QuotaDock/internal/diagnostics"
	"github.com/jungdosa/QuotaDock/internal/wailsapp"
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

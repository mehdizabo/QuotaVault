// Package frontend embeds the compiled Wails web UI bundle.
package frontend

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var distFS embed.FS

// Assets returns the built frontend/dist filesystem rooted at index.html.
func Assets() (fs.FS, error) {
	return fs.Sub(distFS, "dist")
}

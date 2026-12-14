package quotavault

import (
	_ "embed"
	"strings"
)

//go:embed VERSION
var embeddedVersion string

// Version returns the application version declared by VERSION.
func Version() string {
	return strings.TrimSpace(embeddedVersion)
}

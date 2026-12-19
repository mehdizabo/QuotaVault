// Package providers embeds the provider SVG assets shipped with QuotaVault.
package providers

import "embed"

// SVGFiles contains the embedded provider icons. The lobe-icons assets
// (anthropic, claude, claude-color, gemini, gemini-color, google, google-color,
// grok, openai) are MIT licensed, see LICENSE-lobe-icons.txt; opencode,
// opendesign, sideren, tokenharbor and wallet are custom QuotaVault SVGs.
// Runtime CDN access is not required.
//
//go:embed *.svg
var SVGFiles embed.FS

// Read returns an embedded provider SVG.
func Read(name string) ([]byte, error) {
	return SVGFiles.ReadFile(name)
}

package security

import (
	"strings"
	"testing"
)

func TestSensitiveLogMasking(t *testing.T) {
	input := `Authorization: Bearer fake-secret access_token=alpha refresh_token=beta cookie=session password=pw user@example.invalid {"csrf_token":"gamma","api_key":"delta"}`
	masked := MaskSecrets(input)
	for _, secret := range []string{"fake-secret", "alpha", "beta", "session", "pw", "user@example.invalid", "gamma", "delta"} {
		if strings.Contains(masked, secret) {
			t.Errorf("masked output retained %q: %s", secret, masked)
		}
	}
}

func TestURLAllowlist(t *testing.T) {
	for _, value := range []string{"https://openai.com/", "https://auth.openai.com/login", "https://claude.ai/", "https://code.claude.com/docs/en/quickstart", "https://developers.openai.com/codex/cli/", "https://docs.x.ai/docs/grok-build", "https://opencode.ai/docs/", "https://tokenharbor.ai/", "https://tokenharbor.ai/docs/", "https://github.com/mehdizabo/QuotaVault/releases/latest", "https://tailscale.com/download/mac", "https://login.tailscale.com/f/funnel?node=abc", "https://pkgs.tailscale.com/stable/Tailscale-latest-macos.pkg"} {
		if !IsAllowedExternalURL(value) {
			t.Errorf("expected allowed: %s", value)
		}
	}
	for _, value := range []string{"http://openai.com", "https://openai.com.evil.invalid", "https://127.0.0.1", "https://user@openai.com"} {
		if IsAllowedExternalURL(value) {
			t.Errorf("expected rejected: %s", value)
		}
	}
}

func TestProviderRequestURLAllowlist(t *testing.T) {
	for _, value := range []string{"https://api.anthropic.com/api/oauth/usage", "https://platform.claude.com/v1/oauth/token", "https://grok.com/grok_api_v2.GrokBuildBilling/GetGrokCreditsConfig"} {
		if !IsAllowedProviderRequestURL(value) {
			t.Errorf("expected provider request URL to be allowed: %s", value)
		}
	}
	for _, value := range []string{"http://api.anthropic.com/api/oauth/usage", "https://anthropic.com/api/oauth/usage", "https://api.anthropic.com.evil.invalid/", "https://user@platform.claude.com/", "https://api.grok.com/", "https://grok.com.evil.invalid/"} {
		if IsAllowedProviderRequestURL(value) {
			t.Errorf("expected provider request URL to be rejected: %s", value)
		}
	}
}

func TestUpdateURLAllowlist(t *testing.T) {
	for _, value := range []string{
		"https://api.github.com/repos/mehdizabo/QuotaVault/releases/latest",
		"https://objects.githubusercontent.com/github-production-release-asset/file",
		"https://release-assets.githubusercontent.com/github-production-release-asset/file",
		"https://api.github.com:443/repos/mehdizabo/QuotaVault/releases/latest",
		// A release asset's browser_download_url is served from github.com itself.
		"https://github.com/mehdizabo/QuotaVault/releases/download/v0.7.10/QuotaVault-0.7.10-win-x64-Setup.exe",
	} {
		if !IsAllowedUpdateURL(value) {
			t.Errorf("expected update URL to be allowed: %s", value)
		}
	}
	for _, value := range []string{
		"https://api.github.com.evil.com/",
		"https://evil.com/api.github.com",
		"http://api.github.com/repos/mehdizabo/QuotaVault/releases/latest",
		"https://api.github.com:444/repos/mehdizabo/QuotaVault/releases/latest",
		"https://user@api.github.com/repos/mehdizabo/QuotaVault/releases/latest",
		"https://github.com.evil.com/mehdizabo/QuotaVault/releases/download/v1/x.exe",
		"https://gist.github.com/mehdizabo/QuotaVault/releases/download/v1/x.exe",
	} {
		if IsAllowedUpdateURL(value) {
			t.Errorf("expected update URL to be rejected: %s", value)
		}
	}
}

func TestPaletteValidation(t *testing.T) {
	if len(PaletteIDs()) != 17 || !IsPaletteID("white") || !IsPaletteID("blue") || IsPaletteID("#00aaff") {
		t.Fatal("palette allowlist mismatch")
	}
}

func TestModulePathsSurviveMasking(t *testing.T) {
	// A real crash stack. The email pattern used to swallow "fyne.io/fyne/v2@v2.8.0"
	// and leave "[REDACTED_EMAIL]/internal/driver/glfw/...", which made panics
	// impossible to read.
	stack := `fyne.io/fyne/v2/internal/driver/glfw.getMonitorScale
	fyne.io/fyne/v2@v2.8.0/internal/driver/glfw/window_desktop.go:297
github.com/go-gl/glfw/v3.4/glfw.PollEvents
	github.com/go-gl/glfw/v3.4@v3.4.0-20240506104042-037f3cc74f2a/v3.4/glfw/window.go:1010
github.com/mehdizabo/QuotaVault/cmd/quotavault/main.go:609`

	masked := MaskSecrets(stack)
	for _, keep := range []string{
		"fyne.io/fyne/v2@v2.8.0",
		"github.com/go-gl/glfw/v3.4@v3.4.0-20240506104042-037f3cc74f2a",
		"window_desktop.go:297",
	} {
		if !strings.Contains(masked, keep) {
			t.Errorf("module path %q was redacted out of the stack: %s", keep, masked)
		}
	}
	if strings.Contains(masked, "[REDACTED_EMAIL]") {
		t.Errorf("stack trace should contain no addresses to redact: %s", masked)
	}
}

func TestEmailsAreStillMasked(t *testing.T) {
	// The module-path exemption must not become a way to smuggle an address past
	// the redactor, so check the shapes that sit closest to the exemption.
	for _, address := range []string{
		"user@example.invalid",
		"first.last+tag@sub.example.invalid",
		"someone@v2.example.invalid",
		"a/b@example.invalid",
	} {
		masked := MaskSecrets("contact " + address + " for details")
		if strings.Contains(masked, "@example.invalid") {
			t.Errorf("address %q survived masking: %s", address, masked)
		}
	}
}

func TestAuthWebNavigationAllowlist(t *testing.T) {
	for _, value := range []string{
		"https://claude.ai/login",
		"https://www.claude.ai/",
		"https://auth.anthropic.com/oauth",
		"https://challenges.cloudflare.com.claude.ai/",
		"https://accounts.x.ai/sign-in",
		"https://grok.com/?_s=usage",
		"https://open-design.ai/cloud/login",
		"https://amr-api.open-design.ai/api/v1/auth/google/start",
		"https://accounts.google.com/o/oauth2/v2/auth",
		"https://gds.google.com/web/chip",
		"https://consent.google.com/",
		"https://accounts.youtube.com/accounts/SetSID",
		"https://www.codebyai.net/login",
		"https://github.com/login/oauth/authorize",
	} {
		if !IsAllowedAuthWebNavigationURL(value) {
			t.Errorf("expected auth navigation URL to be allowed: %s", value)
		}
	}
	for _, value := range []string{
		"http://claude.ai/login",
		"https://claude.ai.evil.invalid/",
		"https://evil.invalid/claude.ai",
		"https://user@claude.ai/",
		"https://claude.ai:8443/",
		"https://192.168.0.1/",
		"https://openai.com/",
		"https://www.google.com/search?q=test",
		"https://codebyai.net.evil.invalid/",
	} {
		if IsAllowedAuthWebNavigationURL(value) {
			t.Errorf("expected auth navigation URL to be rejected: %s", value)
		}
	}
}

func TestAuthWebFetchAllowlistIsExactHost(t *testing.T) {
	for _, value := range []string{
		"https://claude.ai/api/organizations",
		"https://grok.com/api/usage",
		"https://open-design.ai/cloud/",
		"https://amr-api.open-design.ai/api/v1/workspaces",
		"https://amr-api.open-design.ai/api/v1/workspaces/ws_1/billing/snapshot",
		"https://www.codebyai.net/api/user/profile",
	} {
		if !IsAllowedAuthWebFetchURL(value) {
			t.Errorf("expected auth fetch URL to be allowed: %s", value)
		}
	}
	// The fetch surface is credentialed, so subdomains that navigation admits
	// must NOT be accepted here.
	for _, value := range []string{
		"https://auth.anthropic.com/oauth",
		"https://www.claude.ai/api/organizations",
		"https://accounts.x.ai/",
		"https://accounts.google.com/o/oauth2/v2/auth",
		"https://www.open-design.ai/cloud/",
		"https://api.codebyai.net/api/user/profile",
		"https://github.com/user",
		"http://claude.ai/api/organizations",
		"https://claude.ai.evil.invalid/api/organizations",
		"https://user@claude.ai/api/organizations",
	} {
		if IsAllowedAuthWebFetchURL(value) {
			t.Errorf("expected auth fetch URL to be rejected: %s", value)
		}
	}
}

// Only Google's cookies travel between sign-in windows; a service's own session
// must stay in its own profile so two accounts never mix.
func TestSharedSignInCookieDomain(t *testing.T) {
	for _, domain := range []string{"google.com", ".google.com", "accounts.google.com", ".accounts.google.com", "Accounts.Google.COM"} {
		if !IsSharedSignInCookieDomain(domain) {
			t.Errorf("expected %q to be shared", domain)
		}
	}
	for _, domain := range []string{"", ".", "google.com.evil.invalid", "notgoogle.com", "claude.ai", ".claude.ai", "codebyai.net", "github.com", "google.it"} {
		if IsSharedSignInCookieDomain(domain) {
			t.Errorf("expected %q to stay in its own profile", domain)
		}
	}
}

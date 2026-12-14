# Security

QuotaVault reads usage limits from tools you are already signed in to, and it runs on your own
machine. This page explains what it touches, what it sends, and how to report a problem.

## Reporting a vulnerability

Use GitHub's private reporting form:
[**Report a vulnerability**](https://github.com/mehdizabo/QuotaVault/security/advisories/new).
That keeps the report private until there is a fix.

Please do not open a public issue for anything exploitable. For ordinary bugs, a normal
[issue](https://github.com/mehdizabo/QuotaVault/issues) is the right place.

This is a single-maintainer project, so treat any timeline as best effort. I will acknowledge
a report as soon as I see it and tell you what I plan to do about it.

## What QuotaVault does with credentials

It does not ask you for any. There is no login screen, no field to paste a session key, and
no cookie extraction.

What it actually does, per provider:

- **Claude.** Reads the OAuth credentials that Claude Code already stored, either from its
  local credentials file or from an environment override. When those file-based credentials
  are close to expiry, QuotaVault sends the refresh token to Anthropic's token endpoint and
  writes the refreshed values back to that same file atomically. It then sends the access
  token to Anthropic's usage endpoint to read your limits.
- **Codex.** Talks to the official Codex CLI app-server over stdio. QuotaVault does not handle
  the credentials itself.
- **Antigravity.** Reads from the IDE's language server on `127.0.0.1`, after verifying the
  process it is talking to.

Tokens, cookies, and raw credential-file contents are never drawn in the UI and never written
to the log. Only normalized usage rates, plan labels validated against an allowlist, and reset
times reach the interface.

## Where it connects

Outbound traffic is checked against an allowlist of exact hostnames over HTTPS. The list lives
in `internal/security/security.go`, which is the thing to read if you want to be sure rather
than take my word for it. At the time of writing it is:

| Host | Purpose |
|---|---|
| `api.anthropic.com` | Claude usage |
| `platform.claude.com` | Claude token refresh |
| `api.github.com` | Update check |
| `github.com` | Release asset download, which redirects to the two hosts below |
| `objects.githubusercontent.com` | Release asset download |
| `release-assets.githubusercontent.com` | Release asset download |

Update requests carry no credentials. Everything else stays on loopback. There is no
telemetry, no analytics, and no crash reporting.

A Grok provider is in development on `main` and adds `grok.com` to the same list. It is not
in any release yet, so it is not in the binary you downloaded.

## Local files

| Path | Contents |
|---|---|
| `%APPDATA%\QuotaVault\settings.json` | Your settings. Survives uninstall. Never synced. |
| `%LOCALAPPDATA%\QuotaVault\quotavault.log` | Diagnostic log, capped at 1 MB. Secrets and email addresses are redacted before writing. |
| `%LOCALAPPDATA%\QuotaVault\crash.log` | Written only after an abnormal exit. |

Neither log is transmitted anywhere. If you attach one to an issue, skim it first.

## Wallet (saved API keys)

The optional Wallet tab stores API keys you add yourself; QuotaVault does not ask for any.

- Secrets live in an AES-256-GCM encrypted vault (`wallet.vault` in the app data directory,
  file mode `0600`, atomic writes, a fresh random nonce per save). The 256-bit master key is a
  single generic-password item in the OS credential store (Apple Keychain on macOS, Credential
  Manager on Windows, Secret Service on Linux). Earlier builds kept one keychain item per key;
  those are folded into the vault on launch and the old copies deleted.
- `settings.json` only ever holds the identifier, endpoint and masked preview (`sk••••1234`).
  The full key never crosses the UI bridge: Copy puts it on the clipboard from Go, and balance
  checks send it only in the `Authorization` header to the saved endpoint.
- A vault that fails authentication (tampered or encrypted under another key) is refused,
  never silently reset. A missing master key never regenerates over an existing vault.
- Balance probes call the saved endpoint's origin for standard billing shapes (OpenRouter,
  DeepSeek, Moonshot, LiteLLM, OpenAI-compatible billing) and display at most a formatted
  figure. Services with no balance API show no figure and keep the key.

## Verifying a download

Release binaries are currently **unsigned**, so Windows SmartScreen will warn you the first
time you run one. That warning is expected and I would rather you verify the file than click
through it.

Every release ships `SHA256SUMS.txt`. In PowerShell:

```powershell
Get-FileHash .\QuotaVault-<version>-win-x64-portable.exe -Algorithm SHA256
```

Compare the result with the matching line in `SHA256SUMS.txt` from the same release.

If you would rather not run an installer at all, the portable executable is a single file
with nothing to uninstall.

Code signing is being pursued. Until it is in place, checksums and the public build script in
`build/windows/` are how you can check what you are running.

## Updates

QuotaVault checks GitHub Releases once at startup and whenever you ask it to. There is no
background polling and the check carries no credentials. A downloaded update is verified
against the release asset's SHA-256 twice: after the download completes, and again
immediately before the installer runs.

## Supported versions

Only the latest release gets fixes. There are no maintenance branches.

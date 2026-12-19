# Security

QuotaVault is a macOS app (Wails v3: Go backend, React frontend) that reads usage limits from
tools you are already signed in to, and it runs on your own Mac. This page explains what it
touches, what it sends, and how to report a problem.

## Reporting a vulnerability

Use GitHub's private reporting form:
[**Report a vulnerability**](https://github.com/mehdizabo/QuotaVault/security/advisories/new)
(<https://github.com/mehdizabo/QuotaVault/security/advisories>). That keeps the report private
until there is a fix.

Please do not open a public issue for anything exploitable. For ordinary bugs, a normal
[issue](https://github.com/mehdizabo/QuotaVault/issues) is the right place.

This is a single-maintainer project, so treat any timeline as best effort. I will acknowledge
a report as soon as I see it and tell you what I plan to do about it.

## What QuotaVault does with credentials

It does not ask you for provider passwords. There is no login screen for the services it
monitors, no field to paste a session key, and no cookie extraction.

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
- **Grok, OpenDesign and similar web-session providers.** Sign-in happens in an embedded
  WebView, and usage is read from the account API over the same session. Where that session is
  used for a credentialed fetch, it goes only to the exact hosts listed below.
- **OpenCode, Token Harbor, Sideren, Wallet, AWS and Google Cloud.** OpenCode reads its local
  credentials; API-key providers and the Wallet use keys you saved yourself; AWS and Google
  Cloud use the official `aws` / `gcloud` CLIs already signed in on your Mac.

Tokens, cookies, and raw credential-file contents are never drawn in the UI and never written
to the log. Only normalized usage rates, plan labels validated against an allowlist, and reset
times reach the interface.

## Where it connects

Outbound traffic is gated by allowlists in `internal/security/security.go`, which is the thing
to read if you want to be sure rather than take my word for it. There are separate lists for
different jobs, because a sign-in flow visits more hosts than it ever sends secrets to.

**Provider credential requests (exact host match):**

| Host | Purpose |
|---|---|
| `api.anthropic.com` | Claude usage |
| `platform.claude.com` | Claude token refresh |
| `grok.com` | Grok usage |

**Update checks and downloads (exact host match, no credentials):**

| Host | Purpose |
|---|---|
| `api.github.com` | Update check |
| `github.com` | Release asset download, which redirects to the two hosts below |
| `objects.githubusercontent.com` | Release asset download |
| `release-assets.githubusercontent.com` | Release asset download |

**Sign-in WebView navigation (suffix match, for embedded logins):** the provider's own domains
(`claude.ai`, `claude.com`, `anthropic.com`, `grok.com`, `x.ai`, `open-design.ai`) plus the
Google OAuth and consent hosts it bounces through, `codebyai.net`, and `github.com` (a wallet
service sign-in choice).

**Credentialed auth fetch (exact host match, closed set):** `claude.ai`, `grok.com`,
`open-design.ai`, `amr-api.open-design.ai`, `www.codebyai.net` — the in-session fetch that reads
usage from the account API.

**Links opened in your browser (suffix match):** official documentation and dashboard domains
for the supported providers, plus `apps.apple.com` and `aws.amazon.com`.

Separately, the optional multi-currency Wallet total fetches daily European Central Bank
reference rates from `https://api.frankfurter.dev` (free, anonymous, cached for 12 hours with
an offline fallback). It sends no credentials.

Everything else stays on loopback (for example the Antigravity language server, and the phone
web app served locally and through Tailscale Funnel). There is no telemetry, no analytics, and
no crash reporting.

## Local files

| Path | Contents |
|---|---|
| `~/Library/Application Support/QuotaVault/settings.json` | Your settings. Survives uninstall. Never synced. |
| `~/Library/Application Support/QuotaVault/wallet.vault` | The encrypted API-key vault (`0600`). |
| `~/Library/Application Support/QuotaVault/quotavault.log` | Diagnostic log, capped at 1 MB. Secrets and email addresses are redacted before writing. |
| `~/Library/Application Support/QuotaVault/crash.log` | Written only after an abnormal exit, capped at 256 KB. |

The logs are never transmitted anywhere. If you attach one to an issue, skim it first.

## Wallet (saved API keys)

The optional Wallet stores API keys you add yourself; QuotaVault does not ask for any.

- Secrets live in an AES-256-GCM encrypted vault (`wallet.vault`, file mode `0600`, atomic
  writes, a fresh random nonce per save). The 256-bit master key is a single item in the macOS
  login Keychain, gated by Touch ID. Earlier builds kept one keychain item per key; those are
  folded into the vault on launch and the old copies deleted.
- `settings.json` only ever holds the identifier, endpoint and masked preview (`sk••••1234`).
  The full key never crosses the UI bridge: Copy puts it on the clipboard from Go, and balance
  checks send it only in the `Authorization` header to the saved endpoint.
- A vault that fails authentication (tampered or encrypted under another key) is refused,
  never silently reset. A missing master key never regenerates over an existing vault.
- Balance probes call the saved endpoint's origin for standard billing shapes (OpenRouter,
  DeepSeek, Moonshot, LiteLLM, OpenAI-compatible billing) and display at most a formatted
  figure. Services with no balance API show no figure and keep the key.

## Verifying a download

Release bundles are **ad-hoc signed but not notarized with an Apple Developer ID**, so on first
launch Gatekeeper will warn that it cannot verify the app. That warning is expected; see the
README's Gatekeeper section for the right-click → Open path. I would rather you verify the file
than click through it.

Every release ships a `.sha256` file (`<hash>  <filename>`) and the zip's checksum:

```sh
shasum -a 256 QuotaVault-v<version>-macos.zip
```

Compare the result with the matching `.sha256` from the same release.

If you would rather not trust a download at all, the release bundle is reproducible from
source with `./scripts/build-release.sh`.

## Updates

QuotaVault checks GitHub Releases once at startup and whenever you ask it to. There is no
background polling and the check carries no credentials. A downloaded update is verified
against the release asset's SHA-256 twice: after the download completes, and again immediately
before it is installed.

## Supported versions

Only the latest release gets fixes. There are no maintenance branches.

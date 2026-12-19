# QuotaVault for macOS

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Wails v3](https://img.shields.io/badge/GUI-Wails%20v3-DF0000)](https://wails.io/)
[![React](https://img.shields.io/badge/UI-React%2019-61DAFB?logo=react&logoColor=white)](https://react.dev/)
[![Platform](https://img.shields.io/badge/platform-macOS%20Apple%20Silicon-000000?logo=apple&logoColor=white)](#requirements)

<p align="center">
  <img src="docs/showcase/gifs/01-demo-hero-overview.gif" alt="QuotaVault for macOS and iPhone — overview" width="800" />
</p>

QuotaVault is a native **macOS menu-bar and desktop widget** that keeps your
**AI service quotas** in one glance: Claude, Codex, Antigravity, Grok, OpenCode,
Token Harbor, Sideren and OpenDesign, with usage rings, reset countdowns and
**consumption pace estimates** that tell you whether you are burning quota
faster than the clock. It also holds an **encrypted API key wallet** and can
serve a **mobile web app** to your phone over Tailscale, unlocked with Face ID
or Touch ID.

Built in Go with **Wails v3** and a **React** frontend, as a native macOS app.

## What it does

- **Quota monitoring.** Always-on-top widget, menu-bar popover and a compact
  nano strip. Each provider gets a lane with rings per quota window (session,
  weekly, monthly…), a reset countdown, wallet/credit line and severity colors
  when a window runs low.
- **Pace estimates.** Besides "how much is left", QuotaVault estimates how fast
  you are consuming each window, so you see whether you will run out before the
  reset.
- **Encrypted API Key Wallet.** Store API keys and endpoints for many services.
  Secrets live in a single **AES-256-GCM** vault file on disk; the 256-bit
  master key sits in the macOS login Keychain and is gated by **Touch ID**. The
  secret never crosses the UI bridge, and a saved key can show the service's
  balance right in the widget.
- **Detached floating rack.** Pull any provider card or wallet entry out of the
  popover into a small always-on-top rack that stays visible over every app and
  Space. Reorder slots with Cmd+drag.
- **Mobile web app via Tailscale.** A guided setup serves a phone-sized PWA
  through Tailscale Funnel, so your phone can see the same quotas without a VPN
  app. Log in with the access key once, then add **Face ID / Touch ID
  passkeys**.
- **Optional local AI assistant** to read a wallet balance from an unfamiliar
  provider's page. **Off by default**; see
  [Optional AI Assistant](#optional-ai-assistant-off-by-default).

## Screenshots

<p align="center">
  <img src="docs/showcase/screenshots/01-dashboard-dark.png" alt="QuotaVault Desktop Dashboard (Dark)" width="320" />
  &nbsp;&nbsp;&nbsp;
  <img src="docs/showcase/screenshots/02-menubar-rings-popover.png" alt="QuotaVault Menu-Bar Rings Popover" width="290" />
</p>

<p align="center">
  <img src="docs/showcase/screenshots/03-nano-bar-dark.png" alt="QuotaVault Nano HUD Bar" width="680" />
</p>

<p align="center">
  <sub><strong>Detached ring widgets</strong> — resize 2×2 → 1×4, Cmd+drag reorder, hover percentage</sub>
</p>

<p align="center">
  <img src="docs/showcase/gifs/02-demo-detached-ring-rack.gif" alt="Detached ring widget resize, reorder and hover" width="680" />
</p>

<p align="center">
  <img src="docs/showcase/screenshots/04-detached-ring-widgets.png" alt="2x2 Grid and 1x4 Floating Ring Rack" width="680" />
</p>

<p align="center">
  <sub><strong>Encrypted wallet, ⌘K search, cloud credits and alerts</strong></sub>
</p>

<p align="center">
  <img src="docs/showcase/gifs/03-demo-cmdk-cloud-search.gif" alt="Cmd+K search to AWS Bedrock and Google Vertex AI" width="320" />
  &nbsp;&nbsp;&nbsp;
  <img src="docs/showcase/screenshots/05-wallet-vault-dark.png" alt="AES-256-GCM Encrypted API Key Wallet (keys redacted)" width="330" />
</p>

<p align="center">
  <img src="docs/showcase/screenshots/06-search-cmdk-light.png" alt="Cmd+K Settings Search (Light)" width="250" />
  <img src="docs/showcase/screenshots/07-cloud-credits-light.png" alt="AWS Bedrock & Google Vertex AI Credits" width="250" />
  <img src="docs/showcase/screenshots/08-alerts-light.png" alt="Usage Alerts 80% / 90% Thresholds" width="250" />
</p>

<p align="center">
  <sub><strong>Mobile PWA on iPhone via Tailscale</strong> (Face ID / Touch ID passkey)</sub>
</p>

<p align="center">
  <img src="docs/showcase/gifs/04-demo-mobile-pwa.gif" alt="QuotaVault Mobile PWA on iPhone" width="280" />
  &nbsp;&nbsp;&nbsp;&nbsp;
  <img src="docs/showcase/screenshots/09-mobile-pwa-iphone.png" alt="Grid and Slider mobile views" width="520" />
</p>

## Supported providers

| Provider | Source |
|---|---|
| **Claude** | Claude Code login already on this Mac (up to five accounts) |
| **Codex** | The official Codex CLI |
| **Antigravity** | The Antigravity CLI (`agy`) usage report |
| **Grok** | Your Grok / xAI account session |
| **OpenCode** | OpenCode's local credentials and usage endpoint |
| **Token Harbor** | API key (plan + free-tier buckets) |
| **Sideren** | API key (`sdn_…`) |
| **OpenDesign** | The signed-in OpenDesign web session |
| **AWS Bedrock** | AWS Credits / Budgets via `aws login` (or `aws sso login`) |
| **Google Vertex AI** | Google Cloud Billing Credits via `gcloud` OAuth / ADC |
| **Wallet** | Any API key you save in the encrypted vault, totalled across currencies |

A provider that fails never blocks the others. Connection methods, sign-in and
install guidance are in **Settings → Connections**.

### Wallet, cloud credits and currencies

- **Cloud billing.** AWS and Google Cloud credits sit next to your quotas.
  On AWS, press **AWS Login** in **Settings → Providers → Connections** (it runs
  `aws login`, or `aws sso login`), and the balance refreshes automatically with
  `aws billing get-credits`, falling back to `aws budgets describe-budgets`;
  you can also paste the AWS Credits page balance by hand. On Google Cloud,
  connect `gcloud` (OAuth or ADC), then **+ Balance → Open GCP Credits**, press
  `⌘A ⌘C` on the page and come back: the clipboard is read automatically (or
  press **Read clipboard**), and the credits are summed locally, skipping
  expired or exhausted ones. This works even with the AI assistant off.
- **Multi-currency Wallet.** Every row stays in its original currency (for
  example `€277.33` or `$199.85`). Only the Wallet header total and the bar
  proportions convert non-USD entries to USD, using the daily official European
  Central Bank reference rates from `api.frankfurter.dev` (free, anonymous,
  cached for 12 hours with an offline fallback).

## Features

- Light, dark and system themes; per-provider colors; configurable warning
  thresholds; 12 interface languages.
- Press `⌘K` in Settings to search any option: the search matches Italian and
  English labels and tolerates typos.
- Three display sizes (Normal, Compact, Nano) plus the menu-bar popover.
- Built-in updater that downloads and SHA-256 verifies the macOS release zip
  from GitHub Releases.
- Everything stays on your Mac: no telemetry, no analytics, no QuotaVault
  account or cloud service.

## Requirements

- **macOS 13 or newer** on **Apple Silicon** (arm64).
- Optional, only for phone access: a free **Tailscale** account and the
  Tailscale app on the Mac (the setup wizard installs it for you).

## Download

Get QuotaVault for macOS on **[Gumroad](https://mehdizabo.gumroad.com/l/quotavault)**
— **pay what you want**. Unzip the download and move `QuotaVault.app` wherever
you like (for example `/Applications`).

The source code lives on GitHub at
[mehdizabo/QuotaVault](https://github.com/mehdizabo/QuotaVault); GitHub hosts
the source only, with no prebuilt binary attached to Releases. The current
version is the one in the [`VERSION`](VERSION) file.

> The Gatekeeper steps below apply to any downloaded copy, Gumroad included.

## First launch on macOS (Gatekeeper)

The app is **ad-hoc signed but not notarized with an Apple Developer ID**, so
the first time you open a downloaded copy macOS will refuse it with a message
like *"Apple could not verify QuotaVault is free of malware"*. That is
Gatekeeper saying it has never seen this file, not that something is wrong
with it. You only need to do this once.

**Option A — Right-click → Open**

1. Unzip the download and drag `QuotaVault.app` to `/Applications`.
2. **Right-click** (or Control-click) `QuotaVault.app` and choose **Open**.
3. In the dialog, click **Open** again. macOS remembers the choice.

**Option B — System Settings**

1. Double-click the app once and dismiss the warning.
2. Open **System Settings → Privacy & Security**.
3. Scroll to the security section, find the message about `QuotaVault.app` and
   click **Open Anyway**, then confirm with your password or Touch ID.

**Optional: remove the quarantine flag from Terminal**

```sh
xattr -dr com.apple.quarantine /Applications/QuotaVault.app
```

**Optional: verify the checksum first**

If the download includes a `.sha256` file (`<hash>  <filename>`), compare it
before opening anything:

```sh
shasum -a 256 QuotaVault-v<VERSION>-macos.zip
```

If you prefer to build it yourself instead of trusting a download, see
[Building from source](#building-from-source).

After the first launch, QuotaVault lives in the menu bar: it is an accessory
app by default, with no Dock icon. Open **Settings → General** and enable
*Show in taskbar* if you want a Dock icon.

## Quick setup

Everything below happens in **Settings** (`⌘,` from the menu bar).

### 1. Sign in your local CLIs

QuotaVault reads the tools already on your Mac; it never asks for their
passwords. Run each one once in Terminal and sign in:

```sh
claude      # Claude Code
codex       # OpenAI Codex CLI
opencode    # OpenCode
agy         # Antigravity CLI
gcloud auth application-default login   # Google Vertex AI
aws login   # AWS (or: aws sso login)
```

A CLI that is missing or signed out is listed in **Settings → Connections**
with a rescan button, and the other providers keep working.

### 2. Add API keys to the Wallet

Open **Settings → Wallet → +** and paste an API key (and an endpoint, if the
service needs one). Keys are encrypted with AES-256-GCM; the master key lives
in the macOS login Keychain behind Touch ID, and the plaintext never crosses
the UI bridge.

### 3. Connect cloud credits

- **AWS** (Bedrock + AWS Credits / Budgets): open
  **Settings → Providers → Connections → AWS Login**. It runs `aws login` (or
  `aws sso login`) once, then the balance refreshes through
  `aws billing get-credits`, falling back to `aws budgets describe-budgets`.
  Pasting the balance from the AWS Credits page also works.
- **Google Cloud** (Vertex AI + Billing Credits): connect `gcloud` (OAuth or
  ADC), then **+ Balance → Open GCP Credits**. Press `⌘A ⌘C` on the page and
  return: QuotaVault reads the clipboard automatically (or press
  **Read clipboard**), sums the credits locally, and skips expired or
  exhausted ones.

### 4. Find any option with `⌘K`

Press `⌘K` anywhere in Settings to search every option. The search matches
both Italian and English labels and tolerates typos, so `lingua` and
`language` both find the language picker.

## Mobile access and keeping your Mac awake

Your phone talks **directly to your Mac** through Tailscale Funnel; there is no
QuotaVault server in the cloud, so the Mac must be on and awake while you use
the phone.

1. On the Mac, open **Settings → General → Remote web** and follow the guided
   setup: install Tailscale if needed, sign in, then enable Funnel. The wizard
   shows a QR code and the `https://<your-mac>.ts.net` address when it is ready.
2. On the phone, scan the QR code (or open the address) over the same HTTPS
   URL and enter the access key shown in the settings panel.
3. In Safari, **Share → Add to Home Screen** to save it as an app.
4. Back in the phone app, open the security panel and **enable Face ID / Touch
   ID** to register a passkey for this device.

**Keep the Mac awake.** With the lid closed or the Mac asleep, the phone cannot
reach it. Either keep it plugged in with the lid open, or use
[Amphetamine](https://apps.apple.com/app/amphetamine/id937984704), or set
**System Settings → Energy** (Battery on some models) so the Mac does not sleep
while connected to power. A phone that shows "offline" is almost always talking
to a sleeping Mac.

## Optional AI Assistant (off by default)

QuotaVault can help you read a wallet balance from a provider whose dashboard
has no usable API. It is **disabled by default** and only runs when you turn it
on.

There is **no QuotaVault backend server**. The assistant is local-first and has
three levels you choose from:

1. **Curated free-tier providers** that QuotaVault knows about, with their own
   endpoints and models.
2. **Bring your own key (BYOK)**: any provider you configure, with the API key
   stored in the **encrypted vault**.
3. **Already-connected local tools & cloud**: CLIs already signed in on your Mac (`claude`, `codex`, `opencode`), a local **Ollama** model, **AWS Bedrock** (`aws` CLI or `AWS_BEARER_TOKEN_BEDROCK`), or **Google Vertex AI** (`gcloud` ADC or `VERTEX_API_KEY`).

### Privacy of the AI assistant

- **Keys never leave the Mac.** API keys stay in the encrypted vault and are
  only used locally to make the request you configured.
- **Pasted text is sanitized locally before anything is sent.** When you paste
  a page to extract a strange provider's wallet balance, QuotaVault strips
  emails, names, API keys and other personal data on your Mac, and shows you
  the **exact preview** of the sanitized snippet before sending.
- **Only the provider you chose sees the sanitized snippet.** No other service
  receives it, and there is no QuotaVault server in between.
- **Every extracted balance asks you to verify it.** QuotaVault shows the value
  it read and asks you to check if it's right before saving it to the wallet.

## Privacy

- No telemetry, no analytics, no crash reporting, no QuotaVault account.
- Settings and data live in `~/Library/Application Support/QuotaVault/`
  (`settings.json` and the encrypted `wallet.vault`); the vault master key is in
  the login Keychain. Logs are local, bounded and redacted.
- Quota reads use the sign-ins and official CLIs already on your Mac, and
  refreshing never spends your quota or credits.
- Outbound requests go only to the provider endpoints you are monitoring (and
  GitHub for update checks); everything else is loopback.

## Known issues & limitations

- **Ad-hoc signed, not notarized.** The macOS bundle carries no Apple
  Developer ID signature, so Gatekeeper shows its warning once on first launch.
  See [First launch on macOS (Gatekeeper)](#first-launch-on-macos-gatekeeper).
- **Prebuilt releases are Apple Silicon only.** They target macOS 13+ on arm64;
  Intel Macs need to [build from source](#building-from-source).
- **Google Cloud promotional and trial credits are manual.** Google offers no
  public API or `gcloud` command for them, and blocks OAuth inside embedded
  WebViews, so refreshing them uses the `Open GCP Credits` → `⌘A ⌘C` →
  auto-clipboard flow that sums them locally.
- **Automatic AWS Credits lookup has requirements.** It needs AWS CLI v2.44+
  signed in via `aws login` (or `aws sso login`) with the
  `billing:GetCredits` permission; otherwise QuotaVault falls back to
  `aws budgets` or a pasted balance.
- **The phone app needs your Mac awake.** The Remote Mobile Web App (Tailscale
  Funnel) talks directly to your Mac with no cloud relay, so a sleeping Mac
  shows as offline.
- **USD totals use daily ECB reference rates.** Multi-currency Wallet totals
  can differ from spot FX by roughly 0.3% or less.

## Building from source

Requires Go 1.26+, Node.js with pnpm, and Xcode Command Line Tools.

```sh
git clone https://github.com/mehdizabo/QuotaVault.git
cd QuotaVault

# 1. Build the React frontend (Wails embeds frontend/dist)
cd frontend && pnpm install && pnpm build && cd ..

# 2. Build the app
go build -tags=production ./cmd/quotavault
```

Or build the full macOS release bundle (`.app`, zip and `.sha256`):

```sh
./scripts/build-release.sh
```

Output lands in `dist/release/`. See [docs/RELEASING.md](docs/RELEASING.md) for
the release flow, and `scripts/install-dev-app.sh` for a live-linked dev build.

## Credits

**Inspired by QuotaDock (MIT)** by
[jungdosa](https://github.com/jungdosa/QuotaDock). QuotaVault reuses core
provider and architecture ideas from that project; the macOS port, Wails/React
interface, encrypted wallet, mobile web app and AI assistant are additions on
top of it.

- Original MIT copyright notice, dependency list and file-level provenance
  (verbatim, heavily derived, moderately derived): [THIRD_PARTY.md](THIRD_PARTY.md)
- Full license text: [LICENSE](LICENSE)

Thanks also to the Wails, go-webauthn and Tailscale projects.

## Bugs, questions, security

- Something broken, or an idea:
  [open an issue](https://github.com/mehdizabo/QuotaVault/issues)
- Something exploitable: please
  [report it privately](https://github.com/mehdizabo/QuotaVault/security/advisories/new).
  Details in [SECURITY.md](SECURITY.md).
- What changed between versions: [CHANGELOG.md](CHANGELOG.md)
- Sending a patch: [CONTRIBUTING.md](CONTRIBUTING.md)

## License

MIT © 2026 jungdosa (original QuotaDock project) and 2026 Mehdi Davide
(mehdizabo) for the QuotaVault macOS port and additions. See [LICENSE](LICENSE)
and [THIRD_PARTY.md](THIRD_PARTY.md).

---

<sub>keywords: macOS quota widget · Claude usage monitor · Codex quota · Antigravity
usage · Grok usage · AI quota tracker · menu bar app · API key wallet · Touch ID ·
Tailscale Funnel · Wails v3 · Go · React</sub>

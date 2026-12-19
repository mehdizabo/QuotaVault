# Third-party notices

QuotaVault for macOS is a port and derivative of **QuotaDock**, and it is built
on the work of many other projects. This file lists what QuotaVault is derived
from or depends on, with their license notices.

## QuotaDock

QuotaVault is derived from **QuotaDock** by
[jungdosa](https://github.com/jungdosa), at
<https://github.com/jungdosa/QuotaDock>, licensed under the MIT License.

Code and assets were reused, modified and extended from QuotaDock: the
provider, process, diagnostics, security, settings, update, datetime, model,
i18n, platform and WebView packages, the `qvwatch` watcher (renamed from
`qdwatch`), plus test fixtures and provider icons. The macOS port, the Wails v3
application layer, the React frontend, the encrypted wallet, the mobile web app
and the AI assistant are QuotaVault additions. This tree is macOS-only: the
Windows-only sources (`*_windows.go` and the `go-webview2` WebView backend) and
the unused Fyne-era icon sizes were removed in the macOS-only cleanup.

The full MIT notice covering both the original QuotaDock work and the
QuotaVault changes is reproduced below.

```
MIT License

Copyright (c) 2026 jungdosa
Copyright (c) 2026 Mehdi Davide (mehdizabo)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## QuotaDock provenance

How QuotaVault's files relate to QuotaDock's `main` branch:

### Verbatim reused

Files taken unchanged from QuotaDock (the ones that matter on macOS):

- **Go:** `internal/diagnostics/paint.go`, `paint_test.go`,
  `internal/model/model_test.go`, `internal/security/repository_test.go`,
  `internal/process/tree_unix.go`, `sysproc_other.go`,
  `internal/provider/grok/grpcweb.go`, `grpcweb_test.go`, `protoscan_test.go`,
  `internal/provider/antigravity/discovery_other.go`,
  `internal/platform/geometry.go`, `geometry_test.go`,
  `tray_promotion.go`, `tray_promotion_other.go`,
  `internal/update/launch_other.go`.
- **Test fixtures:** all 12 files under `testdata/`.
- **Icons:** 9 provider SVGs from lobe-icons plus `LICENSE-lobe-icons.txt`
  under `assets/providers/`.

### Heavily derived

Packages substantially modified or renamed from QuotaDock:

- `internal/provider/{antigravity,claude,codex,grok}`
- `internal/process`, `internal/diagnostics`, `internal/security`,
  `internal/settings`, `internal/update`, `internal/datetime`,
  `internal/model`, `internal/i18n`, `internal/platform`
- `internal/webview` (`message`, `session`, `webview`)
- `cmd/qvwatch` (renamed from `cmd/qdwatch`)
- `internal/wailsapp/state.go` (renamed from `internal/ui/state.go`)

### Moderately derived

- `appmetadata.go`
- `internal/webview/message.go`, `session_other.go`, `runtime_other.go` and
  `message_test.go`
- `internal/provider/grok/grok.go`
- `internal/model/accounts.go`

### Extended translations

- `internal/i18n/locales/*.json` (11 locales), extended from QuotaDock's
  translations.

### Original QuotaVault additions (macOS port)

- `frontend/` — the React 19 + Vite UI.
- `internal/wailsapp/` — except `state.go`, which is derived (above).
- `internal/wallet/` — the encrypted vault, auto-probing balances, AWS
  Credits and ECB FX rates.
- `internal/aiassistant/`, `internal/clipboard/`.
- `internal/provider/{opencode,opendesign,sideren,tokenharbor,wallet}`.
- `internal/webview/*_darwin.*`.
- `scripts/*.sh`, `cmd/quotavault/`.

## Bundled dependencies

Versions match `go.mod` and `frontend/package.json` at the time of writing.

### Go

| Module | Version | License |
|---|---|---|
| `github.com/fxamacker/cbor/v2` | v2.9.4 | MIT |
| `github.com/go-webauthn/webauthn` | v0.18.2 | BSD-3-Clause |
| `github.com/wailsapp/wails/v3` | v3.1.0 | MIT |
| `github.com/zalando/go-keyring` | v0.2.6 | MIT |
| `golang.org/x/sys` | v0.49.0 | BSD-3-Clause |
| `modernc.org/sqlite` | v1.64.0 | BSD-3-Clause |
| `github.com/skip2/go-qrcode` | v0.0.0-20200617195104-da1b6568686e | MIT |

### Frontend

| Package | Version | License |
|---|---|---|
| `react` | ^19.0.0 | MIT |
| `react-dom` | ^19.0.0 | MIT |
| `@wailsio/runtime` | 3.1.0 | MIT |

## Provider icons

- **lobe-icons** (MIT, <https://github.com/lobehub/lobe-icons>): `anthropic.svg`,
  `claude.svg`, `claude-color.svg`, `gemini.svg`, `gemini-color.svg`,
  `google.svg`, `google-color.svg`, `grok.svg`, `openai.svg`. License text in
  `assets/providers/LICENSE-lobe-icons.txt`.
- **Custom QuotaVault icons:** `opencode.svg`, `sideren.svg`, `opendesign.svg`,
  `tokenharbor.svg`, `wallet.svg` were drawn for QuotaVault, not taken from
  lobe-icons.

Provider logos are trademarks of their respective owners and are used only to
identify the services whose usage QuotaVault displays.

## Other acknowledgements

- **Tailscale** by Tailscale Inc. Not bundled and not linked: QuotaVault only
  drives the official `tailscale` CLI, when the user chooses to enable remote
  access to the phone, to serve the local mobile web app through Tailscale
  Funnel. Tailscale's own license terms apply to that software.
- **Frankfurter** (<https://frankfurter.dev>): not bundled. Optional
  multi-currency Wallet USD totals fetch daily European Central Bank reference
  rates from `api.frankfurter.dev`, a free anonymous public API, cached for 12
  hours with an offline fallback.

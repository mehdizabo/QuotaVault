# Contributing

Thanks for looking. QuotaVault is a small project maintained by one person, so the most useful
things you can send are usually bug reports and questions rather than large patches.

## Reporting a bug

Open an [issue](https://github.com/mehdizabo/QuotaVault/issues). What helps most:

- Your macOS version and whether the Mac is Apple Silicon or Intel
- Which providers you have signed in to, and which one misbehaves
- What the row showed versus what you expected
- Whether it happens every time or only sometimes

If the app crashed or the window came up blank, there may be something useful in
`~/Library/Application Support/QuotaVault/quotavault.log` or `crash.log` next to it. Secrets and
email addresses are redacted before those files are written, but have a look before you attach one.

For anything security-sensitive, use the private report form described in
[SECURITY.md](SECURITY.md) instead of a public issue.

## Building

QuotaVault targets **macOS** and is built with **Wails v3** (a Go backend plus a React
frontend). You need:

- Go 1.26 or newer
- Node.js with pnpm, for the React frontend in `frontend/`
- Xcode Command Line Tools

```sh
git clone https://github.com/mehdizabo/QuotaVault.git
cd QuotaVault

# React frontend (Wails embeds frontend/dist)
cd frontend && pnpm install && pnpm build && cd ..

go build -tags=production ./cmd/quotavault
```

Or build the full macOS release bundle (`.app`, zip and `.sha256`):

```sh
./scripts/build-release.sh
```

Output lands in `dist/release/`. `scripts/install-dev-app.sh` builds and installs a live-linked
dev app. See [docs/RELEASING.md](docs/RELEASING.md) for the release flow. Please do not publish
a release as part of ordinary work.

Before sending a change:

```sh
go test -race ./...
go vet ./...

cd frontend && pnpm typecheck && pnpm build
```

## Sending a change

Open an issue first if the change is more than a few lines. It saves you writing something I
was already planning differently.

A few things worth knowing before you start:

- **QuotaVault is macOS-only.** It is derived from upstream
  [QuotaDock](https://github.com/jungdosa/QuotaDock), but this tree keeps no
  other-platform code for parity: the Windows-only sources and the
  `go-webview2` WebView backend are gone, and `internal/platform/` holds the
  macOS files directly. Changes should build and run on macOS; do not
  reintroduce Windows/Linux fallbacks.
- **`cmd/quotavault` is entry point and wiring only.** Provider, security, settings, wallet and
  UI logic belong in their existing `internal/` packages.
- **Never introduce cookie extraction, session-token entry, or web scraping.** Usage has to
  come from the official local interfaces. Reading usage must not cost the user any quota or
  credits.
- **Touching a UI string means touching every locale.** All locale files under
  `internal/i18n/locales/` plus the completeness test.
- **Changing the settings schema means checking backward compatibility** against existing
  user settings, with safe defaults.

## Commit messages

English, please, and Conventional Commits style:

```
feat: add a start-minimized option
fix: repaint the window when it comes up blank
docs: describe how to verify a download
```

`feat`, `fix`, `docs`, `refactor`, `test`, `chore`. One logical change per commit. Explain in
the body why the change was needed if it is not obvious from the subject.

## Translations

The locales live in `internal/i18n/locales/`. Corrections from native speakers are very
welcome, especially where a string reads like it was translated rather than written. Keep
placeholders intact and try to match the length of the original, since several strings sit in
tight layouts.

# Releasing QuotaVault for macOS

QuotaVault has two kinds of macOS builds:

| | Dev build | Release build |
|---|---|---|
| Script | `scripts/install-dev-app.sh` | `scripts/build-release.sh` |
| Output | `~/Applications/QuotaVault.app` | `dist/release/QuotaVault.app` + zip |
| Linked to repo | Yes (`Contents/Resources/dev-repo.txt`) | No |
| Extra UI | Live-linked / **Rebuild** button, LIVE DEV banner | Version footer + **Update** button |
| Purpose | Local development | Distribution via Gumroad |

The dev build stays in `~/Applications/QuotaVault.app`; building a release does not touch it.

## Building a release

1. Bump the version in `VERSION` (repo root). The bundle version and the app's
   `appmetadata.Version()` both come from this file, and the updater compares against it.
2. Run the script from the repo root:

   ```sh
   ./scripts/build-release.sh
   ```

   The output directory defaults to `dist/release/`. Override it if needed:

   ```sh
   QUOTAVAULT_RELEASE_DIR=/path/to/out ./scripts/build-release.sh
   ```

The script builds the frontend (`pnpm build`), embeds it into the Go binary with
`go build -tags=production`, generates the `.icns`, writes `Info.plist`, ad-hoc signs the
bundle, and zips it. It does **not** write `dev-repo.txt`; the script fails if that file is
present in the bundle.

### Artifacts

In `dist/release/`:

- `QuotaVault.app` — standalone bundle (no dev surfaces)
- `QuotaVault-v<VERSION>-macos.zip` — the distributable archive uploaded to Gumroad
- `QuotaVault-v<VERSION>-macos.zip.sha256` — checksum in `<hash>  <filename>` format

`dist/` is git-ignored, so these artifacts are never committed.

## Where releases go

- **GitHub hosts source code only.** Pushing a `v*` tag (or running the Release
  workflow manually) builds the app on `macos-latest` with `./scripts/build-release.sh`
  and keeps the zip + checksum as CI workflow artifacts for inspection. Nothing is
  attached to GitHub Releases, and the workflow runs with `contents: read`.
- **The prebuilt macOS app is distributed on Gumroad** (pay what you want):
  <https://mehdizabo.gumroad.com/l/quotavault>. Upload the zipped `.app` (and ideally
  the `.sha256` next to it) to the Gumroad product for each version.

## Signing and Gatekeeper

The script signs the bundle ad-hoc (`codesign --force --deep --sign -`). This is enough for
the app to run locally, but it is **not** notarized with an Apple Developer ID, so macOS
Gatekeeper may refuse the first launch after download. Users can bypass that once via
**right-click the app → Open** (or System Settings → Privacy & Security → Open Anyway).
To ship without the warning, sign with a Developer ID Application certificate and
notarize before zipping.

## In-app update button

The release build shows the version in the footer and an **Update** button that looks for
the macOS zip on the latest GitHub Release and downloads it to `~/Downloads`. With
GitHub Releases carrying source only there is no mac asset to download, so the button
falls back to opening the release page; point users at the Gumroad product for the
binary.

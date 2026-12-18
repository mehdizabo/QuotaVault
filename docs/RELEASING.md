# Releasing QuotaVault for macOS

QuotaVault has two kinds of macOS builds:

| | Dev build | Release build |
|---|---|---|
| Script | `scripts/install-dev-app.sh` | `scripts/build-release.sh` |
| Output | `~/Applications/QuotaVault.app` | `dist/release/QuotaVault.app` + zip |
| Linked to repo | Yes (`Contents/Resources/dev-repo.txt`) | No |
| Extra UI | Live-linked / **Rebuild** button, LIVE DEV banner | Version footer + **Update** button |
| Purpose | Local development | Distribution via GitHub Releases |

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
- `QuotaVault-v<VERSION>-macos.zip` — the distributable archive. The asset name must contain
  `macos` and end in `.zip`; the in-app updater looks for exactly that.
- `QuotaVault-v<VERSION>-macos.zip.sha256` — checksum in `<hash>  <filename>` format

`dist/` is git-ignored, so these artifacts are never committed.

## Publishing the GitHub Release

1. Create a release with tag `v<VERSION>` (for example `v1.0.0`), matching `VERSION`.
2. Attach `QuotaVault-v<VERSION>-macos.zip` as a release asset (and the `.sha256` file).
3. Publish the release.

The release build does not expose the dev-only surfaces (LIVE DEV banner, Rebuild). It shows
the current version in the footer and an **Update** button that downloads the macOS zip from
the latest GitHub Release into `~/Downloads`.

## Signing and Gatekeeper

The script signs the bundle ad-hoc (`codesign --force --deep --sign -`). This is enough for
the app to run locally, but it is **not** notarized with an Apple Developer ID, so macOS may
refuse the first launch after download. Users can bypass that once via **right-click the app
→ Open** (or System Settings → Privacy & Security → Open Anyway). To ship without the warning,
sign with a Developer ID Application certificate and notarize before zipping.

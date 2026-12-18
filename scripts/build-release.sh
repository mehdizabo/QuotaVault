#!/usr/bin/env bash
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APP_NAME="QuotaVault"
OUT_DIR="${QUOTAVAULT_RELEASE_DIR:-$REPO_DIR/dist/release}"
APP_BUNDLE="$OUT_DIR/$APP_NAME.app"
VERSION="$(tr -d '[:space:]' < "$REPO_DIR/VERSION")"

if [[ -z "$VERSION" ]]; then
  echo "error: VERSION is empty or missing ($REPO_DIR/VERSION)" >&2
  exit 1
fi

export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/Library/pnpm:$HOME/.local/share/pnpm:$HOME/go/bin:$PATH"

mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"
APP_BUNDLE="$OUT_DIR/$APP_NAME.app"

# Never overwrite the live-linked dev install.
if [[ "$APP_BUNDLE" == "$HOME/Applications/$APP_NAME.app" ]]; then
  echo "error: refusing to build the release into the dev app path: $APP_BUNDLE" >&2
  echo "       pick a different QUOTAVAULT_RELEASE_DIR (default: $REPO_DIR/dist/release)" >&2
  exit 1
fi

echo "==> Building frontend ($REPO_DIR/frontend)..."
(cd "$REPO_DIR/frontend" && pnpm build)

echo "==> Recreating standalone bundle ($APP_BUNDLE)..."
rm -rf "$APP_BUNDLE"
mkdir -p "$APP_BUNDLE/Contents/MacOS" "$APP_BUNDLE/Contents/Resources"

ICON_SRC="$REPO_DIR/assets/icon-512.png"
if [[ -f "$ICON_SRC" ]] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  echo "==> Generating AppIcon.icns..."
  ICONSET_ROOT="$(mktemp -d)"
  trap 'rm -rf "$ICONSET_ROOT"' EXIT
  ICONSET_TMP="$ICONSET_ROOT/AppIcon.iconset"
  mkdir -p "$ICONSET_TMP"
  sips -z 16 16     "$ICON_SRC" --out "$ICONSET_TMP/icon_16x16.png"      >/dev/null
  sips -z 32 32     "$ICON_SRC" --out "$ICONSET_TMP/icon_16x16@2x.png"   >/dev/null
  sips -z 32 32     "$ICON_SRC" --out "$ICONSET_TMP/icon_32x32.png"      >/dev/null
  sips -z 64 64     "$ICON_SRC" --out "$ICONSET_TMP/icon_32x32@2x.png"   >/dev/null
  sips -z 128 128   "$ICON_SRC" --out "$ICONSET_TMP/icon_128x128.png"    >/dev/null
  sips -z 256 256   "$ICON_SRC" --out "$ICONSET_TMP/icon_128x128@2x.png" >/dev/null
  sips -z 256 256   "$ICON_SRC" --out "$ICONSET_TMP/icon_256x256.png"    >/dev/null
  sips -z 512 512   "$ICON_SRC" --out "$ICONSET_TMP/icon_256x256@2x.png" >/dev/null
  sips -z 512 512   "$ICON_SRC" --out "$ICONSET_TMP/icon_512x512.png"    >/dev/null
  iconutil -c icns "$ICONSET_TMP" -o "$APP_BUNDLE/Contents/Resources/AppIcon.icns"
fi

echo "==> Compiling Go binary (v$VERSION, release lock enabled)..."
(cd "$REPO_DIR" && go build -tags=production -ldflags "-X github.com/mehdizabo/QuotaVault/internal/wailsapp.releaseBuild=true" -o "$APP_BUNDLE/Contents/MacOS/$APP_NAME" ./cmd/quotavault)
chmod 755 "$APP_BUNDLE/Contents/MacOS/$APP_NAME"

cat > "$APP_BUNDLE/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleDisplayName</key>
  <string>QuotaVault</string>
  <key>CFBundleExecutable</key>
  <string>QuotaVault</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>com.mehdizabo.quotavault</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>QuotaVault</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>LSMinimumSystemVersion</key>
  <string>13.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
</dict>
</plist>
PLIST

# A release bundle must never carry the dev marker.
if [[ -e "$APP_BUNDLE/Contents/Resources/dev-repo.txt" ]]; then
  echo "error: dev-repo.txt must not exist in a release bundle: $APP_BUNDLE/Contents/Resources/dev-repo.txt" >&2
  exit 1
fi

echo "==> Signing bundle ad-hoc..."
if ! codesign --force --deep --sign - "$APP_BUNDLE"; then
  echo "error: codesign failed for $APP_BUNDLE" >&2
  exit 1
fi

ZIP_NAME="$APP_NAME-v${VERSION}-macos.zip"
ZIP_PATH="$OUT_DIR/$ZIP_NAME"
echo "==> Creating $ZIP_NAME..."
rm -f "$ZIP_PATH" "$ZIP_PATH.sha256"
ditto -c -k --keepParent "$APP_BUNDLE" "$ZIP_PATH"
(cd "$OUT_DIR" && shasum -a 256 "$ZIP_NAME" > "$ZIP_NAME.sha256")

echo
echo "Release built (v$VERSION):"
echo "  bundle: $APP_BUNDLE"
echo "  zip:    $ZIP_PATH"
echo "  sha256: $ZIP_PATH.sha256"
cat "$ZIP_PATH.sha256"
echo
echo "Next steps:"
echo "  - Publish a GitHub Release with tag v$VERSION and upload $(basename "$ZIP_PATH") as an asset"
echo "    (the updater picks the asset whose name contains 'macos' and ends with '.zip')."
echo "  - The live-linked dev app in ~/Applications/QuotaVault.app was not touched."

#!/usr/bin/env bash
# Build the sandboxed Mac App Store package, ready to upload with Transporter.
# Bump info.productVersion in wails.json first; App Store Connect rejects a
# version it has already seen. See AGENTS.md.
set -euo pipefail
cd "$(dirname "$0")"

# Wails v2 can't read packages built by Go 1.27+, so use a 1.25 toolchain
# (go downloads it once). See AGENTS.md.
export GOTOOLCHAIN=go1.25.14

TEAM=X3UVKT2D2Q
APP_IDENTITY="Apple Distribution: Alexander Watson ($TEAM)"
PROFILE=build/darwin/embedded.provisionprofile
ENTITLEMENTS=build/darwin/appstore.entitlements
APP=build/bin/authors-workshop.app
PKG=build/bin/authors-workshop.pkg

# The installer certificate shows up under either of Apple's two names for it.
PKG_IDENTITY="$(security find-identity -v | grep -oE "\"(3rd Party Mac Developer Installer|Mac Installer Distribution): [^\"]*\($TEAM\)\"" | head -1 | tr -d '"' || true)"

if [[ ! -f "$PROFILE" ]]; then
    echo "Missing $PROFILE — download the Mac App Store provisioning profile and save it there."
    exit 1
fi
if ! security find-identity -v -p codesigning | grep -qF "$APP_IDENTITY"; then
    echo "Missing the \"$APP_IDENTITY\" certificate."
    exit 1
fi
if [[ -z "$PKG_IDENTITY" ]]; then
    echo "Missing the Mac Installer Distribution certificate for team $TEAM."
    exit 1
fi

WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"

echo "── Build (universal, App Store) ──"
"$WAILS" build -clean -platform darwin/universal -tags appstore

echo "── Icon (every size) ──"
# Wails' icon only has the @2x sizes; App Store validation needs the 1x ones too.
ICONSET="$(mktemp -d)/iconfile.iconset"
mkdir -p "$ICONSET"
for size in 16 32 128 256 512; do
    sips -z $size $size build/appicon.png --out "$ICONSET/icon_${size}x${size}.png" >/dev/null
    sips -z $((size * 2)) $((size * 2)) build/appicon.png --out "$ICONSET/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns -o "$APP/Contents/Resources/iconfile.icns" "$ICONSET"

echo "── Sign (sandboxed) ──"
cp "$PROFILE" "$APP/Contents/embedded.provisionprofile"
# The profile came from a browser download; Apple rejects any file carrying
# its quarantine attribute (ITMS-91109), so clear extended attributes app-wide.
xattr -cr "$APP"
codesign --force --timestamp --sign "$APP_IDENTITY" --entitlements "$ENTITLEMENTS" "$APP"
codesign --verify --strict --verbose=2 "$APP"

echo "── Package ──"
rm -f "$PKG"
productbuild --component "$APP" /Applications --sign "$PKG_IDENTITY" "$PKG"

version="$(grep -o '"productVersion": *"[^"]*"' wails.json | grep -o '[0-9][^"]*')"
echo "── Ready: $PKG (v$version) ──"
echo "Upload it with Apple's Transporter app (free on the Mac App Store): sign in, drag the .pkg in, Deliver."

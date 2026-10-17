#!/usr/bin/env bash
# Build a signed, notarized Mac disk image ready to attach to a GitHub Release.
# Bump info.productVersion in wails.json before running. See AGENTS.md.
set -euo pipefail
cd "$(dirname "$0")"

IDENTITY="Developer ID Application: Alexander Watson (X3UVKT2D2Q)"
PROFILE="authors-workshop" # notarytool keychain profile (store-credentials)
APP=build/bin/authors-workshop.app
DMG=build/bin/authors-workshop-mac.dmg
STAGE=build/bin/dmg-stage
UPLOAD=build/bin/notarize.zip

WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"

echo "── Build (universal) ──"
"$WAILS" build -clean -platform darwin/universal

echo "── Sign ──"
codesign --force --options runtime --timestamp --sign "$IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

# notarize submits a file and waits, failing the script unless Apple accepts it.
notarize() {
    local result
    result="$(xcrun notarytool submit "$1" --keychain-profile "$PROFILE" --wait)"
    echo "$result"
    if ! grep -q "status: Accepted" <<<"$result"; then
        echo "Notarization was not accepted. For details run:"
        echo "  xcrun notarytool log <submission id> --keychain-profile $PROFILE"
        exit 1
    fi
}

echo "── Notarize app (usually a few minutes) ──"
ditto -c -k --keepParent "$APP" "$UPLOAD"
notarize "$UPLOAD"
rm -f "$UPLOAD"

echo "── Staple + verify ──"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

# The app is stapled before it goes in the image, so it opens offline once
# copied out; the image is notarized and stapled too, so it mounts without a
# Gatekeeper warning. The Applications link gives the familiar drag-to-install.
echo "── Disk image ──"
rm -rf "$STAGE" "$DMG"
mkdir -p "$STAGE"
ditto "$APP" "$STAGE/$(basename "$APP")"
ln -s /Applications "$STAGE/Applications"
hdiutil create -volname "Author's Workshop" -srcfolder "$STAGE" -fs HFS+ -format UDZO -ov "$DMG"
rm -rf "$STAGE"
codesign --force --timestamp --sign "$IDENTITY" "$DMG"

echo "── Notarize disk image ──"
notarize "$DMG"
xcrun stapler staple "$DMG"
spctl --assess --type open --context context:primary-signature --verbose "$DMG"

version="$(grep -o '"productVersion": *"[^"]*"' wails.json | grep -o '[0-9][^"]*')"
echo "── Ready: $DMG (v$version) ──"
echo "Publish with:"
echo "  gh release create v$version $DMG --repo alextwatson/authors-workshop-app --title \"Author's Workshop v$version\" --notes \"...\""

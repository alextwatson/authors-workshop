#!/usr/bin/env bash
# Build a signed, notarized Mac release zip ready to attach to a GitHub Release.
# Bump info.productVersion in wails.json before running. See AGENTS.md.
set -euo pipefail
cd "$(dirname "$0")"

IDENTITY="Developer ID Application: Alexander Watson (X3UVKT2D2Q)"
PROFILE="authors-workshop" # notarytool keychain profile (store-credentials)
APP=build/bin/authors-workshop.app
ZIP=build/bin/authors-workshop-mac.zip
UPLOAD=build/bin/notarize.zip

WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"

echo "── Build (universal) ──"
"$WAILS" build -clean -platform darwin/universal

echo "── Sign ──"
codesign --force --options runtime --timestamp --sign "$IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

echo "── Notarize (usually a few minutes) ──"
ditto -c -k --keepParent "$APP" "$UPLOAD"
result="$(xcrun notarytool submit "$UPLOAD" --keychain-profile "$PROFILE" --wait)"
rm -f "$UPLOAD"
echo "$result"
if ! grep -q "status: Accepted" <<<"$result"; then
    echo "Notarization was not accepted. For details run:"
    echo "  xcrun notarytool log <submission id> --keychain-profile $PROFILE"
    exit 1
fi

echo "── Staple + verify ──"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

echo "── Zip ──"
rm -f "$ZIP"
ditto -c -k --sequesterRsrc --keepParent "$APP" "$ZIP"

version="$(grep -o '"productVersion": *"[^"]*"' wails.json | grep -o '[0-9][^"]*')"
echo "── Ready: $ZIP (v$version) ──"
echo "Publish with:"
echo "  gh release create v$version $ZIP --repo alextwatson/authors-workshop-app --title \"Author's Workshop v$version\" --notes \"...\""

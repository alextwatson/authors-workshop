#!/usr/bin/env bash
# Build a signed, notarized Mac release disk image ready to upload to the
# website's downloads bucket. Bump info.productVersion in wails.json before
# running. See AGENTS.md.
set -euo pipefail
cd "$(dirname "$0")"

# Wails v2 can't read packages built by Go 1.27+, so use a 1.25 toolchain
# (go downloads it once). See AGENTS.md.
export GOTOOLCHAIN=go1.25.14

IDENTITY="Developer ID Application: Alexander Watson (X3UVKT2D2Q)"
PROFILE="authors-workshop" # notarytool keychain profile (store-credentials)
APP=build/bin/authors-workshop.app
DMG=build/bin/authors-workshop-mac.dmg
UPLOAD=build/bin/notarize.zip
STAGE=build/bin/dmg

WAILS="$(command -v wails || echo "$(go env GOPATH)/bin/wails")"

# notarize submits a file and waits, failing the release unless Apple accepts it.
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

echo "── Build (universal) ──"
"$WAILS" build -clean -platform darwin/universal

echo "── Sign ──"
codesign --force --options runtime --timestamp --sign "$IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

echo "── Notarize app (usually a few minutes) ──"
ditto -c -k --keepParent "$APP" "$UPLOAD"
notarize "$UPLOAD"
rm -f "$UPLOAD"

echo "── Staple + verify app ──"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

# The disk image opens to the app next to an Applications shortcut, over a
# background with an arrow, so the writer drags it across instead of running
# it from Downloads. Finder lays out the window, which needs Automation
# permission for the terminal the first time.
echo "── Disk image ──"
NAME="Author's Workshop"
RW=build/bin/rw.dmg
rm -rf "$STAGE" "$DMG" "$RW"
mkdir -p "$STAGE/.background"
ditto "$APP" "$STAGE/$NAME.app"
ln -s /Applications "$STAGE/Applications"
cp build/darwin/dmg-background.tiff "$STAGE/.background/background.tiff"
hdiutil create -volname "$NAME" -srcfolder "$STAGE" -format UDRW -ov "$RW"
rm -rf "$STAGE"
VOLUME="$(hdiutil attach -nobrowse -noautoopen "$RW" | grep -o '/Volumes/.*')"
osascript <<EOF
tell application "Finder"
    tell disk "$(basename "$VOLUME")"
        open
        set current view of container window to icon view
        set toolbar visible of container window to false
        set statusbar visible of container window to false
        set bounds of container window to {200, 120, 800, 548}
        set opts to icon view options of container window
        set arrangement of opts to not arranged
        set icon size of opts to 128
        set background picture of opts to file ".background:background.tiff"
        set position of item "$NAME.app" of container window to {150, 190}
        set position of item "Applications" of container window to {450, 190}
        update without registering applications
        delay 1
        close
    end tell
end tell
EOF
sync
hdiutil detach "$VOLUME"
hdiutil convert "$RW" -format UDZO -ov -o "$DMG"
rm -f "$RW"
codesign --force --timestamp --sign "$IDENTITY" "$DMG"

echo "── Notarize disk image ──"
notarize "$DMG"
xcrun stapler staple "$DMG"
spctl --assess --type open --context context:primary-signature --verbose "$DMG"

version="$(grep -o '"productVersion": *"[^"]*"' wails.json | grep -o '[0-9][^"]*')"
echo "── Ready: $DMG (v$version) ──"
echo "Publish with:"
echo "  CLOUDFLARE_ACCOUNT_ID=eea800e68cb5a9d45ed0f96772618652 wrangler r2 object put authors-workshop-downloads/authors-workshop-mac.dmg --file $DMG --remote --content-type application/x-apple-diskimage --cache-control \"public, max-age=300\""

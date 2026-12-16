#!/usr/bin/env bash
# Builds the iPhone app and uploads it to App Store Connect for TestFlight.
# Signs with the Xcode account for team X3UVKT2D2Q (Xcode → Settings →
# Accounts). Each upload gets a timestamp build number, so there is nothing to
# bump; change MARKETING_VERSION in the Xcode project for a new version.
#   ios/testflight.sh            build and upload
#   ios/testflight.sh --no-upload  build the .ipa only (build/ios/export)
set -euo pipefail
cd "$(dirname "$0")"

UPLOAD=1
[[ "${1:-}" == "--no-upload" ]] && UPLOAD=0

OUT=../build/ios
ARCHIVE=$OUT/AuthorsWorkshop.xcarchive
BUILD_NUMBER=$(date +%Y%m%d%H%M)

echo "── Go core ──"
./build-core.sh

rm -rf "$OUT" && mkdir -p "$OUT"

echo "── Archive (build $BUILD_NUMBER) ──"
xcodebuild -project AuthorsWorkshop.xcodeproj -scheme AuthorsWorkshop \
    -configuration Release -destination 'generic/platform=iOS' \
    -archivePath "$ARCHIVE" -allowProvisioningUpdates \
    CURRENT_PROJECT_VERSION="$BUILD_NUMBER" \
    archive -quiet

DESTINATION=export
[[ $UPLOAD == 1 ]] && DESTINATION=upload
cat > "$OUT/ExportOptions.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>method</key><string>app-store-connect</string>
	<key>destination</key><string>$DESTINATION</string>
	<key>teamID</key><string>X3UVKT2D2Q</string>
	<key>signingStyle</key><string>automatic</string>
	<key>manageAppVersionAndBuildNumber</key><false/>
</dict>
</plist>
PLIST

echo "── Export ($DESTINATION) ──"
xcodebuild -exportArchive -archivePath "$ARCHIVE" \
    -exportOptionsPlist "$OUT/ExportOptions.plist" \
    -exportPath "$OUT/export" -allowProvisioningUpdates

if [[ $UPLOAD == 1 ]]; then
    echo "Uploaded build $BUILD_NUMBER. It appears in App Store Connect → TestFlight once processed (5–30 min)."
else
    echo "Built $OUT/export/AuthorsWorkshop.ipa (build $BUILD_NUMBER)."
fi

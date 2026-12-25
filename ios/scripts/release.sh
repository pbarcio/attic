#!/bin/sh
# Builds the app for real devices, on a Mac.
#   sh ios/scripts/release.sh 7            the archive only: nothing is signed, nothing leaves the Mac
#   sh ios/scripts/release.sh 7 export     signs it, too. Apple then registers the bundle ids of project.yml for your team
#   sh ios/scripts/release.sh 7 upload     and sends it to App Store Connect (TestFlight)
# Signing needs ~/.appstoreconnect/env (ASC_KEY_ID, ASC_ISSUER_ID, TEAM) and the key in ~/.appstoreconnect/private_keys.
set -e
BUILD=${1:?the number of the build}
WHAT=${2:-archive}
export PATH=/opt/homebrew/bin:$PATH
cd "$(dirname "$0")/.."
[ "$WHAT" = archive ] || . ~/.appstoreconnect/env
xcodegen generate -q
A=build/Attic.xcarchive
rm -rf "$A"
xcodebuild archive -project Attic.xcodeproj -scheme Attic -configuration Release -destination 'generic/platform=iOS' -archivePath "$A" -derivedDataPath build/dd \
  DEVELOPMENT_TEAM="${TEAM:-}" CURRENT_PROJECT_VERSION="$BUILD" CODE_SIGNING_ALLOWED=NO CODE_SIGNING_REQUIRED=NO > archive.log 2>&1 || true
grep -E 'error:|\*\* ARCHIVE' archive.log | sort -u
APP=$A/Products/Applications/Attic.app
[ -d "$APP" ] || exit 1
[ "$WHAT" = archive ] && exit 0

# A signature of our own that says what the app may do; Apple's signing keeps that. The two helpers come first: the app's covers them.
ID=$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' "$APP/Info.plist")
sign() {
  cat > build/sign.entitlements <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>application-identifier</key><string>$TEAM.$2</string>
<key>com.apple.developer.team-identifier</key><string>$TEAM</string>
<key>com.apple.security.application-groups</key><array><string>group.$ID</string></array>
<key>keychain-access-groups</key><array><string>$TEAM.$ID.shared</string></array>
</dict></plist>
P
  codesign --force --sign - --entitlements build/sign.entitlements --generate-entitlement-der "$1"
}
# without a team at build time the names in Info.plist have no team in front
for P in "$APP" "$APP/PlugIns/AtticShare.appex" "$APP/PlugIns/AtticFiles.appex"; do /usr/libexec/PlistBuddy -c "Set :SharedKeychain $TEAM.$ID.shared" "$P/Info.plist"; done
sign "$APP/PlugIns/AtticShare.appex" "$ID.share"
sign "$APP/PlugIns/AtticFiles.appex" "$ID.files"
sign "$APP" "$ID"
cat > build/Export.plist <<P
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>method</key><string>app-store-connect</string><key>destination</key><string>$WHAT</string>
<key>teamID</key><string>$TEAM</string><key>signingStyle</key><string>automatic</string>
</dict></plist>
P
xcodebuild -exportArchive -archivePath "$A" -exportOptionsPlist build/Export.plist -exportPath "build/$WHAT" -allowProvisioningUpdates \
  -authenticationKeyPath ~/.appstoreconnect/private_keys/AuthKey_"$ASC_KEY_ID".p8 -authenticationKeyID "$ASC_KEY_ID" -authenticationKeyIssuerID "$ASC_ISSUER_ID" > export.log 2>&1 || true
grep -E 'error|Upload succeeded|EXPORT' export.log

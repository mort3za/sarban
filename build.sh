#!/bin/bash
# Builds "build/Negah.app". A release sets VERSION and ARCHS; without them, it is
# a build for this Mac that does not look for updates.
set -euo pipefail
cd "$(dirname "$0")"

version="${VERSION:-dev}"
macos=14.0
# As flags, because Go does not see MACOSX_DEPLOYMENT_TARGET when it reuses built parts.
export CGO_ENABLED=1 CGO_CFLAGS="-O2 -g -mmacosx-version-min=$macos" CGO_LDFLAGS="-mmacosx-version-min=$macos"

app="build/Negah.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp assets/icon.icns "$app/Contents/Resources/"

parts=()
for arch in ${ARCHS:-$(go env GOARCH)}; do
  GOARCH="$arch" go build -tags desktop,production -ldflags "-s -w -X main.version=$version" -o "build/negah-$arch" .
  parts+=("build/negah-$arch")
done
lipo -create "${parts[@]}" -output "$app/Contents/MacOS/negah"
rm "${parts[@]}"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Negah</string>
  <key>CFBundleIdentifier</key><string>com.mort3za.negah</string>
  <key>CFBundleExecutable</key><string>negah</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>${version/#dev/0.0.0}</string>
  <key>LSMinimumSystemVersion</key><string>$macos</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

codesign --force --sign - "$app"
echo "Built $app ($version)"

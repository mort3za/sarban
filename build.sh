#!/bin/bash
# Builds "build/Claude Deck.app".
set -euo pipefail
cd "$(dirname "$0")"

app="build/Claude Deck.app"
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp assets/icon.icns "$app/Contents/Resources/"

go build -tags desktop,production -ldflags "-s -w" -o "$app/Contents/MacOS/claude-deck" .

cat > "$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Claude Deck</string>
  <key>CFBundleIdentifier</key><string>com.mort3za.claude-deck</string>
  <key>CFBundleExecutable</key><string>claude-deck</string>
  <key>CFBundleIconFile</key><string>icon</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0.0</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST

codesign --force --sign - "$app"
echo "Built $app"

#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BUILD_DIR="$ROOT_DIR/build"
APP_NAME="ReelStudio"
APP_BUNDLE="$BUILD_DIR/$APP_NAME.app"
ICONSET_DIR="$BUILD_DIR/$APP_NAME.iconset"
ICNS_PATH="$BUILD_DIR/$APP_NAME.icns"

mkdir -p "$BUILD_DIR" "$ICONSET_DIR"

echo "==> Generating minimalist graphite + glacier-blue viewfinder icon (1024x1024)"
swift - "$BUILD_DIR/icon_1024.png" << 'SWIFT'
import AppKit
import CoreGraphics
import Foundation

let outPath = CommandLine.arguments[1]
let size = 1024
let cs = CGColorSpaceCreateDeviceRGB()
guard let ctx = CGContext(
    data: nil,
    width: size,
    height: size,
    bitsPerComponent: 8,
    bytesPerRow: size * 4,
    space: cs,
    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
) else {
    fatalError("CGContext creation failed")
}

ctx.setAllowsAntialiasing(true)
ctx.setShouldAntialias(true)

// macOS squircle inset (standard ~10% margin)
let pad: CGFloat = 100
let rect = CGRect(x: pad, y: pad, width: CGFloat(size) - pad*2, height: CGFloat(size) - pad*2)
let radius: CGFloat = 188
let squircle = CGPath(roundedRect: rect, cornerWidth: radius, cornerHeight: radius, transform: nil)

// Deep graphite gradient background
ctx.saveGState()
ctx.addPath(squircle)
ctx.clip()
let gradColors = [
    CGColor(red: 0.14, green: 0.16, blue: 0.20, alpha: 1.0),
    CGColor(red: 0.08, green: 0.09, blue: 0.12, alpha: 1.0),
] as CFArray
if let grad = CGGradient(colorsSpace: cs, colors: gradColors, locations: [0.0, 1.0]) {
    ctx.drawLinearGradient(grad, start: CGPoint(x: 512, y: 924), end: CGPoint(x: 512, y: 100), options: [])
}

// Subtle upper-left glacier-blue atmospheric glow
let glowColors = [
    CGColor(red: 0.34, green: 0.71, blue: 0.91, alpha: 0.22),
    CGColor(red: 0.34, green: 0.71, blue: 0.91, alpha: 0.0),
] as CFArray
if let glow = CGGradient(colorsSpace: cs, colors: glowColors, locations: [0.0, 1.0]) {
    ctx.drawRadialGradient(glow, startCenter: CGPoint(x: 360, y: 700), startRadius: 20, endCenter: CGPoint(x: 360, y: 700), endRadius: 520, options: [])
}
ctx.restoreGState()

// Crisp 1px inner rim highlight
ctx.saveGState()
ctx.addPath(squircle)
ctx.setStrokeColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.14))
ctx.setLineWidth(4)
ctx.strokePath()
ctx.restoreGState()

// Minimalist glacier-blue viewfinder corner brackets
let vfRect = CGRect(x: 274, y: 318, width: 476, height: 388)
let arm: CGFloat = 96
ctx.setStrokeColor(CGColor(red: 0.345, green: 0.706, blue: 0.910, alpha: 1.0))
ctx.setLineWidth(28)
ctx.setLineCap(.round)
ctx.setLineJoin(.round)

let corners: [(CGPoint, CGPoint, CGPoint)] = [
    // bottom-left
    (CGPoint(x: vfRect.minX, y: vfRect.minY + arm), CGPoint(x: vfRect.minX, y: vfRect.minY), CGPoint(x: vfRect.minX + arm, y: vfRect.minY)),
    // bottom-right
    (CGPoint(x: vfRect.maxX - arm, y: vfRect.minY), CGPoint(x: vfRect.maxX, y: vfRect.minY), CGPoint(x: vfRect.maxX, y: vfRect.minY + arm)),
    // top-left
    (CGPoint(x: vfRect.minX, y: vfRect.maxY - arm), CGPoint(x: vfRect.minX, y: vfRect.maxY), CGPoint(x: vfRect.minX + arm, y: vfRect.maxY)),
    // top-right
    (CGPoint(x: vfRect.maxX - arm, y: vfRect.maxY), CGPoint(x: vfRect.maxX, y: vfRect.maxY), CGPoint(x: vfRect.maxX, y: vfRect.maxY - arm)),
]
for (p0, p1, p2) in corners {
    ctx.beginPath()
    ctx.move(to: p0)
    ctx.addLine(to: p1)
    ctx.addLine(to: p2)
    ctx.strokePath()
}

// Subtle inner frame hairline
let innerFrame = vfRect.insetBy(dx: 56, dy: 56)
let innerPath = CGPath(roundedRect: innerFrame, cornerWidth: 28, cornerHeight: 28, transform: nil)
ctx.addPath(innerPath)
ctx.setStrokeColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.16))
ctx.setLineWidth(5)
ctx.strokePath()

// Center glacier-blue focus aperture dot
ctx.setFillColor(CGColor(red: 0.345, green: 0.706, blue: 0.910, alpha: 1.0))
ctx.fillEllipse(in: CGRect(x: 512 - 26, y: 512 - 26, width: 52, height: 52))

guard let img = ctx.makeImage() else { fatalError("makeImage failed") }
let rep = NSBitmapImageRep(cgImage: img)
guard let data = rep.representation(using: .png, properties: [:]) else { fatalError("png encode failed") }
try data.write(to: URL(fileURLWithPath: outPath))
SWIFT

# Generate full macOS iconset via sips + iconutil
for sz in 16 32 128 256 512; do
  sips -z "$sz" "$sz" "$BUILD_DIR/icon_1024.png" --out "$ICONSET_DIR/icon_${sz}x${sz}.png" >/dev/null
  sz2=$((sz * 2))
  sips -z "$sz2" "$sz2" "$BUILD_DIR/icon_1024.png" --out "$ICONSET_DIR/icon_${sz}x${sz}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET_DIR" -o "$ICNS_PATH"
rm -rf "$ICONSET_DIR" "$BUILD_DIR/icon_1024.png"

echo "==> Building reel-studio binary"
rm -rf "$APP_BUNDLE"
mkdir -p "$APP_BUNDLE/Contents/MacOS" "$APP_BUNDLE/Contents/Resources"
(cd "$ROOT_DIR" && go build -o "$APP_BUNDLE/Contents/MacOS/$APP_NAME" ./cmd/reel-studio)
cp "$ICNS_PATH" "$APP_BUNDLE/Contents/Resources/$APP_NAME.icns"

cat > "$APP_BUNDLE/Contents/Info.plist" << 'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleExecutable</key>
  <string>ReelStudio</string>
  <key>CFBundleIconFile</key>
  <string>ReelStudio</string>
  <key>CFBundleIdentifier</key>
  <string>com.yem.reel-studio</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>Reel Studio</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>0.5.0</string>
  <key>CFBundleVersion</key>
  <string>5</string>
  <key>LSMinimumSystemVersion</key>
  <string>14.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
</dict>
</plist>
PLIST

echo "==> Installing /Applications/$APP_NAME.app"
rm -rf "/Applications/$APP_NAME.app"
cp -R "$APP_BUNDLE" "/Applications/$APP_NAME.app"
touch "/Applications/$APP_NAME.app"
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "/Applications/$APP_NAME.app" || true

echo "==> Installed /Applications/$APP_NAME.app successfully"
ls -la "/Applications/$APP_NAME.app/Contents/MacOS/$APP_NAME" "/Applications/$APP_NAME.app/Contents/Resources/$APP_NAME.icns"

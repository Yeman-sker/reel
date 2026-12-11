#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BUILD_DIR="$ROOT_DIR/build"
APP_NAME="ReelStudio"
APP_BUNDLE="$BUILD_DIR/$APP_NAME.app"
ICONSET_DIR="$BUILD_DIR/$APP_NAME.iconset"
ICNS_PATH="$BUILD_DIR/$APP_NAME.icns"

mkdir -p "$BUILD_DIR" "$ICONSET_DIR"

echo "==> Generating Luminous Pearl × Iris Lavender viewfinder icon (1024x1024)"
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

// macOS squircle inset
let pad: CGFloat = 100
let rect = CGRect(x: pad, y: pad, width: CGFloat(size) - pad*2, height: CGFloat(size) - pad*2)
let radius: CGFloat = 192
let squircle = CGPath(roundedRect: rect, cornerWidth: radius, cornerHeight: radius, transform: nil)

// Luminous Pearl frosted gradient background
ctx.saveGState()
ctx.addPath(squircle)
ctx.clip()
let gradColors = [
    CGColor(red: 0.985, green: 0.984, blue: 0.990, alpha: 1.0),
    CGColor(red: 0.935, green: 0.938, blue: 0.958, alpha: 1.0),
] as CFArray
if let grad = CGGradient(colorsSpace: cs, colors: gradColors, locations: [0.0, 1.0]) {
    ctx.drawLinearGradient(grad, start: CGPoint(x: 512, y: 924), end: CGPoint(x: 512, y: 100), options: [])
}

// Mist Lilac (#F3EFFA) atmospheric wash (upper-left)
let lilacGlow = [
    CGColor(red: 0.953, green: 0.937, blue: 0.980, alpha: 0.72),
    CGColor(red: 0.953, green: 0.937, blue: 0.980, alpha: 0.0),
] as CFArray
if let glow = CGGradient(colorsSpace: cs, colors: lilacGlow, locations: [0.0, 1.0]) {
    ctx.drawRadialGradient(glow, startCenter: CGPoint(x: 340, y: 740), startRadius: 20, endCenter: CGPoint(x: 340, y: 740), endRadius: 540, options: [])
}

// Soft Lavender Mist (#EAE4F7) wash (lower-right)
let lavGlow = [
    CGColor(red: 0.918, green: 0.894, blue: 0.969, alpha: 0.78),
    CGColor(red: 0.918, green: 0.894, blue: 0.969, alpha: 0.0),
] as CFArray
if let glow = CGGradient(colorsSpace: cs, colors: lavGlow, locations: [0.0, 1.0]) {
    ctx.drawRadialGradient(glow, startCenter: CGPoint(x: 720, y: 260), startRadius: 20, endCenter: CGPoint(x: 720, y: 260), endRadius: 520, options: [])
}
ctx.restoreGState()

// Crisp pearl outer & specular white inner rim
ctx.saveGState()
ctx.addPath(squircle)
ctx.setStrokeColor(CGColor(red: 0.15, green: 0.13, blue: 0.20, alpha: 0.10))
ctx.setLineWidth(4)
ctx.strokePath()
let innerSq = CGPath(roundedRect: rect.insetBy(dx: 4, dy: 4), cornerWidth: radius - 4, cornerHeight: radius - 4, transform: nil)
ctx.addPath(innerSq)
ctx.setStrokeColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.92))
ctx.setLineWidth(6)
ctx.strokePath()
ctx.restoreGState()

// Tier-4 Deep Iris (#6B4FA8) & Tier-3 Morandi Iris (#8E72C8) optical viewfinder corner brackets
let vfRect = CGRect(x: 274, y: 318, width: 476, height: 388)
let arm: CGFloat = 96
ctx.setLineCap(.round)
ctx.setLineJoin(.round)

let corners: [(CGPoint, CGPoint, CGPoint)] = [
    (CGPoint(x: vfRect.minX, y: vfRect.minY + arm), CGPoint(x: vfRect.minX, y: vfRect.minY), CGPoint(x: vfRect.minX + arm, y: vfRect.minY)),
    (CGPoint(x: vfRect.maxX - arm, y: vfRect.minY), CGPoint(x: vfRect.maxX, y: vfRect.minY), CGPoint(x: vfRect.maxX, y: vfRect.minY + arm)),
    (CGPoint(x: vfRect.minX, y: vfRect.maxY - arm), CGPoint(x: vfRect.minX, y: vfRect.maxY), CGPoint(x: vfRect.minX + arm, y: vfRect.maxY)),
    (CGPoint(x: vfRect.maxX - arm, y: vfRect.maxY), CGPoint(x: vfRect.maxX, y: vfRect.maxY), CGPoint(x: vfRect.maxX, y: vfRect.maxY - arm)),
]
// Soft lavender outer halo behind brackets
ctx.setStrokeColor(CGColor(red: 0.812, green: 0.761, blue: 0.918, alpha: 0.55))
ctx.setLineWidth(42)
for (p0, p1, p2) in corners {
    ctx.beginPath()
    ctx.move(to: p0)
    ctx.addLine(to: p1)
    ctx.addLine(to: p2)
    ctx.strokePath()
}
// Deep Iris precision brackets
ctx.setStrokeColor(CGColor(red: 0.420, green: 0.310, blue: 0.659, alpha: 1.0))
ctx.setLineWidth(26)
for (p0, p1, p2) in corners {
    ctx.beginPath()
    ctx.move(to: p0)
    ctx.addLine(to: p1)
    ctx.addLine(to: p2)
    ctx.strokePath()
}

// Delicate inner frosted lens frame
let innerFrame = vfRect.insetBy(dx: 58, dy: 58)
let innerPath = CGPath(roundedRect: innerFrame, cornerWidth: 28, cornerHeight: 28, transform: nil)
ctx.addPath(innerPath)
ctx.setFillColor(CGColor(red: 1.0, green: 1.0, blue: 1.0, alpha: 0.48))
ctx.fillPath()
ctx.addPath(innerPath)
ctx.setStrokeColor(CGColor(red: 0.812, green: 0.761, blue: 0.918, alpha: 0.65))
ctx.setLineWidth(4)
ctx.strokePath()

// Tier-5 Smoked Rosewood-Black (#262133) center lens aperture dot with Tier-3 Morandi Iris halo
ctx.setFillColor(CGColor(red: 0.557, green: 0.447, blue: 0.784, alpha: 0.24))
ctx.fillEllipse(in: CGRect(x: 512 - 50, y: 512 - 50, width: 100, height: 100))
ctx.setFillColor(CGColor(red: 0.149, green: 0.129, blue: 0.200, alpha: 1.0))
ctx.fillEllipse(in: CGRect(x: 512 - 26, y: 512 - 26, width: 52, height: 52))

guard let img = ctx.makeImage() else { fatalError("makeImage failed") }
let rep = NSBitmapImageRep(cgImage: img)
guard let data = rep.representation(using: .png, properties: [:]) else { fatalError("png encode failed") }
try data.write(to: URL(fileURLWithPath: outPath))
SWIFT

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
  <string>0.6.0</string>
  <key>CFBundleVersion</key>
  <string>6</string>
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

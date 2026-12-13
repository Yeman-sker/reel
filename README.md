# Reel

Deterministic product demo and showreel rendering engine built in Go on top of [`egoist/mygo`](https://github.com/egoist/mygo).

Reel separates raw capture assets (**Take Bundles**) from declarative edit scripts (**`project.reel.json`**) and deterministic frame-quantized timelines (**Render IR**), enabling AI agents and developers to produce keynote-grade 1080p/60fps product videos, high-resolution stills, and sub-second semantic contact sheets.

## Features (Phase 1 Complete · Milestones 1–6)

- **Immutable Take Bundles (`pkg/take`)**: Self-contained directory format (`manifest.json`, `media/`, `telemetry/events.jsonl`, `telemetry/markers.json`, `proxy/contact-sheet.jpg`) supporting static screenshots and MP4/MOV video streams with normalized `[0,1]×[0,1]` telemetry and optional `ui_bounds`.
- **Standard JSON Authoring IR (`pkg/authoring`)**: Frame-rate-independent logical timing and relative anchors (`marker("share-drawer") + 200ms`, `prev.end - 300ms`, `beat(16)`), recursive composition (`title_card`, `segment`, `transition`, `sequence`), multi-track `audio_tracks` (`bgm` / `sfx` / `voiceover`, fade-in/out, loop), and stable-ID declarative `overrides`.
- **Deterministic 3-Pass Compiler (`internal/compiler`)**:
  1. **Anchor Resolution** → quantized `[startFrame, endFrame)` with rational `FPSNum/FPSDen` timebase.
  2. **Camera & Layout Solver** → aspect-aware safe-area framing (`16:9` / `9:16` / `1:1` / `poster` `1:√2` `1080×1530`) with strict focus priority: `explicit_rect > ui_bounds > cursor_cluster > full_viewport`.
  3. **Override Patch Pass** → applies stable-ID overrides and emits structured `diagnostics[]`.
- **Theme Packs (`pkg/theme`)**: Pluggable visual and motion grammar with built-in **`kyoto-paper`** and **`studio-dark`** themes.
- **Kage Shader Frame Evaluator & Hardware Decode/Export (`internal/mediadecode`, `internal/eval`, `internal/sink`)**:
  - Dual-mode `FrameSource` powered by native macOS **`AVAssetReader` + `AVAssetReaderTrackOutput` (`32BGRA`)** hardware decoding on Darwin (zero external process overhead for `ModeSequential`; near-forward fast stepping + `timeRange` seek + LRU cache for `ModeRandomAccess`; `ffmpeg` fallback on non-Darwin or unsupported codecs).
  - Kage fragment shaders (`mygo/ui/shader`) for procedural stage backgrounds and camera-projected SDF focus spotlights, paired with damped spring camera motion and native typography.
  - Apple Silicon VideoToolbox (`h264_videotoolbox`) 1080p/60fps MP4 export, high-res PNG stills, and annotated semantic `preview-sheet` generation.
- **Native macOS & Headless Web/CDP Capture (`internal/capture`)**:
  - Window/app discovery (`reel windows --json`) returning PID, BundleID, title, and window geometry via CoreGraphics + AppKit (including background/off-space windows).
  - Zero-disturbance macOS background window capture via `ScreenCaptureKit` (`desktopIndependentWindow` + `AVAssetWriter`) and Region Capture, with structured `SCREEN_RECORDING_PERMISSION_DENIED` diagnostics, plus native macOS **`AXUIElement` Accessibility Tree Capture** (`ax_darwin.m`) extracting semantic native controls into `telemetry/ui_bounds.json` (with graceful non-blocking fallback when Accessibility permission is not granted).
  - **Headless Web/CDP Capture & Scripted Auto-Acting (`--url` / `--cdp-ws` / `--viewport` / `--selectors` / `--script`)**: Launches headless Chrome/Chromium (`--headless=new`, 2× DPR) in the background, executes declarative `ActionScript` steps (`wait`, `hover`, `click`, `type`, `scroll`, `mark`) with real CDP input dispatch + normalized telemetry + DOM `ui_bounds.json` refresh at every `mark`, and encodes timestamp-aligned frames into `media/video.mov`.
  - **Smart Take Activity Analyzer (`internal/analyze`, `reel analyze take`, `reel_analyze_take`)**: Combines ~4fps video MSE frame-diff analysis with `events.jsonl`, `markers.json`, and `ui_bounds.json` to emit `telemetry/analysis.json` (`idle_spans[]` with `suggested_speed`, `scene_cuts[]`, `hotspots[]` matched to `ui_bounds`, and ranked 3–5 `highlights[]`).
  - **Auto-Director Draft Engine (`internal/draft`, `reel draft`, `reel_auto_draft`)**: Turns one or more Take Bundles into a ready-to-render `project.reel.json` (`keynote` / `social` / `editorial` presets, `16:9` / `9:16` / `1:1` / `poster` `1:√2`, opening TitleCard hook, `idle_spans` SpeedRamps, restrained `≥ 1.6s` CameraCues prioritizing `target_ui`, quadrant-avoiding Callouts, styled transitions, and default macOS `.heic` wallpaper).
  - **Cinematic Optical Polish**: Restrained micro-3D optical perspective tilt (`perspective_tilt`, strictly `≤ 3.5°`) with coupled depth shadow shift, 60ms staggered spring entrances on `TitleCard` (`eyebrow → title → subtitle → footer`) and `Callout`, plus `1:√2` editorial poster (`1080×1530`) support end-to-end including Reel Studio's 4-option aspect segmented control (`16:9 | 9:16 | 1:1 | 海报`).
  - Normalized `[0,1]×[0,1]` pointer/click telemetry recording (`telemetry/events.jsonl`), live semantic `Mark(label, meta)` tagging (`telemetry/markers.json`), and automatic immutable `Take Bundle` finalization.
- **Pure-Go 48kHz Multi-Track Audio Mixer (`internal/audio`)**:
  - Stereo 48kHz float32 mixing for `bgm`, `sfx`, and `voiceover` tracks with per-track gain, fade-in/fade-out, looping, automatic smooth BGM ducking under voiceover, and `tanh` soft limiting, muxed as 48kHz stereo AAC into the final MP4.
- **Thin stdio JSON-RPC 2.0 MCP Server (`cmd/reel-mcp`)**:
  - 100% shares `internal/engine` with zero duplicated business logic; exposes 13 symmetric tools including live `reel_record_start` (with optional `actions` script) / `reel_record_mark` / `reel_record_stop`, `reel_analyze_take`, and `reel_auto_draft`.
- **Native MyGo Refinement Workbench (`cmd/reel-studio`, `internal/studio`, `/Applications/ReelStudio.app`)**:
  - Thin macOS native dark-graphite workbench over `internal/compiler` + `internal/eval` with LRU-cached live viewport, `Space` / `←` / `→` / `M` transport controls, **native macOS `AVAudioEngine` live 48kHz audio preview & Mute toggle**, clickable semantic track strip (`TitleCard` / `Segment` / `Camera Cue` / `Callout`), **direct mouse drag & 4-corner handle resizing on the Focus Guide overlay**, welcome empty state with native macOS file dialog when launched without `--project`, one-click `Theme Pack` & `Aspect` switching, declarative `overrides[nodeID]` inspector (atomically persisted to `project.reel.json` and recompiled live), and non-blocking `Export Still` / `Preview Sheet` / `Export MP4`.
  - Packagable as `/Applications/ReelStudio.app` with custom graphite + glacier-blue viewfinder `ReelStudio.icns` via `./scripts/package-studio.sh`.
- **Telemetry-Driven Visuals, Cinematic Motion & Multi-Product Showreel (Milestone 4)**:
  - **Telemetry → Visuals**: Critically-damped spring-smoothed vector macOS cursor (with click-press bounce and idle fade-out), dual-ring accent click ripples, and frosted bottom-right keystroke HUD pills (`⌘E`, `Space`, etc.) that never collide with bottom-left Callouts.
  - **Cinematic Transitions & `SpeedRamp`**: Deterministic `slide_push` and `zoom_cut` transitions plus piecewise-integrated `speed_ramps` (`outputFrame -> sourceTimeMs`) that automatically adjust segment duration and downstream anchors.
  - **Multi-Product Showreel**: Recursive `sequence_ref` sub-project embedding with cycle detection (`SEQUENCE_REF_CYCLE`), automatic per-segment `Product.AccentColor` theme harmonization (`stage glow`, `click ripples`, `callout accent`, `keystroke HUD`), and `beat_grid` cut snapping (`bpm` + `offset_ms` or explicit `beats_ms[]`).

## CLI Quick Reference

All commands support `--json` for structured machine-readable receipts and `diagnostics[]`.

```bash
# Build CLI, MCP server, and Native Studio
go build -o reel ./cmd/reel
go build -o reel-mcp ./cmd/reel-mcp
go build -o reel-studio ./cmd/reel-studio

# Package and install /Applications/ReelStudio.app (with custom ReelStudio.icns)
./scripts/package-studio.sh

# Launch Native Studio (with a project or empty welcome screen)
open /Applications/ReelStudio.app
./reel-studio --project project.reel.json
# Shortcuts: Space (Play/Pause), Left/Right (±1 frame), Shift+Left/Right (±10 frames)

# 1. Discover capturable macOS windows
./reel windows --json

# 2. Record a macOS app, screen region, or headless Web URL (with optional ActionScript) into a Take Bundle
./reel record --app Halcyon --duration 8s --out takes/live-demo --json
./reel record --region 0,0,1440,900 --duration 5s --out takes/region-demo --json
./reel record --url https://example.com --viewport 1440x900 --script actions.json --out takes/web-demo --json

# 2b. Analyze a Take Bundle for idle spans, scene cuts, hotspots, and highlights
./reel analyze take takes/web-demo --json

# 2c. Auto-direct one or more Takes into a ready-to-render project.reel.json
./reel draft --take takes/web-demo --style keynote --aspect 16:9 --out keynote.reel.json --json
./reel draft --take takes/web-demo --style editorial --aspect poster --out poster.reel.json --json

# 3. Ingest an existing screenshot or MP4/MOV video into a Take Bundle
./reel ingest --in shot.png --out takes/today --id today \
  --product-id halcyon --product-name Halcyon --markers markers.json --json

# 4. Inspect Take Bundle metadata, markers, and proxy path
./reel inspect take takes/today --json

# 5. Compile project.reel.json without rendering (zero render cost)
./reel compile project.reel.json --dry-run --json

# 6. Generate an annotated semantic keyframe review sheet
./reel preview-sheet project.reel.json --out preview-sheet.png --json

# 7. Render a single high-resolution still at a timestamp or frame
./reel still project.reel.json --at 3500ms --out still.png --json

# 8. Export 1080p/60fps MP4 via VideoToolbox hardware encoding + 48kHz AAC mix
./reel render project.reel.json --out demo.mp4 --json

# List built-in themes
./reel themes --json
```

## MCP Server (`cmd/reel-mcp`)

Run `./reel-mcp` over stdio (JSON-RPC 2.0, MCP `2024-11-05`). Exposed tools:

- `reel_list_windows`, `reel_list_themes`
- `reel_ingest`, `reel_inspect_take`, `reel_analyze_take`, `reel_auto_draft`
- `reel_compile`, `reel_preview_sheet`, `reel_still`, `reel_render`
- `reel_record_start`, `reel_record_mark`, `reel_record_stop`

## Development

```bash
go test -count=1 ./...
go vet ./...
```

Requires Go 1.27+, `../mygo` sibling checkout (referenced via `replace` in `go.mod`), and `ffmpeg` / `ffprobe` on `PATH`.

# Reel Architecture

Reel enforces a strict one-way package dependency DAG so core contracts remain pure Go and cross-platform testable without CGO, Metal, or GUI dependencies.

## Package Dependency Graph

```text
pkg/take         (Take Bundle schema, validation, loader/writer)
pkg/theme        (Theme Pack registry: kyoto-paper, studio-dark)
pkg/authoring    (project.reel.json Authoring IR, recursive composition, overrides)
pkg/renderir     (Quantized frame-level Timeline, rational FPS, diagnostics)
        │
        ▼
internal/compiler     (3-pass lowering: Anchor Resolution → Camera Solver → Override Patch)
internal/mediadecode  (Dual-mode FrameSource: Sequential stream + RandomAccess LRU)
internal/audio        (Pure-Go 48kHz float32 multi-track mixer, BGM ducking, soft limiter)
internal/eval         (Deterministic EvalFrame via mygo/ui + mygo/ui/shader Kage shaders)
internal/sink         (VideoToolbox MP4 muxer + 48kHz AAC, PNG stills, preview/contact sheets)
internal/capture      (macOS ScreenCaptureKit + AXUIElement, headless Web/CDP + ActionScript)
internal/analyze      (Smart Take activity analyzer: MSE scene cuts, idle spans, hotspots, highlights)
internal/draft        (Auto-director rough-cut generator: keynote/social/editorial + 1:√2 poster)
        │
        ▼
internal/engine       (Stateless orchestration core + live SessionManager shared by CLI & MCP)
internal/studio       (Headless-testable Studio controller: LRU viewport cache, atomic JSON overrides)
        │
        ▼
cmd/reel              (Thin headless CLI adapter with --json receipts)
cmd/reel-mcp          (Thin stdio JSON-RPC 2.0 MCP server over internal/engine)
cmd/reel-studio       (Thin MyGo native macOS refinement workbench over internal/studio)
```

## Compilation Pipeline (`internal/compiler`)

`Compile(ctx, CompileInput) -> (*CompileResult, error)` lowers logical `project.reel.json` specs into a deterministic `renderir.Timeline`:

1. **Anchor Resolution**: Flattens nested `sequence` and external `sequence_ref` sub-projects (with canonical-path cycle detection emitting `SEQUENCE_REF_CYCLE`), evaluates relative time expressions (`prev.end - 300ms`, `marker("id") + 200ms`, `beat(N)`, `node("id").end`), applies optional `beat_grid` cut snapping, integrates `speed_ramps` piecewise into exact output durations, wires transitions (`crossfade`, `slide_left`, `slide_push`, `zoom_blur`, `zoom_cut`), and quantizes all intervals into half-open `[StartFrame, EndFrame)` using `renderir.Rational`.
2. **Camera, Telemetry & Layout Solver**: Computes aspect-specific safe areas (`16:9`, `9:16`, `1:1`, `poster` `1:√2` `1080×1530`) from the active `Theme Pack` (harmonized to `Take.Manifest.Product.AccentColor` when `use_product_accent` is active), fits source media into the safe area, resolves each camera cue's focus region with strict precedence (`explicit_rect > ui_bounds > cursor_cluster > full_viewport`), and compiles normalized `telemetry/events.jsonl` into critically-damped `CursorTrack`, `ClickRipples`, and merged `KeystrokeHUDs`.
3. **Override Patch Pass**: Applies declarative `overrides[nodeID]` for clips, camera cues, and callouts. Reports `DANGLING_OVERRIDE`, `MISSING_MARKER`, `OUT_OF_BOUNDS_SLICE`, `SAFE_AREA_OVERFLOW`, and `UNKNOWN_THEME` in `diagnostics[]`.

## Rendering, Audio, and Capture Boundaries

- **`internal/mediadecode`**: Static images load once into `*image.RGBA`. On macOS, video takes decode natively via **`AVAssetReader` + `AVAssetReaderTrackOutput` (`kCVPixelFormatType_32BGRA`)** (`avreader_darwin.m` / `avreader_darwin.go`) with zero subprocess overhead in `ModeSequential` and near-forward stepping + `timeRange` seeking + bounded LRU cache in `ModeRandomAccess`, falling back cleanly to `ffmpeg` on non-Darwin platforms or unsupported codecs.
- **`internal/eval`**: Pure-Go cached procedural stage backdrop & rounded-rect SDF spotlight renderer (`spotlight.go`), restrained micro-3D optical perspective tilt (`ComputePerspectiveTilt`, `≤ 3.5°`) with coupled depth shadow shift, 60ms staggered spring entrances on `TitleCard` & `Callout`, vector `ui.Path` cursor & dual-ring click ripples, frosted bottom-right keystroke HUDs, `slide_push` / `zoom_cut` transitions, and `SpeedRamp` `OutputMsToSourceMs` lookup. Analytical damped spring physics (`EvalSpring`) guarantee identical pixels for any frame index regardless of evaluation order.
- **`internal/audio`**: Pure-Go stereo 48kHz float32 mixer combining `bgm`, `sfx`, and `voiceover` tracks with fade-in/fade-out, attack/release envelope follower for smooth BGM ducking under voiceover, and `tanh` soft limiting above 0.88.
- **`internal/sink`**: Streams raw RGBA frames into `ffmpeg` (`h264_videotoolbox` hardware encoding on Apple Silicon) and muxes the mixed 48kHz WAV stream as stereo 48kHz AAC.
- **`internal/capture`**: Platform-isolated (`darwin.go` + `sck_darwin.m` + `bundle_darwin.m` + `ax_darwin.m` vs `other.go` + `ax_other.go`) plus cross-platform headless Web/CDP (`web_cdp.go` + `cdp_ws.go` + `script.go`). Supports zero-disturbance macOS `ScreenCaptureKit` (`desktopIndependentWindow` + `AVAssetWriter`) background capture across Spaces, native `AXUIElement` semantic control tree probing into `telemetry/ui_bounds.json` (gracefully degrading when Accessibility permission is absent), native `sourceRect` region capture, and headless Chrome DevTools Protocol capture (`--url` / `--cdp-ws` / `--script`) that executes declarative `ActionScript` steps (`wait`, `hover`, `click`, `type`, `scroll`, `mark`), aligns frames by monotonic capture timestamps, and refreshes normalized `[0,1]×[0,1]` DOM element bounds into `telemetry/ui_bounds.json`.
- **`internal/analyze` & `internal/draft`**: `analyze` combines ~4fps video MSE frame-diff analysis with `events.jsonl`, `markers.json`, and `ui_bounds.json` to persist `telemetry/analysis.json` (`idle_spans[]`, `scene_cuts[]`, `hotspots[]`, ranked `highlights[]`); `draft` consumes those analyses to synthesize complete `authoring.Project` files (`keynote` / `social` / `editorial`, `16:9` / `9:16` / `1:1` / `poster`) via `reel draft` and MCP tool #13 `reel_auto_draft`.
- **`internal/studio` & `cmd/reel-studio`**: Strictly enforces the declarative-override invariant — every inspector tweak and direct viewport focus-box drag/corner-resize (`focus_drag.go`: `ViewportToSourceNormalized`, `HitTestFocusHandle`, `ApplyFocusDrag`) writes atomically to `project.reel.json` and triggers `internal/compiler.Compile` rather than mutating `Render IR`. Integrates native macOS `AVAudioEngine` live 48kHz audio preview (`audio_darwin.m` / `audio_darwin.go` + `M` mute toggle) synchronized with transport Play/Pause/Seek, zero-arg welcome screen (`mygo.Dialog.Open`), `--verify-shots <dir>`, and macOS `.app` bundling via `scripts/package-studio.sh`.

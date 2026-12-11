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
internal/capture      (macOS CoreGraphics/AppKit window discovery, composite capture, telemetry)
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

1. **Anchor Resolution**: Flattens nested `sequence` nodes, evaluates relative time expressions (`prev.end - 300ms`, `marker("id") + 200ms`, `beat(N)`, `node("id").end`), wires transitions across adjacent clip boundaries, and quantizes all intervals into half-open `[StartFrame, EndFrame)` using `renderir.Rational`.
2. **Camera & Layout Solver**: Computes aspect-specific safe areas (`16:9`, `9:16`, `1:1`) from the active `Theme Pack`, fits source media into the safe area, and resolves each camera cue's focus region with strict precedence:
   `explicit_rect > ui_bounds > cursor_cluster > full_viewport`.
3. **Override Patch Pass**: Applies declarative `overrides[nodeID]` for clips, camera cues, and callouts. Reports `DANGLING_OVERRIDE`, `MISSING_MARKER`, `OUT_OF_BOUNDS_SLICE`, `SAFE_AREA_OVERFLOW`, and `UNKNOWN_THEME` in `diagnostics[]`.

## Rendering, Audio, and Capture Boundaries

- **`internal/mediadecode`**: Static images load once into `*image.RGBA`. Video takes use a persistent streaming `ffmpeg` raw RGBA pipe in `ModeSequential` (zero per-frame seek overhead during export) and a bounded LRU frame cache in `ModeRandomAccess` (sub-second `still` and `preview-sheet` evaluation).
- **`internal/eval`**: Uses `mygo/ui` and `mygo/ui/shader` Kage fragment shaders (`stageShader` for procedural paper/studio backdrops, `spotlightShader` rendered onto a transparent half-res `ui.Canvas` with exact camera crop projection `ProjectFocusToFrame` and edge-bleed suppression, plus `windowFrameShader`). Analytical damped spring physics (`EvalSpring`) guarantee identical pixels for any frame index regardless of evaluation order.
- **`internal/audio`**: Pure-Go stereo 48kHz float32 mixer combining `bgm`, `sfx`, and `voiceover` tracks with fade-in/fade-out, attack/release envelope follower for smooth BGM ducking under voiceover, and `tanh` soft limiting above 0.88.
- **`internal/sink`**: Streams raw RGBA frames into `ffmpeg` (`h264_videotoolbox` hardware encoding on Apple Silicon) and muxes the mixed 48kHz WAV stream as stereo 48kHz AAC.
- **`internal/capture`**: Platform-isolated (`darwin.go` + `sck_darwin.m` + `bundle_darwin.m` vs `other.go`). Uses native macOS `ScreenCaptureKit` (`SCShareableContent` + `SCContentFilter(desktopIndependentWindow:)` + `SCStream` + `AVAssetWriter`) for zero-disturbance background window capture across Spaces without stealing focus or capturing foreground occlusions, plus native `sourceRect` region capture and 60Hz normalized `[0,1]×[0,1]` telemetry.
- **`internal/studio` & `cmd/reel-studio`**: Strictly enforces the declarative-override invariant — every inspector tweak (zoom, spotlight, focus rect, scale, start/end offset, theme, aspect) writes atomically to `project.reel.json` and triggers `internal/compiler.Compile` rather than mutating `Render IR`. Supports `--verify-shots <dir>` for isolated 2x Retina GPU screenshot verification.

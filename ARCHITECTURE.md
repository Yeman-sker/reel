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
internal/eval         (Deterministic EvalFrame via mygo/ui + mygo/ui/shader Kage shaders)
internal/sink         (VideoToolbox MP4 muxer, PNG stills, preview-sheet & contact-sheet)
        │
        ▼
internal/engine       (Stateless orchestration core shared by CLI, future MCP, and Studio)
        │
        ▼
cmd/reel              (Thin headless CLI adapter with --json receipts)
```

## Compilation Pipeline (`internal/compiler`)

`Compile(ctx, CompileInput) -> (*CompileResult, error)` lowers logical `project.reel.json` specs into a deterministic `renderir.Timeline`:

1. **Anchor Resolution**: Flattens nested `sequence` nodes, evaluates relative time expressions (`prev.end - 300ms`, `marker("id") + 200ms`, `beat(N)`, `node("id").end`), wires transitions across adjacent clip boundaries, and quantizes all intervals into half-open `[StartFrame, EndFrame)` using `renderir.Rational`.
2. **Camera & Layout Solver**: Computes aspect-specific safe areas (`16:9`, `9:16`, `1:1`) from the active `Theme Pack`, fits source media into the safe area, and resolves each camera cue's focus region with strict precedence:
   `explicit_rect > ui_bounds > cursor_cluster > full_viewport`.
3. **Override Patch Pass**: Applies declarative `overrides[nodeID]` for clips, camera cues, and callouts. Reports `DANGLING_OVERRIDE`, `MISSING_MARKER`, `OUT_OF_BOUNDS_SLICE`, `SAFE_AREA_OVERFLOW`, and `UNKNOWN_THEME` in `diagnostics[]`.

## Rendering & Decode Boundaries

- **`internal/mediadecode`**: Static images load once into `*image.RGBA`. Video takes use a persistent streaming `ffmpeg` raw RGBA pipe in `ModeSequential` (zero per-frame seek overhead during export) and a bounded LRU frame cache in `ModeRandomAccess` (sub-second `still` and `preview-sheet` evaluation).
- **`internal/eval`**: Uses `mygo/ui` and `mygo/ui/shader` Kage fragment shaders (`stageShader` for procedural paper/studio backdrops, `spotlightShader` rendered onto a transparent `ui.Canvas` for SDF focus dimming, plus `windowFrameShader`). Analytical damped spring physics (`EvalSpring`) guarantee identical pixels for any frame index regardless of evaluation order.
- **`internal/sink`**: Streams raw RGBA frames directly into `ffmpeg` (`h264_videotoolbox` hardware encoding on Apple Silicon) with ordered multi-worker frame evaluation when safe.

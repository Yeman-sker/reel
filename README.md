# Reel

Deterministic product demo and showreel rendering engine built in Go on top of [`egoist/mygo`](https://github.com/egoist/mygo).

Reel separates raw capture assets (**Take Bundles**) from declarative edit scripts (**`project.reel.json`**) and deterministic frame-quantized timelines (**Render IR**), enabling AI agents and developers to produce keynote-grade 1080p/60fps product videos, high-resolution stills, and sub-second semantic contact sheets.

## Features (Milestone 1)

- **Immutable Take Bundles (`pkg/take`)**: Self-contained directory format (`manifest.json`, `media/`, `telemetry/events.jsonl`, `telemetry/markers.json`, `proxy/contact-sheet.jpg`) supporting static screenshots and MP4/MOV video streams with normalized `[0,1]×[0,1]` telemetry and optional `ui_bounds`.
- **Standard JSON Authoring IR (`pkg/authoring`)**: Frame-rate-independent logical timing and relative anchors (`marker("share-drawer") + 200ms`, `prev.end - 300ms`, `beat(16)`), recursive composition (`title_card`, `segment`, `transition`, `sequence`), and stable-ID declarative `overrides`.
- **Deterministic 3-Pass Compiler (`internal/compiler`)**:
  1. **Anchor Resolution** → quantized `[startFrame, endFrame)` with rational `FPSNum/FPSDen` timebase.
  2. **Camera & Layout Solver** → aspect-aware safe-area framing (`16:9` / `9:16` / `1:1`) with strict focus priority: `explicit_rect > ui_bounds > cursor_cluster > full_viewport`.
  3. **Override Patch Pass** → applies stable-ID overrides and emits structured `diagnostics[]`.
- **Theme Packs (`pkg/theme`)**: Pluggable visual and motion grammar with built-in **`kyoto-paper`** and **`studio-dark`** themes.
- **Kage Shader Frame Evaluator & Hardware Export (`internal/mediadecode`, `internal/eval`, `internal/sink`)**:
  - Dual-mode `FrameSource` (`Sequential` pipe for video export, `RandomAccess` LRU cache for stills/preview sheets).
  - Kage fragment shaders (`mygo/ui/shader`) for procedural stage backgrounds and feathered SDF focus spotlights, paired with damped spring camera motion and native typography.
  - Apple Silicon VideoToolbox (`h264_videotoolbox`) 1080p/60fps MP4 export, high-res PNG stills, and annotated semantic `preview-sheet` generation.

## CLI Quick Reference

All commands support `--json` for structured machine-readable receipts and `diagnostics[]`.

```bash
# Build CLI
go build -o reel ./cmd/reel

# 1. Ingest a screenshot or MP4/MOV video into a Take Bundle (+ proxy contact sheet)
./reel ingest --in shot.png --out takes/today --id today \
  --product-id halcyon --product-name Halcyon --markers markers.json --json

# 2. Inspect Take Bundle metadata, markers, and proxy path
./reel inspect take takes/today --json

# 3. Compile project.reel.json without rendering (zero render cost)
./reel compile project.reel.json --dry-run --json

# 4. Generate an annotated semantic keyframe review sheet
./reel preview-sheet project.reel.json --out preview-sheet.png --json

# 5. Render a single high-resolution still at a timestamp or frame
./reel still project.reel.json --at 3500ms --out still.png --json

# 6. Export 1080p/60fps MP4 via VideoToolbox hardware encoding
./reel render project.reel.json --out demo.mp4 --json

# List built-in themes
./reel themes --json
```

## Development

```bash
go test -count=1 -v ./...
go vet ./...
```

Requires Go 1.27+, `../mygo` sibling checkout (referenced via `replace` in `go.mod`), and `ffmpeg` / `ffprobe` on `PATH`.

# Reel Repository Rules

## Multimodal 60fps Video Verification (Mandatory)

- **Never rely solely on static screenshots** for UI animations, micro-interactions, sliders, springs, Kubai hover icons, timeline scrubbing, or video rendering changes — static frames hide click latency, spring overshoot, frame drops, and hover flicker.
- **Always record a real 60fps `.mp4` verification video** (via `reel-studio --project <proj> --verify-video <out.mp4>` using background `ScreenCaptureKit`, without stealing user focus), which automatically generates both the full-window 60fps video and **4 native 1:1 zoomed 60fps component micro-interaction videos** (`verify-zoom-inspector.mp4`, `verify-zoom-topbar.mp4`, `verify-zoom-transport.mp4`, `verify-zoom-timeline.mp4`).
- **Watch the full `.mp4` AND all 4 zoomed 60fps component `.mp4` clips directly with `read_file`** (full-window 2560×1600 video downscales micro-interactions) to audit:
  1. 0ms click-to-slide responsiveness and smooth 60fps spring settling (`verify-zoom-inspector.mp4`);
  2. Kubai icon hover physics and tooltip centering (`verify-zoom-topbar.mp4`);
  3. Magnetic hover pill continuity and alignment (`verify-zoom-transport.mp4`);
  4. Elastic playhead glide, live timecode badge alignment, clip pill centering, and Cue pearl dragging (`verify-zoom-timeline.mp4`).
- If any frame drop, flicker, clipping, baseline drift, or awkward transition is spotted in any video, **fix it immediately and re-record + re-watch** until clean before shipping.

## 1:1 Native Retina Crop Inspection Gate (Mandatory)

- Full-window screenshots hide 1–2px typography baseline drift, unwanted endpoint ticks, overlapping dots, and subtle control misalignment.
- Before declaring any UI change done, **in addition to watching the 60fps `.mp4`**, use `ffmpeg` to extract **1:1 native 2× Retina local crops** of every modified control/region and inspect each crop directly with `read_file`, explicitly checking:
  1. 1:1 symmetrical vertical centering of text inside pills, badges, and tooltips (no bottom-heavy baseline drift);
  2. No stray endpoint ticks/artifacts on slider rails (`0%`/`100%`) or borders;
  3. Clean z-order layering (no vertical lines slicing through Cue dots, no overlapping double dots);
  4. Pixel-accurate hover/active pill alignment (no drift onto neighbor controls).
- Never report completion until every local 1:1 Retina crop is visually verified spotless.

## Cursor Style, Kinematics & Pointer Effects Alignment

- **Upstream alignment with `trycua/cua` (MIT)**: Reel's cursor geometry (`cursor_style: "cua"`, default), human-factors kinematics (`internal/cursormotion`, `signature_arc` / `spring_settle` / `magnetic` / `comet_swoop` / `adaptive`), multi-shape semantic cursors (`arrow` / `pointer` / `text`), and pointer visual effects (`Magnet Glow`, `Speed Glow`, `Comet Trail`, `4s Idle Float`) align uniformly with upstream [`trycua/cua`](https://github.com/trycua/cua) (`@trycua/cursor-motion`, MIT License). Retain MIT attribution when syncing or extending upstream cursor algorithms.

## Workspace Boundaries

- Never modify `../mygo`, `../halcyon`, or user iCloud `HealthSync` data.
- Never commit `*.png`, `*.mp4`, `build/`, or `design/shots/` media artifacts into Git.

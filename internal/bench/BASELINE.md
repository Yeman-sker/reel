# Reel Performance Baseline Report

- **Date**: 2026-12-13 (UTC)
- **Hardware**: Apple M4 (10 CPUs, 16 GB RAM), `darwin/arm64`
- **Go**: `go1.27.3`
- **Baseline Commit**: `69a6a3c` (branch `perf/benchmark-suite`)
- **System Load during full run**: `load averages: 11.57 8.52 6.07` (concurrent Stage 1 work active on host; all benchmarks verified real work output via non-black pixel checksums, PCM bounds/envelope checks, and `ffprobe` validation)
- **Machine-readable baseline**: [`bench-baseline.json`](../../bench-baseline.json)

## How to Run & Gate Regressions

```bash
# Run full 6-pipeline benchmark suite and update JSON baseline
./scripts/bench.sh --json bench-baseline.json

# Gate a PR/branch against the saved baseline (>10% median regression fails)
./scripts/bench.sh --compare bench-baseline.json --threshold 10

# Filter a single pipeline + run native Go testing.B microbenchmarks
./scripts/bench.sh --filter compiler --gobench
```

## 6 Core Pipelines — Measured Baseline

| Pipeline | Benchmark | Median | P95 | P99 | Min / Max | B/op | allocs/op | Throughput | Budget |
| :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | :--- |
| **1. Compiler** | `compiler_small_4seg` | `0.016 ms` | `0.021 ms` | `0.029 ms` | `0.014 / 0.031 ms` | `113,912` | `139` | — | — |
| **1. Compiler** | `compiler_showreel_full` (SpeedRamp + BeatGrid + SequenceRef) | `0.161 ms` | `0.335 ms` | `0.365 ms` | `0.151 / 0.369 ms` | `348,026` | `756` | — | — |
| **2. Decode** | `decode_avreader_sequential` (1080p60 H.264 `.mov`) | `0.866 ms` | `1.307 ms` | `2.962 ms` | `0.613 / 5.054 ms` | `8,299,092` | `4` | **`1154.47 fps`** | — |
| **2. Decode** | `decode_avreader_random_miss` (cross-GOP seek) | `37.825 ms` | `54.474 ms` | `63.816 ms` | `24.598 / 66.151 ms` | `8,299,182` | `6` | `26.44 fps` | — |
| **2. Decode** | `decode_avreader_random_hit` (LRU hit) | `0.001 ms` | `0.027 ms` | `0.039 ms` | `0.001 / 0.044 ms` | `8` | `0` | **`909,091 fps`** | — |
| **3. Eval** | `eval_1080p_theme_stage` (cached stage backdrop) | `23.413 ms` | `26.310 ms` | `26.563 ms` | `18.260 / 26.626 ms` | `8,482,971` | `102` | `42.71 fps` | **OVER** (`<16.67ms`) |
| **3. Eval** | `eval_1080p_heic_wallpaper_hit` (`Mac Purple.heic`, cold decode `148.9 ms`) | `19.449 ms` | `22.192 ms` | `22.208 ms` | `17.656 / 22.212 ms` | `8,482,432` | `101` | `51.42 fps` | **OVER** (`<16.67ms`) |
| **3. Eval** | `eval_1080p_full_fx` (Spotlight + Cursor + Ripple + HUD + Callout) | **`199.836 ms`** | **`230.614 ms`** | **`236.526 ms`** | `185.638 / 238.004 ms` | `14,628,996` | `365` | **`5.00 fps`** | **OVER** (`<16.67ms`) |
| **4. Audio** | `audio_mix_60s_2track_duck` (48kHz stereo, 60s) | `24.656 ms` | `26.419 ms` | `26.703 ms` | `23.587 / 26.774 ms` | `46,096,392` (`43.96 MB`) | `3` | **`2433.51 xRT`** | — |
| **4. Audio** | `audio_mix_60s_3track_duck` (48kHz stereo, 60s) | `33.079 ms` | `39.709 ms` | `41.419 ms` | `29.951 / 41.846 ms` | `46,096,406` (`43.96 MB`) | `3` | **`1813.85 xRT`** | — |
| **5. Sink E2E** | `sink_render_1080p60_5s_vt` (300 frames, H.264 VT + 48kHz AAC) | **`34,903.5 ms`** | `36,353.4 ms` | `36,558.6 ms` | `31,935.9 / 36,610.0 ms` | `5.92 GB` | `77,584` | **`8.60 fps` (`0.14 xRT`)** | — |
| **6. Studio UI** | `studio_ui_set_theme` | `2.102 ms` | `18.318 ms` | `39.513 ms` | `0.182 / 45.721 ms` | `327,468` | `788` | — | **OVER** (`<2.00ms`) |
| **6. Studio UI** | `studio_ui_set_aspect` | `3.708 ms` | `25.439 ms` | `30.508 ms` | `0.519 / 31.822 ms` | `1,870,829` | `786` | — | **OVER** (`<2.00ms`) |
| **6. Studio UI** | `studio_ui_set_wallpaper` | `0.757 ms` | `4.367 ms` | `4.974 ms` | `0.343 / 5.147 ms` | `1,194,068` | `753` | — | **OVER** (`<2.00ms`) |
| **6. Studio UI** | `studio_ui_update_override` | `0.336 ms` | `5.362 ms` | `7.353 ms` | `0.203 / 8.142 ms` | `1,763,032` | `734` | — | **OVER** (`<2.00ms`) |
| **6. Studio UI** | `studio_ui_mixed_interactions` | `1.334 ms` | `11.501 ms` | `20.275 ms` | `0.307 / 23.758 ms` | `7,700,565` | `920` | — | **OVER** (`<2.00ms`) |

### E2E 5s 1080p60 Export Stage Breakdown (`sink_render_1080p60_5s_vt`)

- **Eval (Kage + CPU compositing)**: `32,772.5 ms` (**95.4%**)
- **Encode (VideoToolbox H.264 + AAC mux)**: `1,057.4 ms` (**3.1%**)
- **Decode (AVAssetReader sequential)**: `411.4 ms` (**1.2%**)
- **Audio (decode + 48kHz mix + WAV)**: `115.0 ms` (**0.3%**)

## Top 3 Real Bottlenecks & Optimization Roadmap

1. **P0 — `eval.Evaluator` Spotlight Kage Shader & Single-Threaded Export (`95.4%` of E2E export, `199.8 ms/frame` full FX)**
   - **Evidence**: Adding Spotlight + Cursor + Ripple + Callout jumps single-frame eval from `23.4 ms` to **`199.8 ms` (+176 ms/frame, 12x over the 16.67 ms 60fps budget)**. End-to-end 5s export runs at `8.60 fps` (`0.14 xRT`) because `internal/eval/eval.go:drawSpotlightOverlay` executes `spotlightShader.Draw` on a CPU-rasterized `ui.Canvas` every frame, and `sink.RenderMP4` defaults to `Workers: 1` (leaving 9 of 10 M4 cores idle).
   - **Optimization**:
     1. Replace or cache `drawSpotlightOverlay`: during camera hold (`weight == 1.0`), `(cx, cy, hw, hh, dimAlpha)` is constant across dozens of frames — caching the spotlight bitmap or replacing the per-pixel Kage SDF with a fast Go/SIMD separable mask or quarter-res canvas cuts ~150–170 ms/frame immediately.
     2. Default `sink.RenderOptions.Workers` to `min(runtime.NumCPU(), 6)` (with per-worker/pooled `Evaluator` or parallel frame eval) — since VideoToolbox Encode (`3.1%`) and AVAssetReader Decode (`1.2%`) are 20–80x faster than Eval, parallelizing Eval yields a near-linear **4–6x E2E speedup**.
     3. Reuse/pool the `8.29 MB` RGBA frame buffers in `eval.EvalFrame` and `mediadecode.avReaderSource` (currently allocating `5.92 GB` across 300 frames).

2. **P1 — Studio UI Main-Thread Tail Spikes (`P95 = 4.4–25.4 ms`, `P99 = 5.0–39.5 ms`, violating `< 2 ms` budget)**
   - **Evidence**: While `studio_ui_update_override` median is `0.336 ms`, P95/P99 spikes to `5.4–39.5 ms` with `1.2–7.7 MB/op`.
   - **Root Cause (`internal/studio/controller.go:206-233`)**: Every `SetTheme` / `SetAspect` / `SetWallpaper` / `UpdateOverride` calls `recompileLocked()`, which (a) omits preloaded `Takes` so `compiler.Compile` re-reads `manifest.json` & `events.jsonl` from disk on every slider tick, and (b) unconditionally spawns `go c.refreshAudioMixAsync(...)` which launches `ffmpeg` + allocates ~10 MB PCM + contends on `c.mu.Lock()` and GC even when audio tracks did not change.
   - **Optimization**: Cache loaded `take.Bundle`s on `Controller` (invalidated by mtime/path) and only trigger `refreshAudioMixAsync` when an audio-affecting fingerprint (audio tracks, timeline duration, or theme audio gain/duck config) actually changes. Expected result: P99 drops cleanly below `< 0.5 ms`.

3. **P2 — `AVAssetReader` Random-Access Seek Miss Latency (`37.8 ms` median, `54.5 ms` P95, `26.4 fps`)**
   - **Evidence**: Sequential decode is blazingly fast (`0.866 ms`, `1,154 fps`), and LRU hit is instant (`0.001 ms`), but cross-GOP random seek misses cost `37.8–63.8 ms` plus `8.3 MB` allocation per miss.
   - **Optimization**: During timeline scrubbing in Studio, coalesce/debounce seek requests to the latest playhead frame, pre-warm adjacent GOP keyframes asynchronously, and use a half-res proxy or pooled `[]byte` slab for the 32-frame LRU cache to cut GC pressure.

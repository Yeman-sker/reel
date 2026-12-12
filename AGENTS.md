# Reel Repository Rules

## Multimodal 60fps Video Verification (Mandatory)

- **Never rely solely on static screenshots** for UI animations, micro-interactions, sliders, springs, Kubai hover icons, timeline scrubbing, or video rendering changes — static frames hide click latency, spring overshoot, frame drops, and hover flicker.
- **Always record a real 60fps `.mp4` verification video** (e.g. via `reel-studio --project <proj> --verify-video <out.mp4>` using background `ScreenCaptureKit`, without stealing user focus) and **watch the `.mp4` directly with `read_file`** to audit:
  1. 0ms click-to-slide responsiveness and smooth 60fps spring settling;
  2. Kubai icon hover physics and magnetic hover pill continuity (zero flicker);
  3. Bipolar slider fill, track breathing, and magnetic detent snap;
  4. Elastic playhead glide, live timecode badge alignment, and Cue pearl dragging.
- If any frame drop, flicker, clipping, or awkward transition is spotted in the video, **fix it immediately and re-record + re-watch the video** until clean before shipping.

## Workspace Boundaries

- Never modify `../mygo`, `../halcyon`, or user iCloud `HealthSync` data.
- Never commit `*.png`, `*.mp4`, `build/`, or `design/shots/` media artifacts into Git.

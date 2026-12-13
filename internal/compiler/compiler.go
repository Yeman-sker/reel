package compiler

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

type CompileInput struct {
	Project *authoring.Project
	BaseDir string
	Takes   map[string]*take.Bundle
}

type CompileResult struct {
	Timeline    *renderir.Timeline    `json:"timeline"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type resolvedNode struct {
	node    authoring.Node
	startMs int64
	endMs   int64
}

func Compile(ctx context.Context, in CompileInput) (*CompileResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Project == nil {
		return nil, fmt.Errorf("compiler: nil project")
	}
	if err := in.Project.Validate(); err != nil {
		return nil, err
	}

	diags := make([]renderir.Diagnostic, 0)

	// Load themes
	themeID := in.Project.Theme
	if themeID == "" {
		themeID = theme.DefaultID
	}
	pack, ok := theme.Get(themeID)
	if !ok {
		diags = append(diags, renderir.Diagnostic{
			Severity: renderir.SeverityWarning,
			Code:     "UNKNOWN_THEME",
			Message:  fmt.Sprintf("unknown theme %q; falling back to %q", themeID, theme.DefaultID),
		})
		pack = theme.MustGet(theme.DefaultID)
		themeID = pack.ID
	}

	// Load referenced Take Bundles
	takes := make(map[string]*take.Bundle, len(in.Project.Takes)+len(in.Takes))
	for k, v := range in.Takes {
		takes[k] = v
	}
	for alias, relPath := range in.Project.Takes {
		if _, exists := takes[alias]; exists {
			continue
		}
		p := relPath
		if !filepath.IsAbs(p) && in.BaseDir != "" {
			p = filepath.Join(in.BaseDir, p)
		}
		b, err := take.Load(p)
		if err != nil {
			return nil, fmt.Errorf("compiler: load take %q (%s): %w", alias, p, err)
		}
		takes[alias] = b
	}

	w, h, fpsNum, fpsDen := in.Project.Output.Resolved()
	fps := renderir.Rational{Num: fpsNum, Den: fpsDen}
	safeArea := renderir.Rect{
		X: float64(w) * pack.Stage.SafeMarginX,
		Y: float64(h) * pack.Stage.SafeMarginY,
		W: float64(w) * (1 - 2*pack.Stage.SafeMarginX),
		H: float64(h) * (1 - 2*pack.Stage.SafeMarginY),
	}

	// Pass 1: Anchor Resolution (flattens recursive Sequence & external SequenceRef nodes)
	visited := make(map[string]bool)
	flatNodes, err := expandNodes(in.Project.Composition, in.BaseDir, takes, visited, &diags, "")
	if err != nil {
		return nil, err
	}
	grid := buildBeatGrid(in.Project)
	env := anchorEnv{
		bpm:        grid.bpm,
		allTakes:   takes,
		nodeBounds: make(map[string][2]int64),
	}

	var clips []renderir.Clip
	var transitions []renderir.TransitionClip
	var clickSFXMix []renderir.AudioClip
	var pendingTransition *authoring.Node

	for _, node := range flatNodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if node.Kind == authoring.NodeTransition {
			nCopy := node
			pendingTransition = &nCopy
			continue
		}

		var curTake *take.Bundle
		if node.Kind == authoring.NodeSegment {
			b, exists := takes[node.Segment.Take]
			if !exists {
				return nil, fmt.Errorf("compiler: segment %q references unknown take %q", node.ID, node.Segment.Take)
			}
			curTake = b
		}
		env.take = curTake

		var startMs int64
		if node.Start != "" {
			resolved, miss, err := resolveTimeExpr(node.Start, env)
			if err != nil {
				return nil, fmt.Errorf("compiler: node %q start %q: %w", node.ID, node.Start, err)
			}
			if miss != "" {
				diags = append(diags, renderir.Diagnostic{
					Severity: renderir.SeverityWarning,
					Code:     "MISSING_MARKER",
					NodeID:   node.ID,
					Message:  fmt.Sprintf("marker %q not found while resolving start %q; defaulted to 0ms", miss, node.Start),
				})
			}
			startMs = resolved
		} else if env.hasPrev {
			startMs = env.prevEndMs
			if pendingTransition != nil {
				dur := pendingTransition.Transition.DurationMs
				if dur <= 0 {
					dur = pack.Motion.DefaultTransitionMs
				}
				if dur > 0 && startMs >= dur {
					startMs -= dur
				}
			}
		}

		// Optional BeatGrid cut snapping for segments & transitions
		if (grid.snapCuts || node.SnapToBeat) && env.hasPrev && startMs > 0 {
			minAllowed := env.prevStartMs + 200
			if snapped, changed := grid.snap(startMs, minAllowed); changed {
				startMs = snapped
			}
		}

		// Compute segment duration (integrating SpeedRamps if present)
		var speedSegs []renderir.SpeedSegment
		var durMs int64
		if node.Kind == authoring.NodeSegment && node.Segment != nil && len(node.Segment.SpeedRamps) > 0 {
			srcEnd := node.Segment.OutMs
			if srcEnd <= node.Segment.InMs {
				if curTake != nil && curTake.Manifest.Source.DurationMs > node.Segment.InMs {
					srcEnd = curTake.Manifest.Source.DurationMs
				} else if node.DurationMs > 0 {
					srcEnd = node.Segment.InMs + node.DurationMs
				} else {
					srcEnd = node.Segment.InMs + 2500
				}
			}
			rate := node.Segment.PlaybackRate
			if rate <= 0 {
				rate = 1.0
			}
			speedSegs, durMs = compileSpeedRamp(node.Segment.InMs, srcEnd, rate, node.Segment.SpeedRamps)
			if durMs <= 0 {
				durMs = resolveNodeDurationMs(node, curTake)
			}
		} else {
			durMs = resolveNodeDurationMs(node, curTake)
		}
		endMs := startMs + durMs

		if startMs < 0 {
			diags = append(diags, renderir.Diagnostic{
				Severity: renderir.SeverityWarning,
				Code:     "OUT_OF_BOUNDS_SLICE",
				NodeID:   node.ID,
				Message:  fmt.Sprintf("node %q resolved start %dms < 0; clamped to 0ms", node.ID, startMs),
			})
			startMs = 0
			if endMs <= startMs {
				endMs = startMs + max(durMs, 500)
			}
		}

		startFrame := fps.MsToFrame(startMs)
		endFrame := fps.MsToFrame(endMs)
		if endFrame <= startFrame {
			endFrame = startFrame + 1
			diags = append(diags, renderir.Diagnostic{
				Severity: renderir.SeverityWarning,
				Code:     "OUT_OF_BOUNDS_SLICE",
				NodeID:   node.ID,
				Message:  fmt.Sprintf("node %q collapsed to <=0 frames; expanded to 1 frame", node.ID),
			})
		}

		var clip renderir.Clip
		clip.ID = node.ID
		clip.StartFrame = startFrame
		clip.EndFrame = endFrame

		switch node.Kind {
		case authoring.NodeTitleCard:
			clip.Kind = renderir.ClipTitleCard
			clip.TitleCard = &renderir.TitleCardClip{
				Eyebrow:  node.TitleCard.Eyebrow,
				Title:    node.TitleCard.Title,
				Subtitle: node.TitleCard.Subtitle,
				Footer:   node.TitleCard.Footer,
			}

		case authoring.NodeSegment:
			clip.Kind = renderir.ClipSegment
			rate := node.Segment.PlaybackRate
			if rate <= 0 {
				rate = 1.0
			}
			if curTake.Manifest.Source.Kind == take.SourceVideo && curTake.Manifest.Source.DurationMs > 0 {
				reqEnd := node.Segment.InMs + int64(float64(durMs)*rate)
				if reqEnd > curTake.Manifest.Source.DurationMs+50 {
					diags = append(diags, renderir.Diagnostic{
						Severity: renderir.SeverityWarning,
						Code:     "OUT_OF_BOUNDS_SLICE",
						NodeID:   node.ID,
						Message:  fmt.Sprintf("segment %q requests media up to %dms but take %q duration is %dms", node.ID, reqEnd, curTake.Manifest.ID, curTake.Manifest.Source.DurationMs),
					})
				}
			}

			// Pass 2: Camera & Layout Solver
			frameRect := fitRect(curTake.Manifest.Source.Width, curTake.Manifest.Source.Height, safeArea)
			accentColor := ""
			if resolveBoolFlag(node.Segment.UseProductAccent, in.Project.UseProductAccent, true) &&
				curTake.Manifest.Product != nil && curTake.Manifest.Product.AccentColor != "" {
				accentColor = curTake.Manifest.Product.AccentColor
			}
			cursorStyle := strings.ToLower(strings.TrimSpace(node.Segment.CursorStyle))
			if cursorStyle == "" {
				cursorStyle = strings.ToLower(strings.TrimSpace(in.Project.CursorStyle))
			}
			switch cursorStyle {
			case "cua", "figma", "macos":
			default:
				cursorStyle = "cua"
			}
			cursorColor := strings.TrimSpace(node.Segment.CursorColor)
			if cursorColor == "" {
				cursorColor = strings.TrimSpace(in.Project.CursorColor)
			}
			if cursorColor == "" && (cursorStyle == "cua" || cursorStyle == "figma") && accentColor != "" {
				cursorColor = accentColor
			}
			cursorLabel := strings.TrimSpace(node.Segment.CursorLabel)
			if cursorLabel == "" {
				cursorLabel = strings.TrimSpace(in.Project.CursorLabel)
			}
			cursorMotion := strings.ToLower(strings.TrimSpace(node.Segment.CursorMotion))
			if cursorMotion == "" {
				cursorMotion = strings.ToLower(strings.TrimSpace(in.Project.CursorMotion))
			}
			switch cursorMotion {
			case "signature_arc", "spring_settle", "magnetic", "comet_swoop", "adaptive":
			default:
				cursorMotion = "signature_arc"
			}
			defaultTrail := cursorMotion == "comet_swoop"
			cursorTrail := resolveBoolFlag(node.Segment.CursorTrail, in.Project.CursorTrail, defaultTrail)
			cursorHeading := strings.ToLower(strings.TrimSpace(node.Segment.CursorHeading))
			if cursorHeading == "" {
				cursorHeading = strings.ToLower(strings.TrimSpace(in.Project.CursorHeading))
			}
			if cursorHeading != "fixed" {
				cursorHeading = "bank"
			}
			cursorAutoShape := resolveBoolFlag(node.Segment.CursorAutoShape, in.Project.CursorAutoShape, true)
			cursorActionBadge := resolveBoolFlag(node.Segment.CursorActionBadge, in.Project.CursorActionBadge, false)
			clickStyle := strings.ToLower(strings.TrimSpace(node.Segment.ClickStyle))
			if clickStyle == "" {
				clickStyle = strings.ToLower(strings.TrimSpace(in.Project.ClickStyle))
			}
			switch clickStyle {
			case "shutter", "detent", "pulse", "ripple":
			default:
				clickStyle = "shutter"
			}

			segClip := &renderir.SegmentClip{
				TakeID:            curTake.Manifest.ID,
				TakeDir:           curTake.Dir,
				SourcePath:        curTake.MediaPath(),
				SourceKind:        curTake.Manifest.Source.Kind,
				SourceWidth:       curTake.Manifest.Source.Width,
				SourceHeight:      curTake.Manifest.Source.Height,
				SourceInMs:        node.Segment.InMs,
				PlaybackRate:      rate,
				SpeedSegments:     speedSegs,
				AccentColor:       accentColor,
				FrameRect:         frameRect,
				CornerRadius:      pack.Frame.CornerRadius,
				Scale:             1.0,
				PerspectiveTilt:   resolveBoolFlag(node.Segment.PerspectiveTilt, in.Project.PerspectiveTilt, false),
				CursorStyle:       cursorStyle,
				CursorColor:       cursorColor,
				CursorLabel:       cursorLabel,
				CursorMotion:      cursorMotion,
				CursorTrail:       cursorTrail,
				CursorHeading:     cursorHeading,
				CursorAutoShape:   cursorAutoShape,
				CursorActionBadge: cursorActionBadge,
				ClickStyle:        clickStyle,
			}

			// Compile Telemetry -> Visuals (smoothed cursor, click ripples, keystroke HUD)
			compileTelemetryVisuals(
				curTake,
				segClip,
				startFrame,
				endFrame,
				fps,
				resolveBoolFlag(node.Segment.ShowCursor, in.Project.ShowCursor, true),
				resolveBoolFlag(node.Segment.ShowRipples, in.Project.ShowRipples, true),
				resolveBoolFlag(node.Segment.ShowKeystrokes, in.Project.ShowKeystrokes, true),
			)

			// Optional 18ms synthesized tactile micro-click SFX (role="sfx", never ducks BGM)
			if resolveBoolFlag(node.Segment.ClickSFX, in.Project.ClickSFX, false) {
				sfxFrames := max(fps.MsToFrame(24), 2)
				for idx, rip := range segClip.ClickRipples {
					clickSFXMix = append(clickSFXMix, renderir.AudioClip{
						ID:         fmt.Sprintf("sfx-click-%s-%d", node.ID, idx+1),
						Path:       "builtin://click-sfx",
						Role:       "sfx",
						StartFrame: rip.Frame,
						EndFrame:   min(rip.Frame+sfxFrames, endFrame),
						GainDB:     0,
					})
				}
			}

			// Solve Continuous Camera Path (takes precedence when present; never snaps back to 1.0x)
			if len(node.Segment.CameraPath) > 0 {
				type resolvedPose struct {
					idx     int
					id      string
					atMs    int64
					transMs int64
					holdMs  int64
					zoom    float64
					cx, cy  float64
					rect    take.NormalizedRect
					src     renderir.FocusSource
					spot    float64
					ease    string
				}
				poses := make([]resolvedPose, 0, len(node.Segment.CameraPath))
				for idx, pose := range node.Segment.CameraPath {
					poseID := pose.ID
					if poseID == "" {
						poseID = fmt.Sprintf("%s.pose.%d", node.ID, idx)
					}
					poseAtMs, miss, err := resolveTimeExpr(pose.At, anchorEnv{
						bpm:      in.Project.BPM,
						take:     curTake,
						allTakes: takes,
					})
					if err != nil {
						return nil, fmt.Errorf("compiler: camera_path pose %q at %q: %w", poseID, pose.At, err)
					}
					if miss != "" {
						diags = append(diags, renderir.Diagnostic{
							Severity: renderir.SeverityWarning,
							Code:     "MISSING_MARKER",
							NodeID:   poseID,
							Message:  fmt.Sprintf("marker %q not found in camera_path pose %q", miss, poseID),
						})
					}
					if pose.At == "" && pose.MarkerID != "" {
						if mk, ok := curTake.FindMarker(pose.MarkerID); ok {
							poseAtMs = mk.TMs - node.Segment.InMs
						}
					}
					if poseAtMs < 0 {
						poseAtMs = 0
					}

					transMs := pose.TransitionMs
					if transMs < 0 {
						transMs = 0
					}
					if pose.TransitionMs == 0 && !(idx == 0 && poseAtMs == 0) {
						transMs = 800
					}
					holdMs := pose.HoldMs
					if holdMs < 0 {
						holdMs = 0
					}

					rect := take.NormalizedRect{X: 0, Y: 0, W: 1, H: 1}
					src := renderir.FocusFullViewport
					if pose.FocusRect != nil || pose.TargetUI != "" || pose.MarkerID != "" {
						rect, src = solveFocus(authoring.CameraCue{
							FocusRect: pose.FocusRect,
							TargetUI:  pose.TargetUI,
							MarkerID:  pose.MarkerID,
						}, curTake, node.Segment.InMs+poseAtMs, &diags, poseID)
					}
					cx, cy := rect.Center()
					if pose.Center != nil {
						cx = clamp01(pose.Center.X)
						cy = clamp01(pose.Center.Y)
					}
					zoom := pose.Zoom
					if zoom < 1.0 {
						if zoom <= 0 && src != renderir.FocusFullViewport {
							zoom = defaultZoomForFocus(rect, src)
						} else {
							zoom = 1.0
						}
					}
					spot := clamp01(pose.Spotlight)
					ease := strings.ToLower(strings.TrimSpace(pose.Ease))
					if ease == "" {
						ease = "min_jerk"
					}
					poses = append(poses, resolvedPose{
						idx:     idx,
						id:      poseID,
						atMs:    poseAtMs,
						transMs: transMs,
						holdMs:  holdMs,
						zoom:    zoom,
						cx:      cx,
						cy:      cy,
						rect:    rect,
						src:     src,
						spot:    spot,
						ease:    ease,
					})
				}
				sort.SliceStable(poses, func(i, j int) bool { return poses[i].atMs < poses[j].atMs })

				prevHoldEnd := startFrame
				for i, p := range poses {
					absPeak := startFrame + fps.MsToFrame(p.atMs)
					if absPeak > endFrame {
						absPeak = endFrame
					}
					if absPeak < prevHoldEnd {
						absPeak = prevHoldEnd
					}
					absStart := absPeak - fps.MsToFrame(p.transMs)
					if i == 0 && p.atMs == 0 && p.transMs == 0 {
						absStart = startFrame
					}
					if absStart < prevHoldEnd {
						absStart = prevHoldEnd
					}
					if absStart > absPeak {
						absStart = absPeak
					}
					absHoldEnd := absPeak + fps.MsToFrame(p.holdMs)
					if absHoldEnd > endFrame {
						absHoldEnd = endFrame
					}
					if absHoldEnd < absPeak {
						absHoldEnd = absPeak
					}
					prevHoldEnd = absHoldEnd

					segClip.CameraTrack = append(segClip.CameraTrack, renderir.CameraKeyframe{
						ID:          p.id,
						StartFrame:  absStart,
						PeakFrame:   absPeak,
						HoldEnd:     absHoldEnd,
						EndFrame:    absHoldEnd,
						FocusRect:   p.rect,
						FocusSource: p.src,
						Zoom:        p.zoom,
						Spotlight:   p.spot,
						Continuous:  true,
						CenterX:     p.cx,
						CenterY:     p.cy,
						Ease:        p.ease,
					})
				}
			} else {
				// Solve legacy Camera Cues
				for idx, cue := range node.Segment.Camera {
					cueID := cue.ID
					if cueID == "" {
						cueID = fmt.Sprintf("%s.cam.%d", node.ID, idx)
					}
					cueAtMs, miss, err := resolveTimeExpr(cue.At, anchorEnv{
						bpm:      in.Project.BPM,
						take:     curTake,
						allTakes: takes,
					})
					if err != nil {
						return nil, fmt.Errorf("compiler: camera cue %q at %q: %w", cueID, cue.At, err)
					}
					if miss != "" {
						diags = append(diags, renderir.Diagnostic{
							Severity: renderir.SeverityWarning,
							Code:     "MISSING_MARKER",
							NodeID:   cueID,
							Message:  fmt.Sprintf("marker %q not found in camera cue %q", miss, cueID),
						})
					}

					// If cue references a marker and At was empty, snap to marker time.
					if cue.At == "" && cue.MarkerID != "" {
						if mk, ok := curTake.FindMarker(cue.MarkerID); ok {
							cueAtMs = mk.TMs - node.Segment.InMs
						} else {
							diags = append(diags, renderir.Diagnostic{
								Severity: renderir.SeverityWarning,
								Code:     "MISSING_MARKER",
								NodeID:   cueID,
								Message:  fmt.Sprintf("marker_id %q not found in take %q", cue.MarkerID, curTake.Manifest.ID),
							})
						}
					}

					cueDurMs := cue.DurationMs
					if cueDurMs <= 0 {
						cueDurMs = 1400
					}
					holdMs := cue.HoldMs
					if holdMs <= 0 {
						holdMs = cueDurMs / 2
					}
					rampInMs := max((cueDurMs-holdMs)/2, 200)
					if rampInMs*2 > cueDurMs {
						rampInMs = cueDurMs / 2
						holdMs = 0
					}

					focusRect, focusSource := solveFocus(cue, curTake, node.Segment.InMs+cueAtMs, &diags, cueID)
					zoom := cue.Zoom
					if zoom <= 0 {
						zoom = defaultZoomForFocus(focusRect, focusSource)
					}
					spotlight := cue.Spotlight
					if spotlight < 0 {
						spotlight = 0
					}
					if spotlight > 1 {
						spotlight = 1
					}

					absStart := startFrame + fps.MsToFrame(cueAtMs)
					absPeak := absStart + fps.MsToFrame(rampInMs)
					absHoldEnd := absPeak + fps.MsToFrame(holdMs)
					absEnd := absStart + fps.MsToFrame(cueDurMs)
					if absEnd > endFrame {
						absEnd = endFrame
					}
					if absHoldEnd > absEnd {
						absHoldEnd = absEnd
					}
					if absPeak > absHoldEnd {
						absPeak = absHoldEnd
					}

					segClip.CameraTrack = append(segClip.CameraTrack, renderir.CameraKeyframe{
						ID:          cueID,
						StartFrame:  absStart,
						PeakFrame:   absPeak,
						HoldEnd:     absHoldEnd,
						EndFrame:    absEnd,
						FocusRect:   focusRect,
						FocusSource: focusSource,
						Zoom:        zoom,
						Spotlight:   spotlight,
					})
				}
			}

			// Solve Callouts
			for idx, co := range node.Segment.Callouts {
				coID := co.ID
				if coID == "" {
					coID = fmt.Sprintf("%s.callout.%d", node.ID, idx)
				}
				coAtMs, miss, err := resolveTimeExpr(co.At, anchorEnv{
					bpm:      in.Project.BPM,
					take:     curTake,
					allTakes: takes,
				})
				if err != nil {
					return nil, fmt.Errorf("compiler: callout %q at %q: %w", coID, co.At, err)
				}
				if miss != "" {
					diags = append(diags, renderir.Diagnostic{
						Severity: renderir.SeverityWarning,
						Code:     "MISSING_MARKER",
						NodeID:   coID,
						Message:  fmt.Sprintf("marker %q not found in callout %q", miss, coID),
					})
				}
				coDurMs := co.DurationMs
				if coDurMs <= 0 {
					coDurMs = 1600
				}
				pos := co.Position
				if pos == "" {
					pos = "bottom"
				}
				coStart := startFrame + fps.MsToFrame(coAtMs)
				coEnd := coStart + fps.MsToFrame(coDurMs)
				if coEnd > endFrame {
					coEnd = endFrame
				}
				if coEnd > coStart {
					segClip.Callouts = append(segClip.Callouts, renderir.CalloutClip{
						ID:         coID,
						StartFrame: coStart,
						EndFrame:   coEnd,
						Title:      co.Title,
						Subtitle:   co.Subtitle,
						Position:   pos,
					})
				}
			}

			clip.Segment = segClip
		}

		// Attach pending transition between previous clip and this clip
		if pendingTransition != nil && len(clips) > 0 {
			prevClip := clips[len(clips)-1]
			durMs := pendingTransition.Transition.DurationMs
			if durMs <= 0 {
				durMs = pack.Motion.DefaultTransitionMs
			}
			tFrames := max(fps.MsToFrame(durMs), 1)
			tStart := clip.StartFrame
			tEnd := tStart + tFrames
			if tEnd > prevClip.EndFrame {
				// Ensure overlap for crossfade by clamping to clip overlap if available
				if prevClip.EndFrame > clip.StartFrame {
					tEnd = prevClip.EndFrame
				}
			}
			style := string(pendingTransition.Transition.Style)
			if style == "" {
				style = string(authoring.TransitionCrossfade)
			}
			transitions = append(transitions, renderir.TransitionClip{
				ID:         pendingTransition.ID,
				Style:      style,
				StartFrame: tStart,
				EndFrame:   tEnd,
				FromClipID: prevClip.ID,
				ToClipID:   clip.ID,
			})
			pendingTransition = nil
		}

		clips = append(clips, clip)
		env.prevStartMs = startMs
		env.prevEndMs = endMs
		env.hasPrev = true
		env.nodeBounds[node.ID] = [2]int64{startMs, endMs}
	}

	// Pass 3: Override Patch Pass
	clips, diags = applyOverrides(clips, in.Project.Overrides, fps, safeArea, diags)

	// Compute total duration
	totalFrames := 0
	for _, c := range clips {
		if c.EndFrame > totalFrames {
			totalFrames = c.EndFrame
		}
	}

	// Resolve global audio tracks
	var audioMix []renderir.AudioClip
	for _, tr := range in.Project.AudioTracks {
		startMs, _, err := resolveTimeExpr(tr.Start, env)
		if err != nil {
			return nil, fmt.Errorf("compiler: audio track %q start %q: %w", tr.ID, tr.Start, err)
		}
		p := tr.Path
		if !filepath.IsAbs(p) && in.BaseDir != "" {
			p = filepath.Join(in.BaseDir, p)
		}
		sf := fps.MsToFrame(startMs)
		ef := totalFrames
		if tr.DurationMs > 0 {
			ef = sf + fps.MsToFrame(tr.DurationMs)
		}
		role := tr.Role
		if role == "" {
			role = "bgm"
		}
		audioMix = append(audioMix, renderir.AudioClip{
			ID:         tr.ID,
			Path:       p,
			Role:       role,
			StartFrame: sf,
			EndFrame:   ef,
			GainDB:     tr.GainDB,
			FadeInMs:   tr.FadeInMs,
			FadeOutMs:  tr.FadeOutMs,
			Loop:       tr.Loop,
		})
	}
	audioMix = append(audioMix, clickSFXMix...)

	wallpaper := strings.TrimSpace(in.Project.Wallpaper)
	if wallpaper != "" && !filepath.IsAbs(wallpaper) && in.BaseDir != "" {
		wallpaper = filepath.Join(in.BaseDir, wallpaper)
	}

	tl := &renderir.Timeline{
		ProjectID:   in.Project.ID,
		Title:       in.Project.Title,
		ThemeID:     themeID,
		Wallpaper:   wallpaper,
		Width:       w,
		Height:      h,
		FPS:         fps,
		TotalFrames: totalFrames,
		DurationMs:  fps.FrameToMs(totalFrames),
		SafeArea:    safeArea,
		Clips:       clips,
		Transitions: transitions,
		AudioMix:    audioMix,
	}
	tl.SemanticSamples = buildSemanticSamples(tl)

	return &CompileResult{
		Timeline:    tl,
		Diagnostics: diags,
	}, nil
}

func flattenNodes(nodes []authoring.Node) []authoring.Node {
	var out []authoring.Node
	for _, n := range nodes {
		if n.Kind == authoring.NodeSequence && n.Sequence != nil {
			out = append(out, flattenNodes(n.Sequence.Children)...)
			continue
		}
		out = append(out, n)
	}
	return out
}

func resolveNodeDurationMs(node authoring.Node, b *take.Bundle) int64 {
	if node.DurationMs > 0 {
		return node.DurationMs
	}
	switch node.Kind {
	case authoring.NodeTitleCard:
		return 1800
	case authoring.NodeSegment:
		if node.Segment.OutMs > node.Segment.InMs {
			return node.Segment.OutMs - node.Segment.InMs
		}
		if b != nil && b.Manifest.Source.DurationMs > 0 {
			rem := b.Manifest.Source.DurationMs - node.Segment.InMs
			if rem > 0 {
				return rem
			}
		}
		return 2500
	default:
		return 500
	}
}

func fitRect(srcW, srcH int, safe renderir.Rect) renderir.Rect {
	if srcW <= 0 || srcH <= 0 {
		return safe
	}
	srcAspect := float64(srcW) / float64(srcH)
	safeAspect := safe.W / safe.H
	var w, h float64
	if srcAspect > safeAspect {
		w = safe.W
		h = w / srcAspect
	} else {
		h = safe.H
		w = h * srcAspect
	}
	return renderir.Rect{
		X: safe.X + (safe.W-w)/2,
		Y: safe.Y + (safe.H-h)/2,
		W: w,
		H: h,
	}
}

// solveFocus strictly enforces: explicit_rect > ui_bounds > cursor_cluster > full_viewport.
func solveFocus(cue authoring.CameraCue, b *take.Bundle, sourceTimeMs int64, diags *[]renderir.Diagnostic, cueID string) (take.NormalizedRect, renderir.FocusSource) {
	// 1. explicit_rect
	if cue.FocusRect != nil {
		if cue.FocusRect.Valid() {
			return cue.FocusRect.Clamp(), renderir.FocusExplicitRect
		}
		*diags = append(*diags, renderir.Diagnostic{
			Severity: renderir.SeverityWarning,
			Code:     "INVALID_FOCUS_RECT",
			NodeID:   cueID,
			Message:  fmt.Sprintf("explicit focus_rect %+v invalid; falling back", *cue.FocusRect),
		})
	}

	// 2. ui_bounds (explicit target_ui in ui_bounds.json -> marker ui_bounds -> nearest event ui_bounds within ±750ms)
	if b != nil {
		if cue.TargetUI != "" {
			if el, ok := b.FindUIBound(cue.TargetUI); ok && el.Bounds.Valid() {
				return el.Bounds.Clamp(), renderir.FocusUIBounds
			}
			*diags = append(*diags, renderir.Diagnostic{
				Severity: renderir.SeverityWarning,
				Code:     "MISSING_UI_BOUND",
				NodeID:   cueID,
				Message:  fmt.Sprintf("target_ui %q not found in take %q telemetry/ui_bounds.json", cue.TargetUI, b.Manifest.ID),
			})
		}
		if cue.MarkerID != "" {
			if mk, ok := b.FindMarker(cue.MarkerID); ok && mk.UIBounds != nil && mk.UIBounds.Valid() {
				return mk.UIBounds.Clamp(), renderir.FocusUIBounds
			}
		}
		var bestDist int64 = math.MaxInt64
		var bestBounds *take.NormalizedRect
		for i := range b.Events {
			ev := &b.Events[i]
			if ev.UIBounds == nil || !ev.UIBounds.Valid() {
				continue
			}
			d := abs64(ev.TMs - sourceTimeMs)
			if d <= 750 && d < bestDist {
				bestDist = d
				bestBounds = ev.UIBounds
			}
		}
		if bestBounds != nil {
			return bestBounds.Clamp(), renderir.FocusUIBounds
		}

		// 3. cursor_cluster (events within ±600ms of sourceTimeMs)
		var xs, ys []float64
		for _, ev := range b.Events {
			if abs64(ev.TMs-sourceTimeMs) <= 600 && (ev.Kind == take.EventClick || ev.Kind == take.EventMove) {
				xs = append(xs, ev.X)
				ys = append(ys, ev.Y)
			}
		}
		if len(xs) > 0 {
			minX, maxX := xs[0], xs[0]
			minY, maxY := ys[0], ys[0]
			for i := 1; i < len(xs); i++ {
				if xs[i] < minX {
					minX = xs[i]
				}
				if xs[i] > maxX {
					maxX = xs[i]
				}
				if ys[i] < minY {
					minY = ys[i]
				}
				if ys[i] > maxY {
					maxY = ys[i]
				}
			}
			padX, padY := 0.14, 0.14
			r := take.NormalizedRect{
				X: minX - padX,
				Y: minY - padY,
				W: (maxX - minX) + 2*padX,
				H: (maxY - minY) + 2*padY,
			}.Clamp()
			if r.Valid() {
				return r, renderir.FocusCursorCluster
			}
		}
	}

	// 4. full_viewport
	return take.NormalizedRect{X: 0, Y: 0, W: 1, H: 1}, renderir.FocusFullViewport
}

func defaultZoomForFocus(r take.NormalizedRect, src renderir.FocusSource) float64 {
	if src == renderir.FocusFullViewport {
		return 1.0
	}
	span := math.Max(r.W, r.H)
	if span <= 0 {
		return 1.35
	}
	z := 0.72 / span
	if z < 1.18 {
		z = 1.18
	}
	if z > 2.1 {
		z = 2.1
	}
	return math.Round(z*100) / 100
}

func applyOverrides(clips []renderir.Clip, overrides map[string]authoring.NodeOverride, fps renderir.Rational, safe renderir.Rect, diags []renderir.Diagnostic) ([]renderir.Clip, []renderir.Diagnostic) {
	if len(overrides) == 0 {
		return clips, diags
	}
	matched := make(map[string]bool, len(overrides))
	out := make([]renderir.Clip, 0, len(clips))

	for _, c := range clips {
		if ov, ok := overrides[c.ID]; ok {
			matched[c.ID] = true
			if ov.Disabled != nil && *ov.Disabled {
				continue
			}
			if ov.StartDeltaMs != nil {
				c.StartFrame += fps.MsToFrame(*ov.StartDeltaMs)
				if c.StartFrame < 0 {
					c.StartFrame = 0
					diags = append(diags, renderir.Diagnostic{
						Severity: renderir.SeverityWarning,
						Code:     "OUT_OF_BOUNDS_SLICE",
						NodeID:   c.ID,
						Message:  "override start_delta_ms pushed clip before frame 0; clamped to 0",
					})
				}
			}
			if ov.EndDeltaMs != nil {
				c.EndFrame += fps.MsToFrame(*ov.EndDeltaMs)
				if c.EndFrame <= c.StartFrame {
					c.EndFrame = c.StartFrame + 1
					diags = append(diags, renderir.Diagnostic{
						Severity: renderir.SeverityWarning,
						Code:     "OUT_OF_BOUNDS_SLICE",
						NodeID:   c.ID,
						Message:  "override end_delta_ms collapsed clip; clamped to 1 frame",
					})
				}
			}
			if c.TitleCard != nil {
				if ov.Title != nil {
					c.TitleCard.Title = *ov.Title
				}
				if ov.Subtitle != nil {
					c.TitleCard.Subtitle = *ov.Subtitle
				}
			}
			if c.Segment != nil {
				if ov.Scale != nil && *ov.Scale > 0 {
					c.Segment.Scale = *ov.Scale
					cx := c.Segment.FrameRect.X + c.Segment.FrameRect.W/2
					cy := c.Segment.FrameRect.Y + c.Segment.FrameRect.H/2
					nw := c.Segment.FrameRect.W * (*ov.Scale)
					nh := c.Segment.FrameRect.H * (*ov.Scale)
					c.Segment.FrameRect = renderir.Rect{X: cx - nw/2, Y: cy - nh/2, W: nw, H: nh}
					if nw > safe.W+1 || nh > safe.H+1 {
						diags = append(diags, renderir.Diagnostic{
							Severity: renderir.SeverityWarning,
							Code:     "SAFE_AREA_OVERFLOW",
							NodeID:   c.ID,
							Message:  fmt.Sprintf("override scale %.2f expands frame (%.0fx%.0f) beyond safe area (%.0fx%.0f)", *ov.Scale, nw, nh, safe.W, safe.H),
						})
					}
				}
			}
		}

		// Match camera cues & callouts inside segment
		if c.Segment != nil {
			var cams []renderir.CameraKeyframe
			for _, cam := range c.Segment.CameraTrack {
				if ov, ok := overrides[cam.ID]; ok {
					matched[cam.ID] = true
					if ov.Disabled != nil && *ov.Disabled {
						continue
					}
					if ov.StartDeltaMs != nil {
						delta := fps.MsToFrame(*ov.StartDeltaMs)
						cam.StartFrame += delta
						cam.PeakFrame += delta
					}
					if ov.EndDeltaMs != nil {
						cam.EndFrame += fps.MsToFrame(*ov.EndDeltaMs)
					}
					if ov.FocusRect != nil && ov.FocusRect.Valid() {
						cam.FocusRect = ov.FocusRect.Clamp()
						cam.FocusSource = renderir.FocusExplicitRect
					}
					if ov.Zoom != nil && *ov.Zoom > 0 {
						cam.Zoom = *ov.Zoom
					}
					if ov.Spotlight != nil {
						cam.Spotlight = *ov.Spotlight
					}
				}
				cams = append(cams, cam)
			}
			c.Segment.CameraTrack = cams

			var callouts []renderir.CalloutClip
			for _, co := range c.Segment.Callouts {
				if ov, ok := overrides[co.ID]; ok {
					matched[co.ID] = true
					if ov.Disabled != nil && *ov.Disabled {
						continue
					}
					if ov.StartDeltaMs != nil {
						co.StartFrame += fps.MsToFrame(*ov.StartDeltaMs)
					}
					if ov.EndDeltaMs != nil {
						co.EndFrame += fps.MsToFrame(*ov.EndDeltaMs)
					}
					if ov.Title != nil {
						co.Title = *ov.Title
					}
					if ov.Subtitle != nil {
						co.Subtitle = *ov.Subtitle
					}
				}
				callouts = append(callouts, co)
			}
			c.Segment.Callouts = callouts
		}

		out = append(out, c)
	}

	// Report dangling overrides deterministically
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		if !matched[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		diags = append(diags, renderir.Diagnostic{
			Severity: renderir.SeverityWarning,
			Code:     "DANGLING_OVERRIDE",
			NodeID:   k,
			Message:  fmt.Sprintf("override for node %q did not match any clip, camera cue, or callout", k),
		})
	}
	return out, diags
}

func buildSemanticSamples(tl *renderir.Timeline) []renderir.SamplePoint {
	var raw []renderir.SamplePoint
	add := func(nodeID, label string, kind renderir.SampleKind, frame int) {
		if tl.TotalFrames <= 0 {
			return
		}
		if frame < 0 {
			frame = 0
		}
		if frame >= tl.TotalFrames {
			frame = tl.TotalFrames - 1
		}
		raw = append(raw, renderir.SamplePoint{
			NodeID: nodeID,
			Label:  label,
			Kind:   kind,
			Frame:  frame,
			TimeMs: tl.FPS.FrameToMs(frame),
		})
	}

	for _, c := range tl.Clips {
		mid := c.StartFrame + (c.EndFrame-c.StartFrame)/2
		if c.Kind == renderir.ClipTitleCard {
			add(c.ID, c.TitleCard.Title, renderir.SampleTitle, mid)
			continue
		}
		if c.Segment != nil {
			if len(c.Segment.CameraTrack) == 0 && len(c.Segment.Callouts) == 0 {
				add(c.ID, c.ID, renderir.SampleSegment, mid)
			} else {
				// Establishing shot near start of segment
				est := c.StartFrame + min((c.EndFrame-c.StartFrame)/6, 15)
				add(c.ID, c.ID+" (establish)", renderir.SampleSegment, est)
			}
			for _, cam := range c.Segment.CameraTrack {
				peak := cam.PeakFrame
				if cam.HoldEnd > cam.PeakFrame {
					peak = cam.PeakFrame + (cam.HoldEnd-cam.PeakFrame)/2
				}
				add(cam.ID, fmt.Sprintf("%s (%.2fx)", cam.ID, cam.Zoom), renderir.SampleCameraPeak, peak)
			}
			for _, co := range c.Segment.Callouts {
				coMid := co.StartFrame + (co.EndFrame-co.StartFrame)/2
				add(co.ID, co.Title, renderir.SampleCallout, coMid)
			}
			if len(c.Segment.ClickRipples) > 0 {
				rip := c.Segment.ClickRipples[0]
				add(c.ID+".ripple", "Click Ripple", renderir.SampleCursorRipple, rip.Frame+max(rip.DurationFrames/3, 2))
			}
			if len(c.Segment.KeystrokeHUDs) > 0 {
				kh := c.Segment.KeystrokeHUDs[0]
				add(c.ID+".keys", kh.Keys, renderir.SampleKeystroke, kh.StartFrame+(kh.EndFrame-kh.StartFrame)/2)
			}
		}
	}

	for _, tr := range tl.Transitions {
		mid := tr.StartFrame + (tr.EndFrame-tr.StartFrame)/2
		add(tr.ID, tr.Style, renderir.SampleTransition, mid)
	}

	if tl.TotalFrames > 0 {
		add("timeline.end", "End Frame", renderir.SampleEnd, tl.TotalFrames-1)
	}

	sort.SliceStable(raw, func(i, j int) bool {
		return raw[i].Frame < raw[j].Frame
	})

	// Deduplicate frames that land within 2 frames of an already selected sample
	var dedup []renderir.SamplePoint
	for _, s := range raw {
		if len(dedup) > 0 && abs(s.Frame-dedup[len(dedup)-1].Frame) <= 2 && s.Kind == dedup[len(dedup)-1].Kind {
			continue
		}
		dedup = append(dedup, s)
	}
	return dedup
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

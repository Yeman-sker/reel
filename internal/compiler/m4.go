package compiler

import (
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"

	"reel/internal/cursormotion"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

// expandNodes recursively flattens Sequence nodes and resolves external SequenceRef sub-projects
// with cycle detection and namespaced take loading.
func expandNodes(
	nodes []authoring.Node,
	baseDir string,
	takes map[string]*take.Bundle,
	visited map[string]bool,
	diags *[]renderir.Diagnostic,
	idPrefix string,
) ([]authoring.Node, error) {
	var out []authoring.Node
	for _, n := range nodes {
		switch n.Kind {
		case authoring.NodeSequence:
			if n.Sequence != nil {
				children, err := expandNodes(n.Sequence.Children, baseDir, takes, visited, diags, idPrefix)
				if err != nil {
					return nil, err
				}
				out = append(out, children...)
			}

		case authoring.NodeSequenceRef:
			if n.SequenceRef == nil || strings.TrimSpace(n.SequenceRef.Path) == "" {
				continue
			}
			refPath := n.SequenceRef.Path
			if !filepath.IsAbs(refPath) && baseDir != "" {
				refPath = filepath.Join(baseDir, refPath)
			}
			absRef, err := filepath.Abs(refPath)
			if err != nil {
				return nil, fmt.Errorf("compiler: sequence_ref %q resolve path: %w", n.ID, err)
			}
			if visited[absRef] {
				*diags = append(*diags, renderir.Diagnostic{
					Severity: renderir.SeverityWarning,
					Code:     "SEQUENCE_REF_CYCLE",
					NodeID:   n.ID,
					Message:  fmt.Sprintf("cyclic sequence_ref detected for %s; skipped", absRef),
				})
				continue
			}

			subProj, err := authoring.LoadProject(absRef)
			if err != nil {
				return nil, fmt.Errorf("compiler: sequence_ref %q load %s: %w", n.ID, absRef, err)
			}

			// Namespace sub-project takes so aliases never collide with parent takes
			subDir := filepath.Dir(absRef)
			subPrefix := n.ID + "::"
			if idPrefix != "" {
				subPrefix = idPrefix + subPrefix
			}
			aliasMap := make(map[string]string, len(subProj.Takes))
			for alias, relTake := range subProj.Takes {
				tp := relTake
				if !filepath.IsAbs(tp) {
					tp = filepath.Join(subDir, tp)
				}
				b, err := take.Load(tp)
				if err != nil {
					return nil, fmt.Errorf("compiler: sequence_ref %q load take %q (%s): %w", n.ID, alias, tp, err)
				}
				nsAlias := subPrefix + alias
				takes[nsAlias] = b
				aliasMap[alias] = nsAlias
			}

			visited[absRef] = true
			subChildren, err := expandNodes(subProj.Composition, subDir, takes, visited, diags, subPrefix)
			delete(visited, absRef)
			if err != nil {
				return nil, err
			}

			for i := range subChildren {
				ch := &subChildren[i]
				// Remap take alias if it belongs to this sub-project
				if ch.Kind == authoring.NodeSegment && ch.Segment != nil {
					if mapped, ok := aliasMap[ch.Segment.Take]; ok {
						segCopy := *ch.Segment
						segCopy.Take = mapped
						ch.Segment = &segCopy
					}
				}
				// Apply explicit Start from the sequence_ref node onto the first child if set
				if i == 0 && n.Start != "" && ch.Start == "" {
					ch.Start = n.Start
				}
				if i == 0 && n.SnapToBeat {
					ch.SnapToBeat = true
				}
			}
			out = append(out, subChildren...)

		default:
			nCopy := n
			if idPrefix != "" {
				nCopy.ID = idPrefix + n.ID
			}
			out = append(out, nCopy)
		}
	}
	return out, nil
}

// --- BeatGrid Snapping ---

type beatGrid struct {
	bpm       float64
	offsetMs  int64
	beatsMs   []int64
	tolMs     int64
	snapCuts  bool
	available bool
}

func buildBeatGrid(proj *authoring.Project) beatGrid {
	var g beatGrid
	if proj.BeatGrid != nil {
		g.bpm = proj.BeatGrid.BPM
		g.offsetMs = proj.BeatGrid.OffsetMs
		g.tolMs = proj.BeatGrid.SnapToleranceMs
		g.snapCuts = proj.BeatGrid.SnapCuts
		if len(proj.BeatGrid.BeatsMs) > 0 {
			g.beatsMs = append([]int64(nil), proj.BeatGrid.BeatsMs...)
			sort.Slice(g.beatsMs, func(i, j int) bool { return g.beatsMs[i] < g.beatsMs[j] })
			g.available = true
		}
	}
	if g.bpm <= 0 {
		g.bpm = proj.BPM
	}
	if g.bpm > 0 {
		g.available = true
	}
	if g.tolMs <= 0 {
		g.tolMs = 180
	}
	return g
}

func (g beatGrid) snap(ms int64, minMs int64) (int64, bool) {
	if !g.available {
		return ms, false
	}
	var nearest int64
	var bestDist int64 = math.MaxInt64

	if len(g.beatsMs) > 0 {
		for _, b := range g.beatsMs {
			d := abs64(b - ms)
			if d < bestDist {
				bestDist = d
				nearest = b
			}
		}
	} else if g.bpm > 0 {
		period := 60000.0 / g.bpm
		k := math.Round(float64(ms-g.offsetMs) / period)
		nearest = g.offsetMs + int64(math.Round(k*period))
		bestDist = abs64(nearest - ms)
	}

	if bestDist <= g.tolMs && nearest >= minMs {
		return nearest, nearest != ms
	}
	return ms, false
}

// --- SpeedRamp Piecewise Integration ---

func compileSpeedRamp(inMs, srcEndMs int64, baseRate float64, ramps []authoring.SpeedRampSpec) ([]renderir.SpeedSegment, int64) {
	if baseRate <= 0 {
		baseRate = 1.0
	}
	if srcEndMs <= inMs {
		return nil, 0
	}
	if len(ramps) == 0 {
		outDur := int64(math.Round(float64(srcEndMs-inMs) / baseRate))
		return []renderir.SpeedSegment{{
			OutStartMs: 0,
			OutEndMs:   float64(outDur),
			SrcStartMs: float64(inMs),
			SrcEndMs:   float64(srcEndMs),
			Rate:       baseRate,
		}}, outDur
	}

	// Collect all unique breakpoints within [inMs, srcEndMs]
	pts := []int64{inMs, srcEndMs}
	for _, r := range ramps {
		if r.FromMs > inMs && r.FromMs < srcEndMs {
			pts = append(pts, r.FromMs)
		}
		if r.ToMs > inMs && r.ToMs < srcEndMs {
			pts = append(pts, r.ToMs)
		}
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i] < pts[j] })
	uniq := pts[:0]
	for _, p := range pts {
		if len(uniq) == 0 || uniq[len(uniq)-1] != p {
			uniq = append(uniq, p)
		}
	}

	var segs []renderir.SpeedSegment
	outCursor := 0.0
	for i := 0; i+1 < len(uniq); i++ {
		s0, s1 := uniq[i], uniq[i+1]
		if s1 <= s0 {
			continue
		}
		mid := (s0 + s1) / 2
		rate := baseRate
		for _, r := range ramps {
			if r.Rate > 0 && mid >= r.FromMs && mid < r.ToMs {
				rate = r.Rate
			}
		}
		outSpan := float64(s1-s0) / rate
		segs = append(segs, renderir.SpeedSegment{
			OutStartMs: outCursor,
			OutEndMs:   outCursor + outSpan,
			SrcStartMs: float64(s0),
			SrcEndMs:   float64(s1),
			Rate:       rate,
		})
		outCursor += outSpan
	}
	return segs, int64(math.Round(outCursor))
}

func sourceMsToOutputMs(srcMs int64, segs []renderir.SpeedSegment, inMs int64, baseRate float64) (float64, bool) {
	if len(segs) > 0 {
		f := float64(srcMs)
		if f < segs[0].SrcStartMs || f > segs[len(segs)-1].SrcEndMs {
			return 0, false
		}
		for _, s := range segs {
			if f <= s.SrcEndMs {
				span := s.SrcEndMs - s.SrcStartMs
				if span <= 0 {
					return s.OutStartMs, true
				}
				t := (f - s.SrcStartMs) / span
				return s.OutStartMs + t*(s.OutEndMs-s.OutStartMs), true
			}
		}
		return segs[len(segs)-1].OutEndMs, true
	}
	if baseRate <= 0 {
		baseRate = 1.0
	}
	if srcMs < inMs {
		return 0, false
	}
	return float64(srcMs-inMs) / baseRate, true
}

// --- Telemetry -> Visuals (Critically-damped Cursor + Click Ripples + Keystroke HUD) ---

func resolveBoolFlag(segFlag, projFlag *bool, def bool) bool {
	if segFlag != nil {
		return *segFlag
	}
	if projFlag != nil {
		return *projFlag
	}
	return def
}

func compileTelemetryVisuals(
	b *take.Bundle,
	seg *renderir.SegmentClip,
	startFrame, endFrame int,
	fps renderir.Rational,
	showCursor, showRipples, showKeystrokes bool,
) {
	if b == nil || len(b.Events) == 0 || endFrame <= startFrame {
		return
	}

	type mappedEvent struct {
		outFrame int
		outMs    float64
		ev       take.Event
	}

	var pointerEvs []mappedEvent
	var clickEvs []mappedEvent
	var keyEvs []mappedEvent
	var scrollEvs []mappedEvent

	for _, ev := range b.Events {
		outMs, ok := sourceMsToOutputMs(ev.TMs, seg.SpeedSegments, seg.SourceInMs, seg.PlaybackRate)
		if !ok {
			continue
		}
		absFrame := startFrame + fps.MsToFrame(int64(math.Round(outMs)))
		if absFrame < startFrame || absFrame >= endFrame {
			continue
		}
		me := mappedEvent{outFrame: absFrame, outMs: outMs, ev: ev}
		switch ev.Kind {
		case take.EventMove:
			pointerEvs = append(pointerEvs, me)
		case take.EventClick:
			pointerEvs = append(pointerEvs, me)
			clickEvs = append(clickEvs, me)
		case take.EventScroll:
			scrollEvs = append(scrollEvs, me)
		case take.EventKey:
			if strings.TrimSpace(ev.Key) != "" {
				keyEvs = append(keyEvs, me)
			}
		}
	}

	// 1. Click Impact FX (~300ms tight burst duration)
	rippleFrames := max(fps.MsToFrame(300), 6)
	if showRipples {
		for _, ce := range clickEvs {
			seg.ClickRipples = append(seg.ClickRipples, renderir.ClickRipple{
				Frame:          ce.outFrame,
				DurationFrames: rippleFrames,
				X:              ce.ev.X,
				Y:              ce.ev.Y,
			})
		}
	}

	// 2. Cua human-factors cursor trajectory synthesis (organic Bézier arcs, Fitts timing,
	//    follow-through/spring/magnetic settle, heading bank <= ±8°, and optional comet trail).
	if showCursor && len(pointerEvs) > 0 {
		fpsVal := max(fps.FPS(), 1.0)
		style := cursormotion.NormalizeStyle(seg.CursorMotion)
		headingFixed := seg.CursorHeading == "fixed"
		coordScale := float64(max(seg.SourceWidth, 1280))

		// Extract gesture anchor waypoints (collapsing collinear/straight intermediate move points
		// so both sparse click scripts and dense linear recordings receive authentic Cua kinematics).
		type anchorPt struct {
			frame int
			x, y  float64
		}
		var anchors []anchorPt
		anchors = append(anchors, anchorPt{frame: pointerEvs[0].outFrame, x: pointerEvs[0].ev.X, y: pointerEvs[0].ev.Y})
		pauseFrames := max(fps.MsToFrame(90), 4)
		for i := 1; i < len(pointerEvs); i++ {
			cur := pointerEvs[i]
			prev := pointerEvs[i-1]
			isClick := cur.ev.Kind == take.EventClick
			isLast := i == len(pointerEvs)-1
			gap := cur.outFrame - prev.outFrame
			moved := math.Hypot(cur.ev.X-prev.ev.X, cur.ev.Y-prev.ev.Y)
			if isClick || isLast || gap >= pauseFrames || (moved < 0.0015 && i+1 < len(pointerEvs) && math.Hypot(pointerEvs[i+1].ev.X-cur.ev.X, pointerEvs[i+1].ev.Y-cur.ev.Y) > 0.005) {
				last := anchors[len(anchors)-1]
				if cur.outFrame > last.frame {
					anchors = append(anchors, anchorPt{frame: cur.outFrame, x: cur.ev.X, y: cur.ev.Y})
				} else {
					anchors[len(anchors)-1] = anchorPt{frame: cur.outFrame, x: cur.ev.X, y: cur.ev.Y}
				}
			}
		}

		// Build per-frame Cua planned positions & headings across [firstFrame, endFrame)
		type plannedFrame struct {
			x, y       float64
			headingRad float64
			speedNorm  float64
			active     bool
		}
		firstFrame := anchors[0].frame
		totalSpan := max(endFrame-firstFrame, 1)
		planned := make([]plannedFrame, totalSpan)

		// Fill initial anchor
		for idx := range planned {
			planned[idx] = plannedFrame{x: anchors[0].x, y: anchors[0].y}
		}

		for i := 0; i < len(anchors)-1; i++ {
			a := anchors[i]
			b := anchors[i+1]
			spanFrames := b.frame - a.frame
			if spanFrames <= 0 {
				continue
			}
			distNorm := math.Hypot(b.x-a.x, b.y-a.y)
			if distNorm < 0.002 {
				for f := a.frame; f <= b.frame && f < endFrame; f++ {
					planned[f-firstFrame] = plannedFrame{x: b.x, y: b.y, active: false}
				}
				continue
			}

			// Compute Cua trajectory over the exact available span (capped by Fitts when long pause)
			spanMs := float64(spanFrames) * 1000.0 / fpsVal
			fittsMs := cursormotion.FittsDurationMs(distNorm*coordScale, 36.0, 1.0)
			moveMs := spanMs
			if spanMs > fittsMs*1.35 {
				// Long pause before click: glide gracefully in Fitts time, then rest cleanly at target
				moveMs = fittsMs
			}
			samples := cursormotion.PlanMove(cursormotion.PlanOptions{
				From:         cursormotion.Pt{X: a.x, Y: a.y},
				To:           cursormotion.Pt{X: b.x, Y: b.y},
				Style:        style,
				DurationMs:   moveMs,
				TargetWidth:  0.03,
				CoordScale:   coordScale,
				SampleHz:     fpsVal,
				Seed:         seg.TakeID,
				MaxBankDeg:   8.0,
				HeadingFixed: headingFixed,
			})
			moveFrames := max(int(math.Round(moveMs*fpsVal/1000.0)), 1)
			for df := 0; df <= spanFrames; df++ {
				f := a.frame + df
				if f >= endFrame {
					break
				}
				if df <= moveFrames && len(samples) > 0 {
					u := float64(df) / float64(moveFrames)
					sIdx := int(math.Round(u * float64(len(samples)-1)))
					if sIdx < 0 {
						sIdx = 0
					}
					if sIdx >= len(samples) {
						sIdx = len(samples) - 1
					}
					s := samples[sIdx]
					planned[f-firstFrame] = plannedFrame{
						x:          clamp01(s.X),
						y:          clamp01(s.Y),
						headingRad: s.HeadingBankRad,
						speedNorm:  s.SpeedNorm,
						active:     true,
					}
				} else {
					planned[f-firstFrame] = plannedFrame{x: clamp01(b.x), y: clamp01(b.y), active: false}
				}
			}
		}
		// Hold final anchor position through segment end
		lastA := anchors[len(anchors)-1]
		for f := lastA.frame; f < endFrame; f++ {
			if f >= firstFrame {
				planned[f-firstFrame] = plannedFrame{x: clamp01(lastA.x), y: clamp01(lastA.y)}
			}
		}

		fadeInFrames := max(fps.MsToFrame(120), 2)
		idleHoldFrames := max(fps.MsToFrame(1500), 15)
		fadeOutFrames := max(fps.MsToFrame(350), 4)
		pressFrames := max(fps.MsToFrame(220), 6)
		magnetPreFrames := max(fps.MsToFrame(500), 10)
		magnetPostFrames := max(fps.MsToFrame(200), 4)
		keyPreFrames := max(fps.MsToFrame(100), 2)
		keyPostFrames := max(fps.MsToFrame(550), 12)
		scrollPostFrames := max(fps.MsToFrame(350), 8)
		clickBadgePostFrames := max(fps.MsToFrame(320), 8)

		// Pre-resolve click magnet target rects (event ui_bounds > smallest enclosing b.UIBounds)
		type magnetTarget struct {
			clickFrame int
			rect       take.NormalizedRect
		}
		var magnetTargets []magnetTarget
		for _, ce := range clickEvs {
			var r *take.NormalizedRect
			if ce.ev.UIBounds != nil && ce.ev.UIBounds.Valid() {
				cp := *ce.ev.UIBounds
				r = &cp
			} else if el := hitUIElement(ce.ev.X, ce.ev.Y, b.UIBounds); el != nil && el.Bounds.Valid() {
				cp := el.Bounds
				r = &cp
			}
			if r != nil {
				magnetTargets = append(magnetTargets, magnetTarget{clickFrame: ce.outFrame, rect: *r})
			}
		}

		lastActiveFrame := firstFrame
		pIdx := 0

		for f := firstFrame; f < endFrame; f++ {
			for pIdx+1 < len(pointerEvs) && pointerEvs[pIdx+1].outFrame <= f {
				pIdx++
				lastActiveFrame = pointerEvs[pIdx].outFrame
			}
			curIdx := f - firstFrame
			pf := planned[curIdx]
			if pf.active {
				lastActiveFrame = f
			}

			// Compute opacity (fade in from first event, fade out gracefully after idle)
			opacity := 1.0
			if f-firstFrame < fadeInFrames {
				opacity = float64(f-firstFrame) / float64(fadeInFrames)
			}
			idle := f - lastActiveFrame
			if idle > idleHoldFrames {
				t := float64(idle-idleHoldFrames) / float64(fadeOutFrames)
				if t >= 1.0 {
					opacity = 0
				} else {
					opacity *= (1.0 - t)
				}
			}
			if opacity <= 0.01 {
				continue
			}

			// 3-stage tactile click press curve
			pressScale := 1.0
			for _, ce := range clickEvs {
				df := f - ce.outFrame
				if df >= 0 && df < pressFrames {
					elapsedMs := float64(df) * 1000.0 / fpsVal
					s := EvalClickPressScale(elapsedMs)
					if math.Abs(s-1.0) > math.Abs(pressScale-1.0) {
						pressScale = s
					}
				}
			}

			// Unit velocity vector for Speed Glow trailing offset
			var velX, velY float64
			if pf.speedNorm > 0.02 {
				prevIdx := max(curIdx-1, 0)
				nextIdx := min(curIdx+1, len(planned)-1)
				dvx := planned[nextIdx].x - planned[prevIdx].x
				dvy := planned[nextIdx].y - planned[prevIdx].y
				if l := math.Hypot(dvx, dvy); l > 1e-6 {
					velX = dvx / l
					velY = dvy / l
				}
			}

			// Magnet Glow envelope (~0.5s before click -> ~0.2s after click)
			var magnetRect *take.NormalizedRect
			var magnetGlow float64
			for _, mt := range magnetTargets {
				df := f - mt.clickFrame
				if df < -magnetPreFrames || df > magnetPostFrames {
					continue
				}
				var g float64
				if df <= 0 {
					u := 1.0 + float64(df)/float64(magnetPreFrames)
					u = clamp01(u)
					g = u * u * (3.0 - 2.0*u)
				} else {
					u := 1.0 - float64(df)/float64(magnetPostFrames)
					u = clamp01(u)
					g = u * u
				}
				if g > magnetGlow {
					magnetGlow = g
					cp := mt.rect
					magnetRect = &cp
				}
			}

			// Semantic auto-shape switching ("arrow" | "pointer" | "text")
			shape := "arrow"
			inTyping := false
			for _, ke := range keyEvs {
				if f >= ke.outFrame-keyPreFrames && f <= ke.outFrame+keyPostFrames {
					inTyping = true
					break
				}
			}
			if seg.CursorAutoShape {
				if inTyping {
					shape = "text"
				} else if el := hitUIElement(pf.x, pf.y, b.UIBounds); el != nil {
					if s := shapeForUIElement(el); s != "" {
						shape = s
					}
				} else if magnetRect != nil && magnetGlow > 0.35 && rectContainsPoint(*magnetRect, pf.x, pf.y, 0.008) {
					shape = "pointer"
				}
			}

			// Optional Action Context Badge ("Click" | "Type" | "Scroll" | "Hover")
			var actionLabel string
			if seg.CursorActionBadge {
				inClick := false
				for _, ce := range clickEvs {
					if f >= ce.outFrame-2 && f <= ce.outFrame+clickBadgePostFrames {
						inClick = true
						break
					}
				}
				inScroll := false
				for _, se := range scrollEvs {
					if f >= se.outFrame && f <= se.outFrame+scrollPostFrames {
						inScroll = true
						break
					}
				}
				switch {
				case inClick:
					actionLabel = "Click"
				case inTyping:
					actionLabel = "Type"
				case inScroll:
					actionLabel = "Scroll"
				case shape == "pointer" || shape == "text":
					actionLabel = "Hover"
				}
			}

			// Optional short tapered comet trail (8 trailing samples when moving)
			var trail []renderir.TrailPoint
			if seg.CursorTrail && pf.speedNorm > 0.08 {
				const maxTrail = 8
				for k := 1; k <= maxTrail && curIdx-k >= 0; k++ {
					tp := planned[curIdx-k]
					if math.Hypot(tp.x-pf.x, tp.y-pf.y) < 0.001 {
						continue
					}
					frac := 1.0 - float64(k)/float64(maxTrail+1)
					trail = append(trail, renderir.TrailPoint{
						X:     tp.x,
						Y:     tp.y,
						Alpha: frac * frac * pf.speedNorm,
					})
				}
			}

			seg.CursorTrack = append(seg.CursorTrack, renderir.CursorPoint{
				Frame:       f,
				X:           pf.x,
				Y:           pf.y,
				Opacity:     opacity,
				PressScale:  pressScale,
				HeadingRad:  pf.headingRad,
				SpeedNorm:   pf.speedNorm,
				VelX:        velX,
				VelY:        velY,
				Shape:       shape,
				ActionLabel: actionLabel,
				MagnetRect:  magnetRect,
				MagnetGlow:  magnetGlow,
				Trail:       trail,
			})
		}
	}

	// 3. Keystroke HUDs: merge rapid plain typing bursts into one typing pill,
	//    while keeping discrete shortcuts/special keys as crisp independent keycap groups.
	if showKeystrokes && len(keyEvs) > 0 {
		mergeGap := max(fps.MsToFrame(420), 6)
		hudDur := max(fps.MsToFrame(950), 14)
		lastKeyFrame := -1
		isPlainChar := func(s string) bool {
			r := []rune(s)
			if len(r) != 1 {
				return false
			}
			ch := r[0]
			return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' || ch == '_' || ch == '/' || ch == '@'
		}
		for _, ke := range keyEvs {
			keyLabel := strings.TrimSpace(ke.ev.Key)
			if keyLabel == "" {
				continue
			}
			if n := len(seg.KeystrokeHUDs); n > 0 && lastKeyFrame >= 0 && ke.outFrame-lastKeyFrame <= mergeGap {
				prev := &seg.KeystrokeHUDs[n-1]
				if isPlainChar(keyLabel) && isPlainChar(string([]rune(prev.Keys)[0])) && !strings.ContainsAny(prev.Keys, "⌘⇧⌥⌃+ ") {
					prev.Keys += keyLabel
				} else if !strings.HasSuffix(prev.Keys, keyLabel) {
					prev.Keys = prev.Keys + "  " + keyLabel
				}
				prev.EndFrame = min(ke.outFrame+hudDur, endFrame)
				lastKeyFrame = ke.outFrame
				continue
			}
			seg.KeystrokeHUDs = append(seg.KeystrokeHUDs, renderir.KeystrokeHUD{
				StartFrame: ke.outFrame,
				EndFrame:   min(ke.outFrame+hudDur, endFrame),
				Keys:       keyLabel,
			})
			lastKeyFrame = ke.outFrame
		}
	}
}

// EvalClickPressScale evaluates the 3-stage tactile click key-travel scale curve:
//   - 0 -> 45ms: rapid compression 1.00 -> 0.78x
//   - 45 -> 130ms: underdamped elastic rebound with overshoot 0.78 -> 1.04x
//   - 130 -> 220ms: clean settle 1.04 -> 1.00x
func EvalClickPressScale(elapsedMs float64) float64 {
	if elapsedMs <= 0 || elapsedMs >= 220 {
		return 1.0
	}
	smooth := func(t float64) float64 {
		t = clamp01(t)
		return t * t * (3.0 - 2.0*t)
	}
	switch {
	case elapsedMs < 45.0:
		t := elapsedMs / 45.0
		easeOut := 1.0 - (1.0-t)*(1.0-t)
		return 1.0 - 0.22*easeOut
	case elapsedMs < 130.0:
		t := (elapsedMs - 45.0) / 85.0
		return 0.78 + 0.26*smooth(t)
	default:
		t := (elapsedMs - 130.0) / 90.0
		return 1.04 - 0.04*smooth(t)
	}
}

func rectContainsPoint(r take.NormalizedRect, x, y, tol float64) bool {
	return x >= r.X-tol && x <= r.X+r.W+tol && y >= r.Y-tol && y <= r.Y+r.H+tol
}

func hitUIElement(x, y float64, elems []take.UIElement) *take.UIElement {
	var best *take.UIElement
	bestArea := math.MaxFloat64
	for i := range elems {
		r := elems[i].Bounds
		if !r.Valid() || !rectContainsPoint(r, x, y, 0.004) {
			continue
		}
		area := r.W * r.H
		if area < bestArea {
			bestArea = area
			best = &elems[i]
		}
	}
	return best
}

func shapeForUIElement(el *take.UIElement) string {
	if el == nil {
		return ""
	}
	tag := strings.ToLower(strings.TrimSpace(el.Tag))
	role := strings.ToLower(strings.TrimSpace(el.Role))
	switch tag {
	case "input", "textarea":
		return "text"
	case "button", "a":
		return "pointer"
	}
	switch role {
	case "textbox", "searchbox", "combobox", "axtextfield", "axtextarea", "axsearchfield":
		return "text"
	case "button", "link", "tab", "menuitem", "axbutton", "axlink", "axradiobutton", "axcheckbox", "axtab":
		return "pointer"
	}
	return ""
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

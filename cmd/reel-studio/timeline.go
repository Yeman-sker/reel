package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
)

const (
	playheadSpringStiffness = 520.0
	playheadSpringDamping   = 36.0
	cueSpringStiffness      = 440.0
	cueSpringDamping        = 32.0
	cueTimingMinMS          = -500
	cueTimingMaxMS          = 500
	cueTimingStepMS         = 50
)

var (
	colClipPillBg     = ui.RGBA(255, 255, 255, 0.86)
	colClipPillBorder = ui.RGBA(38, 33, 51, 0.10)
	colCueHoverHalo   = ui.RGBA(142, 114, 200, 0.24)
)

type timelineState struct {
	playheadSpring     springState // normalized [0, 1] along timeline
	playheadInit       bool
	playheadCapSpring  springState // 1.0 idle -> 1.26 hover/scrub
	playheadBadgeAlpha springState // 0 idle -> 1 hover/scrub

	cueSprings map[string]*springState // per-cue pearl diameter (7px -> 11px)

	draggingCueID         string
	dragCueMoved          bool
	dragCueStartX         float32
	dragCueBaseDeltaMs    int64
	dragCuePreviewDeltaMs int64
	dragCueStartAnchor    int

	hoverPlayhead bool
	wasPressed    bool

	// Optional verify-shots overrides for deterministic visual inspection
	forcedHoverCueID   string
	forcedPlayheadLive bool
}

func newTimelineState() *timelineState {
	st := &timelineState{
		cueSprings: make(map[string]*springState),
	}
	st.playheadCapSpring.Snap(1.0)
	st.playheadBadgeAlpha.Snap(0.0)
	return st
}

func (st *timelineState) cueDiameterSpring(id string, initial float64) *springState {
	if st.cueSprings == nil {
		st.cueSprings = make(map[string]*springState)
	}
	sp, ok := st.cueSprings[id]
	if !ok {
		sp = &springState{}
		sp.Snap(initial)
		st.cueSprings[id] = sp
	}
	return sp
}

func (st *timelineState) hasActiveAnim() bool {
	if st == nil {
		return false
	}
	if st.playheadSpring.active || st.playheadCapSpring.active || st.playheadBadgeAlpha.active {
		return true
	}
	for _, sp := range st.cueSprings {
		if sp.active {
			return true
		}
	}
	return false
}

// cueDragDeltaMs converts horizontal pixel drag along the timeline into a 50ms-snapped
// time_offset_ms clamped to [-500, +500].
func cueDragDeltaMs(dragPx, innerW float64, durationMs, baseDeltaMs int64) int64 {
	if innerW <= 0 || durationMs <= 0 {
		return baseDeltaMs
	}
	rawMs := float64(baseDeltaMs) + (dragPx/innerW)*float64(durationMs)
	snapped := int64(math.Round(rawMs/float64(cueTimingStepMS))) * cueTimingStepMS
	if snapped < cueTimingMinMS {
		return cueTimingMinMS
	}
	if snapped > cueTimingMaxMS {
		return cueTimingMaxMS
	}
	return snapped
}

func (a *studioApp) viewFilmstripTimeline(c *ui.Context) {
	tl := a.ctrl.Timeline
	if tl == nil || tl.TotalFrames <= 0 {
		return
	}
	st := a.timeline
	if st == nil {
		st = newTimelineState()
		a.timeline = st
	}
	now := time.Now()

	nodes := a.ctrl.Nodes()
	var clips, cues []studio.NodeSummary
	for _, n := range nodes {
		if n.Kind == string(renderir.ClipTitleCard) || n.Kind == string(renderir.ClipSegment) {
			clips = append(clips, n)
		} else {
			cues = append(cues, n)
		}
	}

	thumbs := make(map[string]*ui.Bitmap, len(clips))
	for _, cl := range clips {
		thumbs[cl.ID] = a.clipThumbBitmap(cl.ID, cl.Anchor)
	}

	targetPlayFrac := float64(a.ctrl.CurrentFrame) / float64(max(tl.TotalFrames-1, 1))
	if !st.playheadInit {
		st.playheadSpring.Snap(targetPlayFrac)
		st.playheadInit = true
	} else if a.scrubbingTrack || a.ctrl.Playing {
		st.playheadSpring.Snap(targetPlayFrac)
	} else if math.Abs(st.playheadSpring.target-targetPlayFrac) > 1e-5 {
		st.playheadSpring.SetTarget(targetPlayFrac, now)
		a.kickAnimLoop()
	}
	st.playheadSpring.AdvanceWith(now, playheadSpringStiffness, playheadSpringDamping)

	totalSec := float64(tl.DurationMs) / 1000.0
	dock := ui.Box(c.Key("filmstrip-dock")).Height(98).FillWidth()

	a.hoverCueID = ""
	a.hoverClipID = ""
	st.hoverPlayhead = false

	padX := float32(12)
	innerW := max(a.lastTimelineW-padX*2, 1)
	curPlayX := padX + float32(clampRange(st.playheadSpring.pos, 0, 1))*innerW

	if px, py, ok := dock.PointerPosition(); ok {
		pressed := dock.Pressed()

		// 1. Check playhead needle/cap proximity (y < 70)
		if py < 70 && math.Abs(float64(px-curPlayX)) <= 10 {
			st.hoverPlayhead = true
		}

		// 2. Detect hover over Cue pearl dots (bottom band y >= 70)
		if py >= 70 || st.draggingCueID != "" {
			for _, cue := range cues {
				cx := padX + (float32(cue.Anchor)/float32(max(tl.TotalFrames-1, 1)))*innerW
				if math.Abs(float64(px-cx)) <= 12 {
					a.hoverCueID = cue.ID
					break
				}
			}
		} else if py >= 22 && py < 70 {
			hoverF := int(math.Round(clampRange(float64(px-padX)/float64(innerW), 0, 1) * float64(tl.TotalFrames-1)))
			for _, cl := range clips {
				if hoverF >= cl.StartFrame && hoverF <= cl.EndFrame {
					a.hoverClipID = cl.ID
					break
				}
			}
		}

		// 3. Pointer press/drag/release state machine: Cue drag takes strict precedence over timeline scrub!
		if pressed && !st.wasPressed {
			if py >= 70 && a.hoverCueID != "" {
				// Grabbed a Cue pearl dot — never trigger underlying timeline scrub!
				a.ctrl.SelectNode(a.hoverCueID)
				ov := a.ctrl.OverrideFor(a.hoverCueID)
				var baseDelta int64
				if ov.StartDeltaMs != nil {
					baseDelta = *ov.StartDeltaMs
				}
				st.draggingCueID = a.hoverCueID
				st.dragCueMoved = false
				st.dragCueStartX = px
				st.dragCueBaseDeltaMs = baseDelta
				st.dragCuePreviewDeltaMs = baseDelta
				for _, cue := range cues {
					if cue.ID == a.hoverCueID {
						st.dragCueStartAnchor = cue.Anchor
						break
					}
				}
			} else {
				// Clicked ruler or clip strip: jump playhead with elastic spring; drag converts to 1:1 scrub.
				targetF := int(math.Round(clampRange(float64(px-padX)/float64(innerW), 0, 1) * float64(tl.TotalFrames-1)))
				if py >= 23 && py < 70 {
					for _, cl := range clips {
						if targetF >= cl.StartFrame && targetF <= cl.EndFrame {
							a.ctrl.SelectNode(cl.ID)
							break
						}
					}
				}
				a.ctrl.Seek(targetF)
				st.playheadSpring.SetTarget(float64(targetF)/float64(max(tl.TotalFrames-1, 1)), now)
				a.kickAnimLoop()
				a.scrubbingTrack = true
			}
		} else if pressed && st.draggingCueID != "" {
			dx := float64(px - st.dragCueStartX)
			if math.Abs(dx) > 2.5 {
				st.dragCueMoved = true
			}
			if st.dragCueMoved {
				st.dragCuePreviewDeltaMs = cueDragDeltaMs(dx, float64(innerW), tl.DurationMs, st.dragCueBaseDeltaMs)
			}
		} else if pressed && a.scrubbingTrack {
			frac := clampRange(float64(px-padX)/float64(innerW), 0, 1)
			a.ctrl.Seek(int(math.Round(frac * float64(tl.TotalFrames-1))))
			st.playheadSpring.Snap(frac)
		} else if !pressed {
			if st.draggingCueID != "" {
				cueID := st.draggingCueID
				finalDelta := st.dragCuePreviewDeltaMs
				moved := st.dragCueMoved
				st.draggingCueID = ""
				st.dragCueMoved = false
				if moved {
					_ = a.ctrl.UpdateOverride(cueID, func(o *authoring.NodeOverride) {
						d := finalDelta
						o.StartDeltaMs = &d
					})
				}
			}
			a.scrubbingTrack = false
		}
		st.wasPressed = pressed

		if st.draggingCueID != "" {
			dock.Cursor(ui.CursorGrabbing)
		} else if a.hoverCueID != "" {
			dock.Cursor(ui.CursorGrab)
		} else if st.hoverPlayhead || a.scrubbingTrack {
			dock.Cursor(ui.CursorResizeEW)
		} else {
			dock.Cursor(ui.CursorPointer)
		}
	} else if !dock.Pressed() {
		if st.draggingCueID != "" {
			cueID := st.draggingCueID
			finalDelta := st.dragCuePreviewDeltaMs
			moved := st.dragCueMoved
			st.draggingCueID = ""
			st.dragCueMoved = false
			if moved {
				_ = a.ctrl.UpdateOverride(cueID, func(o *authoring.NodeOverride) {
					d := finalDelta
					o.StartDeltaMs = &d
				})
			}
		}
		a.scrubbingTrack = false
		st.wasPressed = false
	}

	// Animate playhead cap scale + floating timecode badge fade
	playheadActive := st.hoverPlayhead || a.scrubbingTrack || st.forcedPlayheadLive
	targetCapScale := 1.0
	targetBadgeAlpha := 0.0
	if playheadActive {
		targetCapScale = 1.26
		targetBadgeAlpha = 1.0
	}
	if math.Abs(st.playheadCapSpring.target-targetCapScale) > 1e-4 {
		st.playheadCapSpring.SetTarget(targetCapScale, now)
		a.kickAnimLoop()
	}
	if math.Abs(st.playheadBadgeAlpha.target-targetBadgeAlpha) > 1e-4 {
		st.playheadBadgeAlpha.SetTarget(targetBadgeAlpha, now)
		a.kickAnimLoop()
	}
	st.playheadCapSpring.AdvanceWith(now, playheadSpringStiffness, playheadSpringDamping)
	st.playheadBadgeAlpha.AdvanceWith(now, playheadSpringStiffness, playheadSpringDamping)

	if st.forcedPlayheadLive {
		st.playheadCapSpring.Snap(1.26)
		st.playheadBadgeAlpha.Snap(1.0)
	}

	// Advance per-cue pearl dot springs (7px idle -> 9px selected -> 11px hover/drag)
	cueDias := make(map[string]float32, len(cues))
	for _, cue := range cues {
		isSel := cue.ID == a.ctrl.SelectedNodeID
		isHot := a.hoverCueID == cue.ID || st.draggingCueID == cue.ID || st.forcedHoverCueID == cue.ID
		targetDia := 7.0
		if isHot {
			targetDia = 11.0
		} else if isSel {
			targetDia = 9.0
		}
		sp := st.cueDiameterSpring(cue.ID, targetDia)
		if st.forcedHoverCueID == cue.ID {
			sp.Snap(11.0)
		} else {
			if math.Abs(sp.target-targetDia) > 1e-4 {
				sp.SetTarget(targetDia, now)
				a.kickAnimLoop()
			}
			sp.AdvanceWith(now, cueSpringStiffness, cueSpringDamping)
		}
		cueDias[cue.ID] = float32(clampRange(sp.pos, 6.5, 12.0))
	}

	playFrac := float32(clampRange(st.playheadSpring.pos, 0, 1))
	capScale := float32(clampRange(st.playheadCapSpring.pos, 0.9, 1.35))
	badgeAlpha := float32(clampRange(st.playheadBadgeAlpha.pos, 0, 1))

	dock.Draw(func(p *ui.Painter, r ui.Rect) {
		a.lastTimelineW = r.W
		drawGlassIsland(p, r, radiusIsland)

		innerW := max(r.W-padX*2, 1)
		x0 := r.X + padX

		// 1. Minimalist tick-only ruler
		rulerY := r.Y + 10
		stepSec := 2.0
		if totalSec <= 4.0 {
			stepSec = 1.0
		}
		minorCount := int(math.Ceil(totalSec * 2))
		for i := 0; i <= minorCount; i++ {
			sec := float64(i) * 0.5
			if sec > totalSec+0.01 {
				break
			}
			tx := x0 + float32(sec/max(totalSec, 0.1))*innerW
			isMajor := math.Abs(math.Mod(sec, stepSec)) < 0.01
			tickH := float32(4)
			tickCol := ui.RGBA(28, 34, 48, 0.09)
			if isMajor {
				tickH = 8
				tickCol = ui.RGBA(28, 34, 48, 0.17)
			}
			p.Line(tx, rulerY, tx, rulerY+tickH, 1, tickCol)
		}

		// 2. Compact 46px filmstrip clip cards + bottom-left frosted micro-pill title
		stripY := r.Y + 23
		stripH := float32(46)
		gap := float32(6)
		for i, cl := range clips {
			visStart := cl.StartFrame
			visEnd := cl.EndFrame
			if i > 0 && clips[i-1].EndFrame > cl.StartFrame {
				visStart = (clips[i-1].EndFrame + cl.StartFrame) / 2
			}
			if i+1 < len(clips) && cl.EndFrame > clips[i+1].StartFrame {
				visEnd = (cl.EndFrame + clips[i+1].StartFrame) / 2
			}
			sf := float32(visStart) / float32(max(tl.TotalFrames, 1))
			ef := float32(visEnd) / float32(max(tl.TotalFrames, 1))
			cx := x0 + sf*innerW
			cw := max((ef-sf)*innerW-gap, 40)
			if i == len(clips)-1 {
				cw = max(x0+innerW-cx, 40)
			}
			card := ui.Rect{X: cx, Y: stripY, W: cw, H: stripH}

			selected := cl.ID == a.ctrl.SelectedNodeID
			if !selected && a.ctrl.SelectedNodeID != "" {
				if sel, ok := a.ctrl.SelectedNode(); ok && sel.ParentID == cl.ID {
					selected = true
				}
			}
			hoveredClip := a.hoverClipID == cl.ID

			if selected {
				glow := ui.Rect{X: card.X - 2, Y: card.Y - 2, W: card.W + 4, H: card.H + 4}
				p.Fill(glow, colIrisSoftGlow, radiusBrand+2)
			}
			p.Clip(card, radiusBrand, func() {
				p.Fill(card, colGlassCard, radiusBrand)
				if tb := thumbs[cl.ID]; tb != nil {
					p.Image(tb, card, ui.Cover)
					veilAlpha := float32(0.56)
					if hoveredClip && !selected {
						veilAlpha = 0.44
					}
					p.Fill(card, ui.RGBA(248, 247, 252, veilAlpha), radiusBrand)
				}
				// Bottom-left frosted micro-pill label (visible on selected or hover, optically 1:1 centered)
				if selected || hoveredClip {
					label := friendlyNodeName(cl.ID)
					w := 400
					if selected {
						w = 500
					}
					span := ui.Span{
						Text:   label,
						Size:   10,
						Weight: w,
						Color:  colInkPrimary,
						Font:   fontDisplay,
					}
					tw, th := p.MeasureText(max(card.W-20, 20), span)
					pillW := min(max(tw+12, 32), card.W-12)
					pillH := float32(18)
					pillRect := ui.Rect{
						X: card.X + 6,
						Y: card.Y + stripH - pillH - 5,
						W: pillW,
						H: pillH,
					}
					p.Fill(pillRect, colClipPillBg, 5)
					p.Stroke(pillRect, colClipPillBorder, 5, 0.8)
					tx := pillRect.X + (pillRect.W-tw)*0.5
					ty := pillRect.Y + (pillRect.H-th)*0.5 - 1.5
					p.RichText(tx, ty, tw+2, span)
				}
			})
			if selected {
				p.Stroke(card, colIrisMid, radiusBrand, 1.5)
			} else if hoveredClip {
				p.Stroke(card, colIrisSoft, radiusBrand, 1.1)
			} else {
				p.Stroke(card, colHairlineLight, radiusBrand, 1)
			}
		}

		// 3. Elastic Playhead Needle (stops cleanly above Cue track so it never slices through Cue pearl dots)
		cueTrack := ui.Rect{X: x0, Y: r.Y + 74, W: innerW, H: 16}
		phX := x0 + playFrac*innerW
		capW := 9.0 * capScale
		capH := 12.0 * (1.0 + (capScale-1.0)*0.6)
		capRect := ui.Rect{X: phX - capW*0.5, Y: r.Y + 2 - (capH-12)*0.25, W: capW, H: capH}
		p.Shadow(capRect, radiusMicro, 0, 1.5, 5, 0, colIrisDeepGlow)
		p.Fill(capRect, colIrisDeep, radiusMicro)
		p.Stroke(capRect, colIrisSoft, radiusMicro, 0.8)
		p.Line(phX, capRect.Y+capRect.H, phX, cueTrack.Y-2, 1.8, colIrisMid)

		if badgeAlpha > 0.02 {
			tc := a.ctrl.FormatTimecode(a.ctrl.CurrentFrame)
			tcSpan := ui.Span{
				Text:     tc,
				Size:     10,
				Weight:   500,
				Color:    ui.RGBA(255, 255, 255, badgeAlpha),
				Font:     fontMono,
				Features: "tnum",
			}
			tw, th := p.MeasureText(120, tcSpan)
			bw := tw + 16
			bh := float32(20)
			bx := phX - bw*0.5
			if bx < r.X+4 {
				bx = r.X + 4
			}
			if bx+bw > r.X+r.W-4 {
				bx = r.X + r.W - 4 - bw
			}
			by := capRect.Y - bh - 5
			badgeRect := ui.Rect{X: bx, Y: by, W: bw, H: bh}
			p.Shadow(badgeRect, 6, 0, 4, 12, 0, ui.RGBA(20, 16, 32, 0.20*badgeAlpha))
			p.Fill(badgeRect, colTooltipBg.Alpha(0.94*badgeAlpha), 6)
			p.Stroke(badgeRect, colTooltipRim.Alpha(0.16*badgeAlpha), 6, 0.6)
			p.RichText(badgeRect.X+(bw-tw)*0.5, badgeRect.Y+(bh-th)*0.5-1.25, tw+2, tcSpan)
		}

		// 4. Compact 16px Cue pearl track (drawn cleanly above needle; deduplicated within 10px so no overlapping double-dots)
		p.Fill(cueTrack, colGlassRecessed, radiusSegItem)
		cueCenterY := cueTrack.Y + cueTrack.H/2

		type cueRenderItem struct {
			cue         studio.NodeSummary
			anchorFrame int
			dx          float32
			isSel       bool
			isHot       bool
			dotDia      float32
		}
		var items []cueRenderItem
		for _, cue := range cues {
			anchorFrame := cue.Anchor
			if st.draggingCueID == cue.ID && st.dragCueMoved && tl.DurationMs > 0 {
				deltaDeltaMs := st.dragCuePreviewDeltaMs - st.dragCueBaseDeltaMs
				deltaFrames := int(math.Round(float64(deltaDeltaMs) / float64(tl.DurationMs) * float64(max(tl.TotalFrames-1, 1))))
				anchorFrame = int(clampRange(float64(st.dragCueStartAnchor+deltaFrames), 0, float64(max(tl.TotalFrames-1, 1))))
			}
			cf := float32(anchorFrame) / float32(max(tl.TotalFrames-1, 1))
			dx := x0 + cf*innerW
			isSel := cue.ID == a.ctrl.SelectedNodeID
			isHot := a.hoverCueID == cue.ID || st.draggingCueID == cue.ID || st.forcedHoverCueID == cue.ID
			dotDia := cueDias[cue.ID]
			if dotDia <= 0 {
				dotDia = 7.0
			}
			items = append(items, cueRenderItem{
				cue:         cue,
				anchorFrame: anchorFrame,
				dx:          dx,
				isSel:       isSel,
				isHot:       isHot,
				dotDia:      dotDia,
			})
		}

		// Draw unselected dots first (skipping any that sit within 10px of a selected/hot dot or earlier dot),
		// then draw selected/hot dots cleanly on top.
		var drawnX []float32
		for _, it := range items {
			if it.isSel || it.isHot {
				drawnX = append(drawnX, it.dx)
			}
		}
		for _, it := range items {
			if it.isSel || it.isHot {
				continue
			}
			tooClose := false
			for _, ox := range drawnX {
				if math.Abs(float64(it.dx-ox)) < 10.0 {
					tooClose = true
					break
				}
			}
			if tooClose {
				continue
			}
			drawnX = append(drawnX, it.dx)
			p.Fill(ui.Rect{X: it.dx - 5.5, Y: cueCenterY - 5.5, W: 11, H: 11}, colIrisSoftGlow, 5.5)
			p.Fill(ui.Rect{X: it.dx - it.dotDia/2, Y: cueCenterY - it.dotDia/2, W: it.dotDia, H: it.dotDia}, colGlassSolid, it.dotDia/2)
			p.Stroke(ui.Rect{X: it.dx - it.dotDia/2, Y: cueCenterY - it.dotDia/2, W: it.dotDia, H: it.dotDia}, colIrisSoft, it.dotDia/2, 1.4)
		}
		for _, it := range items {
			if !it.isSel && !it.isHot {
				continue
			}
			if it.isHot {
				haloR := it.dotDia*0.5 + 4.5
				p.Fill(ui.Rect{X: it.dx - haloR, Y: cueCenterY - haloR, W: haloR * 2, H: haloR * 2}, colCueHoverHalo, haloR)
			}
			p.Fill(ui.Rect{X: it.dx - it.dotDia/2, Y: cueCenterY - it.dotDia/2, W: it.dotDia, H: it.dotDia}, colIrisDeep, it.dotDia/2)
			p.Stroke(ui.Rect{X: it.dx - it.dotDia/2, Y: cueCenterY - it.dotDia/2, W: it.dotDia, H: it.dotDia}, colGlassSolid, it.dotDia/2, 1.2)

			tipID := "cue-" + it.cue.ID
			if it.isHot || a.isForcedTooltip(tipID) {
				tipText := a.cueTooltipTextAt(it.cue, it.anchorFrame)
				if st.draggingCueID == it.cue.ID && st.dragCueMoved {
					tipText = fmt.Sprintf("%s · %+dms", tipText, st.dragCuePreviewDeltaMs)
				}
				anchor := ui.Rect{X: it.dx - 6, Y: cueCenterY - 6, W: 12, H: 12}
				a.registerTooltip(tipID, tipText, "", anchor, tipAbove)
			}
		}
	})
}

func (a *studioApp) cueTooltipText(cue studio.NodeSummary) string {
	return a.cueTooltipTextAt(cue, cue.Anchor)
}

func (a *studioApp) cueTooltipTextAt(cue studio.NodeSummary, anchorFrame int) string {
	name := friendlyNodeName(cue.ID)
	tc := a.ctrl.FormatTimecode(anchorFrame)
	if a.ctrl.Timeline != nil {
		for i := range a.ctrl.Timeline.Clips {
			seg := a.ctrl.Timeline.Clips[i].Segment
			if seg == nil {
				continue
			}
			for _, cam := range seg.CameraTrack {
				if cam.ID == cue.ID {
					return fmt.Sprintf("%s · %.2f× · %s", name, cam.Zoom, tc)
				}
			}
		}
	}
	return fmt.Sprintf("%s · %s", name, tc)
}

func estimateClipLabelWidth(s string, fontSize float32) float32 {
	var units float32
	for _, r := range s {
		if r > 0x7f {
			units += 1.02
		} else {
			units += 0.58
		}
	}
	return units * fontSize
}

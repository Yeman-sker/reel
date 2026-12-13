package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Liquid Precision (Scheme A) unified button tokens
var (
	colBtnIconIdle     = ui.Hex("#4F4D63")             // Crisp neutral icon color
	colBtnGhostHoverBg = ui.Hex("#F3EFFA")             // Mist Lilac hover surface
	colBtnGhostHoverBd = ui.RGBA(142, 114, 200, 0.22)  // Hover hairline
	colBtnActiveBg     = ui.Hex("#EFEAF9")             // Toggle-on surface
	colBtnActiveBd     = ui.RGBA(107, 79, 168, 0.30)   // Toggle-on hairline
	colBtnActiveTopRim = ui.RGBA(255, 255, 255, 0.55)  // Top specular rim on active toggle
	colBtnUtilBg       = ui.RGBA(243, 239, 250, 0.88)  // Soft tinted utility normal bg
	colBtnUtilHoverBg  = ui.Hex("#EAE1F8")             // Soft tinted utility hover bg
	colBtnUtilHoverBd  = ui.RGBA(107, 79, 168, 0.38)   // Soft tinted utility hover border
	colSegWellBg       = ui.RGBA(38, 33, 51, 0.052)    // Recessed segmented outer well
	colSegWellInsetTop = ui.RGBA(30, 28, 40, 0.06)     // 1px top inset shadow for physical depth
	colSegActiveBorder = ui.RGBA(38, 33, 51, 0.07)     // Active white card border
	colSegActiveShadow = ui.RGBA(34, 28, 52, 0.09)     // Active white card lift shadow
	colPillBg          = ui.RGBA(255, 255, 255, 0.84)  // Project pill normal bg
	colPillBorder      = ui.RGBA(38, 33, 51, 0.075)    // Project pill border
	colPillHoverBorder = ui.RGBA(142, 114, 200, 0.28)  // Project pill hover border
	colStatusGreenHalo = ui.RGBA(52, 199, 134, 0.18)   // Soft green glow ring
	colStatusAmberHalo = ui.RGBA(216, 154, 62, 0.20)   // Soft amber glow ring
)

// 1. Primary CTA Button (Welcome "打开项目" 32px & Topbar "导出" 26x26)
// Linear precision #5B55B4 flat solid, 1px deeper border, 1px crisp cool-white top highlight,
// and subtle neutral micro-shadow with hover lift & 0.5px press sink.
func drawPrimaryCTAButton(p *ui.Painter, r ui.Rect, rad float32, hovered, pressed bool) {
	box := r
	shadowY := float32(1.5)
	shadowBlur := float32(4.5)
	fill := colIrisCTA
	border := colIrisCTABorder

	switch {
	case pressed:
		box.Y += 0.5
		shadowY = 0.5
		shadowBlur = 2.0
		fill = colIrisCTAPressed
	case hovered:
		shadowY = 2.5
		shadowBlur = 7.0
		fill = colIrisCTAHover
		border = colIrisCTABorderHover
	}

	p.Shadow(box, rad, 0, shadowY, shadowBlur, 0, colIrisCTAShadow)
	p.Fill(box, fill, rad)
	p.Clip(box, rad, func() {
		p.Line(box.X+1, box.Y+1.25, box.X+box.W-1, box.Y+1.25, 1.0, colIrisCTATopHighlight)
	})
	p.Stroke(box, border, rad, 1.0)
}

// centerSquareRect centers a size×size viewBox inside r for crisp 24×24 Kubai icons.
func centerSquareRect(r ui.Rect, size float32) ui.Rect {
	return ui.Rect{
		X: r.X + (r.W-size)*0.5,
		Y: r.Y + (r.H-size)*0.5,
		W: size,
		H: size,
	}
}

// 2. Ghost / Toggle Icon Button (Topbar Still/Grid 26x26 & Transport 5 buttons 24x24)
// Transparent frameless idle -> Mist Lilac glass on hover -> persistent tinted rim when toggled on.
func (a *studioApp) ghostToggleIconBtn(
	c *ui.Context,
	size, rad, iconSize float32,
	iconName string,
	tipID, tipText, tipKey string,
	placement tooltipPlacement,
	active bool,
) ui.Element {
	el := ui.Box(c).Size(size, size).Cursor(ui.CursorPointer)
	hovered := el.Hovered() || a.isVerifyHovered(tipID)
	pressed := el.Pressed()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		box := r
		if pressed {
			box.Y += 0.5
		}
		iconCol := colBtnIconIdle
		switch {
		case active:
			bg := colBtnActiveBg
			if hovered {
				bg = colBtnUtilHoverBg
			}
			p.Fill(box, bg, rad)
			p.Clip(box, rad, func() {
				p.Line(box.X+1, box.Y+1.0, box.X+box.W-1, box.Y+1.0, 1.0, colBtnActiveTopRim)
			})
			p.Stroke(box, colBtnActiveBd, rad, 1.0)
			iconCol = colIrisCTA
		case hovered:
			p.Fill(box, colBtnGhostHoverBg, rad)
			p.Stroke(box, colBtnGhostHoverBd, rad, 1.0)
			iconCol = colIrisCTA
		}
		progress := a.iconAnims.Progress(tipID, iconName, hovered)
		drawKubaiIcon(p, iconName, centerSquareRect(box, iconSize), iconCol, progress, hovered || active)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, tipKey, r, placement)
		}
	})
}

// 3. Soft Tinted Utility Button (Inspector 24x24 Reset icon button)
func (a *studioApp) softUtilityIconBtn(
	c *ui.Context,
	size, rad, iconSize float32,
	iconName string,
	tipID, tipText string,
) ui.Element {
	el := ui.Box(c).Size(size, size).Cursor(ui.CursorPointer)
	hovered := el.Hovered() || a.isVerifyHovered(tipID)
	pressed := el.Pressed()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		box := r
		if pressed {
			box.Y += 0.5
		}
		bg := colBtnUtilBg
		bd := colBtnGhostHoverBd
		iconCol := colIrisDeep
		if hovered {
			bg = colBtnUtilHoverBg
			bd = colBtnUtilHoverBd
			iconCol = colIrisCTA
		}
		p.Fill(box, bg, rad)
		p.Stroke(box, bd, rad, 1.0)
		progress := a.iconAnims.Progress(tipID, iconName, hovered)
		drawKubaiIcon(p, iconName, centerSquareRect(box, iconSize), iconCol, progress, hovered)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, "", r, tipBelow)
		}
	})
}

// 4. Spring-Physics Sliding Segmented Control
// Second-order damped harmonic oscillator (stiffness=420, damping=32.5, mass=1.0, ζ≈0.793):
// crisp ~120ms travel, restrained ~1.7% overshoot, clean rest convergence, interruptible momentum.
const (
	segSpringStiffness  = 420.0
	segSpringDamping    = 32.5
	segSpringMass       = 1.0
	segSpringMaxDT      = 1.0 / 30.0
	segSpringMaxSubstep = 1.0 / 240.0
	segSpringPosEpsilon = 0.0008
	segSpringVelEpsilon = 0.008
)

type springState struct {
	pos      float64
	vel      float64
	target   float64
	lastTick time.Time
	active   bool
}

func (s *springState) Snap(pos float64) {
	s.pos = pos
	s.target = pos
	s.vel = 0
	s.active = false
}

func (s *springState) SetTarget(target float64, now time.Time) {
	s.target = target
	if math.Abs(s.pos-s.target) < segSpringPosEpsilon && math.Abs(s.vel) < segSpringVelEpsilon {
		s.pos = s.target
		s.vel = 0
		s.active = false
		return
	}
	if !s.active {
		s.lastTick = now
	}
	s.active = true
}

func (s *springState) Step(dt float64) {
	s.StepWith(dt, segSpringStiffness, segSpringDamping)
}

func (s *springState) StepWith(dt, stiffness, damping float64) {
	if !s.active || dt <= 0 || math.IsNaN(dt) || math.IsInf(dt, 0) {
		return
	}
	if dt > segSpringMaxDT {
		dt = segSpringMaxDT
	}
	rem := dt
	for rem > 1e-9 {
		h := rem
		if h > segSpringMaxSubstep {
			h = segSpringMaxSubstep
		}
		// Semi-implicit Euler substepping for unconditional stability & crisp responsiveness.
		acc := (stiffness*(s.target-s.pos) - damping*s.vel) / segSpringMass
		s.vel += acc * h
		s.pos += s.vel * h
		rem -= h
	}
	if math.Abs(s.pos-s.target) < segSpringPosEpsilon && math.Abs(s.vel) < segSpringVelEpsilon {
		s.pos = s.target
		s.vel = 0
		s.active = false
	}
}

func (s *springState) Advance(now time.Time) {
	s.AdvanceWith(now, segSpringStiffness, segSpringDamping)
}

func (s *springState) AdvanceWith(now time.Time, stiffness, damping float64) {
	if !s.active {
		return
	}
	if s.lastTick.IsZero() {
		s.lastTick = now
		return
	}
	dt := now.Sub(s.lastTick).Seconds()
	s.lastTick = now
	if dt > 0 {
		s.StepWith(dt, stiffness, damping)
	}
}

type segmentedControlState struct {
	spring       springState
	initialized  bool
	lastW        float32
	lastH        float32
	dragging     bool
	grabbedThumb bool
	dragMoved    bool
	dragStartX   float32
	dragOffset   float64
	pressedIdx   int
	wasPressed   bool
	pressed      bool
}

func (a *studioApp) segmentState(key string, initialIdx int) *segmentedControlState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.segments == nil {
		a.segments = make(map[string]*segmentedControlState)
	}
	st, ok := a.segments[key]
	if !ok {
		st = &segmentedControlState{pressedIdx: -1}
		st.spring.Snap(float64(initialIdx))
		st.initialized = true
		a.segments[key] = st
	}
	return st
}

func (a *studioApp) hasActiveSegments() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, st := range a.segments {
		if st.spring.active || st.dragging {
			return true
		}
	}
	return false
}

func clampSegIdx(idx, n int) int {
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

// handlePointer implements native macOS Click-on-Release + direct thumb drag (>3px).
// Pressing a non-selected option never fires onSelect or launches the spring early;
// releasing inside the control commits the target and launches the spring, while
// dragging outside the control before releasing cancels cleanly.
func (st *segmentedControlState) handlePointer(
	now time.Time,
	n, selectedIdx int,
	pad, gap float32,
	hovered, pressed, hasPtr bool,
	px, py, w, h float32,
) (hoverIdx int, committedIdx int, shouldCommit bool, kickAnim bool) {
	hoverIdx = -1
	committedIdx = selectedIdx
	if w <= 0 {
		w = 1
	}
	if h <= 0 {
		h = 26
	}
	innerW := max(w-pad*2, 1)
	slotW := (innerW - gap*float32(n-1)) / float32(n)
	stride := max(slotW+gap, 1)

	inBounds := hovered
	var ptrSlot float64
	if hasPtr {
		inBounds = px >= 0 && px <= w && py >= 0 && py <= h
		ptrSlot = float64(px-pad-slotW*0.5) / float64(stride)
		if inBounds {
			hoverIdx = clampSegIdx(int(math.Floor(float64(px-pad)/float64(stride))), n)
		}
	}

	if pressed && !st.wasPressed {
		// Mouse down: record press/grab state only — NEVER fire onSelect or launch spring early.
		st.dragging = true
		st.dragMoved = false
		st.dragStartX = px
		st.pressedIdx = hoverIdx
		if hasPtr && math.Abs(ptrSlot-st.spring.pos) <= 0.55 {
			st.grabbedThumb = true
			st.dragOffset = ptrSlot - st.spring.pos
		} else {
			st.grabbedThumb = false
			st.dragOffset = 0
		}
	} else if pressed && st.dragging {
		if st.grabbedThumb && hasPtr {
			if math.Abs(float64(px-st.dragStartX)) > 3.0 {
				st.dragMoved = true
			}
			if st.dragMoved {
				desired := clampRange(ptrSlot-st.dragOffset, 0, float64(n-1))
				st.spring.vel = (desired - st.spring.pos) * 18.0
				st.spring.pos = desired
				st.spring.target = desired
				st.spring.lastTick = now
				st.spring.active = false
			}
		} else {
			if inBounds {
				st.pressedIdx = hoverIdx
			} else {
				st.pressedIdx = -1
			}
		}
	} else if !pressed && st.dragging {
		wasMoved := st.dragMoved
		st.dragging = false
		st.dragMoved = false
		st.grabbedThumb = false
		st.pressedIdx = -1

		if wasMoved {
			// Direct thumb drag release: snap to nearest slot and commit.
			snapped := clampSegIdx(int(math.Round(st.spring.pos)), n)
			st.spring.SetTarget(float64(snapped), now)
			kickAnim = true
			if snapped != selectedIdx {
				committedIdx = snapped
				shouldCommit = true
			}
		} else if inBounds && hoverIdx >= 0 {
			// Click-on-Release inside control bounds: launch spring & commit now.
			targetIdx := hoverIdx
			if targetIdx != selectedIdx {
				st.spring.SetTarget(float64(targetIdx), now)
				kickAnim = true
				committedIdx = targetIdx
				shouldCommit = true
			}
		}
		// If released outside control bounds without dragging thumb -> cancel cleanly.
	}

	st.wasPressed = pressed
	st.pressed = pressed
	return hoverIdx, committedIdx, shouldCommit, kickAnim
}

// springSegmentedControl renders a recessed well with a single continuous sliding liquid-glass
// white thumb driven by second-order spring physics, velocity-coupled micro-stretch, continuous
// text-color interpolation, Click-on-Release activation, and direct drag-to-slide.
func (a *studioApp) springSegmentedControl(
	c *ui.Context,
	id, tipText string,
	labels []string,
	selectedIdx int,
	font string,
	onSelect func(idx int),
) {
	n := len(labels)
	if n == 0 {
		return
	}
	selectedIdx = clampSegIdx(selectedIdx, n)
	st := a.segmentState(id, selectedIdx)
	now := time.Now()

	// Sync external selection changes (e.g. verify-shots or project reload) into spring target.
	activelyDragging := st.dragging && st.dragMoved
	if !activelyDragging && math.Abs(st.spring.target-float64(selectedIdx)) > 1e-6 {
		st.spring.SetTarget(float64(selectedIdx), now)
		a.kickAnimLoop()
	}

	const pad = float32(3)
	const gap = float32(3)

	well := ui.Row(c.Key(id)).
		FillWidth().
		Height(26).
		Padding(pad).
		Gap(gap).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	hovered := well.Hovered()
	pressed := well.Pressed()

	px, py, hasPtr := well.PointerPosition()
	hoverIdx, committedIdx, shouldCommit, kickAnim := st.handlePointer(
		now, n, selectedIdx, pad, gap, hovered, pressed, hasPtr, px, py, st.lastW, st.lastH,
	)
	if kickAnim {
		a.kickAnimLoop()
	}
	if shouldCommit && onSelect != nil {
		onSelect(committedIdx)
	}

	// Advance spring whenever not actively dragging the thumb.
	if !(st.dragging && st.dragMoved) {
		st.spring.Advance(now)
	}

	curPos := st.spring.pos
	curVel := st.spring.vel
	pressedSlot := st.pressedIdx

	well.Draw(func(p *ui.Painter, r ui.Rect) {
		st.lastW = r.W
		st.lastH = r.H

		// Recessed physical outer well + 1px subtle top inset shadow.
		p.Fill(r, colSegWellBg, radiusIconBtn)
		p.Clip(r, radiusIconBtn, func() {
			p.Line(r.X+1, r.Y+0.75, r.X+r.W-1, r.Y+0.75, 1.0, colSegWellInsetTop)
		})

		// Subtle pressed-slot highlight when holding mouse down on a non-selected option (before release)
		innerW := max(r.W-pad*2, 1)
		slotW := (innerW - gap*float32(n-1)) / float32(n)
		stride := slotW + gap
		if pressedSlot >= 0 && pressedSlot != selectedIdx && !st.dragMoved {
			slotRect := ui.Rect{
				X: r.X + pad + float32(pressedSlot)*stride,
				Y: r.Y + pad,
				W: slotW,
				H: max(r.H-pad*2, 1),
			}
			p.Fill(slotRect, ui.RGBA(38, 33, 51, 0.055), radiusSegItem)
		}

		// Single continuous sliding liquid-glass white thumb with velocity-coupled micro-stretch.
		clampedPos := clampRange(curPos, -0.06, float64(n-1)+0.06)

		speed := math.Abs(curVel)
		stretch := math.Min(0.025, speed*0.0032) // strictly <= 2.5% horizontal stretch
		thumbW := slotW * float32(1.0+stretch)
		thumbH := float32(20.0) * float32(1.0-stretch*0.35)
		if st.grabbedThumb && (pressed || st.dragging) {
			thumbW -= 0.4
			thumbH -= 0.6
		}
		centerX := r.X + pad + float32(clampedPos)*stride + slotW*0.5
		centerY := r.Y + r.H*0.5
		thumbRect := ui.Rect{
			X: centerX - thumbW*0.5,
			Y: centerY - thumbH*0.5,
			W: thumbW,
			H: thumbH,
		}
		// Keep thumb cleanly inside the well's inner bounds even during slight overshoot.
		minX := r.X + pad - 0.5
		maxX := r.X + r.W - pad + 0.5 - thumbW
		if thumbRect.X < minX {
			thumbRect.X = minX
		}
		if thumbRect.X > maxX {
			thumbRect.X = maxX
		}

		p.Shadow(thumbRect, radiusSegItem, 0, 1.5, 5, 0, colSegActiveShadow)
		p.Fill(thumbRect, colGlassSolid, radiusSegItem)
		p.Stroke(thumbRect, colSegActiveBorder, radiusSegItem, 1.0)

		if hovered || a.isForcedTooltip(id) {
			a.registerTooltip(id, tipText, "", r, tipBelow)
		}
	}).Children(func() {
		for i, label := range labels {
			coverage := kubaiClamp(1.0-math.Abs(curPos-float64(i)), 0, 1)
			col := colInkSecondary.Mix(colInkPrimary, float32(coverage))
			if hovered && hoverIdx == i && coverage < 0.5 {
				col = col.Mix(colInkPrimary, 0.55)
			}
			if pressedSlot == i && coverage < 0.5 {
				col = colInkPrimary
			}
			w := 400
			if coverage >= 0.5 {
				w = 500
			}
			ui.Row(c.Key(fmt.Sprintf("%s-opt-%d", id, i))).
				Grow(1).
				Height(20).
				Justify(ui.Center).
				AlignItems(ui.Center).
				Children(func() {
					t := ui.Text(c, label).Font(font).FontSize(10.5).FontWeight(w).TextColor(col).SingleLine()
					if font == fontMono {
						t.FontFeatures("tnum")
					}
				})
		}
	})
}

// 5a. Interactive Project Pill (Topbar ● Halcyon -> hover crisp white + iris hairline -> click opens project)
func (a *studioApp) projectPillBtn(
	c *ui.Context,
	shortTitle, tipText string,
	hasDiag bool,
) ui.Element {
	el := ui.Row(c).
		Height(26).
		Padding(0, 10).
		AlignItems(ui.Center).
		Gap(7).
		Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	dotCol := colStatusGreen
	haloCol := colStatusGreenHalo
	if hasDiag {
		dotCol = colStatusAmber
		haloCol = colStatusAmberHalo
	}
	return el.
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := r
			if pressed {
				box.Y += 0.5
			}
			bg := colPillBg
			bd := colPillBorder
			if hovered {
				bg = colGlassSolid
				bd = colPillHoverBorder
			}
			p.Shadow(box, radiusBrand, 0, 2, 7, 0, colShadowContact)
			p.Fill(box, bg, radiusBrand)
			p.Clip(box, radiusBrand, func() {
				p.Line(box.X+1, box.Y+1.0, box.X+box.W-1, box.Y+1.0, 1.0, colGlassRim)
			})
			p.Stroke(box, bd, radiusBrand, 1.0)
			if hovered || a.isForcedTooltip("brand-pill") {
				a.registerTooltip("brand-pill", tipText, "", r, tipBelow)
			}
		}).
		Children(func() {
			ui.Box(c).Size(10, 10).Draw(func(p *ui.Painter, r ui.Rect) {
				cx := r.X + r.W*0.5
				cy := r.Y + r.H*0.5
				p.Fill(ui.Rect{X: cx - 5, Y: cy - 5, W: 10, H: 10}, haloCol, 5)
				p.Fill(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, dotCol, 3)
			})
			ui.Text(c, shortTitle).Font(fontDisplay).FontSize(11.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
		})
}

// 5b. Interactive Timecode Pill (Transport 00:03.67 <-> f220 / 360 click toggle)
func formatTransportReadout(tc string, currentFrame, totalFrames int, showFrames bool) (primary, secondary string) {
	if showFrames {
		return fmt.Sprintf("f%d", currentFrame), fmt.Sprintf(" / %d", totalFrames)
	}
	if dot := strings.IndexByte(tc, '.'); dot >= 0 {
		return tc[:dot], tc[dot:]
	}
	return tc, ""
}

func (a *studioApp) timecodePillBtn(
	c *ui.Context,
	primary, secondary string,
) ui.Element {
	el := ui.Row(c).
		Height(22).
		Padding(0, 7).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	return el.
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := r
			if pressed {
				box.Y += 0.5
			}
			if hovered {
				p.Fill(box, colBtnGhostHoverBg, radiusSegItem)
				p.Stroke(box, colBtnGhostHoverBd, radiusSegItem, 1.0)
			}
			if hovered || a.isForcedTooltip("tr-timecode") {
				a.registerTooltip("tr-timecode", "点击切换时间码 / 帧号", "", r, tipAbove)
			}
		}).
		Children(func() {
			ui.Text(c, primary).Font(fontMono).FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(colInkPrimary).SingleLine()
			if secondary != "" {
				ui.Text(c, secondary).Font(fontMono).FontSize(11).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()
			}
		})
}

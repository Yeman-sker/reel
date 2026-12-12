package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	sliderDetentThreshold = 0.035 // ±3.5% track width magnetic detent zone
	sliderDoubleClickMS   = 320   // double-click window to reset to default
	sliderSpringStiffness = 440.0
	sliderSpringDamping   = 34.0
)

var (
	colSliderTrackBase  = ui.RGBA(30, 36, 52, 0.12)
	colSliderDetent     = ui.RGBA(107, 79, 168, 0.30)
	colSliderDetentSnap = ui.RGBA(107, 79, 168, 0.72)
	colSliderDragHalo   = ui.RGBA(142, 114, 200, 0.24)
)

type sliderSpec struct {
	Key         string
	Label       string
	Value       float64
	Min         float64
	Max         float64
	DefaultVal  float64
	HasDefault  bool
	Bipolar     bool
	Accent      bool
	FormatValue func(v float64) string
	OnCommit    func(v float64)
}

type sliderDragState struct {
	dragging       bool
	verifyDragging bool
	hovered        bool
	wasPressed     bool
	snappedDetent  bool
	value         float64
	lastW         float32
	lastClickAt   time.Time

	trackHSpring springState // 3.0px idle -> 4.5px hover/drag
	thumbRSpring springState // 5.5px idle -> 6.5px hover -> 7.0px drag
	haloSpring   springState // 0 -> 1 soft lavender glow while dragging
	valColSpring springState // 0 (secondary) -> 1 (primary ink)
}

func (s *sliderDragState) hasActiveAnim() bool {
	return s.trackHSpring.active || s.thumbRSpring.active || s.haloSpring.active || s.valColSpring.active
}

// sliderFillInterval computes normalized [start, end] in [0, 1] for standard or bipolar center-fill sliders.
func sliderFillInterval(frac, defaultFrac float64, bipolar bool) (startFrac, endFrac float64) {
	f := clampRange(frac, 0, 1)
	if !bipolar {
		return 0, f
	}
	d := clampRange(defaultFrac, 0, 1)
	if f < d {
		return f, d
	}
	return d, f
}

// applyMagneticDetent snaps frac to defaultFrac when within ±threshold (3.5% track width).
func applyMagneticDetent(frac, defaultFrac, threshold float64) (float64, bool) {
	f := clampRange(frac, 0, 1)
	d := clampRange(defaultFrac, 0, 1)
	if math.Abs(f-d) <= threshold {
		return d, true
	}
	return f, false
}

func (a *studioApp) sliderState(key string, initial float64) *sliderDragState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sliders == nil {
		a.sliders = make(map[string]*sliderDragState)
	}
	st, ok := a.sliders[key]
	if !ok {
		st = &sliderDragState{value: initial}
		st.trackHSpring.Snap(3.0)
		st.thumbRSpring.Snap(5.5)
		st.haloSpring.Snap(0.0)
		st.valColSpring.Snap(0.0)
		a.sliders[key] = st
	}
	return st
}

func (a *studioApp) hasActiveSliders() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, st := range a.sliders {
		if st.hasActiveAnim() || st.dragging {
			return true
		}
	}
	return false
}

// precisionSlider renders an inspector precision slider with:
//   - bipolar center-fill support (e.g. -500ms..+500ms anchored at 0ms)
//   - subtle detent notch at the default anchor with ±3.5% magnetic snap
//   - spring-animated track height (3.0 -> 4.5px), pearl thumb (11 -> 13 -> 14px), and drag halo
//   - double-click on track or value readout to reset to default
func (a *studioApp) precisionSlider(c *ui.Context, spec sliderSpec) {
	st := a.sliderState(spec.Key, spec.Value)
	now := time.Now()

	span := max(spec.Max-spec.Min, 1e-6)
	defaultFrac := clampRange((spec.DefaultVal-spec.Min)/span, 0, 1)

	displayVal := spec.Value
	if st.dragging {
		displayVal = st.value
	} else {
		st.value = spec.Value
		st.snappedDetent = spec.HasDefault && math.Abs(spec.Value-spec.DefaultVal) < span*0.005
	}

	resetToDefault := func() {
		if !spec.HasDefault {
			return
		}
		st.dragging = false
		st.value = spec.DefaultVal
		st.snappedDetent = true
		displayVal = spec.DefaultVal
		if spec.OnCommit != nil {
			spec.OnCommit(spec.DefaultVal)
		}
	}

	ui.Column(c.Key("ps-"+spec.Key)).FillWidth().Gap(5).Children(func() {
		// Smoothly interpolate value readout color from secondary to primary ink on hover/drag.
		targetColT := 0.0
		if st.hovered || st.dragging {
			targetColT = 1.0
		}
		if math.Abs(st.valColSpring.target-targetColT) > 1e-4 {
			st.valColSpring.SetTarget(targetColT, now)
			a.kickAnimLoop()
		}
		st.valColSpring.AdvanceWith(now, sliderSpringStiffness, sliderSpringDamping)
		valCol := colInkSecondary.Mix(colInkPrimary, float32(clampRange(st.valColSpring.pos, 0, 1)))

		valText := spec.FormatValue(displayVal)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, spec.Label).Font(fontUI).FontSize(11.5).FontWeight(400).TextColor(colInkLabel).SingleLine()
			ui.Spacer(c)
			valBox := ui.Box(c.Key("ps-val-" + spec.Key)).Cursor(ui.CursorPointer)
			if spec.HasDefault && valBox.Clicked() {
				if !st.lastClickAt.IsZero() && now.Sub(st.lastClickAt) <= sliderDoubleClickMS*time.Millisecond {
					st.lastClickAt = time.Time{}
					resetToDefault()
				} else {
					st.lastClickAt = now
				}
			}
			valBox.Children(func() {
				ui.Text(c, valText).Font(fontMono).FontSize(10.5).FontWeight(400).FontFeatures("tnum").TextColor(valCol).SingleLine()
			})
		})

		trackEl := ui.Box(c.Key("ps-track-" + spec.Key)).Height(20).FillWidth().Cursor(ui.CursorPointer)
		hovered := trackEl.Hovered() || st.verifyDragging
		st.hovered = hovered
		pressed := trackEl.Pressed()

		if !st.verifyDragging {
			if px, _, ok := trackEl.PointerPosition(); ok {
				if pressed && !st.wasPressed {
					// Check double-click on track to reset directly to default anchor.
					if spec.HasDefault && !st.lastClickAt.IsZero() && now.Sub(st.lastClickAt) <= sliderDoubleClickMS*time.Millisecond {
						st.lastClickAt = time.Time{}
						resetToDefault()
						st.wasPressed = pressed
						goto animateSprings
					}
					st.lastClickAt = now
				}
				if pressed {
					w := max(st.lastW, 1)
					pad := float32(7)
					rawFrac := float64(px-pad) / float64(max(w-pad*2, 1))
					rawFrac = clampRange(rawFrac, 0, 1)
					snapped := false
					if spec.HasDefault {
						rawFrac, snapped = applyMagneticDetent(rawFrac, defaultFrac, sliderDetentThreshold)
					}
					st.dragging = true
					st.snappedDetent = snapped
					st.value = spec.Min + rawFrac*span
					displayVal = st.value
				} else if st.dragging {
					st.dragging = false
					committed := st.value
					if spec.OnCommit != nil {
						spec.OnCommit(committed)
					}
				}
			} else if st.dragging && !pressed {
				st.dragging = false
				if spec.OnCommit != nil {
					spec.OnCommit(st.value)
				}
			}
		}
		st.wasPressed = pressed

	animateSprings:
		targetTrackH := 3.0
		targetThumbR := 5.5 // 11px diameter idle
		targetHalo := 0.0
		if st.dragging {
			targetTrackH = 4.5
			targetThumbR = 7.0 // 14px diameter drag
			targetHalo = 1.0
		} else if hovered {
			targetTrackH = 4.5
			targetThumbR = 6.5 // 13px diameter hover
		}

		if math.Abs(st.trackHSpring.target-targetTrackH) > 1e-4 {
			st.trackHSpring.SetTarget(targetTrackH, now)
			a.kickAnimLoop()
		}
		if math.Abs(st.thumbRSpring.target-targetThumbR) > 1e-4 {
			st.thumbRSpring.SetTarget(targetThumbR, now)
			a.kickAnimLoop()
		}
		if math.Abs(st.haloSpring.target-targetHalo) > 1e-4 {
			st.haloSpring.SetTarget(targetHalo, now)
			a.kickAnimLoop()
		}
		st.trackHSpring.AdvanceWith(now, sliderSpringStiffness, sliderSpringDamping)
		st.thumbRSpring.AdvanceWith(now, sliderSpringStiffness, sliderSpringDamping)
		st.haloSpring.AdvanceWith(now, sliderSpringStiffness, sliderSpringDamping)

		curTrackH := float32(clampRange(st.trackHSpring.pos, 2.5, 5.2))
		curThumbR := float32(clampRange(st.thumbRSpring.pos, 5.0, 7.6))
		curHalo := float32(clampRange(st.haloSpring.pos, 0, 1))

		trackEl.Draw(func(p *ui.Painter, r ui.Rect) {
			st.lastW = r.W
			pad := float32(7)
			trackW := max(r.W-pad*2, 1)
			cy := r.Y + r.H*0.5

			frac := clampRange((displayVal-spec.Min)/span, 0, 1)
			thumbX := r.X + pad + float32(frac)*trackW

			// Base frosted track
			trackRect := ui.Rect{X: r.X + pad, Y: cy - curTrackH/2, W: trackW, H: curTrackH}
			p.Fill(trackRect, colSliderTrackBase, curTrackH/2)

			// Default detent anchor notch: strictly interior only (never draw stray tick at 0% or 100% rail endpoints)
			if spec.HasDefault && defaultFrac > 0.05 && defaultFrac < 0.95 {
				detentX := r.X + pad + float32(defaultFrac)*trackW
				detentCol := colSliderDetent
				if st.snappedDetent {
					detentCol = colSliderDetentSnap
				}
				notchH := curTrackH + 4.0
				p.Fill(ui.Rect{X: detentX - 1.0, Y: cy - notchH/2, W: 2.0, H: notchH}, detentCol, 1.0)
			}

			// Active fill (bipolar from default center OR standard from left)
			fillStart, fillEnd := sliderFillInterval(frac, defaultFrac, spec.Bipolar)
			fx0 := r.X + pad + float32(fillStart)*trackW
			fw := float32(fillEnd-fillStart) * trackW
			if fw > 0.5 {
				fillCol := colIrisSoft
				if spec.Accent || st.dragging {
					fillCol = colIrisMid
				}
				p.Fill(ui.Rect{X: fx0, Y: cy - curTrackH/2, W: fw, H: curTrackH}, fillCol, curTrackH/2)
			}

			// Soft lavender drag halo (rgba(142,114,200,0.24))
			if curHalo > 0.02 {
				haloR := curThumbR + 3.5*curHalo
				haloCol := colSliderDragHalo.Alpha(0.24 * curHalo)
				p.Fill(ui.Rect{X: thumbX - haloR, Y: cy - haloR, W: haloR * 2, H: haloR * 2}, haloCol, haloR)
			} else if spec.Accent {
				glowR := curThumbR + 2.0
				p.Fill(ui.Rect{X: thumbX - glowR, Y: cy - glowR, W: glowR * 2, H: glowR * 2}, colIrisSoftGlow, glowR)
			}

			// Pearl circular thumb with spring-driven radius
			thumbBox := ui.Rect{X: thumbX - curThumbR, Y: cy - curThumbR, W: curThumbR * 2, H: curThumbR * 2}
			p.Shadow(thumbBox, curThumbR, 0, 1.5, 5, 0, ui.RGBA(34, 28, 52, 0.16))
			p.Fill(thumbBox, colGlassSolid, curThumbR)
			if spec.Accent || st.dragging || st.snappedDetent {
				p.Stroke(thumbBox, colIrisDeep, curThumbR, 1.5)
			} else {
				p.Stroke(thumbBox, colIrisSoft, curThumbR, 1.1)
			}
		})
	})
}

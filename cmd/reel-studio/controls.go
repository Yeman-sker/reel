package main

import (
	"github.com/egoist/mygo/ui"
)

// Luminous Pearl Liquid Glass design tokens & macOS CJK/Latin typography
const (
	fontUI      = "PingFang SC, SF Pro Text, -apple-system, Hiragino Sans GB"
	fontDisplay = "SF Pro Display, PingFang SC, -apple-system, Hiragino Sans GB"
	fontMono    = "SF Mono, Menlo, PingFang SC"
)

func pearlTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = colPearlBg
	t.Surface = colGlassSurface
	t.SurfaceHover = colGlassHover
	t.SurfacePressed = colGlassRecessed
	t.Border = colHairlineLight
	t.Text = colInkPrimary
	t.TextMuted = colInkSecondary
	t.Accent = colChampagne
	t.Font = fontUI
	t.FontSize = 13
	return t
}

var (
	colPearlBg        = ui.RGB(244, 244, 247)
	colGlassSurface   = ui.RGBA(255, 255, 255, 0.76)
	colGlassCard      = ui.RGBA(255, 255, 255, 0.82)
	colGlassSolid     = ui.RGB(255, 255, 255)
	colGlassRecessed  = ui.RGBA(30, 36, 52, 0.055)
	colGlassHover     = ui.RGBA(255, 255, 255, 0.94)
	colGlassRim       = ui.RGBA(255, 255, 255, 0.92)
	colHairlineLight  = ui.RGBA(28, 34, 48, 0.075)
	colHairlineSoft   = ui.RGBA(28, 34, 48, 0.045)
	colShadowAmbient  = ui.RGBA(26, 32, 48, 0.08)
	colShadowContact  = ui.RGBA(26, 32, 48, 0.045)
	colShadowViewport = ui.RGBA(26, 32, 48, 0.14)

	colInkPrimary   = ui.RGB(28, 31, 38)
	colInkSecondary = ui.RGB(94, 102, 118)
	colInkMuted     = ui.RGB(142, 148, 162)

	colCharcoal     = ui.RGB(42, 44, 49)
	colCharcoalTop  = ui.RGBA(255, 255, 255, 0.20)
	colChampagne    = ui.RGB(214, 178, 114)
	colChampagneHi  = ui.RGB(234, 206, 154)
	colChampagneSoft = ui.RGBA(214, 178, 114, 0.22)
	colChampagneGlow = ui.RGBA(214, 178, 114, 0.42)

	colStatusGreen = ui.RGB(52, 199, 134)
	colStatusAmber = ui.RGB(228, 162, 54)
)

// drawGlassIsland paints a frosted liquid glass surface with soft multi-layer
// diffused shadow, translucent pearl fill, and crisp specular white inner rim.
func drawGlassIsland(p *ui.Painter, r ui.Rect, radius float32) {
	p.Shadow(r, radius, 0, 14, 34, 0, colShadowAmbient)
	p.Shadow(r, radius, 0, 3, 8, 0, colShadowContact)
	p.Fill(r, colGlassSurface, radius)
	p.Stroke(r, colHairlineLight, radius, 1)
	inner := ui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 0), H: max(r.H-1.5, 0)}
	p.Stroke(inner, colGlassRim, max(radius-0.75, 0), 1.2)
}

type sliderDragState struct {
	dragging bool
	value    float64
	lastW    float32
}

// precisionSlider renders a custom ultra-refined horizontal slider with frosted track,
// luminous champagne-gold active fill, and glowing pearl thumb.
func (a *studioApp) precisionSlider(
	c *ui.Context,
	key string,
	label string,
	valText string,
	value float64,
	minV, maxV float64,
	accentGold bool,
	onCommit func(v float64),
) {
	st := a.sliderState(key, value)
	displayVal := value
	if st.dragging {
		displayVal = st.value
	}

	ui.Column(c.Key("ps-"+key)).FillWidth().Gap(7).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).Font(fontUI).FontSize(13).FontWeight(400).TextColor(colInkPrimary).SingleLine()
			ui.Spacer(c)
			ui.Text(c, valText).Font(fontMono).FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(colInkSecondary).SingleLine()
		})

		trackEl := ui.Box(c.Key("ps-track-" + key)).Height(24).FillWidth().Cursor(ui.CursorPointer)
		if px, _, ok := trackEl.PointerPosition(); ok {
			pressed := trackEl.Pressed()
			if pressed {
				w := max(st.lastW, 1)
				pad := float32(9)
				frac := float64(px-pad) / float64(max(w-pad*2, 1))
				frac = clampRange(frac, 0, 1)
				st.dragging = true
				st.value = minV + frac*(maxV-minV)
				displayVal = st.value
			} else if st.dragging {
				st.dragging = false
				committed := st.value
				onCommit(committed)
			}
		} else if st.dragging && !trackEl.Pressed() {
			st.dragging = false
			onCommit(st.value)
		}

		trackEl.Draw(func(p *ui.Painter, r ui.Rect) {
			st.lastW = r.W
			pad := float32(9)
			trackW := max(r.W-pad*2, 1)
			cy := r.Y + r.H*0.5
			trackH := float32(4.5)

			frac := float32(clampRange((displayVal-minV)/max(maxV-minV, 1e-6), 0, 1))
			thumbX := r.X + pad + frac*trackW

			// Base frosted track
			trackRect := ui.Rect{X: r.X + pad, Y: cy - trackH/2, W: trackW, H: trackH}
			p.Fill(trackRect, ui.RGBA(30, 36, 52, 0.12), trackH/2)

			// Active fill (neutral silver-gray or luminous champagne gold)
			fillCol := ui.RGBA(30, 36, 52, 0.24)
			if accentGold || st.dragging {
				fillCol = colChampagne
			}
			activeW := max(thumbX-(r.X+pad), 0)
			if activeW > 0 {
				p.Fill(ui.Rect{X: r.X + pad, Y: cy - trackH/2, W: activeW, H: trackH}, fillCol, trackH/2)
			}

			// Pearl circular thumb with soft shadow & champagne glow when active
			thumbR := float32(8.5)
			thumbBox := ui.Rect{X: thumbX - thumbR, Y: cy - thumbR, W: thumbR * 2, H: thumbR * 2}
			if accentGold || st.dragging {
				glowBox := ui.Rect{X: thumbX - thumbR - 3, Y: cy - thumbR - 3, W: (thumbR + 3) * 2, H: (thumbR + 3) * 2}
				p.Fill(glowBox, colChampagneSoft, thumbR+3)
			}
			p.Shadow(thumbBox, thumbR, 0, 2, 7, 0, ui.RGBA(24, 30, 44, 0.18))
			p.Fill(thumbBox, colGlassSolid, thumbR)
			if accentGold || st.dragging {
				p.Stroke(thumbBox, colChampagne, thumbR, 1.6)
			} else {
				p.Stroke(thumbBox, colHairlineLight, thumbR, 1.0)
			}
		})
	})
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
		a.sliders[key] = st
	}
	return st
}

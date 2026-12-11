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

// Concentric Corner Radius System (20 -> 16 -> 12 -> 10 -> 9 -> 8 -> 4)
// Obeys R_inner ≈ R_outer - padding so every surface feels warm and calm without bubble-pill excess.
const (
	radiusIsland    float32 = 20 // Floating glass islands (Inspector, Timeline, Welcome card)
	radiusViewport  float32 = 16 // Primary optical viewport canvas
	radiusTransport float32 = 16 // Floating transport dock
	radiusCard      float32 = 12 // Filmstrip clip cards, brand bar, primary CTAs, segmented wells, emblem plate
	radiusIconBtn   float32 = 10 // Ghost icon button & transport icon hover/active fills
	radiusControl   float32 = 9  // Segmented active card (12 - 3 padding), Reset chip, Play button
	radiusSmall     float32 = 8  // Bottom Cue track groove, diagnostic well, focus frame hairline
	radiusMicro     float32 = 4  // Optical viewfinder L-bracket corner radius & playhead cap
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
	t.Accent = colIrisMid
	t.Radius = radiusControl
	t.Font = fontUI
	t.FontSize = 13
	return t
}

var (
	colPearlBg        = ui.RGB(245, 244, 249)
	colGlassSurface   = ui.RGBA(255, 255, 255, 0.78)
	colGlassCard      = ui.RGBA(255, 255, 255, 0.84)
	colGlassSolid     = ui.RGB(255, 255, 255)
	colGlassRecessed  = ui.RGBA(38, 33, 51, 0.052)
	colGlassHover     = ui.RGBA(255, 255, 255, 0.94)
	colGlassRim       = ui.RGBA(255, 255, 255, 0.92)
	colHairlineLight  = ui.RGBA(38, 33, 51, 0.075)
	colHairlineSoft   = ui.RGBA(38, 33, 51, 0.048)
	colShadowAmbient  = ui.RGBA(34, 28, 52, 0.08)
	colShadowContact  = ui.RGBA(34, 28, 52, 0.045)
	colShadowViewport = ui.RGBA(34, 28, 52, 0.14)

	colInkPrimary   = ui.RGB(30, 28, 40)
	colInkSecondary = ui.RGB(94, 92, 112)
	colInkMuted     = ui.RGB(142, 140, 158)

	// 5-Tier Iris / Lavender Accent System (strictly hierarchical, zero flat wash)
	colIrisMist     = ui.Hex("#F3EFFA")            // Tier 1: Mist Lilac (light surfaces, hover fills)
	colIrisSoft     = ui.Hex("#CFC2EA")            // Tier 2: Soft Lavender (structural hairlines, outer rings, subtle halos)
	colIrisSoftGlow = ui.RGBA(207, 194, 234, 0.36) // Tier 2: Diffused lavender glow
	colIrisMid      = ui.Hex("#8E72C8")            // Tier 3: Morandi Iris (active slider fills, playhead needle, active clip edge)
	colIrisDeep     = ui.Hex("#6B4FA8")            // Tier 4: Deep Iris (playhead cap, viewfinder L-brackets, active cue core, reset text)
	colIrisDeepGlow = ui.RGBA(107, 79, 168, 0.30)  // Tier 4: Focused iris shadow

	// Tier 5: Royal Iris Gradient for primary CTA buttons (Export / Open Project)
	colIrisCTATop      = ui.Hex("#7B5EC2")            // Normal top
	colIrisCTABot      = ui.Hex("#6448A8")            // Normal bottom (>6:1 contrast with white)
	colIrisCTAHoverTop = ui.Hex("#876BD0")            // Hover top
	colIrisCTAHoverBot = ui.Hex("#6F53B6")            // Hover bottom
	colIrisCTAPressed  = ui.Hex("#5A3F9B")            // Pressed fill
	colIrisRoyal       = ui.Hex("#5C419E")            // Emblem aperture dot
	colIrisCTARim      = ui.RGBA(243, 239, 250, 0.42) // 1px soft lavender top inner highlight
	colIrisCTABorder   = ui.RGBA(92, 65, 158, 0.28)   // Crisp iris outer hairline
	colIrisCTAShadow   = ui.RGBA(107, 79, 168, 0.26)  // Luminous iris diffused shadow (zero muddy black)
	colIrisCTAContact  = ui.RGBA(92, 65, 158, 0.14)   // Soft contact shadow

	colStatusGreen = ui.RGB(52, 199, 134)
	colStatusAmber = ui.RGB(216, 154, 62)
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

// drawPrimaryIrisButton paints a luminous Royal Iris primary CTA with subtle vertical
// gradient, soft iris diffused shadow, and 1px lavender inner highlight rim.
func drawPrimaryIrisButton(p *ui.Painter, r ui.Rect, rad float32, hovered, pressed bool) {
	p.Shadow(r, rad, 0, 8, 22, 0, colIrisCTAShadow)
	p.Shadow(r, rad, 0, 2, 6, 0, colIrisCTAContact)
	switch {
	case pressed:
		p.Fill(r, colIrisCTAPressed, rad)
	case hovered:
		p.FillGradient(r, ui.LinearGradient{From: colIrisCTAHoverTop, To: colIrisCTAHoverBot, Angle: 180}, rad)
	default:
		p.FillGradient(r, ui.LinearGradient{From: colIrisCTATop, To: colIrisCTABot, Angle: 180}, rad)
	}
	p.Stroke(r, colIrisCTABorder, rad, 1)
	inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(r.W-2, 0), H: max(r.H-2, 0)}
	p.Stroke(inner, colIrisCTARim, max(rad-1, 0), 1)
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

			// Active fill: Tier 3 Morandi Iris for primary/dragging, Tier 2 Soft Lavender for secondary
			fillCol := colIrisSoft
			if accentGold || st.dragging {
				fillCol = colIrisMid
			}
			activeW := max(thumbX-(r.X+pad), 0)
			if activeW > 0 {
				p.Fill(ui.Rect{X: r.X + pad, Y: cy - trackH/2, W: activeW, H: trackH}, fillCol, trackH/2)
			}

			// Pearl circular thumb with Tier 2 lavender halo & Tier 4 deep iris rim when active
			thumbR := float32(8.5)
			thumbBox := ui.Rect{X: thumbX - thumbR, Y: cy - thumbR, W: thumbR * 2, H: thumbR * 2}
			if accentGold || st.dragging {
				glowBox := ui.Rect{X: thumbX - thumbR - 3, Y: cy - thumbR - 3, W: (thumbR + 3) * 2, H: (thumbR + 3) * 2}
				p.Fill(glowBox, colIrisSoftGlow, thumbR+3)
			}
			p.Shadow(thumbBox, thumbR, 0, 2, 7, 0, ui.RGBA(34, 28, 52, 0.16))
			p.Fill(thumbBox, colGlassSolid, thumbR)
			if accentGold || st.dragging {
				p.Stroke(thumbBox, colIrisDeep, thumbR, 1.6)
			} else {
				p.Stroke(thumbBox, colIrisSoft, thumbR, 1.2)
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

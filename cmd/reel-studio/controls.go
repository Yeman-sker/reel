package main

import (
	"github.com/egoist/mygo/ui"
)

// Atelier Pond cotton-paper watercolor design tokens & macOS CJK/Latin typography
const (
	fontUI      = "PingFang SC, SF Pro Text, -apple-system, Hiragino Sans GB"
	fontDisplay = "SF Pro Display, PingFang SC, -apple-system, Hiragino Sans GB"
	fontMono    = "SF Mono, Menlo, PingFang SC"
)

// Concentric Compact Corner Radius System (16 -> 14 -> 12 -> 9 -> 8 -> 7 -> 6 -> 4)
const (
	radiusIsland    float32 = 16 // Floating glass islands (Inspector, Timeline, Welcome card)
	radiusViewport  float32 = 14 // Primary optical viewport canvas
	radiusTransport float32 = 12 // Floating transport dock
	radiusBrand     float32 = 9  // Brand bar, filmstrip clip cards, welcome primary CTA
	radiusIconBtn   float32 = 8  // Topbar 26x26 icon buttons, segmented outer wells
	radiusControl   float32 = 7  // Transport 24x24 buttons, Reset icon button, Tooltip pills
	radiusSegItem   float32 = 6  // Segmented active card (8 - 2 padding), Cue track groove, diagnostic well
	radiusMicro     float32 = 4  // Optical viewfinder L-bracket corner radius & playhead cap
)

func pondTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = colPaperBg
	t.Surface = colGlassSurface
	t.SurfaceHover = colGlassHover
	t.SurfacePressed = colGlassRecessed
	t.Border = colHairlineLight
	t.Text = colInkPrimary
	t.TextMuted = colInkSecondary
	t.Accent = colPondMid
	t.Radius = radiusControl
	t.Font = fontUI
	t.FontSize = 12
	return t
}

var (
	// Cotton paper & rice-paper glass surfaces
	colPaperBg        = ui.Hex("#F6F5EF")
	colGlassSurface   = ui.RGBA(255, 255, 252, 0.85)
	colGlassCard      = ui.RGBA(255, 255, 252, 0.90)
	colGlassSolid     = ui.RGB(255, 255, 253)
	colGlassRecessed  = ui.RGBA(36, 36, 32, 0.052)
	colGlassHover     = ui.RGBA(255, 255, 252, 0.96)
	colGlassRim       = ui.RGBA(255, 255, 252, 0.94)
	colHairlineLight  = ui.RGBA(36, 36, 32, 0.09)
	colHairlineSoft   = ui.RGBA(36, 36, 32, 0.055)
	colShadowAmbient  = ui.RGBA(36, 34, 28, 0.075)
	colShadowContact  = ui.RGBA(36, 34, 28, 0.042)
	colShadowViewport = ui.RGBA(36, 34, 28, 0.13)

	// Warm charcoal pencil ink scale
	colInkPrimary   = ui.Hex("#242420")
	colInkSecondary = ui.Hex("#64635C")
	colInkMuted     = ui.Hex("#96948B")

	// Atelier Pond Watercolor Lake-Teal Scale + 1% Maple-Red Spark
	colPondMist        = ui.Hex("#E9F4F7")            // Tier 1: Morning Dew Cyan (hover fills, reset chip bg, grid duotone)
	colPondMistHover   = ui.Hex("#DDF0F6")            // Tier 1: Pressed/hover tint
	colPondSoft        = ui.Hex("#B4DCEB")            // Tier 2: Clear Sky Blue (clip glow, secondary track, inactive cue ring)
	colPondSoftGlow    = ui.RGBA(180, 220, 235, 0.38) // Tier 2: Diffused sky-blue halo
	colPondMid         = ui.Hex("#5FAAC4")            // Tier 3: Watercolor Teal (active slider track, clip border, playhead needle)
	colPondDeep        = ui.Hex("#2F728E")            // Tier 4: Deep Lake Teal (primary CTA flat fill, L-brackets, active icons)
	colPondDeepHover   = ui.Hex("#3882A1")            // Tier 4: CTA hover
	colPondDeepPressed = ui.Hex("#265F78")            // Tier 4: CTA pressed
	colPondDeepBorder  = ui.Hex("#235A72")            // Tier 4: 1px precision deeper border
	colPondCTARim      = ui.RGBA(255, 255, 255, 0.20) // Tier 4: 1px cool-white top inner highlight
	colPondCTAShadow   = ui.RGBA(36, 36, 32, 0.14)    // Restrained neutral micro-shadow

	// 1% Warm Maple-Red Spark (#C85A3A) — strictly reserved for playhead cap, active cue core, welcome emblem dot
	colMapleSpark = ui.Hex("#C85A3A")
	colMapleGlow  = ui.RGBA(200, 90, 58, 0.24)

	// Topbar health indicator: Tender Lotus Green (#7FA650)
	colStatusLotus = ui.Hex("#7FA650")
	colStatusAmber = ui.Hex("#C87E3A")
)

// drawGlassIsland paints a rice-paper translucent surface with warm diffused shadow
// and 1px pencil-gray hairline border.
func drawGlassIsland(p *ui.Painter, r ui.Rect, radius float32) {
	p.Shadow(r, radius, 0, 12, 30, 0, colShadowAmbient)
	p.Shadow(r, radius, 0, 2.5, 7, 0, colShadowContact)
	p.Fill(r, colGlassSurface, radius)
	p.Stroke(r, colHairlineLight, radius, 1)
	inner := ui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 0), H: max(r.H-1.5, 0)}
	p.Stroke(inner, colGlassRim, max(radius-0.75, 0), 1.0)
}

// drawPrimaryPondButton paints a flat Deep Lake Teal (#2F728E) precision CTA
// with 1px deeper solid border (#235A72), 1px top cool-white inner highlight, and neutral micro-shadow.
func drawPrimaryPondButton(p *ui.Painter, r ui.Rect, rad float32, hovered, pressed bool) {
	p.Shadow(r, rad, 0, 1.5, 4.5, 0, colPondCTAShadow)
	fill := colPondDeep
	switch {
	case pressed:
		fill = colPondDeepPressed
	case hovered:
		fill = colPondDeepHover
	}
	p.Fill(r, fill, rad)
	p.Clip(r, rad, func() {
		p.Line(r.X+1, r.Y+1.25, r.X+r.W-1, r.Y+1.25, 1.0, colPondCTARim)
	})
	p.Stroke(r, colPondDeepBorder, rad, 1.0)
}

type sliderDragState struct {
	dragging bool
	value    float64
	lastW    float32
}

// precisionSlider renders a compact horizontal slider with 3px watercolor track,
// Tier-3 teal / Tier-2 sky-blue fill, and 12px/14px rice-paper thumb.
func (a *studioApp) precisionSlider(
	c *ui.Context,
	key string,
	label string,
	valText string,
	value float64,
	minV, maxV float64,
	accentPrimary bool,
	onCommit func(v float64),
) {
	st := a.sliderState(key, value)
	displayVal := value
	if st.dragging {
		displayVal = st.value
	}

	ui.Column(c.Key("ps-"+key)).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).Font(fontUI).FontSize(11.5).FontWeight(400).TextColor(colInkPrimary).SingleLine()
			ui.Spacer(c)
			ui.Text(c, valText).Font(fontMono).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(colInkSecondary).SingleLine()
		})

		trackEl := ui.Box(c.Key("ps-track-" + key)).Height(18).FillWidth().Cursor(ui.CursorPointer)
		hovered := trackEl.Hovered()
		if px, _, ok := trackEl.PointerPosition(); ok {
			pressed := trackEl.Pressed()
			if pressed {
				w := max(st.lastW, 1)
				pad := float32(7)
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
			pad := float32(7)
			trackW := max(r.W-pad*2, 1)
			cy := r.Y + r.H*0.5
			trackH := float32(3.0)

			frac := float32(clampRange((displayVal-minV)/max(maxV-minV, 1e-6), 0, 1))
			thumbX := r.X + pad + frac*trackW

			// Base track (3px)
			trackRect := ui.Rect{X: r.X + pad, Y: cy - trackH/2, W: trackW, H: trackH}
			p.Fill(trackRect, ui.RGBA(36, 36, 32, 0.11), trackH/2)

			// Active fill: Tier-3 Watercolor Teal for primary/dragging, Tier-2 Clear Sky Blue for secondary
			fillCol := colPondSoft
			if accentPrimary || st.dragging {
				fillCol = colPondMid
			}
			activeW := max(thumbX-(r.X+pad), 0)
			if activeW > 0 {
				p.Fill(ui.Rect{X: r.X + pad, Y: cy - trackH/2, W: activeW, H: trackH}, fillCol, trackH/2)
			}

			// Compact circular thumb (12px dia, 14px on hover/drag)
			thumbR := float32(6.0)
			if hovered || st.dragging {
				thumbR = 7.0
			}
			thumbBox := ui.Rect{X: thumbX - thumbR, Y: cy - thumbR, W: thumbR * 2, H: thumbR * 2}
			if accentPrimary || st.dragging {
				glowBox := ui.Rect{X: thumbX - thumbR - 2.5, Y: cy - thumbR - 2.5, W: (thumbR + 2.5) * 2, H: (thumbR + 2.5) * 2}
				p.Fill(glowBox, colPondSoftGlow, thumbR+2.5)
			}
			p.Shadow(thumbBox, thumbR, 0, 1.5, 5, 0, ui.RGBA(36, 36, 32, 0.15))
			p.Fill(thumbBox, colGlassSolid, thumbR)
			if accentPrimary || st.dragging {
				p.Stroke(thumbBox, colPondDeep, thumbR, 1.5)
			} else {
				p.Stroke(thumbBox, colPondSoft, thumbR, 1.1)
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

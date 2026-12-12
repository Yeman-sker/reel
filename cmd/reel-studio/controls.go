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

// Concentric Compact Corner Radius System (16 -> 14 -> 12 -> 9 -> 8 -> 7 -> 6 -> 4)
// Obeys R_inner ≈ R_outer - padding so every surface feels compact, warm, and razor-crisp.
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
	t.FontSize = 12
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

	// Refined ink hierarchy for 4-tier typographic scale
	colInkPrimary   = ui.Hex("#1E1C28") // T1 titles, brand, active segment, timecode main, selected clip
	colInkLabel     = ui.Hex("#282638") // T2 slider Chinese labels
	colInkValue     = ui.Hex("#5E5C70") // T3 slider SF Mono readouts, welcome keycaps
	colInkClipIdle  = ui.Hex("#6E6C80") // T3 unselected timeline clip labels
	colInkSecondary = ui.Hex("#78768C") // T2 project subtitle, welcome subtitle, inactive segments
	colInkSection   = ui.Hex("#8E8CA0") // T4 inspector section labels (receded)
	colInkRuler     = ui.Hex("#9896AA") // T4 timeline ruler ticks, welcome shortcut descriptions
	colInkMuted     = ui.Hex("#A09EB2") // T3/T4 timecode fraction & subtle separators

	// 5-Tier Iris / Lavender Accent System (strictly hierarchical, zero flat wash)
	colIrisMist     = ui.Hex("#F3EFFA")            // Tier 1: Mist Lilac (light surfaces, hover fills)
	colIrisSoft     = ui.Hex("#CFC2EA")            // Tier 2: Soft Lavender (structural hairlines, outer rings, subtle halos)
	colIrisSoftGlow = ui.RGBA(207, 194, 234, 0.36) // Tier 2: Diffused lavender glow
	colIrisMid      = ui.Hex("#8E72C8")            // Tier 3: Morandi Iris (active slider fills, playhead needle, active clip edge)
	colIrisDeep     = ui.Hex("#6B4FA8")            // Tier 4: Deep Iris (playhead cap, viewfinder L-brackets, active cue core, reset text)
	colIrisDeepGlow = ui.RGBA(107, 79, 168, 0.30)  // Tier 4: Focused iris shadow

	// Tier 5: Linear Precision Indigo-Violet (#5B55B4) for primary CTA buttons
	colIrisCTA             = ui.Hex("#5B55B4")            // Normal flat solid
	colIrisCTAHover        = ui.Hex("#645EC0")            // Hover flat solid
	colIrisCTAPressed      = ui.Hex("#504AA3")            // Pressed flat solid
	colIrisCTABorder       = ui.Hex("#4A449E")            // 1px precision deeper solid border
	colIrisCTABorderHover  = ui.Hex("#524CA8")            // Hover 1px border
	colIrisRoyal           = ui.Hex("#5B55B4")            // Emblem aperture dot
	colIrisCTATopHighlight = ui.RGBA(255, 255, 255, 0.22) // 1px crisp cool-white top inner highlight
	colIrisCTAShadow       = ui.RGBA(24, 24, 56, 0.14)    // Restrained neutral micro-shadow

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

package eval

import (
	"math"

	"github.com/egoist/mygo/ui"

	"reel/pkg/renderir"
	"reel/pkg/theme"
)

// ProjectPointToStage projects a normalized [0,1]x[0,1] source point through the exact
// camera crop rectangle into stage pixel coordinates inside fr.
func ProjectPointToStage(nx, ny, srcW, srcH float64, crop renderir.Rect, fr ui.Rect) (x, y float32, visible bool) {
	if crop.W <= 0 || crop.H <= 0 {
		return 0, 0, false
	}
	u := (nx*srcW - crop.X) / crop.W
	v := (ny*srcH - crop.Y) / crop.H
	if u < -0.05 || u > 1.05 || v < -0.05 || v > 1.05 {
		return 0, 0, false
	}
	return fr.X + float32(u)*fr.W, fr.Y + float32(v)*fr.H, true
}

// drawClickRipples renders dual-ring expanding accent ripples for clicks active at frame.
func drawClickRipples(
	p *ui.Painter,
	seg *renderir.SegmentClip,
	crop renderir.Rect,
	fr ui.Rect,
	pack theme.Pack,
	frame int,
	clipAlpha float32,
) {
	if len(seg.ClickRipples) == 0 {
		return
	}
	srcW := float64(seg.SourceWidth)
	srcH := float64(seg.SourceHeight)
	accent := pack.Stage.Accent

	for _, rip := range seg.ClickRipples {
		df := frame - rip.Frame
		if df < 0 || df >= rip.DurationFrames {
			continue
		}
		cx, cy, ok := ProjectPointToStage(rip.X, rip.Y, srcW, srcH, crop, fr)
		if !ok {
			continue
		}
		u := float64(df) / float64(max(rip.DurationFrames, 1))
		// Cubic ease-out expansion
		ease := 1.0 - math.Pow(1.0-u, 3)
		fade := math.Pow(1.0-u, 1.5) * float64(clipAlpha)

		// Outer soft halo ring
		rOuter := float32(10.0 + ease*48.0)
		var outer ui.Path
		outer.Circle(cx, cy, rOuter)
		p.FillPath(&outer, toUIColor(accent, 0.16*fade))
		p.StrokePath(&outer, float32(2.6*(1.0-0.45*u)), toUIColor(accent, 0.78*fade))

		// Inner crisp accent ring
		rInner := float32(6.0 + ease*28.0)
		var inner ui.Path
		inner.Circle(cx, cy, rInner)
		p.StrokePath(&inner, float32(2.0*(1.0-0.3*u)), toUIColor(accent, 0.92*fade))
	}
}

// ResolveFigmaCursorColor resolves the interior fill color for the Figma-style vector cursor:
// explicit cursor_color > segment product accent_color > Figma signature deep ink (#18181B).
func ResolveFigmaCursorColor(seg *renderir.SegmentClip) theme.Color {
	if seg != nil {
		if seg.CursorColor != "" {
			if col, ok := theme.ParseHexColor(seg.CursorColor); ok {
				return col
			}
		}
		if seg.AccentColor != "" {
			if col, ok := theme.ParseHexColor(seg.AccentColor); ok {
				return col
			}
		}
	}
	return theme.Color{R: 24, G: 24, B: 27, A: 255} // #18181B
}

// buildRoundedPolyPath builds a closed polygon path with micro-rounded vertices via QuadTo,
// keeping every vertex scaled around the anchor origin (ox, oy).
func buildRoundedPolyPath(ox, oy, scale float32, pts [][2]float32, radii []float32) *ui.Path {
	n := len(pts)
	scaled := make([][2]float32, n)
	for i, pt := range pts {
		scaled[i] = [2]float32{ox + pt[0]*scale, oy + pt[1]*scale}
	}

	var path ui.Path
	path.Join(ui.RoundJoin).Cap(ui.RoundCap)

	for i := 0; i < n; i++ {
		prev := scaled[(i-1+n)%n]
		curr := scaled[i]
		next := scaled[(i+1)%n]

		r := float32(0)
		if i < len(radii) {
			r = radii[i] * scale
		}

		// Edge vectors entering and leaving curr
		dx1, dy1 := prev[0]-curr[0], prev[1]-curr[1]
		len1 := float32(math.Hypot(float64(dx1), float64(dy1)))
		dx2, dy2 := next[0]-curr[0], next[1]-curr[1]
		len2 := float32(math.Hypot(float64(dx2), float64(dy2)))

		if r <= 0.01 || len1 <= 0.01 || len2 <= 0.01 {
			if i == 0 {
				path.MoveTo(curr[0], curr[1])
			} else {
				path.LineTo(curr[0], curr[1])
			}
			continue
		}
		maxR := min(len1, len2) * 0.35
		if r > maxR {
			r = maxR
		}
		pInX := curr[0] + dx1/len1*r
		pInY := curr[1] + dy1/len1*r
		pOutX := curr[0] + dx2/len2*r
		pOutY := curr[1] + dy2/len2*r

		if i == 0 {
			path.MoveTo(pInX, pInY)
		} else {
			path.LineTo(pInX, pInY)
		}
		path.QuadTo(curr[0], curr[1], pOutX, pOutY)
	}
	path.Close()
	return &path
}

// buildAsymmetricRoundRect constructs a Figma teardrop capsule path with independent
// corner radii (top-left tightened to point toward the cursor tip).
func buildAsymmetricRoundRect(x, y, w, h, rTL, rTR, rBR, rBL float32) *ui.Path {
	var p ui.Path
	p.Join(ui.RoundJoin).Cap(ui.RoundCap)
	p.MoveTo(x+rTL, y)
	p.LineTo(x+w-rTR, y)
	p.QuadTo(x+w, y, x+w, y+rTR)
	p.LineTo(x+w, y+h-rBR)
	p.QuadTo(x+w, y+h, x+w-rBR, y+h)
	p.LineTo(x+rBL, y+h)
	p.QuadTo(x, y+h, x, y+h-rBL)
	p.LineTo(x, y+rTL)
	p.QuadTo(x, y, x+rTL, y)
	p.Close()
	return &p
}

// drawVectorCursor renders the iconic Figma asymmetric dart pointer (default) or legacy
// macOS arrow ("macos"), anchored strictly at the tip (0, 0) during click-press compression,
// with optional Figma collaborator label pill.
func drawVectorCursor(
	p *ui.Painter,
	seg *renderir.SegmentClip,
	crop renderir.Rect,
	fr ui.Rect,
	frame int,
	clipAlpha float32,
) {
	if len(seg.CursorTrack) == 0 {
		return
	}
	var pt *renderir.CursorPoint
	lo, hi := 0, len(seg.CursorTrack)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		if seg.CursorTrack[mid].Frame == frame {
			pt = &seg.CursorTrack[mid]
			break
		}
		if seg.CursorTrack[mid].Frame < frame {
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	if pt == nil || pt.Opacity <= 0.01 {
		return
	}

	px, py, ok := ProjectPointToStage(pt.X, pt.Y, float64(seg.SourceWidth), float64(seg.SourceHeight), crop, fr)
	if !ok {
		return
	}

	alpha := float32(clamp01(pt.Opacity * float64(clipAlpha)))
	press := float32(pt.PressScale)
	if press <= 0 {
		press = 1.0
	}

	if seg.CursorStyle == "macos" {
		scale := press * 1.45
		buildMacArrow := func(ox, oy float32) *ui.Path {
			coords := [][2]float32{
				{0, 0},
				{0, 21.5},
				{5.1, 16.6},
				{8.8, 24.4},
				{12.0, 22.9},
				{8.3, 15.1},
				{15.4, 15.1},
			}
			var path ui.Path
			path.MoveTo(ox+coords[0][0]*scale, oy+coords[0][1]*scale)
			for _, c := range coords[1:] {
				path.LineTo(ox+c[0]*scale, oy+c[1]*scale)
			}
			path.Close()
			return &path
		}
		p.FillPath(buildMacArrow(px+1.5, py+3.0), ui.RGBA(0, 0, 0, 0.28*alpha))
		arrow := buildMacArrow(px, py)
		p.StrokePath(arrow, 2.8, ui.RGBA(255, 255, 255, 0.96*alpha))
		p.FillPath(arrow, ui.RGBA(18, 22, 28, 0.98*alpha))
		return
	}

	// Default: Iconic Figma asymmetric dart pointer
	// Tip strictly anchored at (0, 0) so click compression (~0.86x) never drifts the tip pixel.
	scale := press * 1.48
	figmaVerts := [][2]float32{
		{0.0, 0.0},   // needle tip (pinned at 0,0)
		{5.4, 17.8},  // sleek left wingtip
		{8.9, 11.4},  // classic concave tail notch
		{16.4, 10.6}, // crisp right wingtip
	}
	figmaRadii := []float32{0.55, 1.05, 0.95, 1.05}

	// Layer 1: Soft directional micro-shadow (rgba(15,15,24,0.24), dy ~2px)
	shadowPath := buildRoundedPolyPath(px+0.6, py+2.1, scale, figmaVerts, figmaRadii)
	p.StrokePath(shadowPath, 5.6, ui.RGBA(15, 15, 24, 0.08*alpha))
	p.StrokePath(shadowPath, 3.8, ui.RGBA(15, 15, 24, 0.13*alpha))
	p.FillPath(shadowPath, ui.RGBA(15, 15, 24, 0.16*alpha))

	// Layer 2: Plump pure-white outer border (~2.0px visible net width outside fill)
	arrow := buildRoundedPolyPath(px, py, scale, figmaVerts, figmaRadii)
	p.StrokePath(arrow, 4.2, ui.RGBA(255, 255, 255, 0.99*alpha))

	// Layer 3: Rich solid interior fill (cursor_color / product accent / #18181B)
	fillCol := ResolveFigmaCursorColor(seg)
	p.FillPath(arrow, toUIColor(fillCol, float64(alpha)))

	// Optional Layer 4: Figma collaborator name pill anchored to bottom-right of dart
	if seg.CursorLabel != "" {
		labelSpan := ui.Span{
			Text:   seg.CursorLabel,
			Size:   13,
			Weight: 600,
			Color:  ui.RGBA(255, 255, 255, 0.99*alpha),
		}
		tw, th := p.MeasureText(240, labelSpan)
		padX := float32(10.0)
		padY := float32(5.0)
		pillW := tw + padX*2
		pillH := th + padY*2
		pillX := px + 14.8*scale
		pillY := py + 14.2*scale

		rTL := float32(3.5)
		rOther := min(pillH*0.44, 11.0)

		// Soft pill shadow
		pillShadow := buildAsymmetricRoundRect(pillX+0.5, pillY+2.2, pillW, pillH, rTL, rOther, rOther, rOther)
		p.StrokePath(pillShadow, 3.2, ui.RGBA(15, 15, 24, 0.09*alpha))
		p.FillPath(pillShadow, ui.RGBA(15, 15, 24, 0.20*alpha))

		// Crisp white border + solid fill
		pill := buildAsymmetricRoundRect(pillX, pillY, pillW, pillH, rTL, rOther, rOther, rOther)
		p.StrokePath(pill, 3.0, ui.RGBA(255, 255, 255, 0.96*alpha))
		p.FillPath(pill, toUIColor(fillCol, float64(alpha)))

		// Symmetrically centered white label text (compensates for line-box descender space)
		textX := pillX + padX
		textY := pillY + (pillH-th)*0.5 - 2.2
		p.RichText(textX, textY, tw+6, labelSpan)
	}
}

// drawKeystrokeHUDs renders restrained frosted keycap HUD pills anchored in the
// bottom-right safe zone (never colliding with bottom-left Callout cards).
func drawKeystrokeHUDs(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	fps float64,
	frame int,
	huds []renderir.KeystrokeHUD,
	clipAlpha float32,
) {
	for _, kh := range huds {
		if frame < kh.StartFrame || frame >= kh.EndFrame {
			continue
		}
		localSec := float64(frame-kh.StartFrame) / max(fps, 1)
		remSec := float64(kh.EndFrame-frame) / max(fps, 1)

		enter := EvalSpring(localSec, pack.Motion.OverlaySpring)
		exit := smoothstep(0.0, 0.22, remSec)
		a := clamp01(float64(clipAlpha) * clamp01(enter) * exit)
		if a <= 0.01 {
			return
		}

		keySpan := ui.Span{
			Text:   kh.Keys,
			Size:   22,
			Weight: 700,
			Color:  toUIColor(pack.Typography.InkPrimary, a),
		}
		tw, th := p.MeasureText(stage.W*0.35, keySpan)

		padX := float32(20)
		padY := float32(12)
		dotSpace := float32(16)
		pillW := tw + padX*2 + dotSpace
		pillH := th + padY*2

		marginX := float32(float64(stage.W)*pack.Stage.SafeMarginX) + 12
		slideY := float32((1.0 - enter) * 14.0)
		pillX := stage.W - marginX - pillW
		pillY := stage.H - pillH - 42 + slideY

		pillRect := ui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}
		p.Shadow(pillRect, 14, 0, 10, 26, 0, toUIColor(pack.Frame.ShadowColor, pack.Frame.ShadowAmbient*0.85*a))
		p.Fill(pillRect, toUIColor(pack.Typography.CardBg, a), 14)
		p.Stroke(pillRect, toUIColor(pack.Typography.CardBorder, a), 14, 1.2)

		// Accent keycap indicator dot
		p.Fill(ui.Rect{
			X: pillX + padX - 4,
			Y: pillY + (pillH-8)/2,
			W: 8,
			H: 8,
		}, toUIColor(pack.Stage.Accent, a), 4)

		p.RichText(pillX+padX+dotSpace-4, pillY+padY, tw+10, keySpan)
	}
}

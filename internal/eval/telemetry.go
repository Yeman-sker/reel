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
	spark := pack.Stage.SparkAccent
	if spark.A == 0 {
		spark = accent
	}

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

		// Inner crisp accent ring (uses 1% SparkAccent when defined, e.g., maple-red in pond-paper)
		rInner := float32(6.0 + ease*28.0)
		var inner ui.Path
		inner.Circle(cx, cy, rInner)
		p.StrokePath(&inner, float32(2.0*(1.0-0.3*u)), toUIColor(spark, 0.92*fade))
	}
}

// drawVectorCursor renders an anti-aliased macOS-style vector pointer with drop shadow
// and click-press scale bounce.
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
	// Binary search or direct lookup for frame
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
	scale := float32(pt.PressScale) * 1.45 // crisp 1080p pointer scale

	buildArrow := func(ox, oy float32) *ui.Path {
		// Classic refined macOS cursor arrow polygon (tip at 0,0)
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

	// Soft offset shadow
	p.FillPath(buildArrow(px+1.5, py+3.0), ui.RGBA(0, 0, 0, 0.28*alpha))
	// Crisp white outer border + deep obsidian fill
	arrow := buildArrow(px, py)
	p.StrokePath(arrow, 2.8, ui.RGBA(255, 255, 255, 0.96*alpha))
	p.FillPath(arrow, ui.RGBA(18, 22, 28, 0.98*alpha))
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

		// Accent keycap indicator dot (uses 1% SparkAccent when set)
		dotCol := pack.Stage.Accent
		if pack.Stage.SparkAccent.A > 0 {
			dotCol = pack.Stage.SparkAccent
		}
		p.Fill(ui.Rect{
			X: pillX + padX - 4,
			Y: pillY + (pillH-8)/2,
			W: 8,
			H: 8,
		}, toUIColor(dotCol, a), 4)

		p.RichText(pillX+padX+dotSpace-4, pillY+padY, tw+10, keySpan)
	}
}

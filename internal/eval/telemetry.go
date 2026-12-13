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

func easeOutExpo(t float64) float64 {
	t = clamp01(t)
	if t >= 1.0 {
		return 1.0
	}
	return 1.0 - math.Pow(2.0, -10.0*t)
}

func easeOutCubic(t float64) float64 {
	t = clamp01(t)
	inv := 1.0 - t
	return 1.0 - inv*inv*inv
}

// drawClickRipples renders high-impact click visual primitives anchored at the cursor tip:
//   - "shutter" (default): 0-55ms impact flash core + 6 radial spark ticks + fast shockwave ring
//   - "detent": imploding glass detent disc (13->5px) + single sharp outer shockwave ring
//   - "pulse": bright pure-white inner ring + 35ms lagging product-accent outer high-energy ring
//   - "ripple": legacy dual-ring expanding ripple
func drawClickRipples(
	p *ui.Painter,
	seg *renderir.SegmentClip,
	crop renderir.Rect,
	fr ui.Rect,
	pack theme.Pack,
	fps float64,
	frame int,
	clipAlpha float32,
) {
	if len(seg.ClickRipples) == 0 {
		return
	}
	srcW := float64(seg.SourceWidth)
	srcH := float64(seg.SourceHeight)
	accent := pack.Stage.Accent
	if seg.CursorColor != "" {
		if col, ok := theme.ParseHexColor(seg.CursorColor); ok {
			accent = col
		}
	} else if seg.AccentColor != "" {
		if col, ok := theme.ParseHexColor(seg.AccentColor); ok {
			accent = col
		}
	}
	style := seg.ClickStyle
	if style == "" {
		style = "shutter"
	}
	invFPSMs := 1000.0 / max(fps, 1.0)

	for _, rip := range seg.ClickRipples {
		df := frame - rip.Frame
		if df < 0 || df >= rip.DurationFrames {
			continue
		}
		cx, cy, ok := ProjectPointToStage(rip.X, rip.Y, srcW, srcH, crop, fr)
		if !ok {
			continue
		}
		elapsedMs := float64(df) * invFPSMs
		ca := float64(clipAlpha)

		switch style {
		case "ripple":
			u := float64(df) / float64(max(rip.DurationFrames, 1))
			ease := easeOutCubic(u)
			fade := math.Pow(1.0-u, 1.5) * ca

			var outer ui.Path
			outer.Circle(cx, cy, float32(10.0+ease*48.0))
			p.FillPath(&outer, toUIColor(accent, 0.16*fade))
			p.StrokePath(&outer, float32(2.6*(1.0-0.45*u)), toUIColor(accent, 0.78*fade))

			var inner ui.Path
			inner.Circle(cx, cy, float32(6.0+ease*28.0))
			p.StrokePath(&inner, float32(2.0*(1.0-0.3*u)), toUIColor(accent, 0.92*fade))

		case "detent":
			// B. Glass Detent: imploding specular core (13px -> 5px) + single sharp outer ring (8px -> 38px)
			if elapsedMs < 175.0 {
				uCore := elapsedMs / 175.0
				rCore := float32(13.0 - 8.0*easeOutExpo(uCore))
				coreFade := math.Pow(1.0-uCore, 1.35) * ca
				var disc ui.Path
				disc.Circle(cx, cy, rCore)
				p.FillPath(&disc, toUIColor(accent, 0.26*coreFade))
				p.FillPath(&disc, ui.RGBA(255, 255, 255, float32(0.42*coreFade)))
				p.StrokePath(&disc, 1.3, ui.RGBA(255, 255, 255, float32(0.72*coreFade)))
			}
			if elapsedMs < 295.0 {
				uRing := elapsedMs / 295.0
				rRing := float32(8.0 + 30.0*easeOutExpo(uRing))
				ringFade := math.Pow(1.0-uRing, 1.45) * ca
				ringW := float32(2.6 - 2.2*uRing)
				var ring ui.Path
				ring.Circle(cx, cy, rRing)
				p.StrokePath(&ring, ringW, toUIColor(accent, 0.92*ringFade))
			}

		case "pulse":
			// C. High-Energy Dual Pulse: bright pure-white inner ring + 35ms lagging product-accent outer ring
			if elapsedMs < 245.0 {
				u1 := elapsedMs / 245.0
				r1 := float32(5.0 + 27.0*easeOutExpo(u1))
				f1 := math.Pow(1.0-u1, 1.35) * ca
				w1 := float32(2.8 - 2.3*u1)
				var inner ui.Path
				inner.Circle(cx, cy, r1)
				p.StrokePath(&inner, w1+3.6, toUIColor(accent, 0.22*f1))
				p.StrokePath(&inner, w1, ui.RGBA(255, 255, 255, float32(0.96*f1)))
			}
			if elapsedMs >= 35.0 && elapsedMs < 300.0 {
				u2 := (elapsedMs - 35.0) / 265.0
				r2 := float32(7.0 + 39.0*easeOutExpo(u2))
				f2 := math.Pow(1.0-u2, 1.45) * ca
				w2 := float32(3.0 - 2.5*u2)
				var outer ui.Path
				outer.Circle(cx, cy, r2)
				p.StrokePath(&outer, w2+4.5, toUIColor(accent, 0.18*f2))
				p.StrokePath(&outer, w2, toUIColor(accent, 0.94*f2))
			}

		default: // "shutter" (A. Optical Shutter Impact)
			// 1. 0-55ms bright pure-white impact flash core (r: 4px -> 9px)
			if elapsedMs < 55.0 {
				uFlash := elapsedMs / 55.0
				rFlash := float32(4.0 + 5.0*easeOutExpo(uFlash))
				fFlash := (1.0 - uFlash*uFlash) * ca
				var halo ui.Path
				halo.Circle(cx, cy, rFlash+3.5)
				p.FillPath(&halo, toUIColor(accent, 0.30*fFlash))
				var core ui.Path
				core.Circle(cx, cy, rFlash)
				p.FillPath(&core, ui.RGBA(255, 255, 255, float32(0.95*fFlash)))
			}

			// 2. 0-280ms high-velocity shockwave ring (3.2px -> 0.5px)
			if elapsedMs < 280.0 {
				uRing := elapsedMs / 280.0
				rRing := float32(6.0 + 38.0*easeOutExpo(uRing))
				fRing := math.Pow(1.0-uRing, 1.4) * ca
				wRing := float32(3.2 - 2.7*uRing)
				var ring ui.Path
				ring.Circle(cx, cy, rRing)
				p.StrokePath(&ring, wRing, toUIColor(accent, 0.90*fRing))
			}

			// 3. 25-220ms 6 crisp radial spark ticks (60° spacing, rotated +18° to clear dart body)
			if elapsedMs >= 25.0 && elapsedMs < 220.0 {
				uTick := (elapsedMs - 25.0) / 195.0
				rOut := 11.0 + 33.0*easeOutExpo(uTick)
				rIn := 7.0 + 36.0*easeOutCubic(uTick)
				if rOut > rIn+1.0 {
					fTick := math.Pow(1.0-uTick, 1.25) * ca
					wTick := float32(2.4 - 1.6*uTick)
					const baseAngle = 18.0 * math.Pi / 180.0
					for k := 0; k < 6; k++ {
						ang := baseAngle + float64(k)*(math.Pi/3.0)
						cosA, sinA := math.Cos(ang), math.Sin(ang)
						x0 := cx + float32(rIn*cosA)
						y0 := cy + float32(rIn*sinA)
						x1 := cx + float32(rOut*cosA)
						y1 := cy + float32(rOut*sinA)
						var tick ui.Path
						tick.Cap(ui.RoundCap)
						tick.MoveTo(x0, y0)
						tick.LineTo(x1, y1)
						p.StrokePath(&tick, wTick+1.2, toUIColor(accent, 0.72*fTick))
						p.StrokePath(&tick, max(wTick*0.65, 0.7), ui.RGBA(255, 255, 255, float32(0.95*fTick)))
					}
				}
			}
		}
	}
}

// ResolveCursorColor resolves the interior fill color for Cua (default) or Figma cursor:
// explicit cursor_color > segment product accent_color > Cua sky-cyan #5EC0E8 (or Figma ink #18181B).
func ResolveCursorColor(seg *renderir.SegmentClip) theme.Color {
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
		if seg.CursorStyle == "figma" {
			return theme.Color{R: 24, G: 24, B: 27, A: 255} // #18181B
		}
	}
	return CuaDefaultColor // #5EC0E8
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

// drawVectorCursor blits a cached 4x supersampled Cua (default), Figma, or macOS cursor sprite,
// strictly anchored at the needle tip (sp.tipX, sp.tipY) with velocity-coupled banking (<= ±8°),
// optional comet trail, and Cua's gentle 4s idle float (strictly zeroed during clicks & movement).
func (e *Evaluator) drawVectorCursor(
	p *ui.Painter,
	stage ui.Rect,
	seg *renderir.SegmentClip,
	crop renderir.Rect,
	fr ui.Rect,
	fps float64,
	frame int,
	clipAlpha float32,
) {
	if len(seg.CursorTrack) == 0 {
		return
	}
	var pt *renderir.CursorPoint
	ptIdx := -1
	lo, hi := 0, len(seg.CursorTrack)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		if seg.CursorTrack[mid].Frame == frame {
			pt = &seg.CursorTrack[mid]
			ptIdx = mid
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

	sp := e.getCursorSprite(seg, pt.Shape, pt.ActionLabel, stage.H)
	if sp == nil || sp.bm == nil {
		return
	}
	scaleH := float32(max(float64(stage.H)/1080.0, 0.5))
	cursorCol := ResolveCursorColor(seg)

	// 1. Cua Magnet Glow: soft 6px outset rounded luminous glow frame hugging target ui_bounds
	if pt.MagnetRect != nil && pt.MagnetRect.Valid() && pt.MagnetGlow > 0.01 {
		proj := ProjectFocusToFrame(
			*pt.MagnetRect,
			float64(seg.SourceWidth),
			float64(seg.SourceHeight),
			crop,
			renderir.Rect{X: 0, Y: 0, W: float64(fr.W), H: float64(fr.H)},
			0,
		)
		if proj.W > 2 && proj.H > 2 {
			inflate := float32(6.0) * scaleH
			mr := ui.Rect{
				X: fr.X + float32(proj.X) - inflate,
				Y: fr.Y + float32(proj.Y) - inflate,
				W: float32(proj.W) + inflate*2,
				H: float32(proj.H) + inflate*2,
			}
			rad := min(mr.H*0.28, 12.0*scaleH)
			g := clamp01(pt.MagnetGlow * float64(clipAlpha))
			p.Fill(mr, toUIColor(cursorCol, 0.08*g), rad)
			p.Stroke(mr, toUIColor(cursorCol, 0.18*g), rad, 5.0*scaleH)
			p.Stroke(mr, toUIColor(cursorCol, 0.72*g), rad, 1.5*scaleH)
		}
	}

	// 2. Cua Speed Glow: radial aerodynamic aura trailing 0..18px behind cursor during high-speed glide
	if pt.SpeedNorm > 0.06 && (pt.VelX != 0 || pt.VelY != 0) {
		glowBM := e.getSpeedGlowBitmap(cursorCol)
		if glowBM != nil {
			off := float32(min(pt.SpeedNorm*18.0, 18.0)) * scaleH
			gx := px - float32(pt.VelX)*off
			gy := py - float32(pt.VelY)*off
			r := float32(30.0+pt.SpeedNorm*13.0) * scaleH
			ga := float32(min(pt.SpeedNorm*0.38, 0.38)) * alpha
			if ga > 0.01 {
				p.ImageRegion(
					glowBM,
					ui.Rect{X: 0, Y: 0, W: 128, H: 128},
					ui.Rect{X: gx - r, Y: gy - r, W: r * 2, H: r * 2},
					ui.ImageOptions{Tint: ui.RGBA(255, 255, 255, ga)},
				)
			}
		}
	}

	// 3. Optional smooth tapered Comet Trail flowing softly from the cursor's tail (zero harsh beads)
	if len(pt.Trail) > 0 {
		trailCol := cursorCol
		srcW := float64(seg.SourceWidth)
		srcH := float64(seg.SourceHeight)
		tailOffX := float32(7.0)
		tailOffY := float32(9.0)
		prevX, prevY := px+tailOffX, py+tailOffY
		n := len(pt.Trail)
		for i, tp := range pt.Trail {
			tx, ty, vis := ProjectPointToStage(tp.X, tp.Y, srcW, srcH, crop, fr)
			if !vis {
				break
			}
			tx += tailOffX
			ty += tailOffY
			frac := 1.0 - float64(i)/float64(max(n, 1))
			segAlpha := clamp01(tp.Alpha * float64(alpha) * 0.36)
			if segAlpha > 0.008 {
				segW := float32(1.4 + 6.2*frac*frac)
				var segPath ui.Path
				segPath.Cap(ui.RoundCap)
				segPath.MoveTo(prevX, prevY)
				segPath.LineTo(tx, ty)
				p.StrokePath(&segPath, segW+3.0, toUIColor(trailCol, segAlpha*0.35))
				p.StrokePath(&segPath, segW, toUIColor(trailCol, segAlpha))
			}
			prevX, prevY = tx, ty
		}
	}

	// Cua signature gentle 4-second idle breathing float (strictly disabled during clicks & motion)
	var floatX, floatY, floatRotDeg float32
	isCua := seg.CursorStyle == "" || seg.CursorStyle == "cua"
	if isCua && math.Abs(float64(press-1.0)) < 0.002 && math.Abs(pt.HeadingRad) < 0.002 && ptIdx > 0 {
		nearClick := false
		for _, rip := range seg.ClickRipples {
			df := frame - rip.Frame
			if df >= -3 && df <= rip.DurationFrames {
				nearClick = true
				break
			}
		}
		if !nearClick {
			// Count consecutive stationary frames to ramp float smoothly in
			idleFrames := 0
			for k := ptIdx - 1; k >= 0 && idleFrames < 600; k-- {
				prev := seg.CursorTrack[k]
				if math.Hypot(prev.X-pt.X, prev.Y-pt.Y) > 0.0008 || math.Abs(prev.PressScale-1.0) > 0.002 {
					break
				}
				idleFrames++
			}
			idleSec := float64(idleFrames) / max(fps, 1.0)
			if idleSec > 0.25 {
				ramp := clamp01((idleSec - 0.25) / 0.45)
				ang := math.Mod(idleSec-0.25, 4.0) / 4.0 * 2.0 * math.Pi
				scaleH := float32(max(float64(stage.H)/1080.0, 0.5))
				floatX = float32(math.Sin(ang)*1.3*ramp) * scaleH
				floatY = float32((math.Cos(ang)-1.0)*1.3*ramp) * scaleH
				floatRotDeg = float32(math.Cos(ang) * 1.2 * ramp)
			}
		}
	}

	drawPX := px + floatX
	drawPY := py + floatY

	var dstX, dstY, dstW, dstH float32
	totalRotDeg := float32(clampRange(pt.HeadingRad*180.0/math.Pi, -8.0, 8.0)) + floatRotDeg
	if math.Abs(float64(press-1.0)) < 0.002 && math.Abs(float64(totalRotDeg)) < 0.05 && floatX == 0 && floatY == 0 {
		// 1:1 pixel-snapped blit on resting/upright frames for maximum razor sharpness
		dstX = float32(math.Round(float64(drawPX))) - sp.tipX
		dstY = float32(math.Round(float64(drawPY))) - sp.tipY
		dstW = sp.w
		dstH = sp.h
	} else {
		// Tip-anchored click compression (~0.78x..1.04x) pinned strictly at (drawPX, drawPY)
		dstW = sp.w * press
		dstH = sp.h * press
		dstX = drawPX - sp.tipX*press
		dstY = drawPY - sp.tipY*press
	}

	var imgOpts ui.ImageOptions
	if alpha < 0.999 {
		imgOpts.Tint = ui.RGBA(255, 255, 255, alpha)
	}
	srcRect := ui.Rect{X: 0, Y: 0, W: sp.w, H: sp.h}
	dstRect := ui.Rect{X: dstX, Y: dstY, W: dstW, H: dstH}

	if math.Abs(float64(totalRotDeg)) >= 0.05 {
		p.Transform(ui.Rotation(totalRotDeg), drawPX, drawPY, func() {
			p.ImageRegion(sp.bm, srcRect, dstRect, imgOpts)
		})
	} else {
		p.ImageRegion(sp.bm, srcRect, dstRect, imgOpts)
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

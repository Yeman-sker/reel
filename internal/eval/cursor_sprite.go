package eval

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"

	"reel/pkg/renderir"
	"reel/pkg/theme"
)

type cursorSpriteKey struct {
	style  string
	shape  string // "arrow" | "pointer" | "text"
	r, g, b uint8
	label  string
	sizePx int // target dart height in output pixels (e.g. 32 at 1080p, 64 at 4K)
}

type cursorSprite struct {
	bm   *ui.Bitmap
	tipX float32 // exact needle tip X inside bitmap
	tipY float32 // exact needle tip Y inside bitmap
	w    float32
	h    float32
}

// polySDF computes the exact Euclidean signed distance from (px, py) to a closed simple polygon.
// Negative inside, positive outside.
func polySDF(px, py float64, verts [][2]float64) float64 {
	n := len(verts)
	minDistSq := math.MaxFloat64
	inside := false

	j := n - 1
	for i := 0; i < n; i++ {
		ax, ay := verts[i][0], verts[i][1]
		bx, by := verts[j][0], verts[j][1]

		// Point-in-polygon ray cast
		if ((ay > py) != (by > py)) && (px < (bx-ax)*(py-ay)/(by-ay)+ax) {
			inside = !inside
		}

		// Closest point on segment AB
		abx, aby := bx-ax, by-ay
		apx, apy := px-ax, py-ay
		abLenSq := abx*abx + aby*aby
		var t float64
		if abLenSq > 1e-12 {
			t = (apx*abx + apy*aby) / abLenSq
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
		}
		cx := ax + t*abx - px
		cy := ay + t*aby - py
		dSq := cx*cx + cy*cy
		if dSq < minDistSq {
			minDistSq = dSq
		}
		j = i
	}
	d := math.Sqrt(minDistSq)
	if inside {
		return -d
	}
	return d
}

// gaussianBlurMask applies a clean separable 1D Gaussian blur to a float64 alpha mask.
func gaussianBlurMask(src []float64, w, h int, sigma float64) []float64 {
	if sigma <= 0.1 || w <= 0 || h <= 0 {
		out := make([]float64, len(src))
		copy(out, src)
		return out
	}
	rad := int(math.Ceil(sigma * 3.0))
	if rad < 1 {
		rad = 1
	}
	kernel := make([]float64, rad*2+1)
	var sum float64
	inv2s2 := 1.0 / (2.0 * sigma * sigma)
	for i := -rad; i <= rad; i++ {
		v := math.Exp(-float64(i*i) * inv2s2)
		kernel[i+rad] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}

	tmp := make([]float64, w*h)
	// Horizontal pass
	for y := 0; y < h; y++ {
		rowOff := y * w
		for x := 0; x < w; x++ {
			var acc float64
			for k := -rad; k <= rad; k++ {
				sx := x + k
				if sx >= 0 && sx < w {
					acc += src[rowOff+sx] * kernel[k+rad]
				}
			}
			tmp[rowOff+x] = acc
		}
	}

	out := make([]float64, w*h)
	// Vertical pass
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var acc float64
			for k := -rad; k <= rad; k++ {
				sy := y + k
				if sy >= 0 && sy < h {
					acc += tmp[sy*w+x] * kernel[k+rad]
				}
			}
			out[y*w+x] = acc
		}
	}
	return out
}

// buildRoundedContour subdivides a closed polygon's corners with smooth quadratic
// Bézier fillets (per-vertex radii) and optionally shifts the contour so vertex 0's
// rounded apex sits strictly at (0, 0).
func buildRoundedContour(verts [][2]float64, radii []float64, anchorApex0 bool) [][2]float64 {
	n := len(verts)
	if n < 3 {
		return verts
	}
	const segsPerCorner = 8
	out := make([][2]float64, 0, n*(segsPerCorner+2))
	var apex0 [2]float64
	hasApex0 := false

	for i := 0; i < n; i++ {
		prev := verts[(i-1+n)%n]
		curr := verts[i]
		next := verts[(i+1)%n]

		r := 0.0
		if i < len(radii) {
			r = radii[i]
		}
		dx1, dy1 := prev[0]-curr[0], prev[1]-curr[1]
		len1 := math.Hypot(dx1, dy1)
		dx2, dy2 := next[0]-curr[0], next[1]-curr[1]
		len2 := math.Hypot(dx2, dy2)

		if r <= 0.01 || len1 <= 0.01 || len2 <= 0.01 {
			if i == 0 {
				apex0 = curr
				hasApex0 = true
			}
			out = append(out, curr)
			continue
		}
		maxR := math.Min(len1, len2) * 0.42
		if r > maxR {
			r = maxR
		}
		pIn := [2]float64{curr[0] + dx1/len1*r, curr[1] + dy1/len1*r}
		pOut := [2]float64{curr[0] + dx2/len2*r, curr[1] + dy2/len2*r}

		if i == 0 {
			// Exact midpoint of quadratic Bézier B(0.5) = 0.25*pIn + 0.5*curr + 0.25*pOut
			apex0 = [2]float64{
				0.25*pIn[0] + 0.5*curr[0] + 0.25*pOut[0],
				0.25*pIn[1] + 0.5*curr[1] + 0.25*pOut[1],
			}
			hasApex0 = true
		}

		for s := 0; s <= segsPerCorner; s++ {
			t := float64(s) / float64(segsPerCorner)
			u := 1.0 - t
			x := u*u*pIn[0] + 2*u*t*curr[0] + t*t*pOut[0]
			y := u*u*pIn[1] + 2*u*t*curr[1] + t*t*pOut[1]
			out = append(out, [2]float64{x, y})
		}
	}

	if anchorApex0 && hasApex0 {
		for i := range out {
			out[i][0] -= apex0[0]
			out[i][1] -= apex0[1]
		}
	}
	return out
}

// CuaDefaultColor is the signature sky-cyan fill (#5EC0E8) from trycua/cua (MIT).
var CuaDefaultColor = theme.Color{R: 0x5E, G: 0xC0, B: 0xE8, A: 255}

// buildCuaCursorContour samples the official trycua/cua CURSOR_PATH cubic Bézier contour
// (from trycua/cua libs/typescript/cursor-motion/src/render.ts, MIT License)
// on its 128x128 canvas, translated so hotspot (55, 30) sits strictly at (0, 0).
func buildCuaCursorContour(scale float64) [][2]float64 {
	type cubicSeg struct {
		p0, p1, p2, p3 [2]float64
		steps          int
	}
	// Exact official CURSOR_PATH:
	// M55 30 C48 28 42 33 43 41 C43 41 64 98 64 98 C67 106 73 106 77 99
	// C77 99 86 79 86 79 C88 75 91 72 95 70 C95 70 108 63 108 63
	// C115 59 114 53 107 50 C107 50 55 30 55 30 Z
	segs := []cubicSeg{
		{[2]float64{55, 30}, [2]float64{48, 28}, [2]float64{42, 33}, [2]float64{43, 41}, 12},
		{[2]float64{43, 41}, [2]float64{43, 41}, [2]float64{64, 98}, [2]float64{64, 98}, 4},
		{[2]float64{64, 98}, [2]float64{67, 106}, [2]float64{73, 106}, [2]float64{77, 99}, 12},
		{[2]float64{77, 99}, [2]float64{77, 99}, [2]float64{86, 79}, [2]float64{86, 79}, 4},
		{[2]float64{86, 79}, [2]float64{88, 75}, [2]float64{91, 72}, [2]float64{95, 70}, 10},
		{[2]float64{95, 70}, [2]float64{95, 70}, [2]float64{108, 63}, [2]float64{108, 63}, 4},
		{[2]float64{108, 63}, [2]float64{115, 59}, [2]float64{114, 53}, [2]float64{107, 50}, 12},
		{[2]float64{107, 50}, [2]float64{107, 50}, [2]float64{55, 30}, [2]float64{55, 30}, 4},
	}
	const hotX, hotY = 55.0, 30.0
	out := make([][2]float64, 0, 64)
	for _, seg := range segs {
		for i := 0; i < seg.steps; i++ {
			t := float64(i) / float64(seg.steps)
			u := 1.0 - t
			u2, t2 := u*u, t*t
			x := u2*u*seg.p0[0] + 3*u2*t*seg.p1[0] + 3*u*t2*seg.p2[0] + t2*t*seg.p3[0]
			y := u2*u*seg.p0[1] + 3*u2*t*seg.p1[1] + 3*u*t2*seg.p2[1] + t2*t*seg.p3[1]
			out = append(out, [2]float64{(x - hotX) * scale, (y - hotY) * scale})
		}
	}
	return out
}

// capsuleSDF computes signed distance from (px, py) to a capsule (line segment AB with radius r).
func capsuleSDF(px, py, ax, ay, bx, by, r float64) float64 {
	pax, pay := px-ax, py-ay
	bax, bay := bx-ax, by-ay
	lenSq := bax*bax + bay*bay
	t := 0.0
	if lenSq > 1e-12 {
		t = (pax*bax + pay*bay) / lenSq
		if t < 0 {
			t = 0
		} else if t > 1 {
			t = 1
		}
	}
	return math.Hypot(pax-bax*t, pay-bay*t) - r
}

// roundBoxSDF computes signed distance from (px, py) to a centered rounded box.
func roundBoxSDF(px, py, cx, cy, hw, hh, r float64) float64 {
	qx := math.Abs(px-cx) - hw + r
	qy := math.Abs(py-cy) - hh + r
	dx := math.Max(qx, 0)
	dy := math.Max(qy, 0)
	return math.Min(math.Max(qx, qy), 0) + math.Hypot(dx, dy) - r
}

// pointerHandSDF evaluates a clean, rounded pointing-hand SDF with index fingertip anchored at (0, 0).
func pointerHandSDF(px, py, s float64) float64 {
	x := px / s
	y := py / s
	// Index finger pointing up, tip touching (0, 0)
	d := capsuleSDF(x, y, 0.0, 2.2, 0.0, 12.0, 2.15)
	// Middle, ring, pinky rounded knuckles
	d = math.Min(d, capsuleSDF(x, y, 4.1, 8.8, 4.1, 13.6, 2.05))
	d = math.Min(d, capsuleSDF(x, y, 7.9, 9.8, 7.9, 14.2, 1.95))
	d = math.Min(d, capsuleSDF(x, y, 11.2, 11.4, 11.2, 15.2, 1.75))
	// Thumb reaching smoothly left
	d = math.Min(d, capsuleSDF(x, y, -4.8, 12.2, -1.0, 16.4, 2.05))
	// Rounded palm & wrist cuff
	d = math.Min(d, roundBoxSDF(x, y, 4.8, 16.4, 7.5, 4.6, 4.0))
	d = math.Min(d, roundBoxSDF(x, y, 4.5, 20.6, 5.2, 2.0, 1.5))
	return d * s
}

// textIBeamSDF evaluates a crisp serif I-beam text cursor SDF centered at (0, 0).
func textIBeamSDF(px, py, s float64) float64 {
	x := px / s
	y := py / s
	d := capsuleSDF(x, y, 0.0, -9.8, 0.0, 9.8, 1.1)
	d = math.Min(d, capsuleSDF(x, y, -4.0, -10.0, 4.0, -10.0, 1.0))
	d = math.Min(d, capsuleSDF(x, y, -4.0, 10.0, 4.0, 10.0, 1.0))
	return d * s
}

// renderSpeedGlowBitmap builds a smooth 128x128 radial aura bitmap for Cua Speed Glow.
func renderSpeedGlowBitmap(col theme.Color) *ui.Bitmap {
	const sz = 128
	img := image.NewRGBA(image.Rect(0, 0, sz, sz))
	rf := float64(col.R) / 255.0
	gf := float64(col.G) / 255.0
	bf := float64(col.B) / 255.0
	half := float64(sz) * 0.5
	for y := 0; y < sz; y++ {
		dy := (float64(y) + 0.5 - half) / half
		rowOff := y * img.Stride
		for x := 0; x < sz; x++ {
			dx := (float64(x) + 0.5 - half) / half
			r2 := dx*dx + dy*dy
			if r2 >= 1.0 {
				continue
			}
			// Silky Gaussian-cosine radial falloff
			a := math.Exp(-r2*4.2) * (1.0 - r2)
			o := rowOff + x*4
			img.Pix[o+0] = uint8(math.Round(rf * a * 255.0))
			img.Pix[o+1] = uint8(math.Round(gf * a * 255.0))
			img.Pix[o+2] = uint8(math.Round(bf * a * 255.0))
			img.Pix[o+3] = uint8(math.Round(a * 255.0))
		}
	}
	return ui.NewBitmap(img)
}

func (e *Evaluator) getSpeedGlowBitmap(col theme.Color) *ui.Bitmap {
	key := uint32(col.R)<<16 | uint32(col.G)<<8 | uint32(col.B)
	e.mu.Lock()
	bm := e.glowCache[key]
	e.mu.Unlock()
	if bm != nil {
		return bm
	}
	bm = renderSpeedGlowBitmap(col)
	e.mu.Lock()
	if e.glowCache == nil {
		e.glowCache = make(map[uint32]*ui.Bitmap, 8)
	}
	if len(e.glowCache) >= 16 {
		clear(e.glowCache)
	}
	e.glowCache[key] = bm
	e.mu.Unlock()
	return bm
}

// renderCursorSprite builds a 4x4 (16 samples/px) supersampled crisp Cua (default), Figma,
// or macOS cursor sprite — supporting "arrow", "pointer" (rounded hand), and "text" (I-beam)
// shapes — with soft glow/shadow and optional 4x SDF collaborator/action label pill.
func renderCursorSprite(style, shape string, fillCol theme.Color, label string, sizePx int) *cursorSprite {
	if sizePx < 16 {
		sizePx = 16
	}
	heightScale := float64(sizePx) / 32.0
	isCua := style == "" || style == "cua"
	if shape == "" {
		shape = "arrow"
	}

	var sdfFn func(px, py float64) float64
	var minVX, minVY, maxVX, maxVY float64
	var strokeW float64
	var pillAnchorX, pillAnchorY float64

	switch shape {
	case "pointer":
		handScale := 1.28 * heightScale // ~29px tall rounded pointing hand at 1080p
		sdfFn = func(px, py float64) float64 { return pointerHandSDF(px, py, handScale) }
		minVX, minVY = -7.5*handScale, -1.0*handScale
		maxVX, maxVY = 14.0*handScale, 23.5*handScale
		strokeW = 1.85 * heightScale
		pillAnchorX = 14.5 * handScale
		pillAnchorY = 17.5 * handScale

	case "text":
		beamScale := 1.18 * heightScale // ~26px tall crisp I-beam at 1080p
		sdfFn = func(px, py float64) float64 { return textIBeamSDF(px, py, beamScale) }
		minVX, minVY = -6.0*beamScale, -12.0*beamScale
		maxVX, maxVY = 6.0*beamScale, 12.0*beamScale
		strokeW = 1.75 * heightScale
		pillAnchorX = 9.0 * beamScale
		pillAnchorY = 8.0 * beamScale

	default: // "arrow"
		var verts [][2]float64
		if isCua {
			cuaScale := (42.0 / 128.0) * heightScale
			verts = buildCuaCursorContour(cuaScale)
			strokeW = 5.2 * cuaScale
			pillAnchorX = 56.0 * cuaScale
			pillAnchorY = 54.0 * cuaScale
		} else if style == "macos" {
			designVerts := [][2]float64{
				{0.0, 0.0},
				{0.0, 21.5},
				{5.1, 16.6},
				{8.8, 24.4},
				{12.0, 22.9},
				{8.3, 15.1},
				{15.4, 15.1},
			}
			designRadii := []float64{0.4, 0.6, 0.6, 0.7, 0.7, 0.6, 0.6}
			unitScale := float64(sizePx) / 24.4
			roundedDesign := buildRoundedContour(designVerts, designRadii, true)
			verts = make([][2]float64, len(roundedDesign))
			for i, v := range roundedDesign {
				verts[i] = [2]float64{v[0] * unitScale, v[1] * unitScale}
			}
			strokeW = 2.0 * heightScale
			pillAnchorX = 14.2 * unitScale
			pillAnchorY = 13.8 * unitScale
		} else {
			designVerts := [][2]float64{
				{0.0, 0.0},
				{5.5, 17.8},
				{9.0, 11.6},
				{16.4, 10.7},
			}
			designRadii := []float64{1.25, 2.20, 2.75, 2.20}
			unitScale := float64(sizePx) / 17.8
			roundedDesign := buildRoundedContour(designVerts, designRadii, true)
			verts = make([][2]float64, len(roundedDesign))
			for i, v := range roundedDesign {
				verts[i] = [2]float64{v[0] * unitScale, v[1] * unitScale}
			}
			strokeW = 2.0 * heightScale
			pillAnchorX = 14.2 * unitScale
			pillAnchorY = 13.8 * unitScale
		}
		for _, v := range verts {
			if v[0] < minVX {
				minVX = v[0]
			}
			if v[1] < minVY {
				minVY = v[1]
			}
			if v[0] > maxVX {
				maxVX = v[0]
			}
			if v[1] > maxVY {
				maxVY = v[1]
			}
		}
		sdfFn = func(px, py float64) float64 { return polySDF(px, py, verts) }
	}

	shadowDY := 2.0 * heightScale
	shadowSigma := 1.40 * heightScale
	shadowAlpha := 0.22
	glowSpread := 0.0
	if isCua {
		shadowAlpha = 0.16
		glowSpread = 9.0 * heightScale
	}

	pad := math.Ceil(strokeW + math.Max(shadowSigma*3.2+shadowDY, glowSpread) + 3.0)
	tipX := pad - minVX
	tipY := pad - minVY

	var pillImg *image.RGBA
	var pillOffX, pillOffY int
	if label != "" {
		pillImg = renderCursorLabelPill1x(label, fillCol, heightScale)
		pillOffX = int(math.Round(tipX + pillAnchorX))
		pillOffY = int(math.Round(tipY + pillAnchorY))
	}

	w := int(math.Ceil(tipX + maxVX + pad))
	h := int(math.Ceil(tipY + maxVY + pad))
	if pillImg != nil {
		if pw := pillOffX + pillImg.Bounds().Dx() + 2; pw > w {
			w = pw
		}
		if ph := pillOffY + pillImg.Bounds().Dy() + 2; ph > h {
			h = ph
		}
	}

	// Pass 1: 4x4 subpixel supersampling (16 samples/px) of exact analytical SDF
	const ss = 4
	const invSS = 1.0 / float64(ss)
	const invSamples = 1.0 / float64(ss*ss)

	fgR := make([]float64, w*h)
	fgG := make([]float64, w*h)
	fgB := make([]float64, w*h)
	fgA := make([]float64, w*h)
	silMask := make([]float64, w*h)

	fillRf := float64(fillCol.R) / 255.0
	fillGf := float64(fillCol.G) / 255.0
	fillBf := float64(fillCol.B) / 255.0

	minX := max(int(math.Floor(tipX+minVX-strokeW-2)), 0)
	maxX := min(int(math.Ceil(tipX+maxVX+strokeW+2)), w-1)
	minY := max(int(math.Floor(tipY+minVY-strokeW-2)), 0)
	maxY := min(int(math.Ceil(tipY+maxVY+strokeW+2)), h-1)

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < ss; sy++ {
				py := float64(y) + (float64(sy)+0.5)*invSS - tipY
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)*invSS - tipX
					d := sdfFn(px, py)
					if d <= 0 {
						accR += fillRf
						accG += fillGf
						accB += fillBf
						accA += 1.0
					} else if d <= strokeW {
						accR += 1.0
						accG += 1.0
						accB += 1.0
						accA += 1.0
					}
				}
			}
			idx := y*w + x
			fgR[idx] = accR * invSamples
			fgG[idx] = accG * invSamples
			fgB[idx] = accB * invSamples
			fgA[idx] = accA * invSamples
			silMask[idx] = accA * invSamples
		}
	}

	// Pass 2: Single clean Gaussian drop shadow (shifted down by shadowDY)
	shiftedSil := make([]float64, w*h)
	dyInt := int(math.Floor(shadowDY))
	dyFrac := shadowDY - float64(dyInt)
	for y := 0; y < h; y++ {
		sy0 := y - dyInt
		sy1 := sy0 - 1
		for x := 0; x < w; x++ {
			var v float64
			if sy0 >= 0 && sy0 < h {
				v += silMask[sy0*w+x] * (1.0 - dyFrac)
			}
			if sy1 >= 0 && sy1 < h {
				v += silMask[sy1*w+x] * dyFrac
			}
			shiftedSil[y*w+x] = v
		}
	}
	blurShadow := gaussianBlurMask(shiftedSil, w, h, shadowSigma)

	// Pass 2b (Cua): soft same-color ambient glow matching Cua GLOW_LAYERS without muddy overblur
	var cuaGlow []float64
	if isCua {
		cuaGlow = gaussianBlurMask(silMask, w, h, 3.2*heightScale)
	}

	// Pass 3: Composite foreground (src) OVER Cua colored glow & clean Gaussian shadow (dst)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	const shR = 15.0 / 255.0
	const shG = 15.0 / 255.0
	const shB = 24.0 / 255.0

	for y := 0; y < h; y++ {
		rowOff := y * img.Stride
		for x := 0; x < w; x++ {
			idx := y*w + x
			sa := blurShadow[idx] * shadowAlpha
			dstR := shR * sa
			dstG := shG * sa
			dstB := shB * sa
			dstA := sa

			if isCua && cuaGlow != nil {
				ga := cuaGlow[idx] * 0.34
				if ga > 0.001 {
					invGA := 1.0 - ga
					dstR = fillRf*ga + dstR*invGA
					dstG = fillGf*ga + dstG*invGA
					dstB = fillBf*ga + dstB*invGA
					dstA = ga + dstA*invGA
				}
			}

			srcR, srcG, srcB, srcA := fgR[idx], fgG[idx], fgB[idx], fgA[idx]
			invSrcA := 1.0 - srcA

			outR := clamp01(srcR + dstR*invSrcA)
			outG := clamp01(srcG + dstG*invSrcA)
			outB := clamp01(srcB + dstB*invSrcA)
			outA := clamp01(srcA + dstA*invSrcA)

			o := rowOff + x*4
			img.Pix[o+0] = uint8(math.Round(outR * 255.0))
			img.Pix[o+1] = uint8(math.Round(outG * 255.0))
			img.Pix[o+2] = uint8(math.Round(outB * 255.0))
			img.Pix[o+3] = uint8(math.Round(outA * 255.0))
		}
	}

	// Pass 4: Composite optional 2x-supersampled collaborator label pill beneath dart overlap
	// (pill sits to the bottom-right, composited cleanly with Porter-Duff src-over).
	if pillImg != nil {
		pb := pillImg.Bounds()
		for py := 0; py < pb.Dy(); py++ {
			dy := pillOffY + py
			if dy < 0 || dy >= h {
				continue
			}
			for px := 0; px < pb.Dx(); px++ {
				dx := pillOffX + px
				if dx < 0 || dx >= w {
					continue
				}
				so := py*pillImg.Stride + px*4
				sa := float64(pillImg.Pix[so+3]) / 255.0
				if sa <= 0 {
					continue
				}
				sr := float64(pillImg.Pix[so+0]) / 255.0
				sg := float64(pillImg.Pix[so+1]) / 255.0
				sb := float64(pillImg.Pix[so+2]) / 255.0

				do := dy*img.Stride + dx*4
				dr := float64(img.Pix[do+0]) / 255.0
				dg := float64(img.Pix[do+1]) / 255.0
				db := float64(img.Pix[do+2]) / 255.0
				da := float64(img.Pix[do+3]) / 255.0

				// Place pill UNDER the dart's crisp foreground (dst over src) so the dart always sits on top
				invDA := 1.0 - da
				outR := clamp01(dr + sr*invDA)
				outG := clamp01(dg + sg*invDA)
				outB := clamp01(db + sb*invDA)
				outA := clamp01(da + sa*invDA)

				img.Pix[do+0] = uint8(math.Round(outR * 255.0))
				img.Pix[do+1] = uint8(math.Round(outG * 255.0))
				img.Pix[do+2] = uint8(math.Round(outB * 255.0))
				img.Pix[do+3] = uint8(math.Round(outA * 255.0))
			}
		}
	}

	return &cursorSprite{
		bm:   ui.NewBitmap(img),
		tipX: float32(tipX),
		tipY: float32(tipY),
		w:    float32(w),
		h:    float32(h),
	}
}

// asymRoundRectSDF computes exact Euclidean SDF for a rectangle [0, w] x [0, h]
// with independent corner radii (rTL, rTR, rBR, rBL). Negative inside, positive outside.
func asymRoundRectSDF(x, y, w, h, rTL, rTR, rBR, rBL float64) float64 {
	cx := w * 0.5
	cy := h * 0.5
	px := x - cx
	py := y - cy
	var r float64
	if px < 0 {
		if py < 0 {
			r = rTL
		} else {
			r = rBL
		}
	} else {
		if py < 0 {
			r = rTR
		} else {
			r = rBR
		}
	}
	qx := math.Abs(px) - cx + r
	qy := math.Abs(py) - cy + r
	dx := math.Max(qx, 0)
	dy := math.Max(qy, 0)
	return math.Min(math.Max(qx, qy), 0) + math.Sqrt(dx*dx+dy*dy) - r
}

// renderCursorLabelPill1x renders the Figma teardrop collaborator label pill onto a
// 100% transparent RGBA buffer using 4x4 analytical SDF (fill + pure-white border +
// single clean Gaussian shadow) and 2x supersampled crisp white text.
func renderCursorLabelPill1x(label string, fillCol theme.Color, heightScale float64) *image.RGBA {
	fontSize := float32(13.5 * heightScale)
	padX := float64(10.5 * heightScale)
	padY := float64(5.0 * heightScale)
	strokeW := 1.8 * heightScale
	shadowDY := 2.2 * heightScale
	shadowSigma := 1.45 * heightScale
	const shadowAlpha = 0.22

	// Measure text at 1x DIPs
	var tw, th float32
	_ = ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, _ ui.Rect) {
			sp := ui.Span{Text: label, Size: fontSize, Weight: 600, Color: ui.RGBA(255, 255, 255, 1)}
			tw, th = p.MeasureText(float32(280*heightScale), sp)
		})
	}, 8, 8, 1)

	pillW := float64(tw) + padX*2
	pillH := float64(th) + padY*2
	margin := math.Ceil(strokeW + shadowSigma*3.2 + shadowDY + 2.0)
	cw := int(math.Ceil(pillW + margin*2))
	ch := int(math.Ceil(pillH + margin*2))
	if cw < 16 {
		cw = 16
	}
	if ch < 16 {
		ch = 16
	}

	rTL := 4.5 * heightScale
	rOther := math.Min(pillH*0.46, 12.0*heightScale)

	// Pass 1: 4x4 supersampled pill SDF (fill + pure-white outer border + silhouette mask)
	const ss = 4
	const invSS = 1.0 / float64(ss)
	const invSamples = 1.0 / float64(ss*ss)

	fgR := make([]float64, cw*ch)
	fgG := make([]float64, cw*ch)
	fgB := make([]float64, cw*ch)
	fgA := make([]float64, cw*ch)
	silMask := make([]float64, cw*ch)

	fillRf := float64(fillCol.R) / 255.0
	fillGf := float64(fillCol.G) / 255.0
	fillBf := float64(fillCol.B) / 255.0

	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			var accR, accG, accB, accA float64
			for sy := 0; sy < ss; sy++ {
				py := float64(y) + (float64(sy)+0.5)*invSS - margin
				for sx := 0; sx < ss; sx++ {
					px := float64(x) + (float64(sx)+0.5)*invSS - margin
					d := asymRoundRectSDF(px, py, pillW, pillH, rTL, rOther, rOther, rOther)
					if d <= 0 {
						accR += fillRf
						accG += fillGf
						accB += fillBf
						accA += 1.0
					} else if d <= strokeW {
						accR += 1.0
						accG += 1.0
						accB += 1.0
						accA += 1.0
					}
				}
			}
			idx := y*cw + x
			fgR[idx] = accR * invSamples
			fgG[idx] = accG * invSamples
			fgB[idx] = accB * invSamples
			fgA[idx] = accA * invSamples
			silMask[idx] = accA * invSamples
		}
	}

	// Pass 2: Single clean Gaussian shadow shifted down by shadowDY
	shiftedSil := make([]float64, cw*ch)
	dyInt := int(math.Floor(shadowDY))
	dyFrac := shadowDY - float64(dyInt)
	for y := 0; y < ch; y++ {
		sy0 := y - dyInt
		sy1 := sy0 - 1
		for x := 0; x < cw; x++ {
			var v float64
			if sy0 >= 0 && sy0 < ch {
				v += silMask[sy0*cw+x] * (1.0 - dyFrac)
			}
			if sy1 >= 0 && sy1 < ch {
				v += silMask[sy1*cw+x] * dyFrac
			}
			shiftedSil[y*cw+x] = v
		}
	}
	blurShadow := gaussianBlurMask(shiftedSil, cw, ch, shadowSigma)

	// Pass 3: Render white text on pure black at 2x DPR to extract exact glyph coverage mask
	textHi := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.RGBA(0, 0, 0, 1), 0)
			sp := ui.Span{Text: label, Size: fontSize, Weight: 600, Color: ui.RGBA(255, 255, 255, 1)}
			textX := float32(margin + padX)
			textY := float32(margin + (pillH-float64(th))*0.5 - 2.2*heightScale)
			p.RichText(textX, textY, tw+8, sp)
		})
	}, cw, ch, 2)

	// Pass 4: Composite shadow -> pill fg -> white text glyph mask onto transparent RGBA
	out := image.NewRGBA(image.Rect(0, 0, cw, ch))
	hb := textHi.Bounds()
	hw, hh := hb.Dx(), hb.Dy()
	const shR = 15.0 / 255.0
	const shG = 15.0 / 255.0
	const shB = 24.0 / 255.0

	for y := 0; y < ch; y++ {
		rowOff := y * out.Stride
		for x := 0; x < cw; x++ {
			idx := y*cw + x
			sa := blurShadow[idx] * shadowAlpha
			dstR, dstG, dstB, dstA := shR*sa, shG*sa, shB*sa, sa

			srcR, srcG, srcB, srcA := fgR[idx], fgG[idx], fgB[idx], fgA[idx]
			invSrcA := 1.0 - srcA
			curR := srcR + dstR*invSrcA
			curG := srcG + dstG*invSrcA
			curB := srcB + dstB*invSrcA
			curA := srcA + dstA*invSrcA

			// 2x2 box-downsample white text alpha from black-background raster
			var tSum int
			var tCnt int
			for dy := 0; dy < 2; dy++ {
				sy := y*2 + dy
				if sy >= hh {
					continue
				}
				for dx := 0; dx < 2; dx++ {
					sx := x*2 + dx
					if sx >= hw {
						continue
					}
					so := sy*textHi.Stride + sx*4
					tSum += int(textHi.Pix[so+0])
					tCnt++
				}
			}
			if tCnt > 0 && tSum > 0 {
				ta := float64(tSum) / float64(tCnt*255)
				invTA := 1.0 - ta
				curR = ta + curR*invTA
				curG = ta + curG*invTA
				curB = ta + curB*invTA
				curA = ta + curA*invTA
			}

			o := rowOff + x*4
			out.Pix[o+0] = uint8(math.Round(clamp01(curR) * 255.0))
			out.Pix[o+1] = uint8(math.Round(clamp01(curG) * 255.0))
			out.Pix[o+2] = uint8(math.Round(clamp01(curB) * 255.0))
			out.Pix[o+3] = uint8(math.Round(clamp01(curA) * 255.0))
		}
	}
	return out
}

// getCursorSprite returns a cached 4x supersampled cursor sprite for the segment, shape, and label.
func (e *Evaluator) getCursorSprite(seg *renderir.SegmentClip, shape, labelOverride string, stageH float32) *cursorSprite {
	style := seg.CursorStyle
	switch style {
	case "cua", "figma", "macos":
	default:
		style = "cua"
	}
	if shape == "" {
		shape = "arrow"
	}
	fillCol := ResolveCursorColor(seg)
	if style == "macos" {
		fillCol = theme.Color{R: 18, G: 22, B: 28, A: 255}
	}
	sizePx := int(math.Round(32.0 * max(float64(stageH)/1080.0, 0.5)))
	if sizePx < 16 {
		sizePx = 16
	}

	label := seg.CursorLabel
	if labelOverride != "" {
		if label != "" {
			label = label + " · " + labelOverride
		} else {
			label = labelOverride
		}
	}

	key := cursorSpriteKey{
		style:  style,
		shape:  shape,
		r:      fillCol.R,
		g:      fillCol.G,
		b:      fillCol.B,
		label:  label,
		sizePx: sizePx,
	}

	e.mu.Lock()
	sp := e.cursorCache[key]
	e.mu.Unlock()
	if sp != nil {
		return sp
	}

	sp = renderCursorSprite(style, shape, fillCol, label, sizePx)
	e.mu.Lock()
	if e.cursorCache == nil {
		e.cursorCache = make(map[cursorSpriteKey]*cursorSprite, 8)
	}
	if len(e.cursorCache) >= 64 {
		clear(e.cursorCache)
	}
	e.cursorCache[key] = sp
	e.mu.Unlock()
	return sp
}

package eval

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"

	"reel/pkg/theme"
)

type spotlightCacheKey struct {
	sw, sh   int
	cx2, cy2 int // quantized to 0.5px
	hw2, hh2 int
	feather2 int
	dim255   int // quantized to 1/255
}

// renderSpotlightBitmap computes the exact rounded-rectangle SDF spotlight mask
// matching spotlightShaderSrc in pure Go at half resolution, skipping interior
// zero-alpha pixels and fast-filling exterior uniform-alpha regions.
func renderSpotlightBitmap(sw, sh int, cx, cy, hw, hh, radius, feather, dimAlpha float64) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, sw, sh))
	pix := img.Pix
	stride := img.Stride

	maxA := dimAlpha
	if maxA > 0.85 {
		maxA = 0.85
	}
	if maxA <= 0.001 {
		return ui.NewBitmap(img)
	}
	if feather < 0.001 {
		feather = 0.001
	}
	invFeather := 1.0 / feather

	// Precompute premultiplied RGBA bytes for full outside dim (outside == 1.0)
	fullR := uint8(math.Round(0.03 * maxA * 255.0))
	fullG := uint8(math.Round(0.04 * maxA * 255.0))
	fullB := uint8(math.Round(0.06 * maxA * 255.0))
	fullA := uint8(math.Round(maxA * 255.0))

	// Precompute a full-width outside row template so completely exterior rows
	// (y outside [cy - hh - feather, cy + hh + feather]) copy in a single copy().
	fullRow := make([]byte, sw*4)
	for x := 0; x < sw; x++ {
		off := x * 4
		fullRow[off+0] = fullR
		fullRow[off+1] = fullG
		fullRow[off+2] = fullB
		fullRow[off+3] = fullA
	}

	// Threshold beyond which d >= feather guaranteed (since d = max(qx, qy) - r when q >= 0,
	// or length(max(q, 0)) - r >= max(qx, qy) - r).
	outerThresh := radius + feather

	// Inner X bounds where qx <= 0 (safe interior horizontally, no horizontal SDF contribution)
	innerMinX := cx - (hw - radius)
	innerMaxX := cx + (hw - radius)

	for y := 0; y < sh; y++ {
		row := pix[y*stride : y*stride+sw*4]
		py := float64(y) + 0.5
		qy := math.Abs(py-cy) - hh + radius
		if qy >= outerThresh {
			copy(row, fullRow)
			continue
		}

		qyPos := 0.0
		if qy > 0 {
			qyPos = qy
		}
		qyPos2 := qyPos * qyPos
		// If qy <= 0, any pixel with qx <= 0 has d <= 0 -> outside == 0 (transparent).
		canSkipInterior := qy <= 0 && innerMaxX > innerMinX

		for x := 0; x < sw; x++ {
			px := float64(x) + 0.5
			if canSkipInterior && px >= innerMinX && px <= innerMaxX {
				// Fast jump across transparent interior span
				jumpX := int(math.Floor(innerMaxX - 0.5))
				if jumpX > x {
					if jumpX >= sw {
						break
					}
					x = jumpX
				}
				continue
			}

			qx := math.Abs(px-cx) - hw + radius
			if qx >= outerThresh {
				off := x * 4
				row[off+0] = fullR
				row[off+1] = fullG
				row[off+2] = fullB
				row[off+3] = fullA
				continue
			}

			var d float64
			if qx <= 0 && qy <= 0 {
				if qx > qy {
					d = qx - radius
				} else {
					d = qy - radius
				}
			} else if qx <= 0 {
				d = qy - radius
			} else if qy <= 0 {
				d = qx - radius
			} else {
				d = math.Sqrt(qx*qx+qyPos2) - radius
			}

			if d <= 0 {
				continue
			}
			t := d * invFeather
			var outside float64
			if t >= 1.0 {
				outside = 1.0
			} else {
				outside = t * t * (3.0 - 2.0*t)
			}
			a := outside * dimAlpha
			if a > 0.85 {
				a = 0.85
			}
			off := x * 4
			row[off+0] = uint8(math.Round(0.03 * a * 255.0))
			row[off+1] = uint8(math.Round(0.04 * a * 255.0))
			row[off+2] = uint8(math.Round(0.06 * a * 255.0))
			row[off+3] = uint8(math.Round(a * 255.0))
		}
	}

	return ui.NewBitmap(img)
}

// renderStageBitmap renders the procedural stage backdrop at exact target resolution
// matching stageShaderSrc (vertical gradient + dual radial glow + subtle paper grain + vignette).
func renderStageBitmap(pack theme.Pack, w, h int) *ui.Bitmap {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	pix := img.Pix
	stride := img.Stride

	bgTop := pack.Stage.BgTop.StraightVec4()
	bgBot := pack.Stage.BgBottom.StraightVec4()
	glowCol := pack.Stage.GlowColor.StraightVec4()
	glowStr := pack.Stage.GlowStrength
	grainStr := pack.Stage.GrainStrength
	vigStr := pack.Stage.Vignette

	invW := 1.0 / float64(max(w, 1))
	invH := 1.0 / float64(max(h, 1))

	for y := 0; y < h; y++ {
		uvY := (float64(y) + 0.5) * invH
		baseR := float64(bgTop[0]) + (float64(bgBot[0])-float64(bgTop[0]))*uvY
		baseG := float64(bgTop[1]) + (float64(bgBot[1])-float64(bgTop[1]))*uvY
		baseB := float64(bgTop[2]) + (float64(bgBot[2])-float64(bgTop[2]))*uvY

		dy1 := uvY - 0.16
		dy1Sq := dy1 * dy1
		dy2 := uvY - 0.88
		dy2Sq := dy2 * dy2
		vcy := uvY - 0.5
		vcySq := vcy * vcy

		row := pix[y*stride : y*stride+w*4]
		fy := float64(y) * 311.7
		for x := 0; x < w; x++ {
			uvX := (float64(x) + 0.5) * invW
			r, g, b := baseR, baseG, baseB

			dx1 := (uvX - 0.24) * 1.35
			g1 := math.Exp(-(dx1*dx1+dy1Sq)*2.6) * glowStr
			if g1 > 0.65 {
				g1 = 0.65
			}
			if g1 > 0 {
				r += (float64(glowCol[0]) - r) * g1
				g += (float64(glowCol[1]) - g) * g1
				b += (float64(glowCol[2]) - b) * g1
			}

			dx2 := (uvX - 0.82) * 1.2
			g2 := math.Exp(-(dx2*dx2+dy2Sq)*3.2) * (glowStr * 0.45)
			if g2 > 0.35 {
				g2 = 0.35
			}
			if g2 > 0 {
				r += (float64(glowCol[0]) - r) * g2
				g += (float64(glowCol[1]) - g) * g2
				b += (float64(glowCol[2]) - b) * g2
			}

			if grainStr > 0 {
				hVal := math.Sin(float64(x)*127.1+fy) * 43758.5453123
				hVal = hVal - math.Floor(hVal)
				n := (hVal - 0.5) * 2.0 * grainStr
				r += n
				g += n
				b += n
			}

			vcx := uvX - 0.5
			vig := 1.0 - (vcx*vcx+vcySq)*vigStr*1.4
			if vig < 0.65 {
				vig = 0.65
			} else if vig > 1.0 {
				vig = 1.0
			}
			r = clamp01(r) * vig
			g = clamp01(g) * vig
			b = clamp01(b) * vig

			off := x * 4
			row[off+0] = uint8(r*255.0 + 0.5)
			row[off+1] = uint8(g*255.0 + 0.5)
			row[off+2] = uint8(b*255.0 + 0.5)
			row[off+3] = 255
		}
	}
	return ui.NewBitmap(img)
}

package main

import (
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
)

var (
	pearlBackdropMu sync.Mutex
	pearlBackdropBM *ui.Bitmap
	pearlBackdropW  int
	pearlBackdropH  int
)

// getCachedPearlBackdrop synthesizes the static Luminous Pearl × Iris Liquid Glass
// backdrop once per window size and caches it as an offscreen *ui.Bitmap so 60fps
// UI animations (spring slides, Kubai icon hovers, page switches) blit in O(1)
// with zero per-frame fragment shader overhead.
func getCachedPearlBackdrop(w, h int) *ui.Bitmap {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	pearlBackdropMu.Lock()
	if pearlBackdropBM != nil && pearlBackdropW == w && pearlBackdropH == h {
		bm := pearlBackdropBM
		pearlBackdropMu.Unlock()
		return bm
	}
	pearlBackdropMu.Unlock()

	img := buildPearlBackdropImage(w, h)
	bm := ui.NewBitmap(img)

	pearlBackdropMu.Lock()
	pearlBackdropBM = bm
	pearlBackdropW = w
	pearlBackdropH = h
	pearlBackdropMu.Unlock()
	return bm
}

func buildPearlBackdropImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	pix := img.Pix
	fw := float64(max(w, 1))
	fh := float64(max(h, 1))
	const grainStrength = 0.017

	for y := 0; y < h; y++ {
		uvY := float64(y) / fh
		rowOff := y * img.Stride

		dyLav1 := (uvY - 0.16) * 1.20
		dyLav1Sq := dyLav1 * dyLav1
		dyLav2 := (uvY - 0.88) * 1.05
		dyLav2Sq := dyLav2 * dyLav2
		dyLilac := (uvY - 0.12) * 1.30
		dyLilacSq := dyLilac * dyLilac
		dyIris := (uvY - 0.84) * 1.00
		dyIrisSq := dyIris * dyIris

		for x := 0; x < w; x++ {
			uvX := float64(x) / fw

			// Luminous pearl base with cool lilac-white gradient
			t := uvY*0.82 + uvX*0.18
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			r := 0.974 + (0.946-0.974)*t
			g := 0.970 + (0.942-0.970)*t
			b := 0.986 + (0.968-0.986)*t

			// Primary lavender-mist wash (#EAE4F7) in upper-right
			dx1 := (uvX - 0.88) * 1.05
			lav1 := math.Exp(-(dx1*dx1+dyLav1Sq)*2.3) * 0.50
			if lav1 > 0.52 {
				lav1 = 0.52
			}
			r += (0.918 - r) * lav1
			g += (0.894 - g) * lav1
			b += (0.969 - b) * lav1

			// Secondary soft lavender mist (#EAE4F7) in lower-left
			dx2 := (uvX - 0.12) * 1.15
			lav2 := math.Exp(-(dx2*dx2+dyLav2Sq)*2.7) * 0.42
			if lav2 > 0.44 {
				lav2 = 0.44
			}
			r += (0.918 - r) * lav2
			g += (0.894 - g) * lav2
			b += (0.969 - b) * lav2

			// Tier-1 mist lilac (#F3EFFA) airy halo behind center-upper canvas
			dx3 := (uvX - 0.46) * 1.10
			lilac := math.Exp(-(dx3*dx3+dyLilacSq)*2.6) * 0.34
			if lilac > 0.36 {
				lilac = 0.36
			}
			r += (0.953 - r) * lilac
			g += (0.937 - g) * lilac
			b += (0.980 - b) * lilac

			// Subtle cool iris veil near lower-right dock edge
			dx4 := (uvX - 0.92) * 1.20
			iris := math.Exp(-(dx4*dx4+dyIrisSq)*2.8) * 0.32
			if iris > 0.34 {
				iris = 0.34
			}
			r += (0.896 - r) * iris
			g += (0.874 - g) * iris
			b += (0.958 - b) * iris

			// Fine deterministic etched-glass micro-grain (fast integer hash)
			h1 := uint32(x*374761393 + y*668265263)
			h1 = (h1 ^ (h1 >> 13)) * 1274126177
			g1 := float64(h1&0xffff)/65535.0 - 0.5
			h2 := uint32((x+37)*374761393 + (y+17)*668265263)
			h2 = (h2 ^ (h2 >> 13)) * 1274126177
			g2 := float64(h2&0xffff)/65535.0 - 0.5
			grain := (g1 + g2) * grainStrength

			r = clamp01Backdrop(r + grain)
			g = clamp01Backdrop(g + grain)
			b = clamp01Backdrop(b + grain)

			off := rowOff + x*4
			pix[off+0] = uint8(r*255.0 + 0.5)
			pix[off+1] = uint8(g*255.0 + 0.5)
			pix[off+2] = uint8(b*255.0 + 0.5)
			pix[off+3] = 255
		}
	}
	return img
}

func clamp01Backdrop(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func drawPearlBackdrop(p *ui.Painter, r ui.Rect) {
	bm := getCachedPearlBackdrop(int(math.Round(float64(r.W))), int(math.Round(float64(r.H))))
	p.Image(bm, r, ui.FillBox)
}

package eval

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/pkg/renderir"
	"reel/pkg/theme"
)

func TestDecodeWallpaperCoverAndEvalStage(t *testing.T) {
	// 1. Synthetic PNG cover-crop test (always runs on every platform)
	tmp := t.TempDir()
	wpPath := filepath.Join(tmp, "wp.png")
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 200; x++ {
			src.Set(x, y, color.RGBA{R: 120, G: 95, B: 185, A: 255})
		}
	}
	f, err := os.Create(wpPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, src)
	_ = f.Close()

	// Cover into square 100x100
	cov, err := DecodeWallpaperCover(wpPath, 100, 100)
	if err != nil {
		t.Fatalf("DecodeWallpaperCover(png) failed: %v", err)
	}
	if cov.Bounds().Dx() != 100 || cov.Bounds().Dy() != 100 {
		t.Fatalf("unexpected cover size: %v", cov.Bounds())
	}
	c := cov.RGBAAt(50, 50)
	if c.A != 255 || c.R < 100 || c.B < 160 {
		t.Fatalf("unexpected center pixel: %+v", c)
	}

	// Render full frame via Evaluator with Wallpaper set
	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatalf("NewEvaluator failed: %v", err)
	}
	defer ev.Close()

	tl := &renderir.Timeline{
		ProjectID:   "wp-test",
		ThemeID:     theme.KyotoID,
		Wallpaper:   wpPath,
		Width:       320,
		Height:      180,
		FPS:         renderir.Rational{Num: 60, Den: 1},
		TotalFrames: 10,
	}
	out, err := ev.EvalFrame(context.Background(), tl, 0)
	if err != nil {
		t.Fatalf("EvalFrame with wallpaper failed: %v", err)
	}
	px := out.RGBAAt(10, 10)
	if px.B < 150 {
		t.Fatalf("expected wallpaper pixel in stage corner, got %+v", px)
	}

	// 2. Native macOS .heic system wallpaper test (runs on macOS when present)
	const macHEIC = "/System/Library/Desktop Pictures/Mac Purple.heic"
	if _, err := os.Stat(macHEIC); err == nil {
		hd, err := DecodeWallpaperCover(macHEIC, 640, 360)
		if err != nil {
			t.Fatalf("DecodeWallpaperCover(Mac Purple.heic) failed: %v", err)
		}
		if hd.Bounds().Dx() != 640 || hd.Bounds().Dy() != 360 {
			t.Fatalf("unexpected HEIC size: %v", hd.Bounds())
		}
		nonZero := 0
		for i := 0; i < len(hd.Pix); i += 4 {
			if hd.Pix[i] > 0 || hd.Pix[i+1] > 0 || hd.Pix[i+2] > 0 {
				nonZero++
			}
		}
		if nonZero < 640*360/2 {
			t.Fatalf("decoded HEIC appears mostly blank (%d non-zero pixels)", nonZero)
		}
	}
}

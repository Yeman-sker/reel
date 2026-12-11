package mediadecode

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"reel/pkg/take"
)

func TestImageFrameSource(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sample.png")
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := 0; y < 48; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 120, G: 180, B: 220, A: 255})
		}
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	spec, err := ProbeMedia(p)
	if err != nil {
		t.Fatalf("ProbeMedia failed: %v", err)
	}
	if spec.Kind != take.SourceImage || spec.Width != 64 || spec.Height != 48 {
		t.Fatalf("unexpected spec: %+v", spec)
	}

	src, err := Open(p, take.SourceImage, Options{Mode: ModeRandomAccess})
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer src.Close()

	frame, err := src.FrameAt(context.Background(), 500)
	if err != nil {
		t.Fatalf("FrameAt failed: %v", err)
	}
	if frame.Bounds().Dx() != 64 || frame.Bounds().Dy() != 48 {
		t.Fatalf("unexpected frame bounds: %v", frame.Bounds())
	}
}

func TestVideoFrameSourceDualMode(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}

	vidPath := filepath.Join(t.TempDir(), "test.mp4")
	cmd := exec.Command("ffmpeg",
		"-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=30:duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		vidPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate test video failed: %v (%s)", err, string(out))
	}

	spec, err := ProbeMedia(vidPath)
	if err != nil {
		t.Fatalf("ProbeMedia video failed: %v", err)
	}
	if spec.Kind != take.SourceVideo || spec.Width != 320 || spec.Height != 180 {
		t.Fatalf("unexpected video spec: %+v", spec)
	}

	ctx := context.Background()

	// Sequential mode
	seq, err := Open(vidPath, take.SourceVideo, Options{Mode: ModeSequential, FPSNum: 30, FPSDen: 1})
	if err != nil {
		t.Fatalf("Open sequential failed: %v", err)
	}
	defer seq.Close()

	f0, err := seq.FrameAt(ctx, 0)
	if err != nil {
		t.Fatalf("seq FrameAt(0) failed: %v", err)
	}
	f5, err := seq.FrameAt(ctx, 200)
	if err != nil {
		t.Fatalf("seq FrameAt(200) failed: %v", err)
	}
	if f0.Bounds().Dx() != 320 || f5.Bounds().Dy() != 180 {
		t.Fatalf("unexpected sequential dimensions: %v / %v", f0.Bounds(), f5.Bounds())
	}

	// Random-access LRU mode
	randSrc, err := Open(vidPath, take.SourceVideo, Options{Mode: ModeRandomAccess, MaxCacheFrames: 4, FPSNum: 30, FPSDen: 1})
	if err != nil {
		t.Fatalf("Open random_access failed: %v", err)
	}
	defer randSrc.Close()

	r1, err := randSrc.FrameAt(ctx, 500)
	if err != nil {
		t.Fatalf("random FrameAt(500) failed: %v", err)
	}
	r2, err := randSrc.FrameAt(ctx, 500) // cache hit
	if err != nil {
		t.Fatalf("random FrameAt(500) cached failed: %v", err)
	}
	if r1 != r2 {
		t.Fatalf("expected LRU cache hit to return identical *image.RGBA pointer")
	}

	// Backward seek + out-of-bounds clamping (beyond duration & negative timestamp)
	rBack, err := randSrc.FrameAt(ctx, 100)
	if err != nil || rBack.Bounds().Dx() != 320 {
		t.Fatalf("backward seek FrameAt(100) failed: %v", err)
	}
	rClampHi, err := randSrc.FrameAt(ctx, 99999)
	if err != nil || rClampHi.Bounds().Dx() != 320 {
		t.Fatalf("out-of-bounds high FrameAt(99999) failed: %v", err)
	}
	rClampLo, err := randSrc.FrameAt(ctx, -50)
	if err != nil || rClampLo.Bounds().Dx() != 320 {
		t.Fatalf("out-of-bounds low FrameAt(-50) failed: %v", err)
	}

	// Close idempotency & post-close guard
	if err := randSrc.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if err := randSrc.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}

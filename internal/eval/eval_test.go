package eval

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"reel/internal/mediadecode"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func TestSpringConverges(t *testing.T) {
	sp := theme.MustGet(theme.KyotoID).Motion.CameraSpring
	if v := EvalSpring(0, sp); v != 0 {
		t.Fatalf("EvalSpring(0) = %v, want 0", v)
	}
	if v := EvalSpring(3.0, sp); math.Abs(v-1.0) > 0.01 {
		t.Fatalf("EvalSpring(3.0) = %v, want ~1.0", v)
	}
}

func TestProjectFocusToFrameZoomAndPan(t *testing.T) {
	frame := renderir.Rect{X: 0, Y: 0, W: 1440, H: 900}

	// 1. Zoom 1.0 interior rect maps proportionally
	focusInterior := take.NormalizedRect{X: 0.25, Y: 0.20, W: 0.50, H: 0.50}
	crop1 := ComputeCameraCrop(2000, 1250, 0.5, 0.5, 1.0)
	proj1 := ProjectFocusToFrame(focusInterior, 2000, 1250, crop1, frame, 32)
	if math.Abs(proj1.X-360) > 0.5 || math.Abs(proj1.W-720) > 0.5 {
		t.Fatalf("zoom=1.0 interior projection = %+v, want X=360 W=720", proj1)
	}

	// 2. Zoom 1.46 focusing right-edge drawer (e.g. Halcyon share drawer x=0.72..1.00)
	// Crop clamps right edge to srcW, so projected right edge touches frame.W and extends past feather to avoid gray border leak.
	drawer := take.NormalizedRect{X: 0.72, Y: 0.02, W: 0.28, H: 0.96}
	cx, cy := drawer.Center()
	crop2 := ComputeCameraCrop(2000, 1250, cx, cy, 1.46)
	if math.Abs((crop2.X+crop2.W)-2000) > 0.5 {
		t.Fatalf("expected right-clamped crop, got %+v", crop2)
	}
	proj2 := ProjectFocusToFrame(drawer, 2000, 1250, crop2, frame, 32)
	wantLeft := (0.72*2000 - crop2.X) / crop2.W * frame.W
	if math.Abs(proj2.X-wantLeft) > 0.5 {
		t.Fatalf("drawer left edge = %.2f, want %.2f", proj2.X, wantLeft)
	}
	if proj2.X+proj2.W < frame.W+32 {
		t.Fatalf("expected right edge extended past feather (>= %.1f) to prevent gray edge strip, got %.2f", frame.W+32, proj2.X+proj2.W)
	}

	// 3. Focus completely outside cropped viewport yields empty rect
	offscreen := take.NormalizedRect{X: 0.0, Y: 0.0, W: 0.1, H: 0.1}
	projOff := ProjectFocusToFrame(offscreen, 2000, 1250, crop2, frame, 32)
	if projOff.W != 0 || projOff.H != 0 {
		t.Fatalf("expected empty rect for offscreen focus, got %+v", projOff)
	}
}

func TestEvalFrameBothThemes(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "ui.png")
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / 640), G: uint8(y * 255 / 400), B: 180, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	ev, err := NewEvaluator(Options{DecodeMode: mediadecode.ModeRandomAccess})
	if err != nil {
		t.Fatalf("NewEvaluator failed: %v", err)
	}
	defer ev.Close()

	for _, themeID := range []string{theme.PondID, theme.KyotoID, theme.StudioID} {
		tl := &renderir.Timeline{
			ProjectID:   "eval-test",
			Title:       "Eval Test",
			ThemeID:     themeID,
			Width:       640,
			Height:      360,
			FPS:         renderir.Rational{Num: 30, Den: 1},
			TotalFrames: 90,
			DurationMs:  3000,
			Clips: []renderir.Clip{
				{
					ID:         "title",
					Kind:       renderir.ClipTitleCard,
					StartFrame: 0,
					EndFrame:   30,
					TitleCard: &renderir.TitleCardClip{
						Eyebrow:  "DEMO",
						Title:    "Reel Engine",
						Subtitle: "Deterministic Kage Shader Pipeline",
					},
				},
				{
					ID:         "seg",
					Kind:       renderir.ClipSegment,
					StartFrame: 20,
					EndFrame:   90,
					Segment: &renderir.SegmentClip{
						SourcePath:   imgPath,
						SourceKind:   take.SourceImage,
						SourceWidth:  640,
						SourceHeight: 400,
						PlaybackRate: 1,
						FrameRect:    renderir.Rect{X: 64, Y: 30, W: 512, H: 300},
						CornerRadius: 16,
						CameraTrack: []renderir.CameraKeyframe{
							{
								ID:          "cam-1",
								StartFrame:  35,
								PeakFrame:   50,
								HoldEnd:     70,
								EndFrame:    85,
								FocusRect:   take.NormalizedRect{X: 0.25, Y: 0.25, W: 0.4, H: 0.4},
								FocusSource: renderir.FocusExplicitRect,
								Zoom:        1.5,
								Spotlight:   0.8,
							},
						},
						Callouts: []renderir.CalloutClip{
							{
								ID:         "co-1",
								StartFrame: 40,
								EndFrame:   80,
								Title:      "Focused Inspection",
								Subtitle:   "Kage SDF spotlight aperture",
								Position:   "bottom",
							},
						},
					},
				},
			},
			Transitions: []renderir.TransitionClip{
				{ID: "tr-1", Style: "crossfade", StartFrame: 20, EndFrame: 30, FromClipID: "title", ToClipID: "seg"},
			},
		}

		for _, frame := range []int{12, 25, 55} {
			out, err := ev.EvalFrame(context.Background(), tl, frame)
			if err != nil {
				t.Fatalf("theme=%s frame=%d EvalFrame failed: %v", themeID, frame, err)
			}
			if out.Bounds().Dx() != 640 || out.Bounds().Dy() != 360 {
				t.Fatalf("theme=%s frame=%d wrong bounds %v", themeID, frame, out.Bounds())
			}
		}
	}
}

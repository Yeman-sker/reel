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

	for _, themeID := range []string{theme.KyotoID, theme.StudioID} {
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

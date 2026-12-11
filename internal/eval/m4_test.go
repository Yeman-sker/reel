package eval

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/internal/mediadecode"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func TestEvalM4TransitionsAndTelemetry(t *testing.T) {
	imgPath := filepath.Join(t.TempDir(), "ui.png")
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: 235, G: 232, B: 225, A: 255})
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

	tl := &renderir.Timeline{
		ProjectID:   "m4-eval",
		Title:       "M4 Eval",
		ThemeID:     theme.KyotoID,
		Width:       640,
		Height:      360,
		FPS:         renderir.Rational{Num: 60, Den: 1},
		TotalFrames: 120,
		DurationMs:  2000,
		Clips: []renderir.Clip{
			{
				ID:         "c1",
				Kind:       renderir.ClipSegment,
				StartFrame: 0,
				EndFrame:   70,
				Segment: &renderir.SegmentClip{
					SourcePath:   imgPath,
					SourceKind:   take.SourceImage,
					SourceWidth:  640,
					SourceHeight: 400,
					PlaybackRate: 1,
					AccentColor:  "#4A78D4",
					FrameRect:    renderir.Rect{X: 64, Y: 30, W: 512, H: 300},
					CornerRadius: 16,
					CursorTrack: []renderir.CursorPoint{
						{Frame: 20, X: 0.5, Y: 0.5, Opacity: 1, PressScale: 0.88},
					},
					ClickRipples: []renderir.ClickRipple{
						{Frame: 15, DurationFrames: 24, X: 0.5, Y: 0.5},
					},
					KeystrokeHUDs: []renderir.KeystrokeHUD{
						{StartFrame: 10, EndFrame: 50, Keys: "⌘E"},
					},
				},
			},
			{
				ID:         "c2",
				Kind:       renderir.ClipSegment,
				StartFrame: 50,
				EndFrame:   120,
				Segment: &renderir.SegmentClip{
					SourcePath:   imgPath,
					SourceKind:   take.SourceImage,
					SourceWidth:  640,
					SourceHeight: 400,
					PlaybackRate: 1,
					AccentColor:  "#6366F1",
					FrameRect:    renderir.Rect{X: 64, Y: 30, W: 512, H: 300},
					CornerRadius: 16,
				},
			},
		},
		Transitions: []renderir.TransitionClip{
			{ID: "tr-push", Style: "slide_push", StartFrame: 50, EndFrame: 60, FromClipID: "c1", ToClipID: "c2"},
			{ID: "tr-zoom", Style: "zoom_cut", StartFrame: 60, EndFrame: 70, FromClipID: "c1", ToClipID: "c2"},
		},
	}

	for _, frame := range []int{20, 55, 65, 90} {
		out, err := ev.EvalFrame(context.Background(), tl, frame)
		if err != nil {
			t.Fatalf("EvalFrame(%d) failed: %v", frame, err)
		}
		if out.Bounds().Dx() != 640 || out.Bounds().Dy() != 360 {
			t.Fatalf("frame %d wrong bounds %v", frame, out.Bounds())
		}
	}
}

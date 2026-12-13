package eval

import (
	"context"
	"math"
	"testing"

	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func TestAspectPosterResolution(t *testing.T) {
	for _, raw := range []string{"poster", "1:1.414", "1:sqrt2", "1:√2", "A4"} {
		asp := authoring.NormalizeAspect(raw)
		if asp != authoring.AspectPoster {
			t.Fatalf("NormalizeAspect(%q) = %q, want %q", raw, asp, authoring.AspectPoster)
		}
		w, h, _, _ := (authoring.OutputSpec{Aspect: asp}).Resolved()
		if w != 1080 || h != 1530 {
			t.Fatalf("Resolved(%q) = %dx%d, want 1080x1530", raw, w, h)
		}
	}
}

func TestPerspectiveTiltBoundsAndCoupling(t *testing.T) {
	sp := theme.MustGet(theme.KyotoID).Motion.CameraSpring
	seg := &renderir.SegmentClip{
		PerspectiveTilt: true,
		CameraTrack: []renderir.CameraKeyframe{
			{
				ID:         "cam-1",
				StartFrame: 10,
				PeakFrame:  40,
				HoldEnd:    90,
				EndFrame:   120,
				FocusRect:  take.NormalizedRect{X: 0.72, Y: 0.12, W: 0.24, H: 0.30},
				Zoom:       1.55,
				Spotlight:  0.72,
			},
		},
	}

	var maxAbsYaw, maxAbsPitch float64
	for f := 0; f <= 130; f++ {
		st := ComputePerspectiveTilt(seg, 60, sp, 0, f)
		if math.Abs(st.YawDeg) > 3.5001 || math.Abs(st.PitchDeg) > 3.5001 {
			t.Fatalf("frame %d exceeded 3.5° limit: yaw=%.3f pitch=%.3f", f, st.YawDeg, st.PitchDeg)
		}
		if math.Abs(st.YawDeg) > maxAbsYaw {
			maxAbsYaw = math.Abs(st.YawDeg)
		}
		if math.Abs(st.PitchDeg) > maxAbsPitch {
			maxAbsPitch = math.Abs(st.PitchDeg)
		}
	}
	if maxAbsYaw < 0.5 {
		t.Fatalf("expected noticeable micro-3D yaw during pan/zoom, got max=%.3f°", maxAbsYaw)
	}

	// Disabled flag must return exact zero tilt
	seg.PerspectiveTilt = false
	off := ComputePerspectiveTilt(seg, 60, sp, 0, 50)
	if off != (PerspectiveTiltState{}) {
		t.Fatalf("expected zero tilt when disabled, got %+v", off)
	}
}

func TestTitleCardStaggerAndPosterRender(t *testing.T) {
	sp := theme.MustGet(theme.KyotoID).Motion.OverlaySpring
	// At t=30ms: eyebrow (delay 0ms) is visible, title (delay 60ms) is still waiting
	ebA, ebY := evalStaggerElement(0.03, 0.0, 1.0, 1.0, sp)
	tiA, tiY := evalStaggerElement(0.03, 0.06, 1.0, 1.0, sp)
	if ebA <= 0 || ebY >= 14.0 {
		t.Fatalf("expected eyebrow entering at 30ms, got alpha=%.3f y=%.2f", ebA, ebY)
	}
	if tiA != 0 || tiY != 14.0 {
		t.Fatalf("expected title delayed until 60ms, got alpha=%.3f y=%.2f", tiA, tiY)
	}

	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()

	tl := &renderir.Timeline{
		ProjectID:   "poster-test",
		ThemeID:     theme.KyotoID,
		Width:       1080,
		Height:      1530,
		FPS:         renderir.Rational{Num: 60, Den: 1},
		TotalFrames: 90,
		DurationMs:  1500,
		Clips: []renderir.Clip{
			{
				ID:         "intro",
				Kind:       renderir.ClipTitleCard,
				StartFrame: 0,
				EndFrame:   90,
				TitleCard: &renderir.TitleCardClip{
					Eyebrow:  "FEATURE STUDY",
					Title:    "Halcyon",
					Subtitle: "1:√2 Editorial Poster Layout",
					Footer:   "EDITORIAL · 1:√2 Poster",
				},
			},
		},
	}
	img, err := ev.EvalFrame(context.Background(), tl, 24)
	if err != nil {
		t.Fatalf("EvalFrame poster title card failed: %v", err)
	}
	if img.Bounds().Dx() != 1080 || img.Bounds().Dy() != 1530 {
		t.Fatalf("got poster frame %dx%d, want 1080x1530", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestContinuousCameraPathNeverSnapsBack(t *testing.T) {
	sp := theme.MustGet(theme.KyotoID).Motion.CameraSpring
	seg := &renderir.SegmentClip{
		PerspectiveTilt: true,
		CameraTrack: []renderir.CameraKeyframe{
			{
				ID:         "establish",
				StartFrame: 0, PeakFrame: 0, HoldEnd: 60, EndFrame: 60,
				Zoom: 1.0, CenterX: 0.5, CenterY: 0.5, Spotlight: 0,
				Continuous: true, Ease: "min_jerk",
			},
			{
				ID:         "inspector-closeup",
				StartFrame: 60, PeakFrame: 120, HoldEnd: 210, EndFrame: 210,
				Zoom: 1.82, CenterX: 0.86, CenterY: 0.25, Spotlight: 0.45,
				FocusRect:  take.NormalizedRect{X: 0.78, Y: 0.10, W: 0.20, H: 0.30},
				Continuous: true, Ease: "min_jerk",
			},
			{
				ID:         "slider-pan-follow",
				StartFrame: 210, PeakFrame: 270, HoldEnd: 360, EndFrame: 360,
				Zoom: 1.65, CenterX: 0.86, CenterY: 0.52, Spotlight: 0.40,
				FocusRect:  take.NormalizedRect{X: 0.78, Y: 0.42, W: 0.20, H: 0.20},
				Continuous: true, Ease: "min_jerk",
			},
			{
				ID:         "settle",
				StartFrame: 360, PeakFrame: 420, HoldEnd: 480, EndFrame: 480,
				Zoom: 1.0, CenterX: 0.5, CenterY: 0.5, Spotlight: 0,
				Continuous: true, Ease: "min_jerk",
			},
		},
	}

	// Between inspector-closeup (1.82x) and slider-pan-follow (1.65x), zoom must NEVER dip below 1.65x!
	for f := 120; f <= 360; f++ {
		st := evalCameraState(seg, 60, sp, f)
		if st.zoom < 1.6499 {
			t.Fatalf("frame %d: continuous pan-follow snapped zoom down to %.3f (must stay >= 1.65)", f, st.zoom)
		}
		tilt := ComputePerspectiveTilt(seg, 60, sp, 0, f)
		if math.Abs(tilt.YawDeg) > 2.8001 || math.Abs(tilt.PitchDeg) > 2.8001 {
			t.Fatalf("frame %d: continuous tilt exceeded 2.8° limit: yaw=%.3f pitch=%.3f", f, tilt.YawDeg, tilt.PitchDeg)
		}
	}

	// Midpoint of pan-follow (frame 240) must smoothly interpolate centerY between 0.25 and 0.52
	mid := evalCameraState(seg, 60, sp, 240)
	if math.Abs(mid.focusY-0.385) > 0.01 {
		t.Fatalf("frame 240 midpoint focusY=%.3f, want ~0.385", mid.focusY)
	}
	// Static hold at frame 165 should have near-zero tilt velocity
	holdTilt := ComputePerspectiveTilt(seg, 60, sp, 0, 165)
	if math.Abs(holdTilt.YawDeg) > 0.05 || math.Abs(holdTilt.PitchDeg) > 0.05 {
		t.Fatalf("frame 165 static hold expected near-zero tilt, got yaw=%.3f pitch=%.3f", holdTilt.YawDeg, holdTilt.PitchDeg)
	}
}

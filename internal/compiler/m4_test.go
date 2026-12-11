package compiler

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"reel/pkg/authoring"
	"reel/pkg/take"
)

func TestTelemetryVisualsCompilation(t *testing.T) {
	b := &take.Bundle{
		Dir: "/tmp/tel-take",
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            "tel",
			Source: take.SourceSpec{
				Kind:       take.SourceImage,
				Path:       "media/shot.png",
				Width:      1920,
				Height:     1080,
				FPSNum:     60,
				FPSDen:     1,
				DurationMs: 3000,
			},
			Product: &take.ProductMeta{
				ID:          "halcyon",
				Name:        "Halcyon",
				AccentColor: "#4A78D4",
			},
		},
		Events: []take.Event{
			{TMs: 100, Kind: take.EventMove, X: 0.2, Y: 0.3},
			{TMs: 400, Kind: take.EventMove, X: 0.6, Y: 0.5},
			{TMs: 500, Kind: take.EventClick, X: 0.6, Y: 0.5, Button: "left"},
			{TMs: 520, Kind: take.EventKey, X: 0.6, Y: 0.5, Key: "⌘E"},
			{TMs: 650, Kind: take.EventKey, X: 0.6, Y: 0.5, Key: "Space"},
		},
	}

	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "tel-test",
		Title:         "Telemetry Test",
		Theme:         "kyoto-paper",
		Output:        authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 2800,
				Segment:    &authoring.SegmentSpec{Take: "tel"},
			},
		},
	}

	res, err := Compile(context.Background(), CompileInput{
		Project: proj,
		Takes:   map[string]*take.Bundle{"tel": b},
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	seg := res.Timeline.Clips[0].Segment
	if seg.AccentColor != "#4A78D4" {
		t.Fatalf("AccentColor = %q, want #4A78D4", seg.AccentColor)
	}
	if len(seg.CursorTrack) == 0 {
		t.Fatal("expected non-empty smoothed CursorTrack")
	}
	if len(seg.ClickRipples) != 1 {
		t.Fatalf("got %d ClickRipples, want 1", len(seg.ClickRipples))
	}
	// Two keystrokes 130ms apart merge into one HUD pill
	if len(seg.KeystrokeHUDs) != 1 || seg.KeystrokeHUDs[0].Keys != "⌘E  Space" {
		t.Fatalf("unexpected KeystrokeHUDs: %+v", seg.KeystrokeHUDs)
	}
	// Verify click press bounce dips below 1.0 around click frame
	minScale := 1.0
	for _, pt := range seg.CursorTrack {
		if pt.PressScale < minScale {
			minScale = pt.PressScale
		}
	}
	if minScale >= 0.95 {
		t.Fatalf("expected click press scale dip (~0.88), got minScale=%.3f", minScale)
	}
}

func TestSpeedRampIntegrationAndMapping(t *testing.T) {
	b := makeTestTake("t1")
	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "ramp-test",
		Title:         "Ramp Test",
		Output:        authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:   "seg-ramp",
				Kind: authoring.NodeSegment,
				Segment: &authoring.SegmentSpec{
					Take:  "t1",
					InMs:  0,
					OutMs: 3000,
					SpeedRamps: []authoring.SpeedRampSpec{
						{FromMs: 0, ToMs: 2000, Rate: 2.0}, // 2000ms src -> 1000ms out
						// 2000..3000 at 1.0x -> 1000ms out; total = 2000ms out
					},
				},
			},
			{
				ID:         "after-ramp",
				Kind:       authoring.NodeTitleCard,
				DurationMs: 500,
				TitleCard:  &authoring.TitleCardSpec{Title: "End"},
			},
		},
	}

	res, err := Compile(context.Background(), CompileInput{
		Project: proj,
		Takes:   map[string]*take.Bundle{"t1": b},
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	seg := res.Timeline.Clips[0]
	// Total output duration = 2000ms -> 120 frames at 60fps
	if seg.EndFrame != 120 {
		t.Fatalf("SpeedRamp segment EndFrame = %d, want 120", seg.EndFrame)
	}
	// Downstream clip automatically shifts to start at frame 120
	if res.Timeline.Clips[1].StartFrame != 120 {
		t.Fatalf("downstream clip StartFrame = %d, want 120", res.Timeline.Clips[1].StartFrame)
	}
	// Output 500ms -> Source 1000ms (2.0x region); Output 1500ms -> Source 2500ms (1.0x region)
	if got := seg.Segment.OutputMsToSourceMs(500); math.Abs(float64(got-1000)) > 2 {
		t.Fatalf("OutputMsToSourceMs(500) = %d, want 1000", got)
	}
	if got := seg.Segment.OutputMsToSourceMs(1500); math.Abs(float64(got-2500)) > 2 {
		t.Fatalf("OutputMsToSourceMs(1500) = %d, want 2500", got)
	}
}

func TestBeatGridSnapping(t *testing.T) {
	b := makeTestTake("t1")
	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "beat-snap",
		Title:         "Beat Snap",
		BeatGrid: &authoring.BeatGridSpec{
			BPM:             120, // 500ms per beat: 0, 500, 1000, 1500...
			SnapToleranceMs: 150,
			SnapCuts:        true,
		},
		Output: authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{ID: "c1", Kind: authoring.NodeTitleCard, DurationMs: 920, TitleCard: &authoring.TitleCardSpec{Title: "One"}},
			{ID: "c2", Kind: authoring.NodeSegment, DurationMs: 1000, Segment: &authoring.SegmentSpec{Take: "t1"}},
		},
	}

	res, err := Compile(context.Background(), CompileInput{
		Project: proj,
		Takes:   map[string]*take.Bundle{"t1": b},
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	// c2 naturally starts at 920ms -> snaps to nearest beat 1000ms (frame 60)
	if got := res.Timeline.Clips[1].StartFrame; got != 60 {
		t.Fatalf("BeatGrid snapped StartFrame = %d, want 60 (1000ms)", got)
	}
}

func TestSequenceRefAndCycleDetection(t *testing.T) {
	tmp := t.TempDir()
	takeDir := filepath.Join(tmp, "takes", "t1")
	shotPath := filepath.Join(takeDir, "media", "shot.png")
	if err := os.MkdirAll(filepath.Dir(shotPath), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	img.Set(0, 0, color.RGBA{R: 100, G: 120, B: 200, A: 255})
	f, _ := os.Create(shotPath)
	_ = png.Encode(f, img)
	_ = f.Close()

	if err := take.Write(takeDir, &take.Bundle{
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            "t1",
			Source:        take.SourceSpec{Kind: take.SourceImage, Path: "media/shot.png", Width: 64, Height: 48, FPSNum: 60, FPSDen: 1},
		},
	}); err != nil {
		t.Fatal(err)
	}

	subPath := filepath.Join(tmp, "sub.reel.json")
	mainPath := filepath.Join(tmp, "main.reel.json")

	// sub references main back (creating a cycle to verify SEQUENCE_REF_CYCLE guard!)
	if err := authoring.SaveProject(subPath, &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "sub",
		Title:         "Sub",
		Takes:         map[string]string{"local": "takes/t1"},
		Composition: []authoring.Node{
			{ID: "sub-seg", Kind: authoring.NodeSegment, DurationMs: 600, Segment: &authoring.SegmentSpec{Take: "local"}},
			{ID: "cycle-back", Kind: authoring.NodeSequenceRef, SequenceRef: &authoring.SequenceRefSpec{Path: "main.reel.json"}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	mainProj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "main",
		Title:         "Main",
		Composition: []authoring.Node{
			{ID: "intro", Kind: authoring.NodeTitleCard, DurationMs: 500, TitleCard: &authoring.TitleCardSpec{Title: "Showreel"}},
			{ID: "ref-sub", Kind: authoring.NodeSequenceRef, SequenceRef: &authoring.SequenceRefSpec{Path: "sub.reel.json"}},
		},
	}
	if err := authoring.SaveProject(mainPath, mainProj); err != nil {
		t.Fatal(err)
	}

	res, err := Compile(context.Background(), CompileInput{
		Project: mainProj,
		BaseDir: tmp,
	})
	if err != nil {
		t.Fatalf("Compile with SequenceRef failed: %v", err)
	}
	if len(res.Timeline.Clips) < 2 {
		t.Fatalf("expected >= 2 flattened clips, got %d", len(res.Timeline.Clips))
	}
	foundCycle := false
	for _, d := range res.Diagnostics {
		if d.Code == "SEQUENCE_REF_CYCLE" {
			foundCycle = true
		}
	}
	if !foundCycle {
		t.Fatalf("expected SEQUENCE_REF_CYCLE diagnostic, got %+v", res.Diagnostics)
	}
}

func TestTargetUIBoundsFocusSolving(t *testing.T) {
	b := makeTestTake("web-take")
	b.UIBounds = []take.UIElement{
		{
			ID:     "pricing-cta",
			Role:   "button",
			Tag:    "button",
			Text:   "Start Free Trial",
			Bounds: take.NormalizedRect{X: 0.62, Y: 0.34, W: 0.24, H: 0.14},
		},
	}

	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "ui-bounds-test",
		Title:         "UI Bounds Focus",
		Output:        authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:         "seg-web",
				Kind:       authoring.NodeSegment,
				DurationMs: 2000,
				Segment: &authoring.SegmentSpec{
					Take: "web-take",
					Camera: []authoring.CameraCue{
						{ID: "cam-cta", At: "200ms", DurationMs: 1200, TargetUI: "pricing-cta", Spotlight: 0.75},
						{ID: "cam-missing", At: "1400ms", DurationMs: 400, TargetUI: "non-existent"},
					},
				},
			},
		},
	}

	res, err := Compile(context.Background(), CompileInput{
		Project: proj,
		Takes:   map[string]*take.Bundle{"web-take": b},
	})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	cam := res.Timeline.Clips[0].Segment.CameraTrack[0]
	if cam.FocusSource != "ui_bounds" || math.Abs(cam.FocusRect.X-0.62) > 1e-3 || math.Abs(cam.FocusRect.W-0.24) > 1e-3 {
		t.Fatalf("target_ui focus mismatch: %+v", cam)
	}
	foundMissing := false
	for _, d := range res.Diagnostics {
		if d.Code == "MISSING_UI_BOUND" {
			foundMissing = true
		}
	}
	if !foundMissing {
		t.Fatalf("expected MISSING_UI_BOUND diagnostic, got %+v", res.Diagnostics)
	}
}

package compiler

import (
	"context"
	"testing"

	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

func makeTestTake(id string) *take.Bundle {
	return &take.Bundle{
		Dir: "/tmp/test-take",
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            id,
			Source: take.SourceSpec{
				Kind:       take.SourceImage,
				Path:       "media/test.png",
				Width:      1920,
				Height:     1200,
				FPSNum:     60,
				FPSDen:     1,
				DurationMs: 4000,
			},
		},
		Events: []take.Event{
			{TMs: 1000, Kind: take.EventClick, X: 0.30, Y: 0.40, UIBounds: &take.NormalizedRect{X: 0.20, Y: 0.30, W: 0.25, H: 0.20}},
			{TMs: 2500, Kind: take.EventMove, X: 0.72, Y: 0.62},
			{TMs: 2600, Kind: take.EventClick, X: 0.74, Y: 0.64},
		},
		Markers: []take.Marker{
			{ID: "share-drawer", TMs: 1200, Label: "Share Drawer", UIBounds: &take.NormalizedRect{X: 0.55, Y: 0.15, W: 0.35, H: 0.70}},
		},
	}
}

func TestAnchorResolutionAndSequenceFlattening(t *testing.T) {
	b := makeTestTake("t1")
	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "anchor-test",
		Title:         "Anchor Test",
		Theme:         "kyoto-paper",
		BPM:           120, // 500ms per beat
		Output:        authoring.OutputSpec{Aspect: authoring.Aspect16x9, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:         "intro",
				Kind:       authoring.NodeTitleCard,
				Start:      "0ms",
				DurationMs: 1000,
				TitleCard:  &authoring.TitleCardSpec{Title: "Hello"},
			},
			{
				ID:   "seq-main",
				Kind: authoring.NodeSequence,
				Sequence: &authoring.SequenceSpec{
					Children: []authoring.Node{
						{
							ID:         "seg-prev-overlap",
							Kind:       authoring.NodeSegment,
							Start:      "prev.end - 300ms",
							DurationMs: 2000,
							Segment:    &authoring.SegmentSpec{Take: "t1"},
						},
						{
							ID:         "seg-beat",
							Kind:       authoring.NodeSegment,
							Start:      "beat(8)", // 4000ms at 120 BPM
							DurationMs: 1000,
							Segment:    &authoring.SegmentSpec{Take: "t1"},
						},
					},
				},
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
	if len(res.Timeline.Clips) != 3 {
		t.Fatalf("got %d clips, want 3", len(res.Timeline.Clips))
	}
	// seg-prev-overlap starts at 1000 - 300 = 700ms -> frame 42
	if got := res.Timeline.Clips[1].StartFrame; got != 42 {
		t.Fatalf("seg-prev-overlap startFrame = %d, want 42", got)
	}
	// seg-beat starts at beat(8) = 4000ms -> frame 240
	if got := res.Timeline.Clips[2].StartFrame; got != 240 {
		t.Fatalf("seg-beat startFrame = %d, want 240", got)
	}
}

func TestCameraFocusPriority(t *testing.T) {
	b := makeTestTake("t1")
	explicit := &take.NormalizedRect{X: 0.1, Y: 0.1, W: 0.3, H: 0.3}

	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "focus-priority",
		Title:         "Focus Priority",
		Theme:         "studio-dark",
		Output:        authoring.OutputSpec{Aspect: authoring.Aspect9x16, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 4000,
				Segment: &authoring.SegmentSpec{
					Take: "t1",
					Camera: []authoring.CameraCue{
						{ID: "cue-explicit", At: "0ms", DurationMs: 800, FocusRect: explicit, MarkerID: "share-drawer"},
						{ID: "cue-marker-ui", At: `marker("share-drawer") + 200ms`, DurationMs: 800, MarkerID: "share-drawer"},
						{ID: "cue-cursor", At: "2550ms", DurationMs: 800},
						{ID: "cue-full", At: "3800ms", DurationMs: 200},
					},
				},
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
	cams := res.Timeline.Clips[0].Segment.CameraTrack
	if len(cams) != 4 {
		t.Fatalf("got %d camera keyframes, want 4", len(cams))
	}
	wantSources := []renderir.FocusSource{
		renderir.FocusExplicitRect,
		renderir.FocusUIBounds,
		renderir.FocusCursorCluster,
		renderir.FocusFullViewport,
	}
	for i, want := range wantSources {
		if cams[i].FocusSource != want {
			t.Errorf("camera[%d] (%s) FocusSource = %q, want %q", i, cams[i].ID, cams[i].FocusSource, want)
		}
	}
	// marker("share-drawer") + 200ms = 1400ms -> frame 84
	if cams[1].StartFrame != 84 {
		t.Errorf("cue-marker-ui StartFrame = %d, want 84", cams[1].StartFrame)
	}
}

func TestOverridesAndDiagnostics(t *testing.T) {
	b := makeTestTake("t1")
	scale := 1.25
	zoom := 1.85
	startDelta := int64(100)
	overrideRect := &take.NormalizedRect{X: 0.25, Y: 0.25, W: 0.5, H: 0.5}

	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "override-test",
		Title:         "Override Test",
		Theme:         "kyoto-paper",
		Output:        authoring.OutputSpec{Aspect: authoring.Aspect1x1, FPSNum: 60, FPSDen: 1},
		Composition: []authoring.Node{
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 2000,
				Segment: &authoring.SegmentSpec{
					Take: "t1",
					Camera: []authoring.CameraCue{
						{ID: "cam-1", At: "200ms", DurationMs: 1000},
					},
				},
			},
		},
		Overrides: map[string]authoring.NodeOverride{
			"seg-1": {Scale: &scale, StartDeltaMs: &startDelta},
			"cam-1": {FocusRect: overrideRect, Zoom: &zoom},
			"ghost": {Zoom: &zoom},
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
	if seg.StartFrame != 6 {
		t.Errorf("StartFrame after +100ms delta = %d, want 6", seg.StartFrame)
	}
	if seg.Segment.CameraTrack[0].Zoom != 1.85 || seg.Segment.CameraTrack[0].FocusSource != renderir.FocusExplicitRect {
		t.Errorf("cam-1 override not applied: %+v", seg.Segment.CameraTrack[0])
	}

	codes := map[string]bool{}
	for _, d := range res.Diagnostics {
		codes[d.Code] = true
	}
	if !codes["DANGLING_OVERRIDE"] {
		t.Errorf("expected DANGLING_OVERRIDE diagnostic, got %+v", res.Diagnostics)
	}
	if !codes["SAFE_AREA_OVERFLOW"] {
		t.Errorf("expected SAFE_AREA_OVERFLOW diagnostic for scale=1.25, got %+v", res.Diagnostics)
	}
}

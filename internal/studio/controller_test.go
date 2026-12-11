package studio

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/internal/engine"
	"reel/pkg/authoring"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func setupStudioFixture(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	shotPath := filepath.Join(tmp, "shot.png")
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 110, B: 165, A: 255})
		}
	}
	f, err := os.Create(shotPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	takeDir := filepath.Join(tmp, "takes", "t1")
	if _, err := engine.Ingest(context.Background(), engine.IngestRequest{
		InputPath: shotPath,
		OutDir:    takeDir,
		ID:        "t1",
	}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}

	projPath := filepath.Join(tmp, "project.reel.json")
	if err := authoring.SaveProject(projPath, &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "studio-test",
		Title:         "Studio Test",
		Theme:         theme.KyotoID,
		Output:        authoring.OutputSpec{Aspect: authoring.Aspect16x9, FPSNum: 60, FPSDen: 1},
		Takes:         map[string]string{"t1": takeDir},
		Composition: []authoring.Node{
			{ID: "intro", Kind: authoring.NodeTitleCard, DurationMs: 600, TitleCard: &authoring.TitleCardSpec{Title: "Hello"}},
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 1200,
				Segment: &authoring.SegmentSpec{
					Take: "t1",
					Camera: []authoring.CameraCue{
						{
							ID:         "cam-hero",
							At:         "200ms",
							DurationMs: 800,
							FocusRect:  &take.NormalizedRect{X: 0.5, Y: 0.1, W: 0.4, H: 0.8},
							Zoom:       1.35,
							Spotlight:  0.7,
						},
					},
				},
			},
		},
	}); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}
	return projPath
}

func TestStudioControllerOverrideAndPersistenceLoop(t *testing.T) {
	projPath := setupStudioFixture(t)
	ctrl, err := NewController(projPath)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.Close()

	// 1. Playhead clamping
	if got := ctrl.Seek(-20); got != 0 {
		t.Fatalf("Seek(-20) = %d, want 0", got)
	}
	if got := ctrl.Seek(999999); got != ctrl.Timeline.TotalFrames-1 {
		t.Fatalf("Seek(999999) = %d, want %d", got, ctrl.Timeline.TotalFrames-1)
	}

	// 2. Select camera cue jumps to peak frame and provides focus guide rect
	if !ctrl.SelectNode("cam-hero") {
		t.Fatal("SelectNode(cam-hero) returned false")
	}
	if _, ok := ctrl.ActiveFocusGuideStageRect(); !ok {
		t.Fatal("expected active focus guide rect when cam-hero is selected")
	}

	// 3. Apply declarative override -> atomic persist to project.reel.json + immediate recompile
	revBefore := ctrl.Revision
	if err := ctrl.UpdateOverride("cam-hero", func(ov *authoring.NodeOverride) {
		z := 1.65
		delta := int64(100)
		ov.Zoom = &z
		ov.StartDeltaMs = &delta
	}); err != nil {
		t.Fatalf("UpdateOverride failed: %v", err)
	}
	if ctrl.Revision <= revBefore {
		t.Fatalf("expected revision increment after override")
	}
	_, cam, ok := ctrl.SelectedCameraKeyframe()
	if !ok || cam.Zoom != 1.65 {
		t.Fatalf("recompiled cam-hero zoom = %+v, want 1.65", cam)
	}

	// Reload from disk to prove atomic JSON persistence
	reloaded, err := authoring.LoadProject(projPath)
	if err != nil {
		t.Fatalf("reload project.reel.json failed: %v", err)
	}
	if ov, exists := reloaded.Overrides["cam-hero"]; !exists || ov.Zoom == nil || *ov.Zoom != 1.65 {
		t.Fatalf("override not persisted to project.reel.json: %+v", reloaded.Overrides)
	}

	// 4. Reset override restores original zoom
	if err := ctrl.ResetOverride("cam-hero"); err != nil {
		t.Fatalf("ResetOverride failed: %v", err)
	}
	_, cam, _ = ctrl.SelectedCameraKeyframe()
	if cam.Zoom != 1.35 {
		t.Fatalf("after ResetOverride zoom = %.2f, want 1.35", cam.Zoom)
	}

	// 5. Switch theme & aspect atomically
	if err := ctrl.SetTheme(theme.StudioID); err != nil {
		t.Fatalf("SetTheme failed: %v", err)
	}
	if ctrl.Timeline.ThemeID != theme.StudioID {
		t.Fatalf("Timeline.ThemeID = %q, want %q", ctrl.Timeline.ThemeID, theme.StudioID)
	}
	if err := ctrl.SetAspect(authoring.Aspect9x16); err != nil {
		t.Fatalf("SetAspect failed: %v", err)
	}
	if ctrl.Timeline.Width != 1080 || ctrl.Timeline.Height != 1920 {
		t.Fatalf("9:16 dimensions = %dx%d, want 1080x1920", ctrl.Timeline.Width, ctrl.Timeline.Height)
	}

	// 6. FrameImage LRU cache hit
	img1, r1, err := ctrl.FrameImage(context.Background(), 0)
	if err != nil {
		t.Fatalf("FrameImage failed: %v", err)
	}
	img2, r2, err := ctrl.FrameImage(context.Background(), 0)
	if err != nil || img1 != img2 || r1 != r2 {
		t.Fatalf("expected identical cached frame pointer on second call")
	}
}

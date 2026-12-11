package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"reel/pkg/authoring"
	"reel/pkg/take"
)

func TestCLIEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}

	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "shot.png")
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 120, B: 170, A: 255})
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	markersPath := filepath.Join(tmp, "markers.json")
	rawMarkers, _ := json.Marshal([]take.Marker{
		{ID: "hero", TMs: 200, Label: "Hero", UIBounds: &take.NormalizedRect{X: 0.2, Y: 0.2, W: 0.5, H: 0.5}},
	})
	if err := os.WriteFile(markersPath, rawMarkers, 0o644); err != nil {
		t.Fatal(err)
	}

	takeDir := filepath.Join(tmp, "takes", "shot-1")
	ctx := context.Background()

	// 1. ingest
	if err := run(ctx, []string{
		"ingest",
		"--in", imgPath,
		"--out", takeDir,
		"--id", "shot-1",
		"--product-id", "demo",
		"--product-name", "DemoApp",
		"--markers", markersPath,
		"--json",
	}); err != nil {
		t.Fatalf("ingest failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(takeDir, "proxy", "contact-sheet.jpg")); err != nil {
		t.Fatalf("contact-sheet.jpg missing: %v", err)
	}

	// 2. inspect take
	if err := run(ctx, []string{"inspect", "take", takeDir, "--json"}); err != nil {
		t.Fatalf("inspect take failed: %v", err)
	}

	// 3. write project.reel.json
	projPath := filepath.Join(tmp, "project.reel.json")
	zoom := 1.4
	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "cli-e2e",
		Title:         "CLI E2E",
		Theme:         "kyoto-paper",
		Output:        authoring.OutputSpec{Width: 640, Height: 360, FPSNum: 30, FPSDen: 1},
		Takes:         map[string]string{"shot1": takeDir},
		Composition: []authoring.Node{
			{
				ID:         "intro",
				Kind:       authoring.NodeTitleCard,
				DurationMs: 500,
				TitleCard:  &authoring.TitleCardSpec{Eyebrow: "TEST", Title: "CLI E2E"},
			},
			{
				ID:         "tr-1",
				Kind:       authoring.NodeTransition,
				Transition: &authoring.TransitionSpec{Style: authoring.TransitionCrossfade, DurationMs: 200},
			},
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 800,
				Segment: &authoring.SegmentSpec{
					Take: "shot1",
					Camera: []authoring.CameraCue{
						{ID: "cam-hero", At: "100ms", DurationMs: 500, MarkerID: "hero", Spotlight: 0.6},
					},
					Callouts: []authoring.CalloutSpec{
						{ID: "co-1", At: "150ms", DurationMs: 450, Title: "Hero Panel", Subtitle: "Smooth spring focus"},
					},
				},
			},
		},
		Overrides: map[string]authoring.NodeOverride{
			"cam-hero": {Zoom: &zoom},
		},
	}
	if err := authoring.SaveProject(projPath, proj); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}

	// 4. compile --dry-run --json
	if err := run(ctx, []string{"compile", projPath, "--dry-run", "--json"}); err != nil {
		t.Fatalf("compile failed: %v", err)
	}

	// 5. preview-sheet
	sheetPath := filepath.Join(tmp, "preview-sheet.png")
	if err := run(ctx, []string{"preview-sheet", projPath, "--out", sheetPath, "--json"}); err != nil {
		t.Fatalf("preview-sheet failed: %v", err)
	}
	if st, err := os.Stat(sheetPath); err != nil || st.Size() == 0 {
		t.Fatalf("preview-sheet.png missing or empty: %v", err)
	}

	// 6. still
	stillPath := filepath.Join(tmp, "still.png")
	if err := run(ctx, []string{"still", projPath, "--at", "600ms", "--out", stillPath, "--json"}); err != nil {
		t.Fatalf("still failed: %v", err)
	}
	if st, err := os.Stat(stillPath); err != nil || st.Size() == 0 {
		t.Fatalf("still.png missing or empty: %v", err)
	}

	// 7. render MP4
	mp4Path := filepath.Join(tmp, "out.mp4")
	if err := run(ctx, []string{"render", projPath, "--out", mp4Path, "--json"}); err != nil {
		t.Fatalf("render failed: %v", err)
	}
	if st, err := os.Stat(mp4Path); err != nil || st.Size() == 0 {
		t.Fatalf("out.mp4 missing or empty: %v", err)
	}
}

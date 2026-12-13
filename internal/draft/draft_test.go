package draft

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/internal/analyze"
	"reel/internal/compiler"
	"reel/pkg/authoring"
	"reel/pkg/take"
)

func createSyntheticTake(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "telemetry"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Simple valid PNG source
	img := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	for y := 0; y < 720; y++ {
		for x := 0; x < 1280; x++ {
			img.Set(x, y, color.RGBA{R: 235, G: 238, B: 245, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(dir, "media", "frame.png"))
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	manifest := take.Manifest{
		SchemaVersion: 1,
		ID:            "demo-flow",
		Source: take.SourceSpec{
			Kind:       take.SourceImage,
			Path:       "media/frame.png",
			Width:      1280,
			Height:     720,
			DurationMs: 6500,
			FPSNum:     60,
			FPSDen:     1,
		},
		Product: &take.ProductMeta{
			ID:          "halcyon",
			Name:        "Halcyon",
			Tagline:     "Calm daily movement journal",
			AccentColor: "#3D6CE8",
		},
	}
	rawM, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), rawM, 0o644); err != nil {
		t.Fatal(err)
	}

	markers := []take.Marker{
		{
			ID:       "share-drawer",
			Label:    "Instant Share Card",
			TMs:      2400,
			UIBounds: &take.NormalizedRect{X: 0.62, Y: 0.15, W: 0.34, H: 0.72},
		},
		{
			ID:       "bottom-bar",
			Label:    "Quick Filter",
			TMs:      5000,
			UIBounds: &take.NormalizedRect{X: 0.20, Y: 0.75, W: 0.40, H: 0.15},
		},
	}
	rawMk, _ := json.MarshalIndent(markers, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "telemetry", "markers.json"), rawMk, 0o644); err != nil {
		t.Fatal(err)
	}

	// Pre-populate telemetry/analysis.json to exercise reuse path
	an := analyze.TakeAnalysis{
		TakeDir:    dir,
		TakeID:     "demo-flow",
		DurationMs: 6500,
		IdleSpans: []analyze.IdleSpan{
			{StartMs: 200, EndMs: 1400, DurationMs: 1200, SuggestedSpeed: 2.5},
		},
		SceneCuts: []analyze.SceneCut{
			{TMs: 2350, Score: 0.42},
		},
		Hotspots: []analyze.Hotspot{
			{
				TMs:        2400,
				FocusRect:  take.NormalizedRect{X: 0.62, Y: 0.15, W: 0.34, H: 0.72},
				TargetUI:   "share-btn",
				Intensity:  0.9,
				EventCount: 5,
			},
		},
		Highlights: []analyze.Highlight{
			{
				TMs:       2400,
				Kind:      "marker",
				Label:     "Instant Share Card",
				TargetUI:  "share-btn",
				FocusRect: &take.NormalizedRect{X: 0.62, Y: 0.15, W: 0.34, H: 0.72},
				Score:     0.95,
			},
			{
				// Only 600ms after the first highlight -> MUST be filtered out by >= 1.6s spacing
				TMs:       3000,
				Kind:      "hotspot",
				Label:     "Too Close",
				FocusRect: &take.NormalizedRect{X: 0.3, Y: 0.3, W: 0.2, H: 0.2},
				Score:     0.85,
			},
			{
				TMs:       5000,
				Kind:      "marker",
				Label:     "Quick Filter",
				FocusRect: &take.NormalizedRect{X: 0.20, Y: 0.75, W: 0.40, H: 0.15},
				Score:     0.80,
			},
		},
	}
	rawAn, _ := json.MarshalIndent(an, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "telemetry", "analysis.json"), rawAn, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateStylesAndCompile(t *testing.T) {
	tmp := t.TempDir()
	takeDir := filepath.Join(tmp, "takes", "demo-flow")
	createSyntheticTake(t, takeDir)

	cases := []struct {
		style      Style
		aspectRaw  string
		wantAspect authoring.AspectRatio
		wantW      int
		wantH      int
		wantTitle  int64
		wantTrans  authoring.TransitionStyle
		wantPersp  bool
	}{
		{StyleKeynote, "16:9", authoring.Aspect16x9, 1920, 1080, 1300, authoring.TransitionZoomCut, true},
		{StyleSocial, "9:16", authoring.Aspect9x16, 1080, 1920, 900, authoring.TransitionSlidePush, true},
		{StyleEditorial, "1:1.414", authoring.AspectPoster, 1080, 1530, 1500, authoring.TransitionCrossfade, false},
	}

	for _, tc := range cases {
		outPath := filepath.Join(tmp, string(tc.style)+".reel.json")
		res, err := Generate(context.Background(), Options{
			TakeDirs: []string{takeDir},
			Style:    tc.style,
			Aspect:   authoring.NormalizeAspect(tc.aspectRaw),
			OutPath:  outPath,
		})
		if err != nil {
			t.Fatalf("Generate(%s) failed: %v", tc.style, err)
		}
		if res.Aspect != tc.wantAspect {
			t.Fatalf("style %s: got aspect %q, want %q", tc.style, res.Aspect, tc.wantAspect)
		}
		w, h, _, _ := res.Project.Output.Resolved()
		if w != tc.wantW || h != tc.wantH {
			t.Fatalf("style %s: got %dx%d, want %dx%d", tc.style, w, h, tc.wantW, tc.wantH)
		}
		if res.Project.Title != "Halcyon" {
			t.Fatalf("style %s: expected product title Halcyon, got %q", tc.style, res.Project.Title)
		}
		if res.Project.PerspectiveTilt == nil || *res.Project.PerspectiveTilt != tc.wantPersp {
			t.Fatalf("style %s: unexpected perspective_tilt %v", tc.style, res.Project.PerspectiveTilt)
		}

		// Verify title duration, transition style, speed ramps, restrained cues (>=1.6s), and smart callout avoidance
		intro := res.Project.Composition[0]
		if intro.DurationMs != tc.wantTitle {
			t.Fatalf("style %s: title duration=%dms, want %dms", tc.style, intro.DurationMs, tc.wantTitle)
		}
		tr := res.Project.Composition[1]
		if tr.Transition == nil || tr.Transition.Style != tc.wantTrans {
			t.Fatalf("style %s: transition=%v, want %q", tc.style, tr.Transition, tc.wantTrans)
		}
		seg := res.Project.Composition[2].Segment
		if len(seg.SpeedRamps) != 1 || seg.SpeedRamps[0].Rate < 2.0 || seg.SpeedRamps[0].Rate > 3.0 {
			t.Fatalf("style %s: unexpected speed ramps: %+v", tc.style, seg.SpeedRamps)
		}
		if len(seg.Camera) != 2 {
			t.Fatalf("style %s: expected 2 restrained cues (filtering out too-close 3000ms), got %d: %+v", tc.style, len(seg.Camera), seg.Camera)
		}
		if seg.Camera[0].TargetUI != "share-btn" {
			t.Fatalf("style %s: expected cue[0] to prioritize target_ui=share-btn, got %+v", tc.style, seg.Camera[0])
		}
		if len(seg.Callouts) != 2 {
			t.Fatalf("style %s: expected 2 callouts, got %d", tc.style, len(seg.Callouts))
		}
		// Right-side hotspot -> bottom_left; lower-third hotspot -> top
		if seg.Callouts[0].Position != "bottom_left" {
			t.Fatalf("style %s: callout[0] expected bottom_left to avoid right hotspot, got %q", tc.style, seg.Callouts[0].Position)
		}
		if seg.Callouts[1].Position != "top" {
			t.Fatalf("style %s: callout[1] expected top to avoid bottom hotspot, got %q", tc.style, seg.Callouts[1].Position)
		}

		// Ensure the generated project compiles cleanly with zero errors
		compiled, err := compiler.Compile(context.Background(), compiler.CompileInput{
			Project: res.Project,
			BaseDir: filepath.Dir(outPath),
		})
		if err != nil {
			t.Fatalf("style %s: compiler.Compile failed: %v", tc.style, err)
		}
		if compiled.Timeline.Width != tc.wantW || compiled.Timeline.Height != tc.wantH {
			t.Fatalf("style %s: compiled timeline %dx%d, want %dx%d", tc.style, compiled.Timeline.Width, compiled.Timeline.Height, tc.wantW, tc.wantH)
		}
	}
}

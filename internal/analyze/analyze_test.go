package analyze

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/pkg/take"
)

func solidFrame(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestComputeFrameMSEAndSceneIdleDetection(t *testing.T) {
	dark := solidFrame(128, 72, color.RGBA{R: 20, G: 25, B: 40, A: 255})
	bright := solidFrame(128, 72, color.RGBA{R: 240, G: 238, B: 230, A: 255})

	if d := ComputeFrameMSE(dark, dark); d != 0 {
		t.Fatalf("identical frames MSE = %v, want 0", d)
	}
	cutMSE := ComputeFrameMSE(dark, bright)
	if cutMSE < 0.5 {
		t.Fatalf("high contrast cut MSE = %v, want > 0.5", cutMSE)
	}

	// Build a 4-second diff timeline:
	// 0..1750ms idle (0.0), 2000ms scene cut (0.6), 2250..4000ms idle (0.0)
	var diffs []FrameDiffSample
	for ms := int64(250); ms <= 4000; ms += 250 {
		d := 0.0
		if ms == 2000 {
			d = cutMSE
		}
		diffs = append(diffs, FrameDiffSample{TMs: ms, Diff: d})
	}
	cuts, idles := DetectSceneCutsAndIdleSpans(diffs, nil, 4000)
	if len(cuts) != 1 || cuts[0].TMs != 2000 {
		t.Fatalf("expected 1 scene cut at 2000ms, got %+v", cuts)
	}
	if len(idles) != 2 {
		t.Fatalf("expected 2 idle spans around scene cut, got %+v", idles)
	}
	if idles[0].SuggestedSpeed < 2.0 || idles[1].SuggestedSpeed < 2.0 {
		t.Fatalf("expected suggested_speed >= 2.0, got %+v", idles)
	}
}

func TestClusterHotspotsAndHighlights(t *testing.T) {
	uiBounds := []take.UIElement{
		{
			ID:     "btn-share",
			Role:   "button",
			Text:   "Share",
			Bounds: take.NormalizedRect{X: 0.72, Y: 0.12, W: 0.14, H: 0.08},
		},
		{
			ID:     "tab-trends",
			Role:   "tab",
			Text:   "Trends",
			Bounds: take.NormalizedRect{X: 0.20, Y: 0.08, W: 0.12, H: 0.06},
		},
	}
	events := []take.Event{
		{TMs: 500, Kind: take.EventMove, X: 0.25, Y: 0.10},
		{TMs: 620, Kind: take.EventClick, X: 0.26, Y: 0.11, Button: "left"},
		{TMs: 2100, Kind: take.EventMove, X: 0.78, Y: 0.15},
		{TMs: 2220, Kind: take.EventClick, X: 0.79, Y: 0.16, Button: "left"},
	}
	hotspots := ClusterHotspots(events, uiBounds)
	if len(hotspots) != 2 {
		t.Fatalf("expected 2 clustered hotspots, got %d: %+v", len(hotspots), hotspots)
	}
	if hotspots[0].TargetUI != "tab-trends" || hotspots[1].TargetUI != "btn-share" {
		t.Fatalf("expected matched UI targets [tab-trends, btn-share], got [%s, %s]",
			hotspots[0].TargetUI, hotspots[1].TargetUI)
	}

	markers := []take.Marker{
		{ID: "m1", TMs: 2200, Label: "share-opened"},
	}
	cuts := []SceneCut{{TMs: 3400, Score: 0.82}}
	highlights := RecommendHighlights(markers, hotspots, cuts)
	if len(highlights) != 3 {
		t.Fatalf("expected 3 deduplicated highlights, got %d: %+v", len(highlights), highlights)
	}
}

func TestAnalyzeTakePersistsAnalysisJSON(t *testing.T) {
	tmp := t.TempDir()
	mediaDir := filepath.Join(tmp, "media")
	telDir := filepath.Join(tmp, "telemetry")
	_ = os.MkdirAll(mediaDir, 0o755)
	_ = os.MkdirAll(telDir, 0o755)

	imgPath := filepath.Join(mediaDir, "frame.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, solidFrame(160, 90, color.RGBA{R: 80, G: 120, B: 200, A: 255}))
	_ = f.Close()

	manifest := take.Manifest{
		SchemaVersion: take.SchemaVersion,
		ID:            "analyze-unit",
		Source: take.SourceSpec{
			Kind:       take.SourceImage,
			Path:       "media/frame.png",
			Width:      160,
			Height:     90,
			DurationMs: 2000,
		},
	}
	rawM, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.WriteFile(filepath.Join(tmp, "manifest.json"), rawM, 0o644)
	_ = os.WriteFile(filepath.Join(telDir, "markers.json"), []byte(`[{"id":"m1","t_ms":900,"label":"hero"}]`), 0o644)
	_ = os.WriteFile(filepath.Join(telDir, "events.jsonl"), []byte(`{"t_ms":920,"kind":"click","x":0.5,"y":0.5,"button":"left"}`+"\n"), 0o644)

	res, err := AnalyzeTake(context.Background(), tmp)
	if err != nil {
		t.Fatalf("AnalyzeTake failed: %v", err)
	}
	if len(res.Hotspots) != 1 || len(res.Highlights) != 1 {
		t.Fatalf("unexpected analysis counts: hotspots=%d highlights=%d", len(res.Hotspots), len(res.Highlights))
	}
	if _, err := os.Stat(filepath.Join(telDir, "analysis.json")); err != nil {
		t.Fatalf("telemetry/analysis.json not written: %v", err)
	}
}

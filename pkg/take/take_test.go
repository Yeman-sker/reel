package take

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func writeTinyPNG(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 110, B: 150, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestBundleWriteAndLoad(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "halcyon-take")
	writeTinyPNG(t, filepath.Join(dir, "media", "shot.png"))

	b := &Bundle{
		Manifest: Manifest{
			SchemaVersion: SchemaVersion,
			ID:            "halcyon-today",
			Source: SourceSpec{
				Kind:        SourceImage,
				Path:        "media/shot.png",
				Width:       16,
				Height:      16,
				FPSNum:      60,
				FPSDen:      1,
				ScaleFactor: 2,
			},
			Product: &ProductMeta{
				ID:          "halcyon",
				Name:        "Halcyon",
				Tagline:     "Calm daily health",
				AccentColor: "#276C94",
			},
		},
		Events: []Event{
			{TMs: 100, Kind: EventMove, X: 0.25, Y: 0.4},
			{TMs: 250, Kind: EventClick, X: 0.5, Y: 0.5, Button: "left", UIBounds: &NormalizedRect{X: 0.4, Y: 0.4, W: 0.2, H: 0.15}},
		},
		Markers: []Marker{
			{ID: "share-drawer", TMs: 250, Label: "Share Drawer", UIBounds: &NormalizedRect{X: 0.6, Y: 0.1, W: 0.35, H: 0.8}},
		},
	}

	if err := Write(dir, b); err != nil {
		t.Fatalf("Write failed: %v", err)
	}

	loaded, err := Load(dir)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Manifest.ID != "halcyon-today" {
		t.Fatalf("got id %q, want halcyon-today", loaded.Manifest.ID)
	}
	if len(loaded.Events) != 2 || len(loaded.Markers) != 1 {
		t.Fatalf("got %d events / %d markers, want 2 / 1", len(loaded.Events), len(loaded.Markers))
	}
	if mk, ok := loaded.FindMarker("share-drawer"); !ok || mk.TMs != 250 {
		t.Fatalf("FindMarker(share-drawer) = %+v, %v", mk, ok)
	}
}

func TestValidationRejectsBadTelemetry(t *testing.T) {
	if err := ValidateEvents([]Event{
		{TMs: 300, Kind: EventMove, X: 0.5, Y: 0.5},
		{TMs: 200, Kind: EventMove, X: 0.5, Y: 0.5},
	}); err == nil {
		t.Fatal("expected error for non-monotonic event timestamps")
	}

	if err := ValidateEvents([]Event{
		{TMs: 100, Kind: EventClick, X: 1.2, Y: 0.5},
	}); err == nil {
		t.Fatal("expected error for out-of-range coordinate")
	}

	if err := ValidateMarkers([]Marker{
		{ID: "dup", TMs: 100},
		{ID: "dup", TMs: 200},
	}); err == nil {
		t.Fatal("expected error for duplicate marker IDs")
	}
}

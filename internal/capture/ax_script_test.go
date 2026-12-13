package capture

import (
	"math"
	"testing"
)

func TestNormalizeAXNodesAndMerge(t *testing.T) {
	win := Region{X: 100, Y: 50, W: 1000, H: 600}
	raw := []RawAXNode{
		// Valid button with explicit identifier
		{Role: "AXButton", Title: "Export Video", Identifier: "btn_export", X: 950, Y: 60, W: 100, H: 40},
		// Duplicate identifier -> gets -2 suffix
		{Role: "AXButton", Title: "Export Again", Identifier: "btn_export", X: 820, Y: 60, W: 100, H: 40},
		// AXGroup WITH description -> kept
		{Role: "AXGroup", Description: "Share Drawer", X: 700, Y: 100, W: 350, H: 480},
		// AXGroup WITHOUT title/desc/id -> filtered out
		{Role: "AXGroup", X: 200, Y: 100, W: 200, H: 200},
		// Non-semantic static text -> filtered out
		{Role: "AXStaticText", Title: "Hello", X: 200, Y: 120, W: 80, H: 20},
		// Completely outside window -> filtered out
		{Role: "AXButton", Title: "Offscreen", X: 1400, Y: 800, W: 80, H: 30},
	}

	elems := NormalizeAXNodes(raw, win)
	if len(elems) != 3 {
		t.Fatalf("expected 3 normalized semantic AX elements, got %d: %+v", len(elems), elems)
	}
	if elems[0].ID != "btn-export" || elems[1].ID != "btn-export-2" || elems[2].ID != "share-drawer" {
		t.Fatalf("unexpected slug IDs: %+v", elems)
	}
	// First element X=(950-100)/1000=0.85, Y=(60-50)/600=0.0167, W=0.1, H=40/600
	if math.Abs(elems[0].Bounds.X-0.85) > 1e-4 || math.Abs(elems[0].Bounds.W-0.10) > 1e-4 {
		t.Fatalf("unexpected normalized bounds: %+v", elems[0].Bounds)
	}

	// Merge start + stop snapshots deduplicating by ID and keeping latest bounds.
	updated := NormalizeAXNodes([]RawAXNode{
		{Role: "AXButton", Title: "Export Video", Identifier: "btn_export", X: 900, Y: 60, W: 100, H: 40},
		{Role: "AXTab", Title: "Trends", X: 300, Y: 70, W: 120, H: 30},
	}, win)
	merged := MergeUIElements(elems, updated)
	if len(merged) != 4 {
		t.Fatalf("expected 4 merged elements, got %d", len(merged))
	}
	if math.Abs(merged[0].Bounds.X-0.80) > 1e-4 {
		t.Fatalf("expected updated bounds X=0.80 on merged btn-export, got %.4f", merged[0].Bounds.X)
	}
}

func TestParseAndValidateActionScript(t *testing.T) {
	objJSON := `{
		"actions": [
			{"action": "wait", "ms": 300},
			{"action": "hover", "selector": "#tab-trends", "duration_ms": 200},
			{"action": "click", "selector": "#tab-trends"},
			{"action": "type", "selector": "#search-box", "text": "Halcyon"},
			{"action": "scroll", "dy": 240, "duration_ms": 300},
			{"action": "mark", "label": "trends-opened", "note": "Tab switch complete"}
		]
	}`
	steps, err := ParseActionScript([]byte(objJSON))
	if err != nil {
		t.Fatalf("ParseActionScript(object) failed: %v", err)
	}
	if len(steps) != 6 {
		t.Fatalf("expected 6 steps, got %d", len(steps))
	}

	// Also accepts bare JSON array
	arrJSON := `[{"action":"wait","ms":100},{"action":"click","x":0.5,"y":0.5},{"action":"mark","label":"hero"}]`
	steps2, err := ParseActionScript([]byte(arrJSON))
	if err != nil || len(steps2) != 3 {
		t.Fatalf("ParseActionScript(array) failed: len=%d err=%v", len(steps2), err)
	}

	// Rejects invalid action
	if _, err := ParseActionScript([]byte(`[{"action":"teleport"}]`)); err == nil {
		t.Fatal("expected error for unsupported action kind")
	}
	if _, err := ParseActionScript([]byte(`[{"action":"click"}]`)); err == nil {
		t.Fatal("expected error for click missing selector and (x,y)")
	}
}

package studio

import (
	"math"
	"testing"

	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

func TestViewportToSourceInverseAndHitTesting(t *testing.T) {
	vt := ViewportTransform{
		StageW:    1920,
		StageH:    1080,
		DstRect:   renderir.Rect{X: 20, Y: 10, W: 960, H: 540}, // exact 0.5x display scale
		FrameRect: renderir.Rect{X: 160, Y: 90, W: 1600, H: 900},
		SrcW:      1600,
		SrcH:      900,
		Crop:      renderir.Rect{X: 0, Y: 0, W: 1600, H: 900},
	}

	// Center of frame in viewport coords = DstRect center = (500, 280) -> normalized (0.5, 0.5)
	nx, ny, ok := ViewportToSourceNormalized(500, 280, vt)
	if !ok || math.Abs(nx-0.5) > 1e-4 || math.Abs(ny-0.5) > 1e-4 {
		t.Fatalf("ViewportToSourceNormalized(center) = (%.4f, %.4f, %v), want (0.5, 0.5, true)", nx, ny, ok)
	}

	guide := renderir.Rect{X: 300, Y: 100, W: 200, H: 300}
	if h := HitTestFocusHandle(302, 102, guide, 12); h != HandleTL {
		t.Fatalf("hit TL = %v, want HandleTL", h)
	}
	if h := HitTestFocusHandle(498, 398, guide, 12); h != HandleBR {
		t.Fatalf("hit BR = %v, want HandleBR", h)
	}
	if h := HitTestFocusHandle(400, 250, guide, 12); h != HandleMove {
		t.Fatalf("hit interior = %v, want HandleMove", h)
	}
	if h := HitTestFocusHandle(10, 10, guide, 12); h != HandleNone {
		t.Fatalf("hit outside = %v, want HandleNone", h)
	}
}

func TestApplyFocusDragMoveResizeAndClamp(t *testing.T) {
	init := take.NormalizedRect{X: 0.4, Y: 0.2, W: 0.4, H: 0.5}

	// Move right past boundary -> clamps to X = 1 - W = 0.6
	moved := ApplyFocusDrag(init, HandleMove, 0.5, -0.5)
	if math.Abs(moved.X-0.6) > 1e-3 || math.Abs(moved.Y-0.0) > 1e-3 || math.Abs(moved.W-0.4) > 1e-3 {
		t.Fatalf("clamped move = %+v, want X=0.6 Y=0 W=0.4", moved)
	}

	// Resize TL corner aggressively past opposite corner -> enforces minFocusSpan (0.12)
	resized := ApplyFocusDrag(init, HandleTL, 0.9, 0.9)
	if resized.W < minFocusSpan-1e-3 || resized.H < minFocusSpan-1e-3 {
		t.Fatalf("resized TL violated min size: %+v", resized)
	}

	// Resize BR corner within bounds
	br := ApplyFocusDrag(init, HandleBR, 0.1, 0.1)
	if math.Abs(br.W-0.5) > 1e-3 || math.Abs(br.H-0.6) > 1e-3 {
		t.Fatalf("resized BR = %+v, want W=0.5 H=0.6", br)
	}
}

func TestFocusDragPersistsOverrideAtomically(t *testing.T) {
	projPath := setupStudioFixture(t)
	ctrl, err := NewController(projPath)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.Close()

	if !ctrl.SelectNode("cam-hero") {
		t.Fatal("SelectNode(cam-hero) failed")
	}
	if !ctrl.BeginFocusDrag(HandleMove, 0.7, 0.5) {
		t.Fatal("BeginFocusDrag failed")
	}
	prev, ok := ctrl.UpdateFocusDrag(0.6, 0.45) // dx=-0.1, dy=-0.05
	if !ok || math.Abs(prev.X-0.4) > 1e-3 || math.Abs(prev.Y-0.05) > 1e-3 {
		t.Fatalf("UpdateFocusDrag = %+v, want X=0.4 Y=0.05", prev)
	}
	if err := ctrl.EndFocusDrag(); err != nil {
		t.Fatalf("EndFocusDrag failed: %v", err)
	}

	// Verify persisted atomically to project.reel.json and recompiled
	if err := ctrl.FlushPersist(); err != nil {
		t.Fatalf("FlushPersist failed: %v", err)
	}
	reloaded, err := authoring.LoadProject(projPath)
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	ov, exists := reloaded.Overrides["cam-hero"]
	if !exists || ov.FocusRect == nil || math.Abs(ov.FocusRect.X-0.4) > 1e-3 {
		t.Fatalf("persisted focus_rect override mismatch: %+v", ov)
	}
}

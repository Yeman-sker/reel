package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

var expectedKubaiIcons = []string{
	"image",
	"layout-grid",
	"upload",
	"rotate-ccw",
	"skip-back",
	"play",
	"pause",
	"skip-forward",
	"volume-2",
	"volume-x",
	"focus",
	"folder-open",
	"trash-2",
}

func TestKubaiIconsParseAndSVGPaths(t *testing.T) {
	reg, err := loadKubaiRegistry()
	if err != nil {
		t.Fatalf("loadKubaiRegistry failed: %v", err)
	}
	if len(reg) != len(expectedKubaiIcons) {
		t.Fatalf("expected %d embedded Kubai icons, got %d", len(expectedKubaiIcons), len(reg))
	}

	dst := ui.Rect{X: 10, Y: 10, W: 24, H: 24}
	m, scale := poseToMatrix(dst, restKubaiPose())
	if m.hasNaN() || scale <= 0 {
		t.Fatalf("invalid rest matrix: %+v scale=%v", m, scale)
	}

	for _, name := range expectedKubaiIcons {
		ic, ok := reg[name]
		if !ok {
			t.Errorf("missing expected Kubai icon %q", name)
			continue
		}
		if len(ic.Parts) == 0 {
			t.Errorf("icon %q has no parts", name)
		}
		if len(ic.FX) == 0 {
			t.Errorf("icon %q has no FX definition", name)
		}
		for i, part := range ic.Parts {
			p, err := buildSVGPath(part.D, m)
			if err != nil {
				t.Errorf("icon %q part[%d] (%s) buildSVGPath failed: %v", name, i, part.Key, err)
				continue
			}
			b := p.Bounds()
			if b.W <= 0 && b.H <= 0 {
				t.Errorf("icon %q part[%d] (%s) produced empty bounds %+v", name, i, part.Key, b)
			}
		}
	}
}

func TestKubaiFXSamplingNoNaN(t *testing.T) {
	dst := ui.Rect{X: 0, Y: 0, W: 16, H: 16}

	for _, name := range expectedKubaiIcons {
		ic, ok := getKubaiIcon(name)
		if !ok {
			t.Fatalf("missing icon %q", name)
		}
		spanMS, _ := kubaiIconDurationMS(ic)
		if spanMS <= 0 || math.IsNaN(spanMS) {
			t.Errorf("icon %q invalid duration %v", name, spanMS)
		}

		for _, prog := range []float64{0.0, 0.25, 0.5, 1.0} {
			poses := sampleKubaiFX(ic, prog)
			for key, pose := range poses {
				m, _ := poseToMatrix(dst, pose)
				if m.hasNaN() {
					t.Errorf("icon %q part %q at t=%.2f produced NaN/Inf matrix: pose=%+v mat=%+v", name, key, prog, pose, m)
				}
				if math.IsNaN(pose.Alpha) || pose.Alpha < 0 || pose.Alpha > 1.0001 {
					t.Errorf("icon %q part %q at t=%.2f invalid alpha %v", name, key, prog, pose.Alpha)
				}
				if pose.HasTrim && (math.IsNaN(pose.Trim) || pose.Trim < 0 || pose.Trim > 1.0001) {
					t.Errorf("icon %q part %q at t=%.2f invalid trim %v", name, key, prog, pose.Trim)
				}
			}
		}

		// Verify t=0.25 produces at least one active pose entry for every icon.
		mid := sampleKubaiFX(ic, 0.25)
		if len(mid) == 0 {
			t.Errorf("icon %q returned empty FX poses at t=0.25", name)
		}
	}
}

func TestSVGPathAllCommands(t *testing.T) {
	m := matIdentity()
	// Exercises M/m, L/l, H/h, V/v, C/c, S/s, Q/q, T/t, A/a, Z/z in one path.
	d := "M2 2 L6 2 l2 2 H12 h2 V8 v2 C14 12 12 14 10 14 c-1 0-2-1-2-2 S6 10 4 12 s-2 2-2 4 Q4 20 8 20 q2 0 4-2 T18 16 t2-2 A4 4 0 0 1 22 18 a2 2 0 1 0 -4 0 Z"
	p, err := buildSVGPath(d, m)
	if err != nil {
		t.Fatalf("buildSVGPath failed on full command test: %v", err)
	}
	b := p.Bounds()
	if b.W <= 0 || b.H <= 0 {
		t.Fatalf("expected non-empty bounds, got %+v", b)
	}
}

func TestKubaiAnimManagerIdleAndHover(t *testing.T) {
	mgr := newKubaiAnimManager()
	if mgr.HasActive() {
		t.Fatalf("new manager should have no active animations")
	}
	if p := mgr.Progress("top-still", "image", false); p != 0 {
		t.Fatalf("idle hover=false expected progress 0, got %v", p)
	}
	// Hover edge triggers motion
	_ = mgr.Progress("top-still", "image", true)
	if !mgr.HasActive() {
		t.Fatalf("expected active animation after hover enter")
	}
	// Forced progress for deterministic screenshots
	mgr.setForcedProgress("btn-reset", 0.35)
	if p := mgr.Progress("btn-reset", "rotate-ccw", false); math.Abs(p-0.35) > 1e-6 {
		t.Fatalf("expected forced progress 0.35, got %v", p)
	}
	mgr.clearForcedProgress()
}

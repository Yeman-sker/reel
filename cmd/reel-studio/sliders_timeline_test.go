package main

import (
	"math"
	"testing"
	"time"
)

func TestSliderBipolarFillAndMagneticDetent(t *testing.T) {
	// Bipolar at center (0ms -> frac 0.5, default 0.5) => zero-width fill
	s, e := sliderFillInterval(0.5, 0.5, true)
	if s != 0.5 || e != 0.5 {
		t.Fatalf("bipolar center got [%.3f, %.3f], want [0.5, 0.5]", s, e)
	}
	// Bipolar positive (+250ms -> frac 0.75) => [0.5, 0.75]
	s, e = sliderFillInterval(0.75, 0.5, true)
	if math.Abs(s-0.5) > 1e-6 || math.Abs(e-0.75) > 1e-6 {
		t.Fatalf("bipolar positive got [%.3f, %.3f], want [0.5, 0.75]", s, e)
	}
	// Bipolar negative (-250ms -> frac 0.25) => [0.25, 0.5]
	s, e = sliderFillInterval(0.25, 0.5, true)
	if math.Abs(s-0.25) > 1e-6 || math.Abs(e-0.5) > 1e-6 {
		t.Fatalf("bipolar negative got [%.3f, %.3f], want [0.25, 0.5]", s, e)
	}
	// Standard unipolar slider => [0, frac]
	s, e = sliderFillInterval(0.62, 0.0, false)
	if s != 0 || math.Abs(e-0.62) > 1e-6 {
		t.Fatalf("unipolar got [%.3f, %.3f], want [0, 0.62]", s, e)
	}

	// Magnetic detent within ±3.5% snaps to default anchor
	got, snapped := applyMagneticDetent(0.525, 0.5, sliderDetentThreshold)
	if !snapped || got != 0.5 {
		t.Fatalf("expected magnetic snap within 3.5%%: got=(%.4f, %v)", got, snapped)
	}
	// Outside ±3.5% does not snap
	got, snapped = applyMagneticDetent(0.56, 0.5, sliderDetentThreshold)
	if snapped || math.Abs(got-0.56) > 1e-6 {
		t.Fatalf("expected free movement outside 3.5%%: got=(%.4f, %v)", got, snapped)
	}
}

func TestTimecodeScrubFrame(t *testing.T) {
	if got := timecodeScrubFrame(100, 18, timecodeScrubPxPerFrame, 360); got != 103 {
		t.Fatalf("scrub +18px = %d, want 103", got)
	}
	if got := timecodeScrubFrame(100, -30, timecodeScrubPxPerFrame, 360); got != 95 {
		t.Fatalf("scrub -30px = %d, want 95", got)
	}
	if got := timecodeScrubFrame(2, -60, timecodeScrubPxPerFrame, 360); got != 0 {
		t.Fatalf("scrub clamp min = %d, want 0", got)
	}
	if got := timecodeScrubFrame(358, 60, timecodeScrubPxPerFrame, 360); got != 359 {
		t.Fatalf("scrub clamp max = %d, want 359", got)
	}
}

func TestCueDragDeltaMs(t *testing.T) {
	// 1000px track, 6000ms total duration -> +50px = +300ms
	if got := cueDragDeltaMs(50, 1000, 6000, 0); got != 300 {
		t.Fatalf("cueDragDeltaMs(+50px) = %d, want 300", got)
	}
	// Base +100ms, drag -25px (-150ms) => -50ms
	if got := cueDragDeltaMs(-25, 1000, 6000, 100); got != -50 {
		t.Fatalf("cueDragDeltaMs(-25px, base 100) = %d, want -50", got)
	}
	// Clamping to [-500, +500]
	if got := cueDragDeltaMs(400, 1000, 6000, 0); got != 500 {
		t.Fatalf("cueDragDeltaMs max clamp = %d, want 500", got)
	}
	if got := cueDragDeltaMs(-400, 1000, 6000, 0); got != -500 {
		t.Fatalf("cueDragDeltaMs min clamp = %d, want -500", got)
	}
}

func TestPlayheadElasticSpringConvergenceAndIdle(t *testing.T) {
	now := time.Now()
	st := newTimelineState()
	st.playheadSpring.Snap(0.1)
	st.playheadSpring.SetTarget(0.8, now)
	if !st.hasActiveAnim() {
		t.Fatalf("expected active timeline spring after jump")
	}

	const dt = 1.0 / 60.0
	for i := 0; i < 45; i++ {
		st.playheadSpring.StepWith(dt, playheadSpringStiffness, playheadSpringDamping)
		if math.IsNaN(st.playheadSpring.pos) || math.IsInf(st.playheadSpring.pos, 0) {
			t.Fatalf("playhead spring NaN/Inf at frame %d", i)
		}
	}
	if st.hasActiveAnim() {
		t.Fatalf("expected playhead spring to settle to 0 CPU idle, still active pos=%.5f vel=%.5f",
			st.playheadSpring.pos, st.playheadSpring.vel)
	}
	if st.playheadSpring.pos != 0.8 {
		t.Fatalf("expected exact settled target 0.8, got %.6f", st.playheadSpring.pos)
	}
}

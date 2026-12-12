package main

import (
	"math"
	"testing"
	"time"
)

func TestFormatTransportReadout(t *testing.T) {
	p, s := formatTransportReadout("00:03.67", 220, 360, false)
	if p != "00:03" || s != ".67" {
		t.Fatalf("timecode mode got (%q, %q), want (\"00:03\", \".67\")", p, s)
	}

	p, s = formatTransportReadout("00:03.67", 220, 360, true)
	if p != "f220" || s != " / 360" {
		t.Fatalf("frame mode got (%q, %q), want (\"f220\", \" / 360\")", p, s)
	}
}

func TestShortProjectTitle(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"Halcyon — Calm Daily Health (M2)", "Halcyon"},
		{"Reel Studio - Showreel", "Reel Studio"},
		{"Minimal", "Minimal"},
		{"", "Untitled"},
	}
	for _, tc := range cases {
		if got := shortProjectTitle(tc.in); got != tc.want {
			t.Errorf("shortProjectTitle(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSegmentedSpringPhysics(t *testing.T) {
	now := time.Now()
	var s springState
	s.Snap(0)
	s.SetTarget(1, now)
	if !s.active {
		t.Fatalf("expected spring active after 0 -> 1 target")
	}

	const dt = 1.0 / 60.0
	peak := 0.0
	var posAt350ms float64
	for step := 1; step <= 45; step++ {
		s.Step(dt)
		if math.IsNaN(s.pos) || math.IsInf(s.pos, 0) || math.IsNaN(s.vel) || math.IsInf(s.vel, 0) {
			t.Fatalf("step %d produced NaN/Inf: pos=%v vel=%v", step, s.pos, s.vel)
		}
		if s.pos > peak {
			peak = s.pos
		}
		if step == 21 { // 21 / 60s = 350ms
			posAt350ms = s.pos
		}
	}

	if peak < 1.005 || peak > 1.04 {
		t.Fatalf("0 -> 1 peak overshoot %.4f outside restrained range [1.005, 1.04]", peak)
	}
	if math.Abs(posAt350ms-1.0) > 0.005 {
		t.Fatalf("expected near-rest convergence by 350ms, got pos=%.5f", posAt350ms)
	}
	if s.active || s.pos != 1.0 || s.vel != 0 {
		t.Fatalf("expected clean rest snap after settling, got active=%v pos=%.6f vel=%.6f", s.active, s.pos, s.vel)
	}

	// Mid-flight interruption: 0 -> 2 for 80ms, then retarget to 1 without teleporting.
	var inter springState
	inter.Snap(0)
	inter.SetTarget(2, now)
	for i := 0; i < 5; i++ { // ~83ms
		inter.Step(dt)
	}
	midPos := inter.pos
	midVel := inter.vel
	if midPos <= 0.1 || midPos >= 1.9 || midVel <= 0 {
		t.Fatalf("expected active mid-flight motion before interrupt, got pos=%.4f vel=%.4f", midPos, midVel)
	}
	inter.SetTarget(1, now.Add(83*time.Millisecond))
	if inter.pos != midPos || inter.vel != midVel {
		t.Fatalf("retarget must preserve momentum without teleporting: before=(%.4f,%.4f) after=(%.4f,%.4f)",
			midPos, midVel, inter.pos, inter.vel)
	}
	for i := 0; i < 45; i++ {
		inter.Step(dt)
		if math.IsNaN(inter.pos) || math.IsInf(inter.pos, 0) {
			t.Fatalf("interrupted spring produced NaN/Inf at frame %d", i)
		}
	}
	if inter.active || inter.pos != 1.0 {
		t.Fatalf("interrupted spring failed to settle cleanly at 1.0: active=%v pos=%.6f", inter.active, inter.pos)
	}

	// Frame-hitch resilience (huge dt clamped safely).
	var hitch springState
	hitch.Snap(0)
	hitch.SetTarget(2, now)
	hitch.Step(0.5)
	if math.IsNaN(hitch.pos) || math.IsInf(hitch.pos, 0) || math.Abs(hitch.pos) > 3.0 {
		t.Fatalf("hitch dt=0.5s diverged: pos=%v vel=%v", hitch.pos, hitch.vel)
	}
}

func TestSegmentedClickAdvancesWhileHeld(t *testing.T) {
	st := &segmentedControlState{}
	st.spring.Snap(0)
	now := time.Now()

	// Simulate clicking option 1 while mouse button is still held down (dragMoved == false).
	st.spring.SetTarget(1, now)
	st.dragging = true
	st.dragMoved = false

	// Must NOT freeze while held without dragging > 3px.
	if !(st.dragging && st.dragMoved) {
		st.spring.Advance(now.Add(16 * time.Millisecond))
	}
	if st.spring.pos <= 0.01 {
		t.Fatalf("spring remained frozen while click held: pos=%.5f", st.spring.pos)
	}
}

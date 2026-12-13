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

func TestSegmentedClickOnReleaseAndDrag(t *testing.T) {
	now := time.Now()
	const (
		n   = 2
		pad = float32(3)
		gap = float32(3)
		w   = float32(132)
		h   = float32(26)
	)

	// 1. Mouse-down on non-selected option (idx=1, px=100) must NOT fire onSelect or launch spring early.
	st := &segmentedControlState{pressedIdx: -1}
	st.spring.Snap(0)
	_, committed, shouldCommit, kick := st.handlePointer(now, n, 0, pad, gap, true, true, true, 100, 13, w, h)
	if shouldCommit || kick {
		t.Fatalf("mouse-down must not commit or launch spring early: shouldCommit=%v kick=%v", shouldCommit, kick)
	}
	if st.spring.target != 0 || st.spring.active {
		t.Fatalf("mouse-down prematurely moved spring target=%.2f active=%v", st.spring.target, st.spring.active)
	}
	if st.pressedIdx != 1 {
		t.Fatalf("expected pressedIdx=1 visual feedback while held, got %d", st.pressedIdx)
	}

	// 2. Mouse-up inside control bounds commits idx=1 and launches spring immediately.
	_, committed, shouldCommit, kick = st.handlePointer(now.Add(40*time.Millisecond), n, 0, pad, gap, true, false, true, 100, 13, w, h)
	if !shouldCommit || committed != 1 || !kick {
		t.Fatalf("mouse-up inside bounds must commit idx=1 and kick spring: shouldCommit=%v committed=%d kick=%v", shouldCommit, committed, kick)
	}
	if st.spring.target != 1 || !st.spring.active {
		t.Fatalf("expected spring targeting 1 and active after release, got target=%.2f active=%v", st.spring.target, st.spring.active)
	}

	// 3. Mouse-down on option 1, drag outside control bounds, then release -> cancel cleanly.
	cancelSt := &segmentedControlState{pressedIdx: -1}
	cancelSt.spring.Snap(0)
	cancelSt.handlePointer(now, n, 0, pad, gap, true, true, true, 100, 13, w, h)
	cancelSt.handlePointer(now.Add(20*time.Millisecond), n, 0, pad, gap, false, true, true, -24, 13, w, h)
	if cancelSt.pressedIdx != -1 {
		t.Fatalf("expected pressedIdx cleared when dragged outside, got %d", cancelSt.pressedIdx)
	}
	_, _, shouldCommit, kick = cancelSt.handlePointer(now.Add(40*time.Millisecond), n, 0, pad, gap, false, false, true, -24, 13, w, h)
	if shouldCommit || kick || cancelSt.spring.target != 0 {
		t.Fatalf("release outside control must cancel cleanly: shouldCommit=%v kick=%v target=%.2f", shouldCommit, kick, cancelSt.spring.target)
	}

	// 4. Direct thumb drag (>3px) from slot 0 across to slot 1 -> release snaps & commits idx=1.
	dragSt := &segmentedControlState{pressedIdx: -1}
	dragSt.spring.Snap(0)
	dragSt.handlePointer(now, n, 0, pad, gap, true, true, true, 32, 13, w, h)
	if !dragSt.grabbedThumb {
		t.Fatalf("expected grabbedThumb=true when pressing active thumb")
	}
	dragSt.handlePointer(now.Add(16*time.Millisecond), n, 0, pad, gap, true, true, true, 98, 13, w, h)
	if !dragSt.dragMoved || dragSt.spring.pos < 0.75 {
		t.Fatalf("expected live thumb tracking after >3px drag: dragMoved=%v pos=%.3f", dragSt.dragMoved, dragSt.spring.pos)
	}
	_, committed, shouldCommit, kick = dragSt.handlePointer(now.Add(32*time.Millisecond), n, 0, pad, gap, true, false, true, 98, 13, w, h)
	if !shouldCommit || committed != 1 || !kick {
		t.Fatalf("thumb drag release must snap & commit idx=1: shouldCommit=%v committed=%d kick=%v", shouldCommit, committed, kick)
	}
}

func TestResourcesSwitchNonBlocking(t *testing.T) {
	t.Setenv("REEL_HOME", t.TempDir())
	store := newResourcesStore()
	store.refreshSync()

	// Warm backdrop cache once for 1280x800
	coldStart := time.Now()
	bm1 := getCachedPearlBackdrop(1280, 800)
	coldDur := time.Since(coldStart)
	if bm1 == nil {
		t.Fatalf("expected non-nil cached pearl backdrop")
	}

	// Subsequent Workbench <-> Resources switches must perform 0 disk I/O, 0 subprocesses, and < 0.5ms!
	start := time.Now()
	for i := 0; i < 100; i++ {
		if started := store.ensureLoaded(nil); started {
			t.Fatalf("ensureLoaded must not re-scan after initialization")
		}
		_, _ = store.snapshot()
		bm2 := getCachedPearlBackdrop(1280, 800)
		if bm2 != bm1 {
			t.Fatalf("expected backdrop cache hit to return identical bitmap pointer")
		}
	}
	perSwitch := time.Since(start) / 100
	t.Logf("backdrop cold build (1280x800): %v | cached switch+backdrop hit: %v", coldDur, perSwitch)
	if perSwitch > 500*time.Microsecond {
		t.Fatalf("cached Resources switch took %v (> 0.5ms budget)", perSwitch)
	}
}

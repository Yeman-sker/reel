package cursormotion

import (
	"math"
	"testing"
)

func TestMinJerkBoundaryZeroVelAndAccel(t *testing.T) {
	if MinJerk(0) != 0 || MinJerk(1) != 1 {
		t.Fatalf("MinJerk endpoints: (0)=%v (1)=%v", MinJerk(0), MinJerk(1))
	}
	// Numerical derivative (velocity) at 0 and 1 should be ~0
	eps := 1e-4
	v0 := (MinJerk(eps) - MinJerk(0)) / eps
	v1 := (MinJerk(1) - MinJerk(1-eps)) / eps
	if math.Abs(v0) > 1e-6 || math.Abs(v1) > 1e-6 {
		t.Fatalf("expected zero boundary velocity, got v0=%v v1=%v", v0, v1)
	}
	// Numerical second derivative (acceleration) at 0 and 1 should be ~0
	a0 := (MinJerk(2*eps) - 2*MinJerk(eps) + MinJerk(0)) / (eps * eps)
	a1 := (MinJerk(1) - 2*MinJerk(1-eps) + MinJerk(1-2*eps)) / (eps * eps)
	if math.Abs(a0) > 1e-2 || math.Abs(a1) > 1e-2 {
		t.Fatalf("expected zero boundary acceleration, got a0=%v a1=%v", a0, a1)
	}
}

func TestFittsDurationMonotonicAndClamped(t *testing.T) {
	d1 := FittsDurationMs(80, 24, 1.0)
	d2 := FittsDurationMs(400, 24, 1.0)
	d3 := FittsDurationMs(1200, 24, 1.0)
	if d1 < 300 || d3 > 1000 {
		t.Fatalf("Fitts duration out of [300,1000] clamp: d1=%.1f d3=%.1f", d1, d3)
	}
	if !(d1 <= d2 && d2 <= d3) {
		t.Fatalf("Fitts duration not monotonic: %.1f <= %.1f <= %.1f", d1, d2, d3)
	}
	// Smaller target width should require equal or longer duration
	dNarrow := FittsDurationMs(400, 12, 1.0)
	dWide := FittsDurationMs(400, 96, 1.0)
	if dNarrow < dWide {
		t.Fatalf("expected narrower target to take longer: narrow=%.1f wide=%.1f", dNarrow, dWide)
	}
}

func TestAllStylesArcConvergenceAndBounds(t *testing.T) {
	from := Pt{X: 120, Y: 600}
	to := Pt{X: 980, Y: 220}
	maxBankRad := 8.0 * math.Pi / 180.0

	styles := []Style{
		StyleSignatureArc,
		StyleSpringSettle,
		StyleMagnetic,
		StyleCometSwoop,
		StyleAdaptive,
	}

	for _, st := range styles {
		samples := PlanMove(PlanOptions{
			From:        from,
			To:          to,
			Style:       st,
			TargetWidth: 40,
			CoordScale:  1.0,
			SampleHz:    60,
			Seed:        "test-seed",
		})
		if len(samples) < 10 {
			t.Fatalf("style %s: too few samples (%d)", st, len(samples))
		}
		first, last := samples[0], samples[len(samples)-1]
		if first.X != from.X || first.Y != from.Y {
			t.Fatalf("style %s: start not pinned: %+v != %+v", st, first, from)
		}
		if last.X != to.X || last.Y != to.Y || last.HeadingBankRad != 0 {
			t.Fatalf("style %s: end not converged cleanly: %+v != %+v", st, last, to)
		}

		var maxPerp float64
		dx, dy := to.X-from.X, to.Y-from.Y
		chord := math.Hypot(dx, dy)
		for i, s := range samples {
			if math.IsNaN(s.X) || math.IsNaN(s.Y) || math.IsNaN(s.HeadingBankRad) || math.IsNaN(s.SpeedNorm) {
				t.Fatalf("style %s: NaN at sample %d: %+v", st, i, s)
			}
			if math.Abs(s.HeadingBankRad) > maxBankRad+1e-6 {
				t.Fatalf("style %s: bank %.4f exceeds ±8°", st, s.HeadingBankRad)
			}
			// Perpendicular distance from straight chord
			perp := math.Abs((s.X-from.X)*dy-(s.Y-from.Y)*dx) / chord
			if perp > maxPerp {
				maxPerp = perp
			}
		}
		if maxPerp < 12.0 {
			t.Fatalf("style %s: expected organic arc deviation from straight line, got maxPerp=%.2fpx", st, maxPerp)
		}
	}
}

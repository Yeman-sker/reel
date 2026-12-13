// Package cursormotion implements human-factors cursor trajectory synthesis in pure Go.
//
// Mathematical models (Cua cubic Bézier micro-arcs, arc-length parameterization,
// minimum-jerk & sinusoidal velocity profiles, Fitts's law timing, follow-through and
// spring-settle envelopes) are adapted from trycua/cua (@trycua/cursor-motion),
// Copyright (c) Cua / trycua contributors, licensed under the MIT License.
package cursormotion

import (
	"hash/fnv"
	"math"
	"strings"
)

type Style string

const (
	StyleSignatureArc Style = "signature_arc"
	StyleSpringSettle Style = "spring_settle"
	StyleMagnetic     Style = "magnetic"
	StyleCometSwoop   Style = "comet_swoop"
	StyleAdaptive     Style = "adaptive"
)

// NormalizeStyle maps user-supplied motion style strings to a canonical Style.
func NormalizeStyle(raw string) Style {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "spring_settle", "spring":
		return StyleSpringSettle
	case "magnetic":
		return StyleMagnetic
	case "comet_swoop", "comet":
		return StyleCometSwoop
	case "adaptive":
		return StyleAdaptive
	default:
		return StyleSignatureArc
	}
}

type Pt struct {
	X float64
	Y float64
}

// Sample is one time-quantized point on a planned cursor trajectory.
type Sample struct {
	TMs            float64 // milliseconds from move start
	X              float64 // position in caller's coordinate space (px or normalized)
	Y              float64
	HeadingBankRad float64 // restrained velocity-coupled bank angle in [-8°, +8°]
	SpeedNorm      float64 // normalized instantaneous speed in [0, 1]
}

// PlanOptions configures a single human-factors cursor move from From to To.
type PlanOptions struct {
	From          Pt
	To            Pt
	Style         Style
	DurationMs    float64 // optional explicit duration; <=0 computes Fitts's law duration
	TargetWidth   float64 // target smaller dimension in same units as Distance (default 24px / 0.04 norm)
	CoordScale    float64 // pixels per coordinate unit (1.0 if From/To are in pixels; e.g. 1920 if normalized [0,1])
	SampleHz      float64 // sampling frequency (default 60Hz)
	Seed          string  // optional deterministic seed for adaptive style
	MaxBankDeg    float64 // max heading bank angle in degrees (default 8.0)
	HeadingFixed  bool    // true disables velocity-coupled banking (HeadingBankRad = 0)
}

// MinJerk is the minimum-jerk trajectory profile of a relaxed human reach:
// 10t³ - 15t⁴ + 6t⁵, with zero velocity and zero acceleration at t=0 and t=1.
func MinJerk(t float64) float64 {
	t = clamp01(t)
	return t * t * t * (10.0 - 15.0*t + 6.0*t*t)
}

// InOutSine is a smooth sinusoidal ease-in-out curve.
func InOutSine(t float64) float64 {
	t = clamp01(t)
	return 0.5 - 0.5*math.Cos(math.Pi*t)
}

// FittsDurationMs computes Fitts's law movement duration in milliseconds:
// clamp(150 + 120 * log2(D / max(W, 4) + 1), 300, 1000) * scale.
func FittsDurationMs(distancePx, targetWidthPx, scale float64) float64 {
	if distancePx < 0 {
		distancePx = 0
	}
	if targetWidthPx < 4 {
		targetWidthPx = 4
	}
	if scale <= 0 {
		scale = 1.0
	}
	raw := 150.0 + 120.0*math.Log2(distancePx/targetWidthPx+1.0)
	if raw < 300.0 {
		raw = 300.0
	}
	if raw > 1000.0 {
		raw = 1000.0
	}
	return raw * scale
}

type arcShape struct {
	startHandle float64
	endHandle   float64
	arcSize     float64
	arcFlow     float64
}

type arcLengthPath struct {
	fn     func(u float64) Pt
	us     []float64
	ss     []float64
	length float64
	p0, p1 Pt
	t0, t1 Pt
}

func newArcLengthPath(fn func(u float64) Pt, steps int) *arcLengthPath {
	if steps < 8 {
		steps = 8
	}
	us := make([]float64, steps+1)
	ss := make([]float64, steps+1)
	prev := fn(0)
	var total float64
	for i := 1; i <= steps; i++ {
		u := float64(i) / float64(steps)
		p := fn(u)
		total += math.Hypot(p.X-prev.X, p.Y-prev.Y)
		us[i] = u
		ss[i] = total
		prev = p
	}
	p0 := fn(0)
	p1 := fn(1)
	return &arcLengthPath{
		fn:     fn,
		us:     us,
		ss:     ss,
		length: total,
		p0:     p0,
		p1:     p1,
		t0:     unitVec(p0, fn(1e-3)),
		t1:     unitVec(fn(1-1e-3), p1),
	}
}

func (p *arcLengthPath) atFraction(frac float64) Pt {
	if p.length < 1e-9 {
		return p.fn(clamp01(frac))
	}
	if frac > 1.0 {
		extra := (frac - 1.0) * p.length
		return Pt{X: p.p1.X + p.t1.X*extra, Y: p.p1.Y + p.t1.Y*extra}
	}
	if frac < 0.0 {
		extra := frac * p.length
		return Pt{X: p.p0.X + p.t0.X*extra, Y: p.p0.Y + p.t0.Y*extra}
	}
	target := frac * p.length
	lo, hi := 0, len(p.ss)-1
	for hi-lo > 1 {
		mid := (lo + hi) >> 1
		if p.ss[mid] < target {
			lo = mid
		} else {
			hi = mid
		}
	}
	span := p.ss[hi] - p.ss[lo]
	if span <= 1e-12 {
		return p.fn(p.us[lo])
	}
	u := p.us[lo] + (p.us[hi]-p.us[lo])*(target-p.ss[lo])/span
	return p.fn(u)
}

func naturalSide(a, b Pt) float64 {
	if b.X-a.X >= 0 {
		return -1.0 // bends upward for left-to-right moves
	}
	return 1.0
}

func buildCuaPath(a, b Pt, shape arcShape) *arcLengthPath {
	dx := b.X - a.X
	dy := b.Y - a.Y
	chord := math.Hypot(dx, dy)
	if chord < 1e-9 {
		return newArcLengthPath(func(u float64) Pt { return b }, 8)
	}
	px := -dy / chord
	py := dx / chord
	deflection := chord * shape.arcSize * naturalSide(a, b)
	flow := (shape.arcFlow + 1.0) * 0.5
	c1d := deflection * (1.0 - 0.5*flow)
	c2d := deflection * (1.0 - 0.5*(1.0-flow))

	c1 := Pt{X: a.X + dx*shape.startHandle + px*c1d, Y: a.Y + dy*shape.startHandle + py*c1d}
	c2 := Pt{X: b.X - dx*shape.endHandle + px*c2d, Y: b.Y - dy*shape.endHandle + py*c2d}

	cubicFn := func(u float64) Pt {
		v := 1.0 - u
		v2 := v * v
		u2 := u * u
		return Pt{
			X: v2*v*a.X + 3*v2*u*c1.X + 3*v*u2*c2.X + u2*u*b.X,
			Y: v2*v*a.Y + 3*v2*u*c1.Y + 3*v*u2*c2.Y + u2*u*b.Y,
		}
	}
	return newArcLengthPath(cubicFn, 128)
}

// bumpProfile adds a smooth follow-through overshoot bump peaking at overAt and returning to 1.0.
func bumpProfile(base func(float64) float64, over, overAt float64) func(float64) float64 {
	a := math.Max(overAt*10.0, 1.5)
	b := math.Max((1.0-overAt)*10.0, 1.5)
	peak := math.Pow(a/(a+b), a) * math.Pow(b/(a+b), b)
	return func(tau float64) float64 {
		tau = clamp01(tau)
		if tau <= 0 || tau >= 1 {
			return base(tau)
		}
		bump := (math.Pow(tau, a) * math.Pow(1.0-tau, b)) / peak
		return base(tau) + over*bump
	}
}

// springSettleProfile glides to the target by glideEnd, then adds a damped elastic settle
// converging cleanly to 1.0 at tau=1.0.
func springSettleProfile(base func(float64) float64, amp, cycles, decay, start, glideEnd float64) func(float64) float64 {
	return func(tau float64) float64 {
		tau = clamp01(tau)
		var g float64
		if tau >= glideEnd {
			g = 1.0
		} else {
			g = base(tau / math.Max(glideEnd, 1e-6))
		}
		if tau <= start || tau >= 1.0 {
			return g
		}
		u := (tau - start) / (1.0 - start)
		// Smooth envelope that vanishes cleanly at u=0 and u=1
		env := math.Exp(-decay*u) * math.Sin(u*math.Pi)
		wobble := amp * env * math.Sin(2.0*math.Pi*cycles*u)
		return g + wobble
	}
}

// magneticProfile approaches quickly, decelerates gently near the target's capture zone,
// then pulls cleanly into 1.0 with magnetic snap tension and zero overshoot.
func magneticProfile(tau float64) float64 {
	tau = clamp01(tau)
	if tau <= 0 {
		return 0
	}
	if tau >= 1 {
		return 1
	}
	// Blend min-jerk cruise with a subtle near-target hover-slowdown + crisp final magnetic pull-in
	base := MinJerk(tau)
	// Pull-in tension peaks in the final 28% of the move
	pullZone := clamp01((tau - 0.68) / 0.32)
	pull := pullZone * pullZone * (3.0 - 2.0*pullZone)
	// Slight hesitation around tau=0.68..0.82 before snapping cleanly to 1.0
	hesitate := -0.045 * math.Sin(clamp01((tau-0.55)/0.35)*math.Pi) * (1.0 - pull)
	return clamp01(base + hesitate + (1.0-base)*pull*0.42)
}

// PlanMove synthesizes a complete human-factors cursor trajectory from opts.From to opts.To.
func PlanMove(opts PlanOptions) []Sample {
	coordScale := opts.CoordScale
	if coordScale <= 0 {
		coordScale = 1.0
	}
	hz := opts.SampleHz
	if hz <= 0 {
		hz = 60.0
	}
	maxBankDeg := opts.MaxBankDeg
	if maxBankDeg <= 0 {
		maxBankDeg = 8.0
	}
	maxBankRad := maxBankDeg * math.Pi / 180.0

	distUnits := math.Hypot(opts.To.X-opts.From.X, opts.To.Y-opts.From.Y)
	distPx := distUnits * coordScale
	if distPx < 0.5 {
		return []Sample{
			{TMs: 0, X: opts.To.X, Y: opts.To.Y, HeadingBankRad: 0, SpeedNorm: 0},
		}
	}

	targetW := opts.TargetWidth * coordScale
	if targetW < 4 {
		targetW = 24.0
	}

	style := NormalizeStyle(string(opts.Style))
	if style == StyleAdaptive {
		style = pickAdaptiveStyle(distPx, opts.From, opts.To, opts.Seed)
	}

	var shape arcShape
	var profile func(float64) float64
	var fittsScale float64

	switch style {
	case StyleSpringSettle:
		shape = arcShape{startHandle: 0.30, endHandle: 0.30, arcSize: 0.12, arcFlow: 0.0}
		amp := math.Min(0.05, 6.0/math.Max(distPx, 1.0))
		profile = springSettleProfile(MinJerk, amp, 1.3, 2.6, 0.68, 0.78)
		fittsScale = 1.05

	case StyleMagnetic:
		shape = arcShape{startHandle: 0.32, endHandle: 0.28, arcSize: 0.10, arcFlow: -0.10}
		profile = magneticProfile
		fittsScale = 1.0

	case StyleCometSwoop:
		shape = arcShape{startHandle: 0.28, endHandle: 0.34, arcSize: 0.24, arcFlow: 0.22}
		over := math.Min(0.022, 10.0/math.Max(distPx, 1.0))
		profile = bumpProfile(InOutSine, over, 0.84)
		fittsScale = 0.95

	default: // StyleSignatureArc
		shape = arcShape{startHandle: 0.30, endHandle: 0.30, arcSize: 0.16, arcFlow: 0.15}
		over := math.Min(0.018, 8.0/math.Max(distPx, 1.0))
		profile = bumpProfile(MinJerk, over, 0.82)
		fittsScale = 1.10
	}

	durMs := opts.DurationMs
	if durMs <= 0 {
		durMs = FittsDurationMs(distPx, targetW, fittsScale)
	}
	if durMs < 40 {
		durMs = 40
	}

	path := buildCuaPath(opts.From, opts.To, shape)
	steps := max(int(math.Ceil(durMs*hz/1000.0)), 2)

	samples := make([]Sample, steps+1)
	for i := 0; i <= steps; i++ {
		tau := float64(i) / float64(steps)
		frac := profile(tau)
		pt := path.atFraction(frac)
		samples[i] = Sample{
			TMs: tau * durMs,
			X:   pt.X,
			Y:   pt.Y,
		}
	}
	// Pin exact endpoints so there is 0.000px drift at start and destination
	samples[0].X, samples[0].Y = opts.From.X, opts.From.Y
	samples[steps].X, samples[steps].Y = opts.To.X, opts.To.Y

	// Compute normalized speed and smooth velocity-coupled heading bank (strictly <= ±maxBankRad)
	dtSec := (durMs / 1000.0) / float64(steps)
	if dtSec < 1e-6 {
		dtSec = 1e-6
	}
	speeds := make([]float64, steps+1)
	vxs := make([]float64, steps+1)
	maxSpeed := 0.0
	for i := 1; i < steps; i++ {
		vx := (samples[i+1].X - samples[i-1].X) * coordScale / (2.0 * dtSec)
		vy := (samples[i+1].Y - samples[i-1].Y) * coordScale / (2.0 * dtSec)
		sp := math.Hypot(vx, vy)
		speeds[i] = sp
		vxs[i] = vx
		if sp > maxSpeed {
			maxSpeed = sp
		}
	}

	var smoothBank float64
	for i := 0; i <= steps; i++ {
		if maxSpeed > 1e-6 {
			samples[i].SpeedNorm = clamp01(speeds[i] / maxSpeed)
		}
		if opts.HeadingFixed {
			samples[i].HeadingBankRad = 0
			continue
		}
		// Restrained bank angle coupled to horizontal velocity & travel envelope,
		// returning smoothly to 0 rad at rest.
		tau := float64(i) / float64(steps)
		env := math.Sin(tau * math.Pi)
		var targetBank float64
		if maxSpeed > 1e-6 {
			normVX := vxs[i] / maxSpeed
			targetBank = clampRange(normVX*maxBankRad*0.95*env, -maxBankRad, maxBankRad)
		}
		smoothBank += (targetBank - smoothBank) * 0.35
		samples[i].HeadingBankRad = clampRange(smoothBank, -maxBankRad, maxBankRad)
	}
	samples[0].HeadingBankRad = 0
	samples[steps].HeadingBankRad = 0
	samples[steps].SpeedNorm = 0

	return samples
}

func pickAdaptiveStyle(distPx float64, from, to Pt, seed string) Style {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	// Short hops feel snappiest with spring_settle; long sweeps feel great with signature_arc / comet_swoop
	if distPx < 180 {
		return StyleSpringSettle
	}
	if distPx > 650 && (h.Sum32()%3 == 0) {
		return StyleCometSwoop
	}
	return StyleSignatureArc
}

func unitVec(a, b Pt) Pt {
	dx, dy := b.X-a.X, b.Y-a.Y
	l := math.Hypot(dx, dy)
	if l < 1e-12 {
		return Pt{X: 1, Y: 0}
	}
	return Pt{X: dx / l, Y: dy / l}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

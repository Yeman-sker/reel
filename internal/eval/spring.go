package eval

import (
	"math"

	"reel/pkg/theme"
)

// EvalSpring returns the analytical position x(t) in [0..~1] for a unit step
// from 0 to 1 at time t >= 0 seconds, governed by mass, stiffness, and damping.
func EvalSpring(t float64, sp theme.SpringSpec) float64 {
	if t <= 0 {
		return 0
	}
	m := sp.Mass
	if m <= 0 {
		m = 1
	}
	k := sp.Stiffness
	if k <= 0 {
		k = 180
	}
	c := sp.Damping
	if c <= 0 {
		c = 24
	}

	omega0 := math.Sqrt(k / m)
	zeta := c / (2 * math.Sqrt(k*m))

	var x float64
	switch {
	case zeta < 1.0-1e-6:
		omegaD := omega0 * math.Sqrt(1-zeta*zeta)
		decay := math.Exp(-zeta * omega0 * t)
		x = 1.0 - decay*(math.Cos(omegaD*t)+(zeta*omega0/omegaD)*math.Sin(omegaD*t))
	case math.Abs(zeta-1.0) <= 1e-6:
		decay := math.Exp(-omega0 * t)
		x = 1.0 - decay*(1+omega0*t)
	default:
		s := math.Sqrt(zeta*zeta - 1)
		r1 := -omega0 * (zeta - s)
		r2 := -omega0 * (zeta + s)
		c2 := r1 / (r1 - r2)
		c1 := 1 - c2
		x = 1.0 - (c1*math.Exp(r1*t) + c2*math.Exp(r2*t))
	}
	if t > 2.5 && math.Abs(1-x) < 1e-3 {
		return 1
	}
	return x
}

func smoothstep(edge0, edge1, x float64) float64 {
	if edge1 <= edge0 {
		if x < edge0 {
			return 0
		}
		return 1
	}
	t := clamp01((x - edge0) / (edge1 - edge0))
	return t * t * (3 - 2*t)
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

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

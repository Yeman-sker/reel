package main

// Kubai Icons (github.com/kubai087/kubai-icons, MIT License)
// Pure-Go / MyGo native renderer & 60fps spring hover-motion engine for Kubai Icons
// (icons-line optical stroke weight "2", 24x24 viewBox, duotone tint support).

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

//go:embed kubai_icons.json
var kubaiIconsRawJSON []byte

// kubaiIconDef mirrors the official icons-line JSON (optical weight "2").
type kubaiIconDef struct {
	Name  string        `json:"name"`
	ZH    string        `json:"zh"`
	FX    []kubaiFXSpec `json:"fx"`
	Parts []kubaiPart   `json:"parts"`
}

type kubaiPart struct {
	D    string     `json:"d"`
	K    string     `json:"k"` // "shell" | "line" | "solid"
	Key  string     `json:"key"`
	Tint bool       `json:"tint,omitempty"`
	Lit  bool       `json:"lit,omitempty"`
	Clip [][]string `json:"clip,omitempty"`
}

type kubaiFXSpec struct {
	T       string          `json:"t"`
	On      json.RawMessage `json:"on"`
	By      bool            `json:"by,omitempty"`
	Stagger *float64        `json:"stagger,omitempty"`
	MS      *float64        `json:"ms,omitempty"`
	Deg     *float64        `json:"deg,omitempty"`
	Dip     *float64        `json:"dip,omitempty"`
	Step    *float64        `json:"step,omitempty"`
	Mode    string          `json:"mode,omitempty"`
	O       []float64       `json:"o,omitempty"`
	X       []float64       `json:"x,omitempty"`
	Y       []float64       `json:"y,omitempty"`
	R       []float64       `json:"r,omitempty"`
	S       []float64       `json:"s,omitempty"`
	SX      []float64       `json:"sx,omitempty"`
	SY      []float64       `json:"sy,omitempty"`
	A       []float64       `json:"a,omitempty"`
}

// kubaiPose is the per-part 2D transform + opacity/trim sampled from an FX curve.
type kubaiPose struct {
	X, Y     float64
	R        float64 // degrees
	S        float64
	SX, SY   float64
	OX, OY   float64 // pivot in 24x24 viewBox
	Alpha    float64
	HasTrim  bool
	Trim     float64 // 0..1 stroke draw progress
}

func restKubaiPose() kubaiPose {
	return kubaiPose{
		S:     1,
		SX:    1,
		SY:    1,
		OX:    12,
		OY:    12,
		Alpha: 1,
		Trim:  1,
	}
}

func mergeKubaiPose(a, b kubaiPose) kubaiPose {
	out := kubaiPose{
		X:     a.X + b.X,
		Y:     a.Y + b.Y,
		R:     a.R + b.R,
		S:     a.S * b.S,
		SX:    a.SX * b.SX,
		SY:    a.SY * b.SY,
		OX:    b.OX,
		OY:    b.OY,
		Alpha: a.Alpha * b.Alpha,
	}
	if a.HasTrim && b.HasTrim {
		out.HasTrim = true
		out.Trim = math.Min(a.Trim, b.Trim)
	} else if a.HasTrim {
		out.HasTrim = true
		out.Trim = a.Trim
	} else if b.HasTrim {
		out.HasTrim = true
		out.Trim = b.Trim
	}
	return out
}

// kubaiRegistry holds the parsed embedded official Kubai icons.
var (
	kubaiRegOnce sync.Once
	kubaiRegMap  map[string]kubaiIconDef
	kubaiRegErr  error
)

func loadKubaiRegistry() (map[string]kubaiIconDef, error) {
	kubaiRegOnce.Do(func() {
		var m map[string]kubaiIconDef
		if err := json.Unmarshal(kubaiIconsRawJSON, &m); err != nil {
			kubaiRegErr = fmt.Errorf("kubai icons json: %w", err)
			return
		}
		kubaiRegMap = m
	})
	return kubaiRegMap, kubaiRegErr
}

func getKubaiIcon(name string) (kubaiIconDef, bool) {
	reg, err := loadKubaiRegistry()
	if err != nil {
		return kubaiIconDef{}, false
	}
	ic, ok := reg[name]
	return ic, ok
}

// ---------- Kubai Motion Engine (faithful Go port of packages/core/src/line-motion.js) ----------

const (
	kubaiTAU  = math.Pi * 2
	kubaiSEG  = 150.0 // ms per keyframe step
	kubaiHOME = 0.42  // seconds for damped spring return home
)

func kubaiClamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func kubaiSettle(t, hz, z float64) float64 {
	if t <= 0 {
		return 1
	}
	w := kubaiTAU * hz
	wd := w * math.Sqrt(1-z*z)
	return math.Exp(-z*w*t) * (math.Cos(wd*t) + ((z*w)/wd)*math.Sin(wd*t))
}

func kubaiEaseOut(u float64) float64 {
	c := kubaiClamp(u, 0, 1)
	inv := 1 - c
	return 1 - inv*inv*inv
}

func kubaiInOut(u float64) float64 {
	c := kubaiClamp(u, 0, 1)
	if c < 0.5 {
		return 4 * c * c * c
	}
	t := -2*c + 2
	return 1 - (t*t*t)/2
}

func parseFXGroups(spec kubaiFXSpec) [][]string {
	if len(spec.On) == 0 {
		return [][]string{{"all"}}
	}
	var s string
	if err := json.Unmarshal(spec.On, &s); err == nil {
		if s == "" || s == "all" {
			return [][]string{{"all"}}
		}
		return [][]string{{s}}
	}
	var list []json.RawMessage
	if err := json.Unmarshal(spec.On, &list); err != nil || len(list) == 0 {
		return [][]string{{"all"}}
	}
	groups := make([][]string, 0, len(list))
	for _, raw := range list {
		var single string
		if err := json.Unmarshal(raw, &single); err == nil {
			groups = append(groups, []string{single})
			continue
		}
		var nested []string
		if err := json.Unmarshal(raw, &nested); err == nil && len(nested) > 0 {
			groups = append(groups, nested)
		}
	}
	if len(groups) == 0 {
		return [][]string{{"all"}}
	}
	if spec.By || spec.T == "draw" || spec.T == "variable" {
		return groups
	}
	flat := make([]string, 0, len(groups))
	for _, g := range groups {
		flat = append(flat, g...)
	}
	return [][]string{flat}
}

func fxSpecDurationMS(spec kubaiFXSpec, groupCount int) float64 {
	switch spec.T {
	case "rotate":
		deg := 360.0
		if spec.Deg != nil {
			deg = *spec.Deg
		}
		if math.Abs(deg) >= 180 {
			return 1050
		}
		return 820
	case "draw":
		stagger := 150.0
		if spec.Stagger != nil {
			stagger = *spec.Stagger
		}
		return 380 + float64(max(0, groupCount-1))*stagger + 40
	case "variable":
		step := 160.0
		if spec.Step != nil {
			step = *spec.Step
		}
		return 120 + float64(max(1, groupCount))*step + 460
	case "keys":
		if spec.MS != nil && *spec.MS > 0 {
			return *spec.MS + kubaiHOME*1000
		}
		k := 1
		for _, arr := range [][]float64{spec.X, spec.Y, spec.R, spec.S, spec.SX, spec.SY, spec.A} {
			if len(arr) > k {
				k = len(arr)
			}
		}
		extra := 0.0
		if spec.By {
			stagger := 70.0
			if spec.Stagger != nil {
				stagger = *spec.Stagger
			}
			extra = float64(max(0, groupCount-1)) * stagger
		}
		return 190 + float64(k-1)*kubaiSEG + kubaiHOME*1000 + extra
	default:
		return 460
	}
}

func kubaiIconDurationMS(ic kubaiIconDef) (spanMS float64, loops bool) {
	for _, spec := range ic.FX {
		gs := parseFXGroups(spec)
		d := fxSpecDurationMS(spec, len(gs))
		if d > spanMS {
			spanMS = d
		}
		if spec.T == "variable" {
			loops = true
		}
	}
	if spanMS <= 0 {
		spanMS = 460
	}
	return spanMS, loops
}

func evalKeysChannel(vals []float64, rest float64, isAlpha bool, t, goMS float64) float64 {
	if len(vals) == 0 {
		return rest
	}
	if t <= 0 {
		return rest
	}
	pts := make([]float64, len(vals)+1)
	pts[0] = rest
	copy(pts[1:], vals)
	last := vals[len(vals)-1]
	if t < goMS {
		seg := goMS / float64(len(vals))
		sign := func(v float64) int {
			if v > 1e-9 {
				return 1
			}
			if v < -1e-9 {
				return -1
			}
			return 0
		}
		way := func(q int) int { return sign(pts[q+1] - pts[q]) }
		a := int(math.Floor(t / seg))
		if a >= len(vals) {
			a = len(vals) - 1
		}
		b := a + 1
		d := way(a)
		if d != 0 {
			for a > 0 && way(a-1) == d {
				a--
			}
			for b < len(vals) && way(b) == d {
				b++
			}
		}
		u := (t - float64(a)*seg) / (float64(b-a) * seg)
		eased := kubaiInOut(u)
		if a == 0 {
			eased = kubaiEaseOut(u)
		}
		return pts[a] + (pts[b]-pts[a])*eased
	}
	if isAlpha {
		return last + (rest-last)*kubaiEaseOut((t-goMS)/(kubaiHOME*600))
	}
	return rest + (last-rest)*kubaiSettle((t-goMS)/1000, 2.2, 0.55)
}

func evalFXSpecPose(spec kubaiFXSpec, tMS float64, idx, groupCount int) kubaiPose {
	p := restKubaiPose()
	if len(spec.O) >= 2 {
		p.OX = spec.O[0]
		p.OY = spec.O[1]
	}

	switch spec.T {
	case "rotate":
		u := tMS / 1000.0
		deg := 360.0
		if spec.Deg != nil {
			deg = *spec.Deg
		}
		big := math.Abs(deg) >= 180
		hz, z, L := 1.9, 0.5, 820.0
		if big {
			hz, z, L = 1.25, 0.62, 1050.0
		}
		p.R = deg * (1 - kubaiSettle(u, hz, z))
		if spec.Dip != nil && *spec.Dip != 0 {
			p.S = 1 - (*spec.Dip)*kubaiClamp(tMS/50, 0, 1)*kubaiClamp((L-tMS)/260, 0, 1)
		}

	case "draw":
		stagger := 150.0
		if spec.Stagger != nil {
			stagger = *spec.Stagger
		}
		u := (tMS - float64(idx)*stagger) / 380.0
		p.HasTrim = true
		p.Trim = kubaiEaseOut(u)

	case "variable":
		step := 160.0
		if spec.Step != nil {
			step = *spec.Step
		}
		P := 120 + float64(max(1, groupCount))*step + 460
		q := math.Mod(math.Max(0, tMS), P)
		const dim = 0.25
		fade := func(v float64) float64 { return kubaiClamp(v/120.0, 0, 1) }
		if q < 120 {
			p.Alpha = 1 - (1-dim)*fade(q)
		} else {
			on := q - 120 - float64(idx)*step
			if spec.Mode != "iterative" {
				if on < 0 {
					p.Alpha = dim
				} else {
					p.Alpha = dim + (1-dim)*fade(on)
				}
			} else {
				var lit float64
				if on >= 0 {
					if on < step*1.5 {
						lit = fade(on)
					} else {
						lit = 1 - fade(on-step*1.5)
					}
				}
				end := P - 140
				tail := 0.0
				if q > end {
					tail = fade(q - end)
				}
				p.Alpha = dim + (1-dim)*math.Max(lit, tail)
			}
		}

	case "keys":
		stagger := 70.0
		if spec.Stagger != nil {
			stagger = *spec.Stagger
		}
		t := tMS
		if spec.By {
			t -= float64(idx) * stagger
		}
		k := 1
		for _, arr := range [][]float64{spec.X, spec.Y, spec.R, spec.S, spec.SX, spec.SY, spec.A} {
			if len(arr) > k {
				k = len(arr)
			}
		}
		goMS := 190 + float64(k-1)*kubaiSEG
		if spec.MS != nil && *spec.MS > 0 {
			goMS = *spec.MS
		}
		if len(spec.X) > 0 {
			p.X = evalKeysChannel(spec.X, 0, false, t, goMS)
		}
		if len(spec.Y) > 0 {
			p.Y = evalKeysChannel(spec.Y, 0, false, t, goMS)
		}
		if len(spec.R) > 0 {
			p.R = evalKeysChannel(spec.R, 0, false, t, goMS)
		}
		if len(spec.S) > 0 {
			p.S = evalKeysChannel(spec.S, 1, false, t, goMS)
		}
		if len(spec.SX) > 0 {
			p.SX = evalKeysChannel(spec.SX, 1, false, t, goMS)
		}
		if len(spec.SY) > 0 {
			p.SY = evalKeysChannel(spec.SY, 1, false, t, goMS)
		}
		if len(spec.A) > 0 {
			p.Alpha = kubaiClamp(evalKeysChannel(spec.A, 1, true, t, goMS), 0, 1)
		}
	}
	return p
}

// sampleKubaiFX evaluates all FX specs for an icon at normalized progress t in [0, 1].
// At t <= 0 or (t >= 1 and non-looping), every part rests cleanly at identity.
func sampleKubaiFX(ic kubaiIconDef, progress float64) map[string]kubaiPose {
	if progress <= 0 || len(ic.FX) == 0 {
		return nil
	}
	spanMS, loops := kubaiIconDurationMS(ic)
	if progress >= 1 && !loops {
		return nil
	}
	tMS := kubaiClamp(progress, 0, 1) * spanMS
	poses := make(map[string]kubaiPose, len(ic.Parts)+1)
	for _, spec := range ic.FX {
		gs := parseFXGroups(spec)
		for idx, grp := range gs {
			q := evalFXSpecPose(spec, tMS, idx, len(gs))
			for _, target := range grp {
				if prev, ok := poses[target]; ok {
					poses[target] = mergeKubaiPose(prev, q)
				} else {
					poses[target] = q
				}
			}
		}
	}
	return poses
}

// ---------- 2D Affine Matrix + Full SVG Path Parser -> mygo/ui.Path ----------

type mat2D struct {
	a, b, c, d, e, f float64
}

func matIdentity() mat2D { return mat2D{a: 1, d: 1} }

func matMul(m1, m2 mat2D) mat2D {
	return mat2D{
		a: m1.a*m2.a + m1.c*m2.b,
		b: m1.b*m2.a + m1.d*m2.b,
		c: m1.a*m2.c + m1.c*m2.d,
		d: m1.b*m2.c + m1.d*m2.d,
		e: m1.a*m2.e + m1.c*m2.f + m1.e,
		f: m1.b*m2.e + m1.d*m2.f + m1.f,
	}
}

func matTranslate(tx, ty float64) mat2D { return mat2D{a: 1, d: 1, e: tx, f: ty} }
func matScale(sx, sy float64) mat2D     { return mat2D{a: sx, d: sy} }
func matRotateDeg(deg float64) mat2D {
	rad := deg * math.Pi / 180.0
	co, si := math.Cos(rad), math.Sin(rad)
	return mat2D{a: co, b: si, c: -si, d: co}
}

func (m mat2D) apply(x, y float64) (float32, float32) {
	return float32(m.a*x + m.c*y + m.e), float32(m.b*x + m.d*y + m.f)
}

func (m mat2D) hasNaN() bool {
	return math.IsNaN(m.a) || math.IsNaN(m.b) || math.IsNaN(m.c) || math.IsNaN(m.d) || math.IsNaN(m.e) || math.IsNaN(m.f) ||
		math.IsInf(m.a, 0) || math.IsInf(m.b, 0) || math.IsInf(m.c, 0) || math.IsInf(m.d, 0) || math.IsInf(m.e, 0) || math.IsInf(m.f, 0)
}

func poseToMatrix(r ui.Rect, p kubaiPose) (mat2D, float64) {
	scale := math.Min(float64(r.W), float64(r.H)) / 24.0
	dx := float64(r.X) + (float64(r.W)-24.0*scale)*0.5
	dy := float64(r.Y) + (float64(r.H)-24.0*scale)*0.5
	mVB := matMul(matTranslate(dx, dy), matScale(scale, scale))

	sx := p.S * p.SX
	sy := p.S * p.SY
	mPose := matTranslate(p.X+p.OX, p.Y+p.OY)
	if math.Abs(p.R) > 1e-6 {
		mPose = matMul(mPose, matRotateDeg(p.R))
	}
	if math.Abs(sx-1) > 1e-6 || math.Abs(sy-1) > 1e-6 {
		mPose = matMul(mPose, matScale(sx, sy))
	}
	mPose = matMul(mPose, matTranslate(-p.OX, -p.OY))
	return matMul(mVB, mPose), scale
}

// buildSVGPath parses a full SVG path string (M/m/L/l/H/h/V/v/C/c/S/s/Q/q/T/t/A/a/Z/z)
// and emits a transformed mygo/ui.Path with rounded caps & joins.
func buildSVGPath(d string, m mat2D) (*ui.Path, error) {
	p := (&ui.Path{}).Cap(ui.RoundCap).Join(ui.RoundJoin)
	sc := &svgScanner{s: d}

	var (
		cmd          byte
		cx, cy       float64
		sx, sy       float64
		lastCtrlX    float64
		lastCtrlY    float64
		lastCmd      byte
		hasMove      bool
	)

	for {
		sc.skipWS()
		if sc.eof() {
			break
		}
		if b := sc.peek(); isSVGCommand(b) {
			cmd = b
			sc.pos++
		} else if cmd == 0 {
			return nil, fmt.Errorf("svg path missing initial command near %q", d[sc.pos:])
		}

		rel := cmd >= 'a' && cmd <= 'z'
		upper := cmd
		if rel {
			upper = cmd - ('a' - 'A')
		}

		switch upper {
		case 'M':
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel && hasMove {
				x += cx
				y += cy
			}
			cx, cy = x, y
			sx, sy = x, y
			hasMove = true
			tx, ty := m.apply(cx, cy)
			p.MoveTo(tx, ty)
			lastCmd = upper
			// Subsequent coordinate pairs after M/m are implicit L/l.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}

		case 'L':
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				x += cx
				y += cy
			}
			cx, cy = x, y
			tx, ty := m.apply(cx, cy)
			p.LineTo(tx, ty)
			lastCmd = upper

		case 'H':
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				x += cx
			}
			cx = x
			tx, ty := m.apply(cx, cy)
			p.LineTo(tx, ty)
			lastCmd = upper

		case 'V':
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				y += cy
			}
			cy = y
			tx, ty := m.apply(cx, cy)
			p.LineTo(tx, ty)
			lastCmd = upper

		case 'C':
			x1, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y1, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x2, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y2, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				x1 += cx
				y1 += cy
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			c1x, c1y := m.apply(x1, y1)
			c2x, c2y := m.apply(x2, y2)
			tx, ty := m.apply(x, y)
			p.CubeTo(c1x, c1y, c2x, c2y, tx, ty)
			lastCtrlX, lastCtrlY = x2, y2
			cx, cy = x, y
			lastCmd = upper

		case 'S':
			x2, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y2, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x1, y1 := cx, cy
			if lastCmd == 'C' || lastCmd == 'S' {
				x1 = 2*cx - lastCtrlX
				y1 = 2*cy - lastCtrlY
			}
			if rel {
				x2 += cx
				y2 += cy
				x += cx
				y += cy
			}
			c1x, c1y := m.apply(x1, y1)
			c2x, c2y := m.apply(x2, y2)
			tx, ty := m.apply(x, y)
			p.CubeTo(c1x, c1y, c2x, c2y, tx, ty)
			lastCtrlX, lastCtrlY = x2, y2
			cx, cy = x, y
			lastCmd = upper

		case 'Q':
			x1, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y1, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				x1 += cx
				y1 += cy
				x += cx
				y += cy
			}
			qx, qy := m.apply(x1, y1)
			tx, ty := m.apply(x, y)
			p.QuadTo(qx, qy, tx, ty)
			lastCtrlX, lastCtrlY = x1, y1
			cx, cy = x, y
			lastCmd = upper

		case 'T':
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			x1, y1 := cx, cy
			if lastCmd == 'Q' || lastCmd == 'T' {
				x1 = 2*cx - lastCtrlX
				y1 = 2*cy - lastCtrlY
			}
			if rel {
				x += cx
				y += cy
			}
			qx, qy := m.apply(x1, y1)
			tx, ty := m.apply(x, y)
			p.QuadTo(qx, qy, tx, ty)
			lastCtrlX, lastCtrlY = x1, y1
			cx, cy = x, y
			lastCmd = upper

		case 'A':
			rx, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			ry, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			xRot, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			largeArc, err := sc.nextFlag()
			if err != nil {
				return nil, err
			}
			sweep, err := sc.nextFlag()
			if err != nil {
				return nil, err
			}
			x, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			y, err := sc.nextFloat()
			if err != nil {
				return nil, err
			}
			if rel {
				x += cx
				y += cy
			}
			emitSVGArc(p, m, cx, cy, rx, ry, xRot, largeArc, sweep, x, y)
			cx, cy = x, y
			lastCmd = upper

		case 'Z':
			p.Close()
			cx, cy = sx, sy
			lastCmd = upper
			cmd = 0

		default:
			return nil, fmt.Errorf("unsupported svg command %q", cmd)
		}
	}
	return p, nil
}

// emitSVGArc converts an SVG elliptical arc (W3C SVG 1.1 F.6.5/F.6.6) into cubic Bézier curves.
func emitSVGArc(p *ui.Path, m mat2D, x1, y1, rx, ry, phiDeg float64, largeArc, sweep bool, x2, y2 float64) {
	if math.Hypot(x2-x1, y2-y1) < 1e-9 {
		return
	}
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	if rx < 1e-9 || ry < 1e-9 {
		tx, ty := m.apply(x2, y2)
		p.LineTo(tx, ty)
		return
	}

	phi := phiDeg * math.Pi / 180.0
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)

	dx2 := (x1 - x2) * 0.5
	dy2 := (y1 - y2) * 0.5
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	rxSq := rx * rx
	rySq := ry * ry
	x1pSq := x1p * x1p
	y1pSq := y1p * y1p

	// Ensure radii are large enough.
	lambda := x1pSq/rxSq + y1pSq/rySq
	if lambda > 1 {
		scale := math.Sqrt(lambda)
		rx *= scale
		ry *= scale
		rxSq = rx * rx
		rySq = ry * ry
	}

	num := math.Max(0, rxSq*rySq-rxSq*y1pSq-rySq*x1pSq)
	den := rxSq*y1pSq + rySq*x1pSq
	coef := 0.0
	if den > 1e-12 {
		coef = math.Sqrt(num / den)
	}
	if largeArc == sweep {
		coef = -coef
	}
	cxp := coef * (rx * y1p / ry)
	cyp := coef * -(ry * x1p / rx)

	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)*0.5
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)*0.5

	vecAngle := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		lenProd := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		if lenProd < 1e-12 {
			return 0
		}
		cosA := kubaiClamp(dot/lenProd, -1, 1)
		ang := math.Acos(cosA)
		if ux*vy-uy*vx < 0 {
			ang = -ang
		}
		return ang
	}

	ux := (x1p - cxp) / rx
	uy := (y1p - cyp) / ry
	vx := (-x1p - cxp) / rx
	vy := (-y1p - cyp) / ry

	theta1 := vecAngle(1, 0, ux, uy)
	dTheta := vecAngle(ux, uy, vx, vy)
	if !sweep && dTheta > 0 {
		dTheta -= kubaiTAU
	} else if sweep && dTheta < 0 {
		dTheta += kubaiTAU
	}

	segs := int(math.Ceil(math.Abs(dTheta) / (math.Pi / 2)))
	if segs < 1 {
		segs = 1
	}
	delta := dTheta / float64(segs)
	alpha := math.Sin(delta) * (math.Sqrt(4+3*math.Pow(math.Tan(delta/2), 2)) - 1) / 3

	arcPt := func(th float64) (float64, float64) {
		ct, st := math.Cos(th), math.Sin(th)
		return cx + cosPhi*rx*ct - sinPhi*ry*st, cy + sinPhi*rx*ct + cosPhi*ry*st
	}
	arcDeriv := func(th float64) (float64, float64) {
		ct, st := math.Cos(th), math.Sin(th)
		return -cosPhi*rx*st - sinPhi*ry*ct, -sinPhi*rx*st + cosPhi*ry*ct
	}

	t := theta1
	px1, py1 := arcPt(t)
	d1x, d1y := arcDeriv(t)
	for i := 0; i < segs; i++ {
		tNext := t + delta
		px2, py2 := arcPt(tNext)
		d2x, d2y := arcDeriv(tNext)
		c1x, c1y := m.apply(px1+alpha*d1x, py1+alpha*d1y)
		c2x, c2y := m.apply(px2-alpha*d2x, py2-alpha*d2y)
		ex, ey := m.apply(px2, py2)
		p.CubeTo(c1x, c1y, c2x, c2y, ex, ey)
		t = tNext
		px1, py1 = px2, py2
		d1x, d1y = d2x, d2y
	}
}

type svgScanner struct {
	s   string
	pos int
}

func (sc *svgScanner) eof() bool { return sc.pos >= len(sc.s) }
func (sc *svgScanner) peek() byte {
	if sc.eof() {
		return 0
	}
	return sc.s[sc.pos]
}

func (sc *svgScanner) skipWS() {
	for sc.pos < len(sc.s) {
		b := sc.s[sc.pos]
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == ',' {
			sc.pos++
			continue
		}
		break
	}
}

func isSVGCommand(b byte) bool {
	return strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", b) >= 0
}

func (sc *svgScanner) nextFlag() (bool, error) {
	sc.skipWS()
	if sc.eof() {
		return false, fmt.Errorf("unexpected EOF reading svg arc flag")
	}
	b := sc.s[sc.pos]
	if b == '0' {
		sc.pos++
		return false, nil
	}
	if b == '1' {
		sc.pos++
		return true, nil
	}
	return false, fmt.Errorf("invalid svg arc flag %q", b)
}

func (sc *svgScanner) nextFloat() (float64, error) {
	sc.skipWS()
	if sc.eof() {
		return 0, fmt.Errorf("unexpected EOF reading svg float")
	}
	start := sc.pos
	if sc.s[sc.pos] == '+' || sc.s[sc.pos] == '-' {
		sc.pos++
	}
	hasDot := false
	hasDigit := false
	for sc.pos < len(sc.s) {
		b := sc.s[sc.pos]
		if unicode.IsDigit(rune(b)) {
			hasDigit = true
			sc.pos++
		} else if b == '.' && !hasDot {
			hasDot = true
			sc.pos++
		} else {
			break
		}
	}
	if !hasDigit {
		return 0, fmt.Errorf("invalid svg number near %q", sc.s[start:])
	}
	if sc.pos < len(sc.s) && (sc.s[sc.pos] == 'e' || sc.s[sc.pos] == 'E') {
		sc.pos++
		if sc.pos < len(sc.s) && (sc.s[sc.pos] == '+' || sc.s[sc.pos] == '-') {
			sc.pos++
		}
		for sc.pos < len(sc.s) && unicode.IsDigit(rune(sc.s[sc.pos])) {
			sc.pos++
		}
	}
	return strconv.ParseFloat(sc.s[start:sc.pos], 64)
}

// ---------- 60fps On-Demand Hover Motion Manager ----------

type kubaiAnimState struct {
	iconName   string
	wasHovered bool
	active     bool
	startTime  time.Time
	spanMS     float64
	loops      bool
}

type kubaiAnimManager struct {
	mu           sync.Mutex
	states       map[string]*kubaiAnimState
	forcedFrames map[string]float64 // deterministic progress override for --verify-shots
	onStart      func()
}

func newKubaiAnimManager() *kubaiAnimManager {
	return &kubaiAnimManager{
		states:       make(map[string]*kubaiAnimState),
		forcedFrames: make(map[string]float64),
	}
}

func (m *kubaiAnimManager) setForcedProgress(slotID string, progress float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if progress < 0 {
		delete(m.forcedFrames, slotID)
		return
	}
	m.forcedFrames[slotID] = progress
}

func (m *kubaiAnimManager) clearForcedProgress() {
	m.mu.Lock()
	defer m.mu.Unlock()
	clear(m.forcedFrames)
}

// Progress updates hover state for slotID and returns current FX progress in [0, 1].
// Zero animations running => HasActive() returns false => 0 CPU idle redraws.
func (m *kubaiAnimManager) Progress(slotID, iconName string, hovered bool) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()

	if forced, ok := m.forcedFrames[slotID]; ok {
		return kubaiClamp(forced, 0, 1)
	}

	st, ok := m.states[slotID]
	if !ok {
		st = &kubaiAnimState{iconName: iconName}
		m.states[slotID] = st
	}
	if st.iconName != iconName {
		st.iconName = iconName
		st.active = false
	}

	now := time.Now()
	started := false
	if hovered && !st.wasHovered {
		if ic, exists := getKubaiIcon(iconName); exists {
			spanMS, loops := kubaiIconDurationMS(ic)
			st.spanMS = spanMS
			st.loops = loops
			st.startTime = now
			st.active = true
			started = true
		}
	}
	st.wasHovered = hovered
	if started && m.onStart != nil {
		m.onStart()
	}

	if !st.active || st.spanMS <= 0 {
		return 0
	}

	elapsedMS := float64(now.Sub(st.startTime).Microseconds()) / 1000.0
	if st.loops {
		if !hovered {
			cycles := math.Ceil(math.Max(elapsedMS, 1) / st.spanMS)
			if elapsedMS >= cycles*st.spanMS-16 {
				st.active = false
				return 0
			}
		}
		return math.Mod(elapsedMS, st.spanMS) / st.spanMS
	}
	if elapsedMS >= st.spanMS {
		st.active = false
		return 0
	}
	return kubaiClamp(elapsedMS/st.spanMS, 0, 1)
}

func (m *kubaiAnimManager) HasActive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for _, st := range m.states {
		if !st.active {
			continue
		}
		if st.loops {
			return true
		}
		elapsedMS := float64(now.Sub(st.startTime).Microseconds()) / 1000.0
		if elapsedMS < st.spanMS {
			return true
		}
		st.active = false
	}
	return false
}

// ---------- Drawing Entrypoint ----------

// colKubaiTintFill is the subtle Mist Lilac duotone fill applied to `tint: true` parts
// when hovered or active (never on white-on-CTA buttons).
var colKubaiTintFill = ui.RGBA(207, 194, 234, 0.28)

// drawKubaiIcon renders an official Kubai Icons glyph inside r at 24x24 viewBox scale,
// with optional duotone tint fill and real-time FX motion progress in [0, 1].
func drawKubaiIcon(p *ui.Painter, iconName string, r ui.Rect, col ui.Color, progress float64, showTint bool) {
	ic, ok := getKubaiIcon(iconName)
	if !ok {
		return
	}
	poses := sampleKubaiFX(ic, progress)
	allPose, hasAll := poses["all"]

	partPaths := make(map[string]*ui.Path, len(ic.Parts))
	for _, part := range ic.Parts {
		pose := restKubaiPose()
		if hasAll {
			pose = mergeKubaiPose(pose, allPose)
		}
		if pp, ok := poses[part.Key]; ok {
			pose = mergeKubaiPose(pose, pp)
		}
		alpha := kubaiClamp(pose.Alpha, 0, 1)
		if alpha <= 0.005 {
			continue
		}
		m, scale := poseToMatrix(r, pose)
		if m.hasNaN() {
			continue
		}
		path, err := buildSVGPath(part.D, m)
		if err != nil {
			continue
		}
		partPaths[part.Key] = path

		sw := float32(2.0 * scale)
		if sw < 1.05 {
			sw = 1.05
		}
		fg := col.Alpha((float32(col.A) / 255.0) * float32(alpha))

		drawPart := func() {
			if part.Tint && showTint && part.K == "shell" {
				tintCol := colKubaiTintFill.Alpha((float32(colKubaiTintFill.A) / 255.0) * float32(alpha))
				p.FillPath(path, tintCol)
			}
			if part.K == "solid" {
				p.FillPath(path, fg)
				return
			}
			if pose.HasTrim {
				if pose.Trim <= 0.01 {
					return
				}
				path.Trim(0, float32(kubaiClamp(pose.Trim, 0, 1)))
			}
			p.StrokePath(path, sw, fg)
		}

		if len(part.Clip) > 0 && len(part.Clip[0]) > 0 {
			if clipPath, ok := partPaths[part.Clip[0][0]]; ok && clipPath != nil {
				p.ClipPath(clipPath, drawPart)
				continue
			}
		}
		drawPart()
	}
}

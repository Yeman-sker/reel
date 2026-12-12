package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Kage fragment shader for the Atelier Pond cotton-paper watercolor backdrop:
// warm cotton paper (#F6F5EF -> #F1F0E8) + upper-left watercolor sky-teal (#DDF0F6)
// and lower-right tender lotus-leaf green (#EEF4D8) washes + fine watercolor paper micro-grain.
const pondBackdropShaderSrc = `package main

var GrainStrength float

func hash12(p vec2) float {
	h := dot(p, vec2(127.1, 311.7))
	return fract(sin(h) * 43758.5453123)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	uv := pos / max(sz, vec2(1, 1))

	// Warm cotton paper base (#F6F5EF -> #F1F0E8)
	topPaper := vec3(0.965, 0.961, 0.937)
	botPaper := vec3(0.945, 0.941, 0.910)
	col := mix(topPaper, botPaper, clamp(uv.y*0.82 + uv.x*0.18, 0.0, 1.0))

	// Upper-left watercolor sky-teal wash (#DDF0F6)
	dTeal := length((uv - vec2(0.14, 0.14)) * vec2(1.05, 1.15))
	teal := exp(-dTeal * dTeal * 2.3) * 0.56
	col = mix(col, vec3(0.867, 0.941, 0.965), clamp(teal, 0.0, 0.58))

	// Secondary soft morning-dew sky glow near upper-right edge
	dDew := length((uv - vec2(0.88, 0.18)) * vec2(1.2, 1.1))
	dew := exp(-dDew * dDew * 2.9) * 0.28
	col = mix(col, vec3(0.914, 0.957, 0.969), clamp(dew, 0.0, 0.30))

	// Lower-right tender lotus-leaf green wash (#EEF4D8)
	dLotus := length((uv - vec2(0.86, 0.86)) * vec2(1.05, 1.1))
	lotus := exp(-dLotus * dLotus * 2.4) * 0.54
	col = mix(col, vec3(0.933, 0.957, 0.847), clamp(lotus, 0.0, 0.56))

	// Subtle warm paper breath near lower-left
	dWarm := length((uv - vec2(0.12, 0.88)) * vec2(1.25, 1.1))
	warm := exp(-dWarm * dWarm * 3.0) * 0.24
	col = mix(col, vec3(0.933, 0.957, 0.847), clamp(warm, 0.0, 0.26))

	// Fine watercolor cotton-paper micro-grain
	g1 := hash12(floor(pos)) - 0.5
	g2 := hash12(floor(pos) + vec2(37.0, 17.0)) - 0.5
	grain := (g1 + g2) * GrainStrength
	col = clamp(col + vec3(grain), vec3(0), vec3(1))

	return vec4(col, 1.0)
}
`

var (
	pondShaderOnce sync.Once
	pondShader     *shader.Shader
)

func getPondShader() *shader.Shader {
	pondShaderOnce.Do(func() {
		pondShader = shader.MustCompile(pondBackdropShaderSrc)
	})
	return pondShader
}

func drawPondBackdrop(p *ui.Painter, r ui.Rect) {
	getPondShader().Draw(p, r, shader.Options{
		Uniforms: map[string]any{
			"GrainStrength": float32(0.018),
		},
	})
}

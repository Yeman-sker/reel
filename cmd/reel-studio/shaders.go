package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Kage fragment shader for the Luminous Pearl Liquid Glass workspace backdrop:
// warm pearl base (#F5F5F7 -> #EFF0F6) + soft champagne-gold (#F4E6CE) and
// morning-mist lavender (#E8E6F5) atmospheric corner washes + fine etched-glass micro-grain.
const pearlBackdropShaderSrc = `package main

var GrainStrength float

func hash12(p vec2) float {
	h := dot(p, vec2(127.1, 311.7))
	return fract(sin(h) * 43758.5453123)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	uv := pos / max(sz, vec2(1, 1))

	// Luminous pearl vertical & diagonal base
	topPearl := vec3(0.968, 0.967, 0.976)
	botPearl := vec3(0.938, 0.942, 0.962)
	col := mix(topPearl, botPearl, clamp(uv.y*0.85 + uv.x*0.15, 0.0, 1.0))

	// Warm champagne-gold atmospheric wash (upper-center / right)
	dChamp := length((uv - vec2(0.56, 0.14)) * vec2(1.05, 1.25))
	champ := exp(-dChamp * dChamp * 2.4) * 0.42
	col = mix(col, vec3(0.965, 0.910, 0.818), clamp(champ, 0.0, 0.48))

	// Secondary soft golden warmth near lower-left
	dWarm2 := length((uv - vec2(0.14, 0.88)) * vec2(1.2, 1.1))
	warm2 := exp(-dWarm2 * dWarm2 * 3.0) * 0.24
	col = mix(col, vec3(0.958, 0.908, 0.824), clamp(warm2, 0.0, 0.28))

	// Morning-mist lavender wash (right edge & lower-right)
	dLav := length((uv - vec2(0.92, 0.72)) * vec2(1.15, 0.95))
	lav := exp(-dLav * dLav * 2.5) * 0.44
	col = mix(col, vec3(0.896, 0.894, 0.968), clamp(lav, 0.0, 0.48))

	// Subtle cool mist in upper-left corner
	dMist := length((uv - vec2(0.06, 0.08)) * vec2(1.3, 1.2))
	mist := exp(-dMist * dMist * 3.2) * 0.22
	col = mix(col, vec3(0.918, 0.926, 0.972), clamp(mist, 0.0, 0.26))

	// Fine frosted micro-grain (subtle etched-glass tactile finish, zero blotchiness)
	g1 := hash12(floor(pos)) - 0.5
	g2 := hash12(floor(pos) + vec2(37.0, 17.0)) - 0.5
	grain := (g1 + g2) * GrainStrength
	col = clamp(col + vec3(grain), vec3(0), vec3(1))

	return vec4(col, 1.0)
}
`

var (
	pearlShaderOnce sync.Once
	pearlShader     *shader.Shader
)

func getPearlShader() *shader.Shader {
	pearlShaderOnce.Do(func() {
		pearlShader = shader.MustCompile(pearlBackdropShaderSrc)
	})
	return pearlShader
}

func drawPearlBackdrop(p *ui.Painter, r ui.Rect) {
	getPearlShader().Draw(p, r, shader.Options{
		Uniforms: map[string]any{
			"GrainStrength": float32(0.017),
		},
	})
}

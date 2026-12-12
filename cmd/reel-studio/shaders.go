package main

import (
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// Kage fragment shader for the Luminous Pearl × Iris Liquid Glass workspace backdrop:
// cool pearl base (#F8F7FB -> #F1EFF7) + subtle lavender mist (#EAE4F7) & lilac haze (#F3EFFA)
// atmospheric corner washes + fine etched-glass micro-grain.
const pearlBackdropShaderSrc = `package main

var GrainStrength float

func hash12(p vec2) float {
	h := dot(p, vec2(127.1, 311.7))
	return fract(sin(h) * 43758.5453123)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	uv := pos / max(sz, vec2(1, 1))

	// Luminous pearl base with a whisper of cool lilac-white
	topPearl := vec3(0.974, 0.970, 0.986)
	botPearl := vec3(0.946, 0.942, 0.968)
	col := mix(topPearl, botPearl, clamp(uv.y*0.82 + uv.x*0.18, 0.0, 1.0))

	// Primary lavender-mist atmospheric wash (#EAE4F7) in upper-right & lower-right
	dLav1 := length((uv - vec2(0.88, 0.16)) * vec2(1.05, 1.2))
	lav1 := exp(-dLav1 * dLav1 * 2.3) * 0.50
	col = mix(col, vec3(0.918, 0.894, 0.969), clamp(lav1, 0.0, 0.52))

	// Secondary soft lavender mist (#EAE4F7) in lower-left corner
	dLav2 := length((uv - vec2(0.12, 0.88)) * vec2(1.15, 1.05))
	lav2 := exp(-dLav2 * dLav2 * 2.7) * 0.42
	col = mix(col, vec3(0.918, 0.894, 0.969), clamp(lav2, 0.0, 0.44))

	// Tier-1 mist lilac (#F3EFFA) airy halo behind center-upper canvas
	dLilac := length((uv - vec2(0.46, 0.12)) * vec2(1.1, 1.3))
	lilac := exp(-dLilac * dLilac * 2.6) * 0.34
	col = mix(col, vec3(0.953, 0.937, 0.980), clamp(lilac, 0.0, 0.36))

	// Subtle cool iris veil near lower-right dock edge
	dIris := length((uv - vec2(0.92, 0.84)) * vec2(1.2, 1.0))
	iris := exp(-dIris * dIris * 2.8) * 0.32
	col = mix(col, vec3(0.896, 0.874, 0.958), clamp(iris, 0.0, 0.34))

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

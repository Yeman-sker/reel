package eval

import (
	"sync"

	"github.com/egoist/mygo/ui/shader"
)

// Kage fragment shader for the procedural stage background:
// vertical editorial gradient + off-center atmospheric radial glow +
// subtle organic paper grain + soft cinematic vignette.
const stageShaderSrc = `package main

var BgTop vec4
var BgBottom vec4
var GlowColor vec4
var GlowSecondary vec4
var Params vec4 // x: glowStrength, y: grainStrength, z: vignette, w: unused

func hash12(p vec2) float {
	h := dot(p, vec2(127.1, 311.7))
	return fract(sin(h) * 43758.5453123)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	uv := pos / max(sz, vec2(1, 1))

	// Base vertical gradient
	col := mix(BgTop.rgb, BgBottom.rgb, clamp(uv.y, 0.0, 1.0))

	// Soft upper-left atmospheric radial glow (glacier blue / studio cyan)
	gDist := length((uv - vec2(0.24, 0.16)) * vec2(1.35, 1.0))
	glow := exp(-gDist * gDist * 2.6) * Params.x
	col = mix(col, GlowColor.rgb, clamp(glow, 0.0, 0.65))

	// Secondary subtle bottom-right warmth/depth (e.g., tender lotus-leaf green in pond-paper)
	gDist2 := length((uv - vec2(0.82, 0.88)) * vec2(1.2, 1.0))
	glow2 := exp(-gDist2 * gDist2 * 2.8) * (Params.x * 0.65)
	col = mix(col, GlowSecondary.rgb, clamp(glow2, 0.0, 0.48))

	// Subtle organic paper grain
	n := (hash12(floor(pos)) - 0.5) * 2.0 * Params.y
	col = clamp(col + vec3(n), vec3(0), vec3(1))

	// Soft radial vignette
	vc := uv - vec2(0.5, 0.5)
	vig := 1.0 - dot(vc, vc) * Params.z * 1.4
	col = col * clamp(vig, 0.65, 1.0)

	return vec4(col, 1.0)
}
`

// Kage fragment shader for the spotlight focus aperture:
// smoothly dims everything outside FocusBox (xy: center, zw: half-size) with a
// rounded-rectangle SDF feather so the viewer locks onto the highlighted UI.
const spotlightShaderSrc = `package main

var FocusBox vec4   // x: centerX, y: centerY, z: halfW, w: halfH (in DIPs)
var SpotParams vec4 // x: radius, y: feather, z: dimOpacity, w: unused

func sdRoundedBox(p vec2, b vec2, r float) float {
	q := abs(p) - b + vec2(r, r)
	return min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0, 0.0))) - r
}

func Fragment(dst vec4, pos vec2) vec4 {
	d := sdRoundedBox(pos - FocusBox.xy, FocusBox.zw, SpotParams.x)
	outside := smoothstep(0.0, SpotParams.y, d)
	a := clamp(outside * SpotParams.z, 0.0, 0.85)
	// Premultiplied dark ink tint
	return vec4(0.03*a, 0.04*a, 0.06*a, a)
}
`

// Kage fragment shader for rounded-corner SDF window compositing with border
// and subtle inner top glass highlight.
const windowFrameShaderSrc = `package main

var FrameParams vec4 // x: radius, y: borderWidth, z: unused, w: unused
var BorderColor vec4 // straight RGBA

func sdRoundedBox(p vec2, b vec2, r float) float {
	q := abs(p) - b + vec2(r, r)
	return min(max(q.x, q.y), 0.0) + length(max(q, vec2(0.0, 0.0))) - r
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	half := sz * 0.5
	d := sdRoundedBox(pos - half, half, FrameParams.x)
	alpha := 1.0 - smoothstep(-0.75, 0.75, d)
	if alpha <= 0.001 {
		return vec4(0, 0, 0, 0)
	}

	uv := clamp(pos / max(sz, vec2(1, 1)), vec2(0), vec2(1))
	imgSz := image0Size()
	tex := image0Sample(uv * imgSz)

	// Crisp hairline border inside edge
	bw := FrameParams.y
	borderMask := smoothstep(-bw-0.75, -bw+0.5, d) * alpha
	rgb := mix(tex.rgb, BorderColor.rgb, borderMask * BorderColor.a)

	return vec4(rgb * alpha, alpha)
}
`

var (
	shadersOnce       sync.Once
	stageShader       *shader.Shader
	spotlightShader   *shader.Shader
	windowFrameShader *shader.Shader
	shaderInitErr     error
)

func initShaders() error {
	shadersOnce.Do(func() {
		var err error
		if stageShader, err = shader.Compile(stageShaderSrc); err != nil {
			shaderInitErr = err
			return
		}
		if spotlightShader, err = shader.Compile(spotlightShaderSrc); err != nil {
			shaderInitErr = err
			return
		}
		if windowFrameShader, err = shader.Compile(windowFrameShaderSrc); err != nil {
			shaderInitErr = err
			return
		}
	})
	return shaderInitErr
}

package audio

import (
	"math"
	"sync"
)

// BuiltinClickSFX is the virtual audio track URI for Reel's zero-dependency
// synthesized 18ms damped mechanical micro-click sound effect.
const BuiltinClickSFX = "builtin://click-sfx"

var (
	clickSFXOnce sync.Once
	clickSFXBuf  []float32
)

// SynthesizeClickSFX generates a crisp, tactile ~18ms stereo 48kHz float32 micro-click:
//   - 1.5ms short high-frequency transient click impulse
//   - 1800Hz -> 650Hz rapid exponentially-damped woody/micro-switch resonance
//   - Softly normalized to -10 dBFS (~0.316 peak) so it feels refined and never harsh.
func SynthesizeClickSFX() []float32 {
	clickSFXOnce.Do(func() {
		const durSec = 0.018 // 18ms
		nFrames := int(math.Round(durSec * SampleRate))
		if nFrames < 64 {
			nFrames = 64
		}
		mono := make([]float64, nFrames)

		var phase float64
		var maxAbs float64
		for i := 0; i < nFrames; i++ {
			t := float64(i) / SampleRate

			// 1. 1.5ms crisp transient impulse (filtered high-frequency snap)
			var impulse float64
			if t < 0.0015 {
				u := t / 0.0015
				env := math.Sin(u*math.Pi) * math.Exp(-t/0.00055)
				impulse = env * (0.65*math.Sin(2*math.Pi*4200*t) + 0.35*math.Sin(2*math.Pi*6800*t))
			}

			// 2. 1800Hz -> 650Hz damped tactile body resonance
			freq := 650.0 + 1150.0*math.Exp(-t/0.0032)
			phase += 2.0 * math.Pi * freq / SampleRate
			bodyEnv := math.Exp(-t / 0.0042)
			// Micro fade-in (0.25ms) & fade-out (2.5ms) to eliminate DC pop
			if t < 0.00025 {
				bodyEnv *= t / 0.00025
			}
			if rem := durSec - t; rem < 0.0025 {
				bodyEnv *= math.Max(rem/0.0025, 0)
			}
			body := bodyEnv * (0.78*math.Sin(phase) + 0.22*math.Sin(phase*1.92))

			s := impulse*0.55 + body*0.85
			mono[i] = s
			if a := math.Abs(s); a > maxAbs {
				maxAbs = a
			}
		}

		// Normalize softly to -10 dBFS (~0.3162)
		targetPeak := math.Pow(10.0, -10.0/20.0)
		scale := 1.0
		if maxAbs > 1e-9 {
			scale = targetPeak / maxAbs
		}

		stereo := make([]float32, nFrames*Channels)
		for i := 0; i < nFrames; i++ {
			v := float32(mono[i] * scale)
			stereo[i*2] = v
			stereo[i*2+1] = v
		}
		clickSFXBuf = stereo
	})

	out := make([]float32, len(clickSFXBuf))
	copy(out, clickSFXBuf)
	return out
}

package audio

import (
	"math"
	"testing"
)

func TestSynthesizeClickSFX(t *testing.T) {
	pcm := SynthesizeClickSFX()
	wantFrames := int(math.Round(0.018 * SampleRate))
	if len(pcm) != wantFrames*Channels {
		t.Fatalf("got %d interleaved samples, want %d", len(pcm), wantFrames*Channels)
	}

	var maxAbs float64
	for i, v := range pcm {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			t.Fatalf("sample[%d] is NaN/Inf: %v", i, v)
		}
		if a := math.Abs(float64(v)); a > maxAbs {
			maxAbs = a
		}
	}
	// Peak should be softly normalized near -10 dBFS (~0.3162)
	if maxAbs < 0.25 || maxAbs > 0.35 {
		t.Fatalf("unexpected click SFX peak amplitude %.4f (want ~0.316)", maxAbs)
	}
	// Verify stereo symmetry
	for i := 0; i < len(pcm); i += 2 {
		if pcm[i] != pcm[i+1] {
			t.Fatalf("expected symmetric stereo at frame %d: L=%v R=%v", i/2, pcm[i], pcm[i+1])
		}
	}
}

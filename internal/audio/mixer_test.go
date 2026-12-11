package audio

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func synthSine(freqHz float64, amp float32, frames int) []float32 {
	out := make([]float32, frames*Channels)
	for i := 0; i < frames; i++ {
		s := amp * float32(math.Sin(2*math.Pi*freqHz*float64(i)/SampleRate))
		out[i*Channels] = s
		out[i*Channels+1] = s
	}
	return out
}

func rmsRange(samples []float32, startFrame, endFrame int) float64 {
	var sum float64
	count := 0
	for f := startFrame; f < endFrame; f++ {
		v := float64(samples[f*Channels])
		sum += v * v
		count++
	}
	if count == 0 {
		return 0
	}
	return math.Sqrt(sum / float64(count))
}

func TestMixMultiTrackDuckingFadeAndLimiter(t *testing.T) {
	totalFrames := SampleRate * 3 // 3 seconds

	bgm := Track{
		ID:             "bgm",
		Role:           RoleBGM,
		Samples:        synthSine(220, 0.5, totalFrames),
		StartSample:    0,
		GainDB:         0,
		FadeInSamples:  MsToSamples(200),
		FadeOutSamples: MsToSamples(200),
	}

	// Voiceover active from 1.0s to 2.0s
	vo := Track{
		ID:          "vo",
		Role:        RoleVoiceover,
		Samples:     synthSine(440, 0.4, SampleRate),
		StartSample: SampleRate,
		GainDB:      0,
	}

	// Loud SFX spike at 2.5s to exercise soft limiter
	sfx := Track{
		ID:          "sfx",
		Role:        RoleSFX,
		Samples:     synthSine(880, 1.8, MsToSamples(200)),
		StartSample: MsToSamples(2500),
		GainDB:      6.0,
	}

	cfg := DefaultMixConfig(totalFrames)
	cfg.MasterGainDB = 0
	cfg.DuckDB = -12.0

	mixed := Mix([]Track{bgm, vo, sfx}, cfg)
	if len(mixed) != totalFrames*Channels {
		t.Fatalf("got %d samples, want %d", len(mixed), totalFrames*Channels)
	}

	// 1. Verify fade-in starts silent
	if math.Abs(float64(mixed[0])) > 1e-5 {
		t.Fatalf("expected fade-in start ~0, got %v", mixed[0])
	}

	// 2. Verify zero NaN/Inf and soft limiter bounds [-1, 1]
	for i, s := range mixed {
		if math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) {
			t.Fatalf("sample[%d] is NaN/Inf", i)
		}
		if s < -1.0 || s > 1.0 {
			t.Fatalf("sample[%d] = %v exceeds [-1, 1]", i, s)
		}
	}

	// 3. Verify BGM alone ducks during voiceover window (test by mixing bgm + silent-in-output check:
	// compare bgm-only mix with vo-envelope by setting vo GainDB = -80? No, vo needs to trigger threshold,
	// so measure bgm+vo minus vo directly!)
	bgmOnly := Mix([]Track{bgm}, cfg)
	bgmWithVO := Mix([]Track{bgm, vo}, cfg)
	voOnly := Mix([]Track{vo}, cfg)

	// Subtract voOnly from bgmWithVO in the middle of the VO window (1.3s..1.7s) to isolate ducked BGM
	residual := make([]float32, len(bgmWithVO))
	for i := range residual {
		residual[i] = bgmWithVO[i] - voOnly[i]
	}
	preRMS := rmsRange(residual, MsToSamples(400), MsToSamples(800))
	midRMS := rmsRange(residual, MsToSamples(1300), MsToSamples(1700))
	origMidRMS := rmsRange(bgmOnly, MsToSamples(1300), MsToSamples(1700))

	if midRMS >= preRMS*0.5 || midRMS >= origMidRMS*0.5 {
		t.Fatalf("expected BGM ducking (~-12dB = 0.25x): preRMS=%.4f midRMS=%.4f origMidRMS=%.4f", preRMS, midRMS, origMidRMS)
	}

	// 4. Verify WriteWAV produces valid non-empty RIFF WAVE file
	wavPath := filepath.Join(t.TempDir(), "mix.wav")
	if err := WriteWAV(wavPath, mixed); err != nil {
		t.Fatalf("WriteWAV failed: %v", err)
	}
	st, err := os.Stat(wavPath)
	if err != nil || st.Size() != int64(44+len(mixed)*2) {
		t.Fatalf("unexpected wav file stat: %v, err=%v", st, err)
	}
}

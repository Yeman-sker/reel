package audio

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
)

const (
	SampleRate = 48000
	Channels   = 2
)

type Role string

const (
	RoleBGM       Role = "bgm"
	RoleSFX       Role = "sfx"
	RoleVoiceover Role = "voiceover"
)

type Track struct {
	ID             string
	Role           Role
	Samples        []float32 // interleaved stereo 48kHz PCM
	StartSample    int       // frame offset (per channel)
	EndSample      int       // optional exclusive frame end (0 = natural track length)
	GainDB         float64
	FadeInSamples  int
	FadeOutSamples int
	Loop           bool
}

type MixConfig struct {
	TotalSamples  int // total output frames (per channel)
	MasterGainDB  float64
	DuckDB        float64 // attenuation applied to RoleBGM while RoleVoiceover is active (e.g. -12)
	DuckAttackMs  float64
	DuckReleaseMs float64
	DuckThreshold float32
}

func DefaultMixConfig(totalSamples int) MixConfig {
	return MixConfig{
		TotalSamples:  totalSamples,
		MasterGainDB:  -1.0,
		DuckDB:        -12.0,
		DuckAttackMs:  80,
		DuckReleaseMs: 280,
		DuckThreshold: 0.015,
	}
}

func MsToSamples(ms int64) int {
	if ms <= 0 {
		return 0
	}
	return int(math.Round(float64(ms) * SampleRate / 1000.0))
}

func DBToLinear(db float64) float32 {
	return float32(math.Pow(10.0, db/20.0))
}

// Mix renders multiple stereo 48kHz float32 tracks into a single interleaved stereo buffer
// with per-track gain, fade-in/fade-out, smooth BGM ducking under voiceover, and soft limiting.
func Mix(tracks []Track, cfg MixConfig) []float32 {
	if cfg.TotalSamples <= 0 {
		return nil
	}
	if cfg.DuckAttackMs <= 0 {
		cfg.DuckAttackMs = 80
	}
	if cfg.DuckReleaseMs <= 0 {
		cfg.DuckReleaseMs = 280
	}
	if cfg.DuckThreshold <= 0 {
		cfg.DuckThreshold = 0.015
	}
	if cfg.DuckDB == 0 {
		cfg.DuckDB = -12.0
	}

	out := make([]float32, cfg.TotalSamples*Channels)

	// 1. Build voiceover activity envelope in [0, 1]
	voEnv := buildVoiceoverEnvelope(tracks, cfg)
	duckLinear := DBToLinear(cfg.DuckDB)

	// 2. Sum tracks with fade, gain, looping, and BGM ducking
	for _, tr := range tracks {
		srcFrames := len(tr.Samples) / Channels
		if srcFrames <= 0 {
			continue
		}
		start := max(tr.StartSample, 0)
		end := tr.EndSample
		if end <= 0 || end > cfg.TotalSamples {
			if tr.Loop {
				end = cfg.TotalSamples
			} else {
				end = min(start+srcFrames, cfg.TotalSamples)
			}
		}
		if end <= start {
			continue
		}
		clipLen := end - start
		gain := DBToLinear(tr.GainDB)
		isBGM := tr.Role == "" || tr.Role == RoleBGM

		for i := 0; i < clipLen; i++ {
			dstFrame := start + i
			if dstFrame >= cfg.TotalSamples {
				break
			}
			srcFrame := i
			if tr.Loop {
				srcFrame = i % srcFrames
			} else if srcFrame >= srcFrames {
				break
			}

			env := float32(1.0)
			if tr.FadeInSamples > 0 && i < tr.FadeInSamples {
				env *= float32(i) / float32(tr.FadeInSamples)
			}
			rem := clipLen - 1 - i
			if tr.FadeOutSamples > 0 && rem < tr.FadeOutSamples {
				env *= float32(rem) / float32(tr.FadeOutSamples)
			}

			g := gain * env
			if isBGM && len(voEnv) > dstFrame {
				duck := 1.0 + (duckLinear-1.0)*voEnv[dstFrame]
				g *= duck
			}

			srcIdx := srcFrame * Channels
			dstIdx := dstFrame * Channels
			out[dstIdx] += tr.Samples[srcIdx] * g
			out[dstIdx+1] += tr.Samples[srcIdx+1] * g
		}
	}

	// 3. Master gain + soft limiter (prevents clipping & NaN/Inf)
	master := DBToLinear(cfg.MasterGainDB)
	for i, s := range out {
		v := s * master
		out[i] = softLimit(v)
	}
	return out
}

func buildVoiceoverEnvelope(tracks []Track, cfg MixConfig) []float32 {
	voPeak := make([]float32, cfg.TotalSamples)
	hasVO := false
	for _, tr := range tracks {
		if tr.Role != RoleVoiceover {
			continue
		}
		srcFrames := len(tr.Samples) / Channels
		if srcFrames <= 0 {
			continue
		}
		hasVO = true
		start := max(tr.StartSample, 0)
		end := tr.EndSample
		if end <= 0 || end > cfg.TotalSamples {
			end = min(start+srcFrames, cfg.TotalSamples)
		}
		gain := DBToLinear(tr.GainDB)
		for i := 0; i < end-start; i++ {
			if i >= srcFrames {
				break
			}
			l := float32(math.Abs(float64(tr.Samples[i*Channels] * gain)))
			r := float32(math.Abs(float64(tr.Samples[i*Channels+1] * gain)))
			p := l
			if r > p {
				p = r
			}
			if p > voPeak[start+i] {
				voPeak[start+i] = p
			}
		}
	}
	if !hasVO {
		return nil
	}

	env := make([]float32, cfg.TotalSamples)
	attackCoeff := float32(1.0 - math.Exp(-1.0/(cfg.DuckAttackMs*SampleRate/1000.0)))
	releaseCoeff := float32(1.0 - math.Exp(-1.0/(cfg.DuckReleaseMs*SampleRate/1000.0)))

	// Hold window (~120ms) so short syllables keep BGM smoothly ducked
	holdSamples := MsToSamples(120)
	holdCounter := 0
	var cur float32

	for i := 0; i < cfg.TotalSamples; i++ {
		active := voPeak[i] >= cfg.DuckThreshold
		if active {
			holdCounter = holdSamples
		}
		target := float32(0.0)
		if holdCounter > 0 {
			target = 1.0
			holdCounter--
		}
		if target > cur {
			cur += (target - cur) * attackCoeff
		} else {
			cur += (target - cur) * releaseCoeff
		}
		env[i] = cur
	}
	return env
}

// softLimit applies a smooth tanh knee above 0.88 so output stays strictly within [-1, 1].
func softLimit(x float32) float32 {
	if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
		return 0
	}
	const knee = 0.88
	ax := math.Abs(float64(x))
	if ax <= knee {
		return x
	}
	excess := (ax - knee) / (1.0 - knee)
	limited := knee + (1.0-knee)*math.Tanh(excess)
	if limited > 1.0 {
		limited = 1.0
	}
	if x < 0 {
		return float32(-limited)
	}
	return float32(limited)
}

// DecodeFileToPCM48k decodes any ffmpeg-supported audio file to stereo 48kHz float32 PCM.
func DecodeFileToPCM48k(ctx context.Context, path string) ([]float32, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-v", "error",
		"-i", path,
		"-f", "f32le",
		"-acodec", "pcm_f32le",
		"-ar", "48000",
		"-ac", "2",
		"-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("audio: decode %s: %w (%s)", path, err, strings.TrimSpace(stderr.String()))
	}
	n := len(out) / 4
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		bits := binary.LittleEndian.Uint32(out[i*4 : i*4+4])
		samples[i] = math.Float32frombits(bits)
	}
	return samples, nil
}

// WriteWAV writes interleaved stereo 48kHz float32 PCM as a standard 16-bit PCM WAV file.
func WriteWAV(path string, samples []float32) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("audio: create wav %s: %w", path, err)
	}
	defer f.Close()

	numSamples := len(samples)
	dataBytes := uint32(numSamples * 2)
	riffSize := uint32(36) + dataBytes

	var hdr [44]byte
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], riffSize)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16) // PCM chunk size
	binary.LittleEndian.PutUint16(hdr[20:22], 1)  // PCM format
	binary.LittleEndian.PutUint16(hdr[22:24], Channels)
	binary.LittleEndian.PutUint32(hdr[24:28], SampleRate)
	binary.LittleEndian.PutUint32(hdr[28:32], SampleRate*Channels*2) // byte rate
	binary.LittleEndian.PutUint16(hdr[32:34], Channels*2)            // block align
	binary.LittleEndian.PutUint16(hdr[34:36], 16)                    // bits per sample
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)

	if _, err := f.Write(hdr[:]); err != nil {
		return err
	}

	pcm := make([]byte, numSamples*2)
	for i, s := range samples {
		clamped := softLimit(s)
		v := int16(math.Round(float64(clamped) * 32767.0))
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], uint16(v))
	}
	if _, err := f.Write(pcm); err != nil {
		return err
	}
	return f.Close()
}

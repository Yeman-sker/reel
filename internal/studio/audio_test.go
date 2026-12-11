package studio

import (
	"math"
	"testing"

	"reel/internal/audio"
)

func TestAudioPreviewLifecycleAndIdempotency(t *testing.T) {
	ap := newPlatformAudioPreview()

	// Empty-audio tolerance (no crash or error)
	ap.PlayFrom(0)
	ap.Pause()
	if ap.HasAudio() {
		t.Fatal("expected HasAudio=false before loading PCM")
	}

	// Load 0.25s 48kHz stereo sine wave
	frames := audio.SampleRate / 4
	pcm := make([]float32, frames*audio.Channels)
	for i := 0; i < frames; i++ {
		v := float32(0.05 * math.Sin(2*math.Pi*440*float64(i)/audio.SampleRate))
		pcm[i*2] = v
		pcm[i*2+1] = v
	}
	ap.LoadPCM(pcm)
	if !ap.HasAudio() {
		t.Fatal("expected HasAudio=true after LoadPCM")
	}

	ap.SetMuted(true)
	if !ap.Muted() {
		t.Fatal("expected Muted=true")
	}
	ap.PlayFrom(1200)
	ap.Pause()
	ap.SetMuted(false)
	if ap.Muted() {
		t.Fatal("expected Muted=false")
	}

	// Idempotent Close
	if err := ap.Close(); err != nil {
		t.Fatalf("first Close failed: %v", err)
	}
	if err := ap.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	// Post-close calls must not panic
	ap.PlayFrom(0)
	ap.Pause()
}

func TestControllerMuteAndAudioSync(t *testing.T) {
	projPath := setupStudioFixture(t)
	ctrl, err := NewController(projPath)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.Close()

	if ctrl.Muted {
		t.Fatal("expected Muted=false initially")
	}
	if !ctrl.ToggleMute() || !ctrl.Muted {
		t.Fatal("expected ToggleMute -> true")
	}
	if ctrl.ToggleMute() || ctrl.Muted {
		t.Fatal("expected second ToggleMute -> false")
	}
	ctrl.TogglePlay()
	ctrl.Seek(10)
	ctrl.TogglePlay()
}

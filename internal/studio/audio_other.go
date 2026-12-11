//go:build !darwin

package studio

import "sync"

type AudioPreviewer interface {
	LoadPCM(interleaved []float32)
	PlayFrom(sampleOffset int)
	Pause()
	SetMuted(muted bool)
	Muted() bool
	HasAudio() bool
	Close() error
}

type noopAudioPreview struct {
	mu       sync.Mutex
	muted    bool
	hasAudio bool
}

func newPlatformAudioPreview() AudioPreviewer {
	return &noopAudioPreview{}
}

func (n *noopAudioPreview) LoadPCM(interleaved []float32) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.hasAudio = len(interleaved) > 0
}
func (n *noopAudioPreview) PlayFrom(_ int) {}
func (n *noopAudioPreview) Pause()         {}
func (n *noopAudioPreview) SetMuted(m bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.muted = m
}
func (n *noopAudioPreview) Muted() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.muted
}
func (n *noopAudioPreview) HasAudio() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.hasAudio
}
func (n *noopAudioPreview) Close() error { return nil }

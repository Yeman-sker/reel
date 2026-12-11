//go:build darwin

package studio

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework Foundation
extern void *reelAudioNew(void);
extern int reelAudioLoadPCM(void *h, const float *interleaved, int numFrames);
extern void reelAudioPlayFromFrame(void *h, int startFrame);
extern void reelAudioPause(void *h);
extern void reelAudioSetMuted(void *h, int muted);
extern void reelAudioClose(void *h);
*/
import "C"

import (
	"sync"
	"unsafe"

	"reel/internal/audio"
)

type AudioPreviewer interface {
	LoadPCM(interleaved []float32)
	PlayFrom(sampleOffset int)
	Pause()
	SetMuted(muted bool)
	Muted() bool
	HasAudio() bool
	Close() error
}

type darwinAudioPreview struct {
	mu       sync.Mutex
	handle   unsafe.Pointer
	hasAudio bool
	muted    bool
	closed   bool
}

func newPlatformAudioPreview() AudioPreviewer {
	return &darwinAudioPreview{
		handle: C.reelAudioNew(),
	}
}

func (a *darwinAudioPreview) LoadPCM(interleaved []float32) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.handle == nil {
		return
	}
	frames := len(interleaved) / audio.Channels
	if frames <= 0 {
		C.reelAudioLoadPCM(a.handle, nil, 0)
		a.hasAudio = false
		return
	}
	C.reelAudioLoadPCM(a.handle, (*C.float)(unsafe.Pointer(&interleaved[0])), C.int(frames))
	a.hasAudio = true
}

func (a *darwinAudioPreview) PlayFrom(sampleOffset int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.handle == nil || !a.hasAudio {
		return
	}
	if sampleOffset < 0 {
		sampleOffset = 0
	}
	C.reelAudioPlayFromFrame(a.handle, C.int(sampleOffset))
}

func (a *darwinAudioPreview) Pause() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.handle == nil {
		return
	}
	C.reelAudioPause(a.handle)
}

func (a *darwinAudioPreview) SetMuted(muted bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.muted = muted
	if a.closed || a.handle == nil {
		return
	}
	v := C.int(0)
	if muted {
		v = 1
	}
	C.reelAudioSetMuted(a.handle, v)
}

func (a *darwinAudioPreview) Muted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.muted
}

func (a *darwinAudioPreview) HasAudio() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hasAudio
}

func (a *darwinAudioPreview) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed && a.handle != nil {
		C.reelAudioClose(a.handle)
		a.handle = nil
		a.closed = true
	}
	a.hasAudio = false
	return nil
}

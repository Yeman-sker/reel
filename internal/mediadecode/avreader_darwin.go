//go:build darwin

package mediadecode

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework CoreGraphics -framework Foundation
#include <stdint.h>
#include <stdlib.h>

extern void *reelAVOpen(const char *path, int *outW, int *outH, int64_t *outDurMs, int *outFPSNum, int *outFPSDen, char *errBuf, int errBufLen);
extern int reelAVReadFrame(void *handle, int64_t targetMs, int randomAccess, uint8_t *dstRGBA, int dstSize, int *outW, int *outH, char *errBuf, int errBufLen);
extern void reelAVClose(void *handle);
*/
import "C"

import (
	"container/list"
	"context"
	"fmt"
	"image"
	"math"
	"sync"
	"unsafe"
)

type avReaderSource struct {
	handle       unsafe.Pointer
	mode         Mode
	width        int
	height       int
	durationMs   int64
	fps          float64
	maxCache     int
	lastFrameIdx int64
	lastImg      *image.RGBA
	mu           sync.Mutex
	closed       bool
	lruList      *list.List
	lruMap       map[int64]*list.Element
}

func openPlatformVideoSource(path string, opts Options) (FrameSource, error) {
	if src, err := openAVReaderSource(path, opts); err == nil {
		return src, nil
	}
	// Fallback to ffmpeg for codecs AVAssetReader does not natively decode (e.g. WebM/VP9).
	return openFFmpegVideoSource(path, opts)
}

func openAVReaderSource(path string, opts Options) (FrameSource, error) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	var w, h, fpsNum, fpsDen C.int
	var durMs C.int64_t
	var errBuf [512]C.char

	handle := C.reelAVOpen(cPath, &w, &h, &durMs, &fpsNum, &fpsDen, &errBuf[0], C.int(len(errBuf)))
	if handle == nil {
		return nil, fmt.Errorf("mediadecode: AVAssetReader open %s: %s", path, C.GoString(&errBuf[0]))
	}
	if int(w) <= 0 || int(h) <= 0 {
		C.reelAVClose(handle)
		return nil, fmt.Errorf("mediadecode: AVAssetReader invalid dimensions %dx%d", int(w), int(h))
	}

	fps := float64(fpsNum) / float64(max(int(fpsDen), 1))
	if opts.FPSNum > 0 && opts.FPSDen > 0 {
		fps = float64(opts.FPSNum) / float64(opts.FPSDen)
	}
	if fps <= 0 {
		fps = 60.0
	}
	maxCache := opts.MaxCacheFrames
	if maxCache <= 0 {
		if opts.Mode == ModeSequential {
			maxCache = 10
		} else {
			maxCache = 32
		}
	}

	return &avReaderSource{
		handle:       handle,
		mode:         opts.Mode,
		width:        int(w),
		height:       int(h),
		durationMs:   int64(durMs),
		fps:          fps,
		maxCache:     maxCache,
		lastFrameIdx: -1,
		lruList:      list.New(),
		lruMap:       make(map[int64]*list.Element, maxCache),
	}, nil
}

func (a *avReaderSource) Size() (int, int)  { return a.width, a.height }
func (a *avReaderSource) DurationMs() int64 { return a.durationMs }
func (a *avReaderSource) Mode() Mode        { return a.mode }

func (a *avReaderSource) FrameAt(ctx context.Context, timeMs int64) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if timeMs < 0 {
		timeMs = 0
	}
	if a.durationMs > 0 && timeMs >= a.durationMs {
		timeMs = max(a.durationMs-1, 0)
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.handle == nil {
		return nil, fmt.Errorf("mediadecode: AVAssetReader already closed")
	}

	frameIdx := int64(math.Round(float64(timeMs) * a.fps / 1000.0))
	if a.mode == ModeSequential {
		if frameIdx == a.lastFrameIdx && a.lastImg != nil {
			return a.lastImg, nil
		}
		if elem, ok := a.lruMap[frameIdx]; ok {
			img := elem.Value.(*lruEntry).img
			a.lruList.Remove(elem)
			delete(a.lruMap, frameIdx)
			return img, nil
		}
		// With concurrent workers (e.g. 6 parallel eval workers), a worker may
		// arrive slightly ahead of lastFrameIdx+1. Decode intermediate frames
		// sequentially into the temporary reorder buffer so AVAssetReader never
		// seeks backwards when sibling workers request those frames moments later.
		if frameIdx > a.lastFrameIdx+1 && frameIdx-a.lastFrameIdx <= int64(a.maxCache) {
			for nextIdx := a.lastFrameIdx + 1; nextIdx < frameIdx; nextIdx++ {
				interMs := int64(math.Round(float64(nextIdx) * 1000.0 / a.fps))
				if a.durationMs > 0 && interMs >= a.durationMs {
					interMs = max(a.durationMs-1, 0)
				}
				interImg, err := a.decodeOneLocked(interMs, false)
				if err != nil {
					break
				}
				a.cachePutLocked(nextIdx, interImg)
				a.lastFrameIdx = nextIdx
			}
		}
		useRandom := a.lastFrameIdx >= 0 && frameIdx < a.lastFrameIdx
		img, err := a.decodeOneLocked(timeMs, useRandom)
		if err != nil {
			return nil, err
		}
		if !useRandom {
			a.lastFrameIdx = frameIdx
			a.lastImg = img
		}
		return img, nil
	}

	if elem, ok := a.lruMap[frameIdx]; ok {
		a.lruList.MoveToFront(elem)
		return elem.Value.(*lruEntry).img, nil
	}

	img, err := a.decodeOneLocked(timeMs, true)
	if err != nil {
		return nil, err
	}
	a.cachePutLocked(frameIdx, img)
	return img, nil
}

func (a *avReaderSource) decodeOneLocked(timeMs int64, randomAccess bool) (*image.RGBA, error) {
	buf := make([]byte, a.width*a.height*4)
	var outW, outH C.int
	var errBuf [512]C.char
	randFlag := C.int(0)
	if randomAccess {
		randFlag = 1
	}

	rc := C.reelAVReadFrame(
		a.handle,
		C.int64_t(timeMs),
		randFlag,
		(*C.uint8_t)(unsafe.Pointer(&buf[0])),
		C.int(len(buf)),
		&outW,
		&outH,
		&errBuf[0],
		C.int(len(errBuf)),
	)
	if rc != 0 {
		return nil, fmt.Errorf("mediadecode: AVAssetReader frame at %dms failed: %s", timeMs, C.GoString(&errBuf[0]))
	}

	w, h := int(outW), int(outH)
	if w <= 0 || h <= 0 {
		w, h = a.width, a.height
	}
	return &image.RGBA{
		Pix:    buf[:w*h*4],
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}, nil
}

func (a *avReaderSource) cachePutLocked(frameIdx int64, img *image.RGBA) {
	if elem, exists := a.lruMap[frameIdx]; exists {
		elem.Value.(*lruEntry).img = img
		a.lruList.MoveToFront(elem)
		return
	}
	elem := a.lruList.PushFront(&lruEntry{frameIdx: frameIdx, img: img})
	a.lruMap[frameIdx] = elem
	for a.lruList.Len() > a.maxCache {
		back := a.lruList.Back()
		if back == nil {
			break
		}
		a.lruList.Remove(back)
		delete(a.lruMap, back.Value.(*lruEntry).frameIdx)
	}
}

func (a *avReaderSource) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed && a.handle != nil {
		C.reelAVClose(a.handle)
		a.handle = nil
		a.lastImg = nil
		a.closed = true
	}
	a.lruList.Init()
	clear(a.lruMap)
	return nil
}

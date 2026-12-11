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
	handle     unsafe.Pointer
	mode       Mode
	width      int
	height     int
	durationMs int64
	fps        float64
	maxCache   int
	mu         sync.Mutex
	closed     bool
	lruList    *list.List
	lruMap     map[int64]*list.Element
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
		maxCache = 32
	}

	return &avReaderSource{
		handle:     handle,
		mode:       opts.Mode,
		width:      int(w),
		height:     int(h),
		durationMs: int64(durMs),
		fps:        fps,
		maxCache:   maxCache,
		lruList:    list.New(),
		lruMap:     make(map[int64]*list.Element, maxCache),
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

	frameIdx := int64(math.Floor(float64(timeMs) * a.fps / 1000.0))
	if a.mode == ModeRandomAccess {
		if elem, ok := a.lruMap[frameIdx]; ok {
			a.lruList.MoveToFront(elem)
			return elem.Value.(*lruEntry).img, nil
		}
	}

	buf := make([]byte, a.width*a.height*4)
	var outW, outH C.int
	var errBuf [512]C.char
	randFlag := C.int(0)
	if a.mode == ModeRandomAccess {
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
	img := &image.RGBA{
		Pix:    buf[:w*h*4],
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}

	if a.mode == ModeRandomAccess {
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
	return img, nil
}

func (a *avReaderSource) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed && a.handle != nil {
		C.reelAVClose(a.handle)
		a.handle = nil
		a.closed = true
	}
	a.lruList.Init()
	clear(a.lruMap)
	return nil
}

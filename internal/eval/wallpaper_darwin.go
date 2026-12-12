//go:build darwin

package eval

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework CoreGraphics -framework ImageIO
#include <stdint.h>
#include <stdlib.h>

int reel_decode_wallpaper_cover(const char *path, int dstW, int dstH, uint8_t **outRGBA);
*/
import "C"

import (
	"fmt"
	"image"
	"unsafe"
)

// DecodeWallpaperCover natively decodes a macOS .heic/.jpg/.png wallpaper via ImageIO
// into a centered aspect-fill ("cover") *image.RGBA of size dstW x dstH.
func DecodeWallpaperCover(path string, dstW, dstH int) (*image.RGBA, error) {
	if path == "" {
		return nil, fmt.Errorf("eval: empty wallpaper path")
	}
	if dstW <= 0 || dstH <= 0 {
		return nil, fmt.Errorf("eval: invalid wallpaper target size %dx%d", dstW, dstH)
	}

	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	var outPtr *C.uint8_t
	rc := C.reel_decode_wallpaper_cover(cPath, C.int(dstW), C.int(dstH), &outPtr)
	if rc != 0 || outPtr == nil {
		return nil, fmt.Errorf("eval: ImageIO decode wallpaper %q failed (code %d)", path, int(rc))
	}
	defer C.free(unsafe.Pointer(outPtr))

	n := dstW * dstH * 4
	pix := make([]byte, n)
	copy(pix, unsafe.Slice((*byte)(unsafe.Pointer(outPtr)), n))

	return &image.RGBA{
		Pix:    pix,
		Stride: dstW * 4,
		Rect:   image.Rect(0, 0, dstW, dstH),
	}, nil
}

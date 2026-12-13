//go:build darwin

package capture

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework CoreFoundation -framework Foundation
#include <stdbool.h>

typedef struct {
    char role[64];
    char title[128];
    char desc[128];
    char identifier[128];
    double x, y, w, h;
} ReelAXElement;

extern bool reelAXIsTrusted(void);
extern int reelAXCaptureWindowElements(int pid, double winX, double winY, double winW, double winH, ReelAXElement *out, int maxNodes, int maxDepth);
*/
import "C"

import "reel/pkg/take"

// CaptureAXUIElements recursively traverses the target macOS application's AXUIElement tree
// (max depth 10, max 256 nodes) and returns normalized semantic take.UIElement bounds.
// When Accessibility permission is not granted (!AXIsProcessTrusted), returns (nil, false)
// without blocking recording.
func CaptureAXUIElements(pid int, winBounds Region) ([]take.UIElement, bool) {
	if !bool(C.reelAXIsTrusted()) {
		return nil, false
	}
	if pid <= 0 || !winBounds.Valid() {
		return nil, true
	}
	const (
		maxNodes = 256
		maxDepth = 10
	)
	buf := make([]C.ReelAXElement, maxNodes)
	n := int(C.reelAXCaptureWindowElements(
		C.int(pid),
		C.double(winBounds.X),
		C.double(winBounds.Y),
		C.double(winBounds.W),
		C.double(winBounds.H),
		&buf[0],
		C.int(maxNodes),
		C.int(maxDepth),
	))
	if n < 0 {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}

	raw := make([]RawAXNode, 0, n)
	for i := 0; i < n; i++ {
		item := buf[i]
		raw = append(raw, RawAXNode{
			Role:        C.GoString(&item.role[0]),
			Title:       C.GoString(&item.title[0]),
			Description: C.GoString(&item.desc[0]),
			Identifier:  C.GoString(&item.identifier[0]),
			X:           float64(item.x),
			Y:           float64(item.y),
			W:           float64(item.w),
			H:           float64(item.h),
		})
	}
	return NormalizeAXNodes(raw, winBounds), true
}

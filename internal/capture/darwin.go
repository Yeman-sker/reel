//go:build darwin

package capture

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework ScreenCaptureKit -framework AVFoundation -framework CoreMedia -framework CoreVideo -framework QuartzCore -framework CoreGraphics -framework CoreFoundation -framework ApplicationServices -framework AppKit
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdbool.h>
#include <stdlib.h>

typedef struct {
	uint32_t window_id;
	int pid;
	double x, y, w, h;
	bool on_screen;
	char app_name[256];
	char bundle_id[256];
	char title[256];
} ReelCGWindow;

extern void reelBundleIDForPID(int pid, char *out, int outSize);
extern void *reelSCKStartWindow(uint32_t windowID, const char *outPath, int fps, char *errBuf, int errBufLen);
extern void *reelSCKStartRegion(double x, double y, double w, double h, const char *outPath, int fps, char *errBuf, int errBufLen);
extern int reelSCKStop(void *handle, char *errBuf, int errBufLen);

static bool reelHasScreenCapturePermission(void) {
	return CGPreflightScreenCaptureAccess();
}

static int reelListWindows(ReelCGWindow *out, int maxCount) {
	CFArrayRef list = CGWindowListCopyWindowInfo(
		kCGWindowListOptionAll | kCGWindowListExcludeDesktopElements,
		kCGNullWindowID
	);
	if (!list) return 0;
	CFIndex count = CFArrayGetCount(list);
	int written = 0;
	for (CFIndex i = 0; i < count && written < maxCount; i++) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
		if (!dict) continue;

		int layer = 0;
		CFNumberRef layerRef = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowLayer);
		if (layerRef) CFNumberGetValue(layerRef, kCFNumberIntType, &layer);
		if (layer != 0) continue; // normal application windows

		CGRect bounds = CGRectZero;
		CFDictionaryRef boundsRef = (CFDictionaryRef)CFDictionaryGetValue(dict, kCGWindowBounds);
		if (boundsRef) CGRectMakeWithDictionaryRepresentation(boundsRef, &bounds);
		if (bounds.size.width < 20 || bounds.size.height < 20) continue;

		ReelCGWindow w;
		memset(&w, 0, sizeof(w));
		w.x = bounds.origin.x;
		w.y = bounds.origin.y;
		w.w = bounds.size.width;
		w.h = bounds.size.height;
		CFBooleanRef onScreenRef = (CFBooleanRef)CFDictionaryGetValue(dict, kCGWindowIsOnscreen);
		w.on_screen = (onScreenRef != NULL && CFBooleanGetValue(onScreenRef));

		CFNumberRef idRef = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowNumber);
		if (idRef) CFNumberGetValue(idRef, kCFNumberSInt32Type, &w.window_id);

		CFNumberRef pidRef = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowOwnerPID);
		if (pidRef) {
			CFNumberGetValue(pidRef, kCFNumberIntType, &w.pid);
			reelBundleIDForPID(w.pid, w.bundle_id, (int)sizeof(w.bundle_id));
		}

		CFStringRef ownerRef = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowOwnerName);
		if (ownerRef) CFStringGetCString(ownerRef, w.app_name, sizeof(w.app_name), kCFStringEncodingUTF8);

		CFStringRef nameRef = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowName);
		if (nameRef) CFStringGetCString(nameRef, w.title, sizeof(w.title), kCFStringEncodingUTF8);

		out[written++] = w;
	}
	CFRelease(list);
	return written;
}

static void reelCurrentPointer(double *x, double *y, bool *leftDown, bool *rightDown) {
	CGEventRef ev = CGEventCreate(NULL);
	if (ev) {
		CGPoint pt = CGEventGetLocation(ev);
		*x = pt.x;
		*y = pt.y;
		CFRelease(ev);
	}
	*leftDown = CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, kCGMouseButtonLeft);
	*rightDown = CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, kCGMouseButtonRight);
}
*/
import "C"

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"

	"reel/pkg/take"
)

type DarwinCapturer struct{}

func NewDefaultCapturer() Capturer {
	return &DarwinCapturer{}
}

func (d *DarwinCapturer) ListWindows(_ context.Context) ([]WindowInfo, error) {
	const maxWins = 256
	buf := make([]C.ReelCGWindow, maxWins)
	n := int(C.reelListWindows(&buf[0], C.int(maxWins)))
	out := make([]WindowInfo, 0, n)
	for i := 0; i < n; i++ {
		w := buf[i]
		out = append(out, WindowInfo{
			WindowID: uint32(w.window_id),
			PID:      int(w.pid),
			AppName:  C.GoString(&w.app_name[0]),
			BundleID: C.GoString(&w.bundle_id[0]),
			Title:    C.GoString(&w.title[0]),
			X:        float64(w.x),
			Y:        float64(w.y),
			W:        float64(w.w),
			H:        float64(w.h),
			OnScreen: bool(w.on_screen),
		})
	}
	return out, nil
}

type darwinSession struct {
	id        string
	cfg       RecordConfig
	targetPID int
	bounds    Region
	videoPath string
	sckHandle unsafe.Pointer
	telemetry *TelemetryRecorder
	uiBounds  []take.UIElement
	stopPoll  chan struct{}
	pollDone  chan struct{}
	mu        sync.Mutex
	stopped   bool
}

func (d *DarwinCapturer) Start(ctx context.Context, cfg RecordConfig) (CaptureSession, error) {
	if !bool(C.reelHasScreenCapturePermission()) {
		return nil, &PermissionError{
			Code:        "SCREEN_RECORDING_PERMISSION_DENIED",
			Message:     "macOS Screen Recording permission is not granted for this process",
			Remediation: "Grant Screen Recording access in System Settings -> Privacy & Security -> Screen & System Audio Recording, then retry",
		}
	}

	absOut, err := filepath.Abs(cfg.OutDir)
	if err != nil {
		return nil, err
	}
	mediaDir := filepath.Join(absOut, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	videoPath := filepath.Join(mediaDir, "video.mov")
	fps := cfg.FPS
	if fps <= 0 {
		fps = 60
	}

	cOutPath := C.CString(videoPath)
	defer C.free(unsafe.Pointer(cOutPath))

	var errBuf [512]C.char
	var handle unsafe.Pointer
	var bounds Region
	var targetPID int

	if cfg.Target.Region != nil && cfg.Target.Region.Valid() {
		// Native ScreenCaptureKit display + sourceRect capture (zero UI popups)
		bounds = *cfg.Target.Region
		handle = C.reelSCKStartRegion(
			C.double(bounds.X),
			C.double(bounds.Y),
			C.double(bounds.W),
			C.double(bounds.H),
			cOutPath,
			C.int(fps),
			&errBuf[0],
			C.int(len(errBuf)),
		)
	} else {
		// Native ScreenCaptureKit desktopIndependentWindow background capture:
		// never steals focus, never raises the window, never records occluding foreground windows.
		windows, err := d.ListWindows(ctx)
		if err != nil {
			return nil, err
		}
		win, ok := ResolveTargetWindow(cfg.Target, windows)
		if !ok {
			return nil, fmt.Errorf("capture: no window found matching target %+v", cfg.Target)
		}
		bounds = Region{X: win.X, Y: win.Y, W: win.W, H: win.H}
		targetPID = win.PID
		handle = C.reelSCKStartWindow(
			C.uint32_t(win.WindowID),
			cOutPath,
			C.int(fps),
			&errBuf[0],
			C.int(len(errBuf)),
		)
	}

	if handle == nil {
		return nil, fmt.Errorf("capture: ScreenCaptureKit start failed: %s", C.GoString(&errBuf[0]))
	}

	var startUI []take.UIElement
	if targetPID > 0 {
		if elems, trusted := CaptureAXUIElements(targetPID, bounds); trusted {
			startUI = elems
		} else {
			fmt.Fprintf(os.Stderr, "reel: capture: macOS Accessibility permission not granted; skipping AXUIElement ui_bounds (video recording continues normally)\n")
		}
	}

	started := time.Now()
	sess := &darwinSession{
		id:        fmt.Sprintf("rec-%d", started.UnixNano()),
		cfg:       cfg,
		targetPID: targetPID,
		bounds:    bounds,
		videoPath: videoPath,
		sckHandle: handle,
		telemetry: NewTelemetryRecorder(bounds, started),
		uiBounds:  startUI,
		stopPoll:  make(chan struct{}),
		pollDone:  make(chan struct{}),
	}

	go sess.pollTelemetry()
	return sess, nil
}

func (s *darwinSession) ID() string     { return s.id }
func (s *darwinSession) Bounds() Region { return s.bounds }

func (s *darwinSession) Mark(label string, meta MarkMeta) (take.Marker, error) {
	return s.telemetry.MarkAt(time.Now(), label, meta), nil
}

func (s *darwinSession) pollTelemetry() {
	defer close(s.pollDone)
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	var prevX, prevY float64
	var prevLeft, prevRight bool
	initialized := false

	for {
		select {
		case <-s.stopPoll:
			return
		case now := <-ticker.C:
			var cx, cy C.double
			var cLeft, cRight C.bool
			C.reelCurrentPointer(&cx, &cy, &cLeft, &cRight)
			x, y := float64(cx), float64(cy)
			left, right := bool(cLeft), bool(cRight)

			if !initialized {
				prevX, prevY, prevLeft, prevRight = x, y, left, right
				initialized = true
				continue
			}

			if left && !prevLeft {
				s.telemetry.RecordEventAt(now, x, y, take.EventClick, "left", "", nil)
			} else if right && !prevRight {
				s.telemetry.RecordEventAt(now, x, y, take.EventClick, "right", "", nil)
			} else if math.Abs(x-prevX) >= 2.0 || math.Abs(y-prevY) >= 2.0 {
				s.telemetry.RecordEventAt(now, x, y, take.EventMove, "", "", nil)
			}
			prevX, prevY, prevLeft, prevRight = x, y, left, right
		}
	}
}

func (s *darwinSession) Stop(ctx context.Context) (*take.Bundle, error) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, fmt.Errorf("capture: session %s already stopped", s.id)
	}
	s.stopped = true
	handle := s.sckHandle
	s.sckHandle = nil
	s.mu.Unlock()

	close(s.stopPoll)
	<-s.pollDone

	if handle != nil {
		var errBuf [512]C.char
		rc := C.reelSCKStop(handle, &errBuf[0], C.int(len(errBuf)))
		if rc != 0 {
			return nil, fmt.Errorf("capture: ScreenCaptureKit stop failed: %s", C.GoString(&errBuf[0]))
		}
	}

	if _, statErr := os.Stat(s.videoPath); statErr != nil {
		return nil, fmt.Errorf("capture: recorded video missing %s: %w", s.videoPath, statErr)
	}

	var endUI []take.UIElement
	if s.targetPID > 0 {
		if elems, trusted := CaptureAXUIElements(s.targetPID, s.bounds); trusted {
			endUI = elems
		}
	}
	mergedUI := MergeUIElements(s.uiBounds, endUI)

	events, markers := s.telemetry.Snapshot()
	return FinalizeTakeBundleWithUI(ctx, s.cfg, s.videoPath, events, markers, mergedUI)
}

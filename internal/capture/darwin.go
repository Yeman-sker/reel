//go:build darwin

package capture

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation -framework ApplicationServices -framework AppKit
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

static bool reelHasScreenCapturePermission(void) {
	return CGPreflightScreenCaptureAccess();
}

static int reelListWindows(ReelCGWindow *out, int maxCount) {
	CFArrayRef list = CGWindowListCopyWindowInfo(
		kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements,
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
		w.on_screen = true;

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
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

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
	id          string
	cfg         RecordConfig
	bounds      Region
	videoPath   string
	hasDuration bool
	cmd         *exec.Cmd
	stderr      bytes.Buffer
	waitCh      chan error
	telemetry   *TelemetryRecorder
	stopPoll    chan struct{}
	pollDone    chan struct{}
	mu          sync.Mutex
	stopped     bool
}

func (d *DarwinCapturer) Start(ctx context.Context, cfg RecordConfig) (CaptureSession, error) {
	if !bool(C.reelHasScreenCapturePermission()) {
		return nil, &PermissionError{
			Code:        "SCREEN_RECORDING_PERMISSION_DENIED",
			Message:     "macOS Screen Recording permission is not granted for this process",
			Remediation: "Grant Screen Recording access in System Settings -> Privacy & Security -> Screen & System Audio Recording, then retry",
		}
	}

	windows, err := d.ListWindows(ctx)
	if err != nil {
		return nil, err
	}
	bounds, _, err := ResolveCompositeBounds(cfg.Target, windows)
	if err != nil {
		return nil, err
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

	regionArg := fmt.Sprintf("%d,%d,%d,%d",
		int(math.Round(bounds.X)),
		int(math.Round(bounds.Y)),
		int(math.Round(bounds.W)),
		int(math.Round(bounds.H)),
	)

	hasDuration := cfg.Duration > 0
	args := []string{"-x", "-v", "-R", regionArg}
	if hasDuration {
		secs := max(int(math.Ceil(cfg.Duration.Seconds())), 1)
		args = append(args, "-V", fmt.Sprintf("%d", secs))
	}
	args = append(args, videoPath)

	started := time.Now()
	sess := &darwinSession{
		id:          fmt.Sprintf("rec-%d", started.UnixNano()),
		cfg:         cfg,
		bounds:      bounds,
		videoPath:   videoPath,
		hasDuration: hasDuration,
		waitCh:      make(chan error, 1),
		telemetry:   NewTelemetryRecorder(bounds, started),
		stopPoll:    make(chan struct{}),
		pollDone:    make(chan struct{}),
	}

	cmd := exec.Command("/usr/sbin/screencapture", args...)
	cmd.Stderr = &sess.stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("capture: start macOS screencapture: %w", err)
	}
	sess.cmd = cmd
	go func() {
		sess.waitCh <- cmd.Wait()
	}()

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
	s.mu.Unlock()

	close(s.stopPoll)
	<-s.pollDone

	var waitErr error
	if s.cmd != nil && s.cmd.Process != nil {
		if s.hasDuration {
			// Fixed-duration mode (-V <secs>): let screencapture finish its countdown
			// and flush the QuickTime moov atom naturally; interrupting -V early drops the file.
			timeout := max(s.cfg.Duration+10*time.Second, 15*time.Second)
			select {
			case waitErr = <-s.waitCh:
			case <-ctx.Done():
				_ = s.cmd.Process.Signal(syscall.SIGINT)
				select {
				case waitErr = <-s.waitCh:
				case <-time.After(3 * time.Second):
					_ = s.cmd.Process.Kill()
					waitErr = <-s.waitCh
				}
			case <-time.After(timeout):
				_ = s.cmd.Process.Kill()
				waitErr = <-s.waitCh
			}
		} else {
			// Async Start/Stop mode (no -V): SIGINT tells screencapture to flush moov and exit cleanly.
			_ = s.cmd.Process.Signal(syscall.SIGINT)
			select {
			case waitErr = <-s.waitCh:
			case <-time.After(10 * time.Second):
				_ = s.cmd.Process.Kill()
				waitErr = <-s.waitCh
			}
		}
	}

	if _, statErr := os.Stat(s.videoPath); statErr != nil {
		stderrMsg := strings.TrimSpace(s.stderr.String())
		if stderrMsg != "" || waitErr != nil {
			return nil, fmt.Errorf("capture: screencapture failed to produce %s (waitErr=%v, stderr=%q): %w", s.videoPath, waitErr, stderrMsg, statErr)
		}
		return nil, fmt.Errorf("capture: recorded video missing %s: %w", s.videoPath, statErr)
	}

	events, markers := s.telemetry.Snapshot()
	return FinalizeTakeBundle(ctx, s.cfg, s.videoPath, events, markers)
}

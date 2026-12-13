package capture

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"reel/internal/mediadecode"
	"reel/internal/sink"
	"reel/pkg/take"
)

type WindowInfo struct {
	WindowID uint32  `json:"window_id"`
	PID      int     `json:"pid"`
	AppName  string  `json:"app_name"`
	BundleID string  `json:"bundle_id,omitempty"`
	Title    string  `json:"title,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	OnScreen bool    `json:"on_screen"`
}

type Region struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r Region) Valid() bool {
	return r.W > 0 && r.H > 0
}

// ParseRegion parses "x,y,w,h" into a Region.
func ParseRegion(s string) (Region, error) {
	parts := strings.Split(strings.TrimSpace(s), ",")
	if len(parts) != 4 {
		return Region{}, fmt.Errorf("capture: invalid region %q (expected x,y,w,h)", s)
	}
	vals := make([]float64, 4)
	for i, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil {
			return Region{}, fmt.Errorf("capture: invalid region number %q: %w", p, err)
		}
		vals[i] = v
	}
	r := Region{X: vals[0], Y: vals[1], W: vals[2], H: vals[3]}
	if !r.Valid() {
		return Region{}, fmt.Errorf("capture: region width and height must be positive (%+v)", r)
	}
	return r, nil
}

type RecordTarget struct {
	WindowID  uint32   `json:"window_id,omitempty"`
	AppName   string   `json:"app_name,omitempty"`
	BundleID  string   `json:"bundle_id,omitempty"`
	PID       int      `json:"pid,omitempty"`
	Region    *Region  `json:"region,omitempty"`
	URL       string   `json:"url,omitempty"`
	CDPWS     string   `json:"cdp_ws,omitempty"`
	ViewportW int      `json:"viewport_w,omitempty"`
	ViewportH int      `json:"viewport_h,omitempty"`
	Selectors []string `json:"selectors,omitempty"`
}

type RecordConfig struct {
	OutDir   string            `json:"out_dir"`
	TakeID   string            `json:"take_id,omitempty"`
	Target   RecordTarget      `json:"target"`
	FPS      int               `json:"fps,omitempty"`
	Duration time.Duration     `json:"duration,omitempty"`
	Product  *take.ProductMeta `json:"product,omitempty"`
	Actions  []ActionStep      `json:"actions,omitempty"`
}

type MarkMeta struct {
	ID       string               `json:"id,omitempty"`
	Note     string               `json:"note,omitempty"`
	UIBounds *take.NormalizedRect `json:"ui_bounds,omitempty"`
}

type PermissionError struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
}

func (e *PermissionError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Remediation)
}

type Capturer interface {
	ListWindows(ctx context.Context) ([]WindowInfo, error)
	Start(ctx context.Context, cfg RecordConfig) (CaptureSession, error)
}

type CaptureSession interface {
	ID() string
	Bounds() Region
	Mark(label string, meta MarkMeta) (take.Marker, error)
	Stop(ctx context.Context) (*take.Bundle, error)
}

// TelemetryRecorder normalizes pointer/keyboard events to [0,1]x[0,1] relative
// to the captured target region with strictly monotonic millisecond timestamps.
type TelemetryRecorder struct {
	mu      sync.Mutex
	bounds  Region
	started time.Time
	lastMs  int64
	events  []take.Event
	markers []take.Marker
	markSeq int
}

func NewTelemetryRecorder(bounds Region, started time.Time) *TelemetryRecorder {
	if started.IsZero() {
		started = time.Now()
	}
	return &TelemetryRecorder{
		bounds:  bounds,
		started: started,
		lastMs:  -1,
	}
}

func (tr *TelemetryRecorder) nowMsLocked(at time.Time) int64 {
	if at.IsZero() {
		at = time.Now()
	}
	ms := at.Sub(tr.started).Milliseconds()
	if ms < 0 {
		ms = 0
	}
	if tr.lastMs >= 0 && ms < tr.lastMs {
		ms = tr.lastMs
	}
	tr.lastMs = ms
	return ms
}

// NormalizePoint maps global screen coordinates into [0,1]x[0,1] relative to bounds.
func (tr *TelemetryRecorder) NormalizePoint(screenX, screenY float64) (nx, ny float64, inside bool) {
	if tr.bounds.W <= 0 || tr.bounds.H <= 0 {
		return 0, 0, false
	}
	rx := (screenX - tr.bounds.X) / tr.bounds.W
	ry := (screenY - tr.bounds.Y) / tr.bounds.H
	inside = rx >= 0 && rx <= 1 && ry >= 0 && ry <= 1
	return clamp01(rx), clamp01(ry), inside
}

func (tr *TelemetryRecorder) RecordEventAt(at time.Time, screenX, screenY float64, kind take.EventKind, button, key string, uiBounds *take.NormalizedRect) take.Event {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	nx, ny, _ := tr.NormalizePoint(screenX, screenY)
	ev := take.Event{
		TMs:      tr.nowMsLocked(at),
		Kind:     kind,
		X:        math.Round(nx*10000) / 10000,
		Y:        math.Round(ny*10000) / 10000,
		Button:   button,
		Key:      key,
		UIBounds: uiBounds,
	}
	tr.events = append(tr.events, ev)
	return ev
}

func (tr *TelemetryRecorder) MarkAt(at time.Time, label string, meta MarkMeta) take.Marker {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.markSeq++
	id := strings.TrimSpace(meta.ID)
	if id == "" {
		id = slugify(label)
		if id == "" {
			id = fmt.Sprintf("mark-%d", tr.markSeq)
		}
	}
	// Ensure uniqueness
	base := id
	suffix := 1
	for tr.hasMarkerLocked(id) {
		suffix++
		id = fmt.Sprintf("%s-%d", base, suffix)
	}
	mk := take.Marker{
		ID:       id,
		TMs:      tr.nowMsLocked(at),
		Label:    label,
		UIBounds: meta.UIBounds,
		Note:     meta.Note,
	}
	tr.markers = append(tr.markers, mk)
	return mk
}

func (tr *TelemetryRecorder) hasMarkerLocked(id string) bool {
	for _, m := range tr.markers {
		if m.ID == id {
			return true
		}
	}
	return false
}

func (tr *TelemetryRecorder) Snapshot() ([]take.Event, []take.Marker) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	evs := make([]take.Event, len(tr.events))
	copy(evs, tr.events)
	mks := make([]take.Marker, len(tr.markers))
	copy(mks, tr.markers)
	return evs, mks
}

// ResolveTargetWindow picks the primary matching window (exact WindowID if given,
// otherwise preferring the largest on-screen window and falling back to off-space/background
// windows matching PID / BundleID / AppName) for ScreenCaptureKit's desktopIndependentWindow.
func ResolveTargetWindow(target RecordTarget, windows []WindowInfo) (WindowInfo, bool) {
	var best WindowInfo
	found := false
	bestOnScreen := false
	bestArea := -1.0
	for _, w := range windows {
		if w.W <= 0 || w.H <= 0 {
			continue
		}
		if target.WindowID > 0 {
			if w.WindowID == target.WindowID {
				return w, true
			}
			continue
		}
		match := false
		if target.PID > 0 && w.PID == target.PID {
			match = true
		} else if target.BundleID != "" && strings.EqualFold(w.BundleID, target.BundleID) {
			match = true
		} else if target.AppName != "" && strings.EqualFold(w.AppName, target.AppName) {
			match = true
		}
		if match {
			area := w.W * w.H
			if !found || (w.OnScreen && !bestOnScreen) || (w.OnScreen == bestOnScreen && area > bestArea) {
				best = w
				bestOnScreen = w.OnScreen
				bestArea = area
				found = true
			}
		}
	}
	return best, found
}

// ResolveCompositeBounds computes the union bounding rect for an app/PID target,
// capturing the main window plus attached popovers/drawers in one composite canvas.
func ResolveCompositeBounds(target RecordTarget, windows []WindowInfo) (Region, string, error) {
	if target.Region != nil && target.Region.Valid() {
		return *target.Region, "region", nil
	}
	var matched []WindowInfo
	for _, w := range windows {
		if !w.OnScreen || w.W <= 0 || w.H <= 0 {
			continue
		}
		if target.PID > 0 && w.PID == target.PID {
			matched = append(matched, w)
			continue
		}
		if target.BundleID != "" && strings.EqualFold(w.BundleID, target.BundleID) {
			matched = append(matched, w)
			continue
		}
		if target.AppName != "" && strings.EqualFold(w.AppName, target.AppName) {
			matched = append(matched, w)
		}
	}
	if len(matched) == 0 {
		return Region{}, "", fmt.Errorf("capture: no on-screen windows found matching target %+v", target)
	}
	minX, minY := matched[0].X, matched[0].Y
	maxX, maxY := matched[0].X+matched[0].W, matched[0].Y+matched[0].H
	for _, w := range matched[1:] {
		if w.X < minX {
			minX = w.X
		}
		if w.Y < minY {
			minY = w.Y
		}
		if w.X+w.W > maxX {
			maxX = w.X + w.W
		}
		if w.Y+w.H > maxY {
			maxY = w.Y + w.H
		}
	}
	return Region{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}, matched[0].AppName, nil
}

// FinalizeTakeBundle probes the recorded video, renders proxy/contact-sheet.jpg,
// and writes the self-contained immutable Take Bundle directory.
func FinalizeTakeBundle(ctx context.Context, cfg RecordConfig, videoAbsPath string, events []take.Event, markers []take.Marker) (*take.Bundle, error) {
	return FinalizeTakeBundleWithUI(ctx, cfg, videoAbsPath, events, markers, nil)
}

func FinalizeTakeBundleWithUI(ctx context.Context, cfg RecordConfig, videoAbsPath string, events []take.Event, markers []take.Marker, uiBounds []take.UIElement) (*take.Bundle, error) {
	if _, err := os.Stat(videoAbsPath); err != nil {
		return nil, fmt.Errorf("capture: recorded video missing %s: %w", videoAbsPath, err)
	}
	absOut, err := filepath.Abs(cfg.OutDir)
	if err != nil {
		return nil, err
	}
	spec, err := mediadecode.ProbeMedia(videoAbsPath)
	if err != nil {
		return nil, fmt.Errorf("capture: probe recorded media: %w", err)
	}
	relVideo, err := filepath.Rel(absOut, videoAbsPath)
	if err != nil {
		relVideo = filepath.Join("media", filepath.Base(videoAbsPath))
	}
	spec.Path = filepath.ToSlash(relVideo)

	proxyPath := filepath.Join(absOut, "proxy", "contact-sheet.jpg")
	if err := sink.RenderContactSheet(ctx, videoAbsPath, spec, proxyPath); err != nil {
		return nil, fmt.Errorf("capture: render contact sheet: %w", err)
	}

	takeID := cfg.TakeID
	if takeID == "" {
		takeID = filepath.Base(absOut)
	}
	bundle := &take.Bundle{
		Dir: absOut,
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            takeID,
			CreatedAt:     time.Now().UTC().Format(time.RFC3339),
			Source:        spec,
			Product:       cfg.Product,
			Proxy: take.ProxyMeta{
				ContactSheet: "proxy/contact-sheet.jpg",
			},
		},
		Events:   events,
		Markers:  markers,
		UIBounds: uiBounds,
	}
	if err := take.Write(absOut, bundle); err != nil {
		return nil, err
	}
	return bundle, nil
}

func IsPermissionError(err error) bool {
	var pe *PermissionError
	return errors.As(err, &pe)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

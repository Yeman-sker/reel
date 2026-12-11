package capture

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"reel/pkg/take"
)

type mockSession struct {
	id        string
	cfg       RecordConfig
	bounds    Region
	videoPath string
	telemetry *TelemetryRecorder
}

func (m *mockSession) ID() string     { return m.id }
func (m *mockSession) Bounds() Region { return m.bounds }
func (m *mockSession) Mark(label string, meta MarkMeta) (take.Marker, error) {
	return m.telemetry.MarkAt(time.Now(), label, meta), nil
}
func (m *mockSession) Stop(ctx context.Context) (*take.Bundle, error) {
	events, markers := m.telemetry.Snapshot()
	return FinalizeTakeBundle(ctx, m.cfg, m.videoPath, events, markers)
}

type mockCapturer struct {
	windows []WindowInfo
	deny    bool
	last    *mockSession
}

func (m *mockCapturer) ListWindows(_ context.Context) ([]WindowInfo, error) {
	return m.windows, nil
}

func (m *mockCapturer) Start(_ context.Context, cfg RecordConfig) (CaptureSession, error) {
	if m.deny {
		return nil, &PermissionError{
			Code:        "SCREEN_RECORDING_PERMISSION_DENIED",
			Message:     "permission denied in mock",
			Remediation: "grant permission",
		}
	}
	bounds, _, err := ResolveCompositeBounds(cfg.Target, m.windows)
	if err != nil {
		return nil, err
	}
	mediaDir := filepath.Join(cfg.OutDir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	videoPath := filepath.Join(mediaDir, "video.mov")
	cmd := exec.Command("ffmpeg",
		"-y", "-v", "error",
		"-f", "lavfi", "-i", "color=c=#F5F2EB:s=320x200:r=30:d=0.5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		videoPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, err
	} else {
		_ = out
	}

	sess := &mockSession{
		id:        "mock-rec-1",
		cfg:       cfg,
		bounds:    bounds,
		videoPath: videoPath,
		telemetry: NewTelemetryRecorder(bounds, time.Now()),
	}
	m.last = sess
	return sess, nil
}

func TestCompositeBoundsAndTelemetryNormalization(t *testing.T) {
	wins := []WindowInfo{
		{WindowID: 1, PID: 42, AppName: "Halcyon", X: 100, Y: 100, W: 800, H: 600, OnScreen: true},
		{WindowID: 2, PID: 42, AppName: "Halcyon", X: 820, Y: 140, W: 280, H: 520, OnScreen: true}, // popover
	}
	bounds, app, err := ResolveCompositeBounds(RecordTarget{AppName: "Halcyon"}, wins)
	if err != nil {
		t.Fatalf("ResolveCompositeBounds failed: %v", err)
	}
	if app != "Halcyon" || bounds.X != 100 || bounds.Y != 100 || bounds.W != 1000 || bounds.H != 600 {
		t.Fatalf("unexpected composite bounds: %+v (%s)", bounds, app)
	}

	start := time.Now()
	tr := NewTelemetryRecorder(bounds, start)
	ev1 := tr.RecordEventAt(start.Add(120*time.Millisecond), 600, 400, take.EventClick, "left", "", nil)
	if ev1.X != 0.5 || ev1.Y != 0.5 || ev1.TMs != 120 {
		t.Fatalf("unexpected normalized event: %+v", ev1)
	}
	// Monotonic guard: earlier timestamp clamps to previous TMs
	ev2 := tr.RecordEventAt(start.Add(80*time.Millisecond), 1500, -20, take.EventMove, "", "", nil)
	if ev2.TMs < ev1.TMs || ev2.X != 1 || ev2.Y != 0 {
		t.Fatalf("monotonic/clamp failed: %+v", ev2)
	}
}

func TestMockCaptureSessionTakeBundleAndPermissionError(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}

	ctx := context.Background()
	denied := &mockCapturer{deny: true}
	if _, err := denied.Start(ctx, RecordConfig{OutDir: t.TempDir()}); !IsPermissionError(err) {
		t.Fatalf("expected PermissionError, got %v", err)
	}

	mc := &mockCapturer{
		windows: []WindowInfo{
			{WindowID: 10, PID: 99, AppName: "Halcyon", Title: "Today", X: 50, Y: 50, W: 1000, H: 700, OnScreen: true},
		},
	}
	outDir := filepath.Join(t.TempDir(), "recorded-take")
	sess, err := mc.Start(ctx, RecordConfig{
		OutDir: outDir,
		TakeID: "halcyon-live",
		Target: RecordTarget{AppName: "Halcyon"},
		Product: &take.ProductMeta{
			ID:   "halcyon",
			Name: "Halcyon",
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}

	mc.last.telemetry.RecordEventAt(time.Now().Add(50*time.Millisecond), 550, 400, take.EventClick, "left", "", nil)
	mk, err := sess.Mark("Share Drawer", MarkMeta{
		UIBounds: &take.NormalizedRect{X: 0.72, Y: 0.02, W: 0.27, H: 0.96},
		Note:     "opened share sheet",
	})
	if err != nil {
		t.Fatalf("Mark failed: %v", err)
	}
	if mk.ID != "share-drawer" {
		t.Fatalf("marker id = %q, want share-drawer", mk.ID)
	}

	bundle, err := sess.Stop(ctx)
	if err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	loaded, err := take.Load(bundle.Dir)
	if err != nil {
		t.Fatalf("take.Load failed on recorded bundle: %v", err)
	}
	if len(loaded.Markers) != 1 || len(loaded.Events) != 1 {
		t.Fatalf("got %d markers / %d events, want 1 / 1", len(loaded.Markers), len(loaded.Events))
	}
	if _, err := os.Stat(loaded.ContactSheetPath()); err != nil {
		t.Fatalf("contact-sheet.jpg missing: %v", err)
	}
}

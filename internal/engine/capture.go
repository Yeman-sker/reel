package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"reel/internal/analyze"
	"reel/internal/capture"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

type WindowsResponse struct {
	Windows     []capture.WindowInfo  `json:"windows"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type RecordStartResponse struct {
	SessionID   string                `json:"session_id"`
	Bounds      capture.Region        `json:"bounds"`
	OutDir      string                `json:"out_dir"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type RecordMarkResponse struct {
	SessionID   string                `json:"session_id"`
	Marker      take.Marker           `json:"marker"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type RecordStopResponse struct {
	SessionID   string                `json:"session_id"`
	Bundle      take.Summary          `json:"bundle"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

func ListWindows(ctx context.Context) (*WindowsResponse, error) {
	return ListWindowsWith(ctx, capture.NewDefaultCapturer())
}

func ListWindowsWith(ctx context.Context, cap capture.Capturer) (*WindowsResponse, error) {
	wins, err := cap.ListWindows(ctx)
	if err != nil {
		return nil, err
	}
	if wins == nil {
		wins = []capture.WindowInfo{}
	}
	return &WindowsResponse{
		Windows:     wins,
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

// Record runs a bounded-duration capture session and returns the finalized Take Bundle.
func Record(ctx context.Context, cfg capture.RecordConfig) (*RecordStopResponse, error) {
	if cfg.Target.URL != "" || cfg.Target.CDPWS != "" {
		return RecordWith(ctx, capture.NewWebCapturer(), cfg)
	}
	return RecordWith(ctx, capture.NewDefaultCapturer(), cfg)
}

func RecordWith(ctx context.Context, cap capture.Capturer, cfg capture.RecordConfig) (*RecordStopResponse, error) {
	hasScript := len(cfg.Actions) > 0
	if cfg.Duration <= 0 && !hasScript {
		cfg.Duration = 5 * time.Second
	}
	sess, err := cap.Start(ctx, cfg)
	if err != nil {
		return nil, err
	}

	if hasScript {
		if sw, ok := sess.(capture.ScriptWaiter); ok {
			_ = sw.WaitScript(ctx.Done())
		} else if cfg.Duration > 0 {
			timer := time.NewTimer(cfg.Duration)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
		}
	} else {
		timer := time.NewTimer(cfg.Duration)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}

	stopTimeout := max(cfg.Duration+15*time.Second, 25*time.Second)
	stopCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	bundle, err := sess.Stop(stopCtx)
	if err != nil {
		return nil, err
	}
	return &RecordStopResponse{
		SessionID:   sess.ID(),
		Bundle:      bundle.Summary(),
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

// AnalyzeTake runs smart activity analysis (frame diff idle_spans/scene_cuts + hotspot clustering + highlights).
func AnalyzeTake(ctx context.Context, takeDir string) (*analyze.TakeAnalysis, error) {
	return analyze.AnalyzeTake(ctx, takeDir)
}

// SessionManager tracks active live capture sessions for agent start/mark/stop workflows.
type SessionManager struct {
	cap      capture.Capturer
	mu       sync.Mutex
	sessions map[string]capture.CaptureSession
}

func NewSessionManager(cap capture.Capturer) *SessionManager {
	if cap == nil {
		cap = capture.NewDefaultCapturer()
	}
	return &SessionManager{
		cap:      cap,
		sessions: make(map[string]capture.CaptureSession),
	}
}

func (m *SessionManager) Start(ctx context.Context, cfg capture.RecordConfig) (*RecordStartResponse, error) {
	capImpl := m.cap
	if cfg.Target.URL != "" || cfg.Target.CDPWS != "" {
		capImpl = capture.NewWebCapturer()
	}
	sess, err := capImpl.Start(ctx, cfg)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.sessions[sess.ID()] = sess
	m.mu.Unlock()
	return &RecordStartResponse{
		SessionID:   sess.ID(),
		Bounds:      sess.Bounds(),
		OutDir:      cfg.OutDir,
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

func (m *SessionManager) Mark(sessionID, label string, meta capture.MarkMeta) (*RecordMarkResponse, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("engine: unknown recording session %q", sessionID)
	}
	mk, err := sess.Mark(label, meta)
	if err != nil {
		return nil, err
	}
	return &RecordMarkResponse{
		SessionID:   sessionID,
		Marker:      mk,
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

func (m *SessionManager) Stop(ctx context.Context, sessionID string) (*RecordStopResponse, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	if ok {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("engine: unknown recording session %q", sessionID)
	}
	bundle, err := sess.Stop(ctx)
	if err != nil {
		return nil, err
	}
	return &RecordStopResponse{
		SessionID:   sessionID,
		Bundle:      bundle.Summary(),
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

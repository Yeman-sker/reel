package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"reel/internal/capture"
	"reel/internal/engine"
	"reel/pkg/authoring"
)

type stubCapturer struct{}

func (s *stubCapturer) ListWindows(_ context.Context) ([]capture.WindowInfo, error) {
	return []capture.WindowInfo{
		{WindowID: 7, PID: 100, AppName: "Halcyon", BundleID: "com.yem.halcyon", Title: "Today", X: 0, Y: 0, W: 1440, H: 900, OnScreen: true},
	}, nil
}

func (s *stubCapturer) Start(_ context.Context, _ capture.RecordConfig) (capture.CaptureSession, error) {
	return nil, &capture.PermissionError{Code: "SCREEN_RECORDING_PERMISSION_DENIED", Message: "stub", Remediation: "stub"}
}

func TestMCPStdioJSONRPCFlow(t *testing.T) {
	tmp := t.TempDir()

	// Create a tiny take & project so reel_compile and reel_preview_sheet execute for real
	shotPath := filepath.Join(tmp, "shot.png")
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 60, G: 120, B: 170, A: 255})
		}
	}
	f, err := os.Create(shotPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, img)
	_ = f.Close()

	takeDir := filepath.Join(tmp, "takes", "t1")
	if _, err := engine.Ingest(context.Background(), engine.IngestRequest{
		InputPath: shotPath,
		OutDir:    takeDir,
		ID:        "t1",
	}); err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}

	projPath := filepath.Join(tmp, "project.reel.json")
	if err := authoring.SaveProject(projPath, &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "mcp-test",
		Title:         "MCP Test",
		Theme:         "kyoto-paper",
		Output:        authoring.OutputSpec{Width: 640, Height: 360, FPSNum: 30, FPSDen: 1},
		Takes:         map[string]string{"t1": takeDir},
		Composition: []authoring.Node{
			{ID: "intro", Kind: authoring.NodeTitleCard, DurationMs: 400, TitleCard: &authoring.TitleCardSpec{Title: "MCP"}},
			{ID: "seg1", Kind: authoring.NodeSegment, DurationMs: 600, Segment: &authoring.SegmentSpec{Take: "t1"}},
		},
	}); err != nil {
		t.Fatalf("SaveProject failed: %v", err)
	}

	sheetPath := filepath.Join(tmp, "sheet.png")
	draftPath := filepath.Join(tmp, "draft.reel.json")
	reqs := []rpcRequest{
		{JSONRPC: "2.0", ID: 1, Method: "initialize"},
		{JSONRPC: "2.0", ID: 2, Method: "tools/list"},
		{JSONRPC: "2.0", ID: 3, Method: "tools/call", Params: mustJSON(map[string]any{
			"name":      "reel_list_windows",
			"arguments": map[string]any{},
		})},
		{JSONRPC: "2.0", ID: 4, Method: "tools/call", Params: mustJSON(map[string]any{
			"name":      "reel_compile",
			"arguments": map[string]any{"project_path": projPath},
		})},
		{JSONRPC: "2.0", ID: 5, Method: "tools/call", Params: mustJSON(map[string]any{
			"name":      "reel_preview_sheet",
			"arguments": map[string]any{"project_path": projPath, "out_path": sheetPath},
		})},
		{JSONRPC: "2.0", ID: 6, Method: "tools/call", Params: mustJSON(map[string]any{
			"name": "reel_auto_draft",
			"arguments": map[string]any{
				"take_dirs": []string{takeDir},
				"style":     "keynote",
				"aspect":    "poster",
				"out_path":  draftPath,
			},
		})},
	}

	var inBuf bytes.Buffer
	for _, r := range reqs {
		b, _ := json.Marshal(r)
		inBuf.Write(b)
		inBuf.WriteByte('\n')
	}

	var outBuf bytes.Buffer
	srv := NewServer(&stubCapturer{})
	if err := srv.Serve(context.Background(), &inBuf, &outBuf); err != nil {
		t.Fatalf("Serve failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != len(reqs) {
		t.Fatalf("got %d responses, want %d:\n%s", len(lines), len(reqs), outBuf.String())
	}

	// Check tools/list exposes all 13 expected tools (including reel_analyze_take & reel_auto_draft)
	var listResp struct {
		Result struct {
			Tools []toolDef `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list response: %v", err)
	}
	if len(listResp.Result.Tools) != 13 {
		t.Fatalf("got %d tools, want 13", len(listResp.Result.Tools))
	}
	if _, err := os.Stat(draftPath); err != nil {
		t.Fatalf("expected reel_auto_draft to write %s: %v", draftPath, err)
	}

	// Check reel_preview_sheet actually generated the PNG
	if st, err := os.Stat(sheetPath); err != nil || st.Size() == 0 {
		t.Fatalf("preview sheet not created by reel_preview_sheet tool: %v", err)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

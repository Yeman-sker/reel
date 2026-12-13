package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"reel/internal/capture"
	"reel/internal/draft"
	"reel/internal/engine"
	"reel/internal/sink"
	"reel/pkg/authoring"
	"reel/pkg/take"
	"reel/pkg/theme"
)

const (
	serverName    = "reel-mcp"
	serverVersion = "0.2.0"
	mcpProtocol   = "2024-11-05"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type Server struct {
	sessions *engine.SessionManager
	capturer capture.Capturer
}

func NewServer(cap capture.Capturer) *Server {
	if cap == nil {
		cap = capture.NewDefaultCapturer()
	}
	return &Server{
		sessions: engine.NewSessionManager(cap),
		capturer: cap,
	}
}

func (s *Server) Serve(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			_ = enc.Encode(rpcResponse{
				JSONRPC: "2.0",
				Error:   &rpcError{Code: -32700, Message: fmt.Sprintf("parse error: %v", err)},
			})
			continue
		}
		// Notifications have no id and expect no response.
		if req.ID == nil && req.Method == "notifications/initialized" {
			continue
		}
		resp := s.handle(ctx, req)
		if req.ID != nil {
			if err := enc.Encode(resp); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func (s *Server) handle(ctx context.Context, req rpcRequest) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": mcpProtocol,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		}

	case "ping":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}

	case "tools/list":
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": toolCatalog(),
			},
		}

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("invalid params: %v", err)},
			}
		}
		payload, err := s.callTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{
						{"type": "text", "text": err.Error()},
					},
				},
			}
		}
		raw, _ := json.MarshalIndent(payload, "", "  ")
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": string(raw)},
				},
				"structuredContent": payload,
			},
		}

	default:
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)},
		}
	}
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	switch name {
	case "reel_list_windows":
		return engine.ListWindowsWith(ctx, s.capturer)

	case "reel_list_themes":
		return map[string]any{"themes": theme.List()}, nil

	case "reel_ingest":
		var a struct {
			InputPath   string            `json:"input_path"`
			OutDir      string            `json:"out_dir"`
			ID          string            `json:"id"`
			Product     *take.ProductMeta `json:"product"`
			MarkersPath string            `json:"markers_path"`
			EventsPath  string            `json:"events_path"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.Ingest(ctx, engine.IngestRequest{
			InputPath:   a.InputPath,
			OutDir:      a.OutDir,
			ID:          a.ID,
			Product:     a.Product,
			MarkersPath: a.MarkersPath,
			EventsPath:  a.EventsPath,
		})

	case "reel_inspect_take":
		var a struct {
			Dir string `json:"dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.InspectTake(a.Dir)

	case "reel_analyze_take":
		var a struct {
			Dir string `json:"dir"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.AnalyzeTake(ctx, a.Dir)

	case "reel_auto_draft":
		var a struct {
			TakeDirs  []string `json:"take_dirs"`
			Style     string   `json:"style"`
			Aspect    string   `json:"aspect"`
			Theme     string   `json:"theme"`
			Wallpaper string   `json:"wallpaper"`
			Title     string   `json:"title"`
			Subtitle  string   `json:"subtitle"`
			OutPath   string   `json:"out_path"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return draft.Generate(ctx, draft.Options{
			TakeDirs:  a.TakeDirs,
			Style:     draft.NormalizeStyle(a.Style),
			Aspect:    authoring.NormalizeAspect(a.Aspect),
			Theme:     a.Theme,
			Wallpaper: a.Wallpaper,
			Title:     a.Title,
			Subtitle:  a.Subtitle,
			OutPath:   a.OutPath,
		})

	case "reel_compile":
		var a struct {
			ProjectPath string `json:"project_path"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.CompileProject(ctx, a.ProjectPath)

	case "reel_preview_sheet":
		var a struct {
			ProjectPath string `json:"project_path"`
			OutPath     string `json:"out_path"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.PreviewSheet(ctx, a.ProjectPath, a.OutPath)

	case "reel_still":
		var a struct {
			ProjectPath string `json:"project_path"`
			At          string `json:"at"`
			OutPath     string `json:"out_path"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.Still(ctx, a.ProjectPath, a.At, a.OutPath)

	case "reel_render":
		var a struct {
			ProjectPath string `json:"project_path"`
			OutPath     string `json:"out_path"`
			Codec       string `json:"codec"`
			Bitrate     string `json:"bitrate"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return engine.Render(ctx, a.ProjectPath, a.OutPath, sink.RenderOptions{
			Codec:   a.Codec,
			Bitrate: a.Bitrate,
		})

	case "reel_record_start":
		var a struct {
			OutDir    string            `json:"out_dir"`
			TakeID    string            `json:"take_id"`
			WindowID  uint32            `json:"window_id"`
			AppName   string            `json:"app_name"`
			BundleID  string            `json:"bundle_id"`
			PID       int               `json:"pid"`
			Region    *capture.Region   `json:"region"`
			URL       string            `json:"url"`
			CDPWS     string            `json:"cdp_ws"`
			Viewport  string               `json:"viewport"`
			Selectors []string             `json:"selectors"`
			Actions   []capture.ActionStep `json:"actions"`
			Product   *take.ProductMeta    `json:"product"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		if len(a.Actions) > 0 {
			if err := capture.ValidateActionSteps(a.Actions); err != nil {
				return nil, err
			}
		}
		var vw, vh int
		if a.Viewport != "" {
			var err error
			vw, vh, err = capture.ParseViewport(a.Viewport)
			if err != nil {
				return nil, err
			}
		}
		return s.sessions.Start(ctx, capture.RecordConfig{
			OutDir: a.OutDir,
			TakeID: a.TakeID,
			Target: capture.RecordTarget{
				WindowID:  a.WindowID,
				AppName:   a.AppName,
				BundleID:  a.BundleID,
				PID:       a.PID,
				Region:    a.Region,
				URL:       a.URL,
				CDPWS:     a.CDPWS,
				ViewportW: vw,
				ViewportH: vh,
				Selectors: a.Selectors,
			},
			Product: a.Product,
			Actions: a.Actions,
		})

	case "reel_record_mark":
		var a struct {
			SessionID string               `json:"session_id"`
			Label     string               `json:"label"`
			ID        string               `json:"id"`
			Note      string               `json:"note"`
			UIBounds  *take.NormalizedRect `json:"ui_bounds"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return s.sessions.Mark(a.SessionID, a.Label, capture.MarkMeta{
			ID:       a.ID,
			Note:     a.Note,
			UIBounds: a.UIBounds,
		})

	case "reel_record_stop":
		var a struct {
			SessionID string `json:"session_id"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		return s.sessions.Stop(ctx, a.SessionID)

	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

func toolCatalog() []toolDef {
	obj := func(props map[string]any, req ...string) map[string]any {
		m := map[string]any{"type": "object", "properties": props}
		if len(req) > 0 {
			m["required"] = req
		}
		return m
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

	return []toolDef{
		{Name: "reel_list_windows", Description: "List capturable macOS windows (PID, bundle ID, title, geometry).", InputSchema: obj(map[string]any{})},
		{Name: "reel_list_themes", Description: "List built-in Reel theme packs (kyoto-paper, studio-dark).", InputSchema: obj(map[string]any{})},
		{Name: "reel_ingest", Description: "Ingest a screenshot or MP4/MOV video into a standard Take Bundle with proxy contact sheet.", InputSchema: obj(map[string]any{
			"input_path":   str("Source image or video path"),
			"out_dir":      str("Destination Take Bundle directory"),
			"id":           str("Optional take id"),
			"markers_path": str("Optional markers.json path"),
			"events_path":  str("Optional events.jsonl path"),
		}, "input_path", "out_dir")},
		{Name: "reel_inspect_take", Description: "Inspect Take Bundle manifest, telemetry summary, and contact-sheet path.", InputSchema: obj(map[string]any{
			"dir": str("Take Bundle directory path"),
		}, "dir")},
		{Name: "reel_analyze_take", Description: "Analyze a Take Bundle (frame-diff idle_spans & scene_cuts, telemetry hotspots matched to ui_bounds, and ranked highlights) and persist telemetry/analysis.json.", InputSchema: obj(map[string]any{
			"dir": str("Take Bundle directory path"),
		}, "dir")},
		{Name: "reel_auto_draft", Description: "Auto-direct one or more Take Bundles into a ready-to-render project.reel.json with opening hook, speed ramps, restrained camera cues, smart callouts, styled transitions, and default wallpaper.", InputSchema: obj(map[string]any{
			"take_dirs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "One or more Take Bundle directories"},
			"style":     str("Director style: keynote (default), social, or editorial"),
			"aspect":    str("Output aspect ratio: 16:9 (default), 9:16, 1:1, or poster (1:1.414 / 1080x1530)"),
			"theme":     str("Optional theme id (kyoto-paper | studio-dark)"),
			"wallpaper": str("Optional wallpaper image path (defaults to native macOS .heic)"),
			"title":     str("Optional opening title override"),
			"subtitle":  str("Optional opening subtitle override"),
			"out_path":  str("Output project.reel.json path"),
		}, "take_dirs", "out_path")},
		{Name: "reel_compile", Description: "Dry-run compile project.reel.json into deterministic Render IR and diagnostics.", InputSchema: obj(map[string]any{
			"project_path": str("Path to project.reel.json"),
		}, "project_path")},
		{Name: "reel_preview_sheet", Description: "Generate an annotated semantic keyframe review sheet PNG.", InputSchema: obj(map[string]any{
			"project_path": str("Path to project.reel.json"),
			"out_path":     str("Output PNG path"),
		}, "project_path", "out_path")},
		{Name: "reel_still", Description: "Render a single high-resolution still PNG at a timestamp or frame.", InputSchema: obj(map[string]any{
			"project_path": str("Path to project.reel.json"),
			"at":           str("Timestamp or frame (e.g. 3500ms, f120)"),
			"out_path":     str("Output PNG path"),
		}, "project_path", "at", "out_path")},
		{Name: "reel_render", Description: "Render project.reel.json to 1080p/60fps MP4 with VideoToolbox hardware encoding and 48kHz audio mix.", InputSchema: obj(map[string]any{
			"project_path": str("Path to project.reel.json"),
			"out_path":     str("Output MP4 path"),
			"codec":        str("Optional codec (default h264_videotoolbox)"),
			"bitrate":      str("Optional video bitrate (default 14M)"),
		}, "project_path", "out_path")},
		{Name: "reel_record_start", Description: "Start a zero-disturbance ScreenCaptureKit (background window/region) or headless Web/CDP capture session with telemetry, AX/DOM ui_bounds, and optional ActionScript.", InputSchema: obj(map[string]any{
			"out_dir":   str("Destination Take Bundle directory"),
			"take_id":   str("Optional take id"),
			"window_id": map[string]any{"type": "integer", "description": "Optional target macOS window_id"},
			"app_name":  str("Target macOS app name"),
			"bundle_id": str("Target macOS bundle identifier"),
			"url":       str("Optional target Web URL for headless Chrome/CDP capture"),
			"cdp_ws":    str("Optional existing Chrome DevTools WebSocket URL"),
			"viewport":  str("Optional Web viewport WxH (default 1440x900)"),
			"actions":   map[string]any{"type": "array", "description": "Optional declarative ActionScript steps (wait, hover, click, type, scroll, mark)"},
		}, "out_dir")},
		{Name: "reel_record_mark", Description: "Insert a live semantic marker during an active recording session.", InputSchema: obj(map[string]any{
			"session_id": str("Active recording session id"),
			"label":      str("Semantic marker label"),
			"id":         str("Optional explicit marker id"),
			"note":       str("Optional note"),
		}, "session_id", "label")},
		{Name: "reel_record_stop", Description: "Stop an active recording session and finalize the immutable Take Bundle.", InputSchema: obj(map[string]any{
			"session_id": str("Active recording session id"),
		}, "session_id")},
	}
}

func main() {
	srv := NewServer(nil)
	if err := srv.Serve(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "reel-mcp: %v\n", err)
		os.Exit(1)
	}
}

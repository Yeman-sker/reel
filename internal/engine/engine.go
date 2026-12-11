package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"reel/internal/compiler"
	"reel/internal/eval"
	"reel/internal/mediadecode"
	"reel/internal/sink"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

type IngestRequest struct {
	InputPath   string
	OutDir      string
	ID          string
	Product     *take.ProductMeta
	MarkersPath string
	EventsPath  string
}

type IngestResponse struct {
	Bundle      take.Summary          `json:"bundle"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type PreviewSheetResponse struct {
	OutPath     string                 `json:"out_path"`
	Samples     []renderir.SamplePoint `json:"samples"`
	Diagnostics []renderir.Diagnostic  `json:"diagnostics"`
}

type StillResponse struct {
	OutPath     string                `json:"out_path"`
	Frame       int                   `json:"frame"`
	TimeMs      int64                 `json:"time_ms"`
	Width       int                   `json:"width"`
	Height      int                   `json:"height"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

type RenderResponse struct {
	Stats       *sink.RenderStats     `json:"stats"`
	Diagnostics []renderir.Diagnostic `json:"diagnostics"`
}

func Ingest(ctx context.Context, req IngestRequest) (*IngestResponse, error) {
	if req.InputPath == "" {
		return nil, fmt.Errorf("engine: ingest requires input media path")
	}
	if req.OutDir == "" {
		return nil, fmt.Errorf("engine: ingest requires output take directory")
	}

	spec, err := mediadecode.ProbeMedia(req.InputPath)
	if err != nil {
		return nil, err
	}

	absOut, err := filepath.Abs(req.OutDir)
	if err != nil {
		return nil, err
	}
	mediaDir := filepath.Join(absOut, "media")
	proxyDir := filepath.Join(absOut, "proxy")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(proxyDir, 0o755); err != nil {
		return nil, err
	}

	baseName := filepath.Base(req.InputPath)
	dstMedia := filepath.Join(mediaDir, baseName)
	if err := copyFile(req.InputPath, dstMedia); err != nil {
		return nil, fmt.Errorf("engine: copy media: %w", err)
	}
	spec.Path = filepath.ToSlash(filepath.Join("media", baseName))

	var markers []take.Marker
	if req.MarkersPath != "" {
		raw, err := os.ReadFile(req.MarkersPath)
		if err != nil {
			return nil, fmt.Errorf("engine: read markers %s: %w", req.MarkersPath, err)
		}
		if err := json.Unmarshal(raw, &markers); err != nil {
			return nil, fmt.Errorf("engine: decode markers %s: %w", req.MarkersPath, err)
		}
	}

	var events []take.Event
	if req.EventsPath != "" {
		raw, err := os.ReadFile(req.EventsPath)
		if err != nil {
			return nil, fmt.Errorf("engine: read events %s: %w", req.EventsPath, err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var ev take.Event
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				return nil, fmt.Errorf("engine: decode events line %d: %w", i+1, err)
			}
			events = append(events, ev)
		}
	}

	takeID := req.ID
	if takeID == "" {
		takeID = strings.TrimSuffix(baseName, filepath.Ext(baseName))
	}

	contactSheetAbs := filepath.Join(proxyDir, "contact-sheet.jpg")
	if err := sink.RenderContactSheet(ctx, dstMedia, spec, contactSheetAbs); err != nil {
		return nil, fmt.Errorf("engine: render contact sheet: %w", err)
	}

	bundle := &take.Bundle{
		Dir: absOut,
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            takeID,
			CreatedAt:     time.Now().UTC().Format(time.RFC3339),
			Source:        spec,
			Product:       req.Product,
			Proxy: take.ProxyMeta{
				ContactSheet: "proxy/contact-sheet.jpg",
			},
		},
		Events:  events,
		Markers: markers,
	}

	if err := take.Write(absOut, bundle); err != nil {
		return nil, err
	}

	return &IngestResponse{
		Bundle:      bundle.Summary(),
		Diagnostics: []renderir.Diagnostic{},
	}, nil
}

func InspectTake(dir string) (*take.Summary, error) {
	b, err := take.Load(dir)
	if err != nil {
		return nil, err
	}
	s := b.Summary()
	return &s, nil
}

func CompileProject(ctx context.Context, projectPath string) (*compiler.CompileResult, error) {
	proj, err := authoring.LoadProject(projectPath)
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Dir(projectPath)
	return compiler.Compile(ctx, compiler.CompileInput{
		Project: proj,
		BaseDir: baseDir,
	})
}

func PreviewSheet(ctx context.Context, projectPath, outPath string) (*PreviewSheetResponse, error) {
	res, err := CompileProject(ctx, projectPath)
	if err != nil {
		return nil, err
	}
	ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeRandomAccess})
	if err != nil {
		return nil, err
	}
	defer ev.Close()

	samples, err := sink.RenderPreviewSheet(ctx, func(ctx context.Context, frame int) (*imageRGBA, error) {
		return ev.EvalFrame(ctx, res.Timeline, frame)
	}, res.Timeline, outPath)
	if err != nil {
		return nil, err
	}

	absOut, _ := filepath.Abs(outPath)
	return &PreviewSheetResponse{
		OutPath:     absOut,
		Samples:     samples,
		Diagnostics: res.Diagnostics,
	}, nil
}

func Still(ctx context.Context, projectPath, atExpr, outPath string) (*StillResponse, error) {
	res, err := CompileProject(ctx, projectPath)
	if err != nil {
		return nil, err
	}
	frame, err := parseAtSpec(atExpr, res.Timeline)
	if err != nil {
		return nil, err
	}

	ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeRandomAccess})
	if err != nil {
		return nil, err
	}
	defer ev.Close()

	img, err := ev.EvalFrame(ctx, res.Timeline, frame)
	if err != nil {
		return nil, err
	}
	if err := sink.WritePNG(img, outPath); err != nil {
		return nil, err
	}

	absOut, _ := filepath.Abs(outPath)
	return &StillResponse{
		OutPath:     absOut,
		Frame:       frame,
		TimeMs:      res.Timeline.FPS.FrameToMs(frame),
		Width:       res.Timeline.Width,
		Height:      res.Timeline.Height,
		Diagnostics: res.Diagnostics,
	}, nil
}

func Render(ctx context.Context, projectPath, outPath string, opts sink.RenderOptions) (*RenderResponse, error) {
	res, err := CompileProject(ctx, projectPath)
	if err != nil {
		return nil, err
	}
	tl := res.Timeline

	hasVideo := false
	for _, c := range tl.Clips {
		if c.Segment != nil && c.Segment.SourceKind == take.SourceVideo {
			hasVideo = true
			break
		}
	}

	// For sequential video streams, use ModeSequential with a single evaluator for zero-seek throughput;
	// for static-only timelines, parallelize across CPU cores for fast 1080p/60fps rendering.
	decodeMode := mediadecode.ModeSequential
	if opts.Workers <= 0 {
		if hasVideo {
			opts.Workers = 1
		} else {
			opts.Workers = min(runtime.NumCPU(), 6)
		}
	}
	if opts.Workers > 1 {
		decodeMode = mediadecode.ModeRandomAccess
	}

	ev, err := eval.NewEvaluator(eval.Options{DecodeMode: decodeMode})
	if err != nil {
		return nil, err
	}
	defer ev.Close()

	stats, err := sink.RenderMP4(ctx, func(ctx context.Context, frame int) (*imageRGBA, error) {
		return ev.EvalFrame(ctx, tl, frame)
	}, tl, outPath, opts)
	if err != nil {
		return nil, err
	}

	absOut, _ := filepath.Abs(outPath)
	stats.OutPath = absOut
	return &RenderResponse{
		Stats:       stats,
		Diagnostics: res.Diagnostics,
	}, nil
}

func parseAtSpec(s string, tl *renderir.Timeline) (int, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if s == "" {
		return 0, nil
	}
	var frame int
	switch {
	case strings.HasPrefix(s, "f"):
		n, err := strconv.Atoi(strings.TrimPrefix(s, "f"))
		if err != nil {
			return 0, fmt.Errorf("engine: invalid frame spec %q: %w", s, err)
		}
		frame = n
	case strings.HasSuffix(s, "ms"):
		ms, err := strconv.ParseInt(strings.TrimSuffix(s, "ms"), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("engine: invalid ms spec %q: %w", s, err)
		}
		frame = tl.FPS.MsToFrame(ms)
	case strings.HasSuffix(s, "s"):
		sec, err := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64)
		if err != nil {
			return 0, fmt.Errorf("engine: invalid seconds spec %q: %w", s, err)
		}
		frame = tl.FPS.MsToFrame(int64(sec * 1000))
	default:
		// Bare integer treated as frame index
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("engine: invalid --at value %q (use e.g. 1500ms, 1.5s, f90, or 90)", s)
		}
		frame = n
	}
	if frame < 0 {
		frame = 0
	}
	if tl.TotalFrames > 0 && frame >= tl.TotalFrames {
		frame = tl.TotalFrames - 1
	}
	return frame, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

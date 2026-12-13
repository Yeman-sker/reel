package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"reel/internal/capture"
	"reel/internal/draft"
	"reel/internal/engine"
	"reel/internal/library"
	"reel/internal/sink"
	"reel/pkg/authoring"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "reel: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}

	switch args[0] {
	case "ingest":
		return cmdIngest(ctx, args[1:])
	case "inspect":
		return cmdInspect(args[1:])
	case "analyze":
		return cmdAnalyze(ctx, args[1:])
	case "draft":
		return cmdDraft(ctx, args[1:])
	case "compile":
		return cmdCompile(ctx, args[1:])
	case "preview-sheet":
		return cmdPreviewSheet(ctx, args[1:])
	case "still":
		return cmdStill(ctx, args[1:])
	case "render":
		return cmdRender(ctx, args[1:])
	case "themes":
		return cmdThemes(args[1:])
	case "windows":
		return cmdWindows(ctx, args[1:])
	case "record":
		return cmdRecord(ctx, args[1:])
	case "-h", "--help", "help":
		printUsage()
		return nil
	default:
		return fmt.Errorf("unknown command %q (run 'reel help')", args[0])
	}
}

func cmdIngest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	inPath := fs.String("in", "", "input media file (PNG/JPEG/MP4/MOV)")
	outDir := fs.String("out", "", "output Take Bundle directory")
	id := fs.String("id", "", "optional take id")
	prodID := fs.String("product-id", "", "optional product id")
	prodName := fs.String("product-name", "", "optional product name")
	prodTag := fs.String("product-tagline", "", "optional product tagline")
	prodAccent := fs.String("product-accent", "", "optional product accent hex color")
	prodRev := fs.String("product-revision", "", "optional product revision")
	markersPath := fs.String("markers", "", "optional markers JSON file")
	eventsPath := fs.String("events", "", "optional events JSONL file")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if *inPath == "" && fs.NArg() > 0 {
		*inPath = fs.Arg(0)
	}
	if *outDir == "" && fs.NArg() > 1 {
		*outDir = fs.Arg(1)
	}

	var prod *take.ProductMeta
	if *prodID != "" || *prodName != "" {
		prod = &take.ProductMeta{
			ID:          *prodID,
			Name:        *prodName,
			Tagline:     *prodTag,
			AccentColor: *prodAccent,
			Revision:    *prodRev,
		}
	}

	resp, err := engine.Ingest(ctx, engine.IngestRequest{
		InputPath:   *inPath,
		OutDir:      *outDir,
		ID:          *id,
		Product:     prod,
		MarkersPath: *markersPath,
		EventsPath:  *eventsPath,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	fmt.Printf("Ingested take %q -> %s (%s %dx%d, %dms, %d markers, %d events)\n",
		resp.Bundle.ID, resp.Bundle.Dir, resp.Bundle.Source.Kind,
		resp.Bundle.Source.Width, resp.Bundle.Source.Height,
		resp.Bundle.Source.DurationMs, resp.Bundle.MarkerCount, resp.Bundle.EventCount)
	if resp.Bundle.ContactSheet != "" {
		fmt.Printf("Contact sheet: %s\n", resp.Bundle.ContactSheet)
	}
	return nil
}

func cmdInspect(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: reel inspect take <dir> [--json]")
	}
	if args[0] != "take" {
		return fmt.Errorf("unknown inspect target %q (expected 'take')", args[0])
	}
	fs := flag.NewFlagSet("inspect take", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args[1:])); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: reel inspect take <dir> [--json]")
	}
	summary, err := engine.InspectTake(fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(map[string]any{
			"take":        summary,
			"diagnostics": []any{},
		})
	}
	fmt.Printf("Take: %s (%s)\n", summary.ID, summary.Dir)
	fmt.Printf("Source: %s %dx%d (%dms)\n", summary.Source.Kind, summary.Source.Width, summary.Source.Height, summary.Source.DurationMs)
	if summary.Product != nil {
		fmt.Printf("Product: %s (%s)\n", summary.Product.Name, summary.Product.ID)
	}
	fmt.Printf("Telemetry: %d events, %d markers\n", summary.EventCount, summary.MarkerCount)
	if summary.ContactSheet != "" {
		fmt.Printf("Contact sheet: %s\n", summary.ContactSheet)
	}
	return nil
}

func cmdAnalyze(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("analyze", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	pos := fs.Args()
	if len(pos) < 2 || pos[0] != "take" {
		return fmt.Errorf("usage: reel analyze take <take-dir> [--json]")
	}
	analysis, err := engine.AnalyzeTake(ctx, pos[1])
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(analysis)
	}
	fmt.Printf("Take Analysis: %s (%dms, %d sampled frames)\n", analysis.TakeID, analysis.DurationMs, analysis.SampledFrames)
	fmt.Printf("  idle_spans: %d, scene_cuts: %d, hotspots: %d, highlights: %d\n",
		len(analysis.IdleSpans), len(analysis.SceneCuts), len(analysis.Hotspots), len(analysis.Highlights))
	if analysis.AnalysisPath != "" {
		fmt.Printf("  saved -> %s\n", analysis.AnalysisPath)
	}
	return nil
}

func cmdCompile(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "run Lowering Pass without rendering")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: reel compile <project.reel.json> [--dry-run] [--json]")
	}
	_ = *dryRun
	res, err := engine.CompileProject(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(res)
	}
	tl := res.Timeline
	fmt.Printf("Compiled %q (%s): %dx%d @ %.2ffps, %d frames (%.2fs), %d clips, %d transitions, %d samples\n",
		tl.ProjectID, tl.ThemeID, tl.Width, tl.Height, tl.FPS.FPS(),
		tl.TotalFrames, float64(tl.DurationMs)/1000.0, len(tl.Clips), len(tl.Transitions), len(tl.SemanticSamples))
	for _, d := range res.Diagnostics {
		fmt.Printf("  [%s] %s (%s): %s\n", d.Severity, d.Code, d.NodeID, d.Message)
	}
	return nil
}

func cmdPreviewSheet(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("preview-sheet", flag.ContinueOnError)
	outPath := fs.String("out", "", "output preview-sheet PNG path")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 || *outPath == "" {
		return fmt.Errorf("usage: reel preview-sheet <project.reel.json> --out <path.png> [--json]")
	}
	resp, err := engine.PreviewSheet(ctx, fs.Arg(0), *outPath)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	fmt.Printf("Wrote preview sheet (%d samples) -> %s\n", len(resp.Samples), resp.OutPath)
	return nil
}

func cmdStill(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("still", flag.ContinueOnError)
	at := fs.String("at", "0ms", "timestamp or frame (e.g. 1500ms, 1.5s, f90, 90)")
	outPath := fs.String("out", "", "output still PNG path")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 || *outPath == "" {
		return fmt.Errorf("usage: reel still <project.reel.json> --at <ms|frame> --out <path.png> [--json]")
	}
	resp, err := engine.Still(ctx, fs.Arg(0), *at, *outPath)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	fmt.Printf("Wrote still frame %d (%dms, %dx%d) -> %s\n",
		resp.Frame, resp.TimeMs, resp.Width, resp.Height, resp.OutPath)
	return nil
}

func cmdRender(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	outPath := fs.String("out", "", "output MP4 path")
	codec := fs.String("codec", "h264_videotoolbox", "video codec (h264_videotoolbox, hevc_videotoolbox, libx264)")
	bitrate := fs.String("bitrate", "14M", "target video bitrate")
	workers := fs.Int("workers", 0, "parallel frame workers (0 = auto)")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: reel render <project.reel.json> [--out <path.mp4>] [--json]")
	}
	projPath := fs.Arg(0)
	resolvedOut := strings.TrimSpace(*outPath)
	if resolvedOut == "" {
		if err := library.EnsureDirs(); err != nil {
			return err
		}
		projID := strings.TrimSuffix(projPath, ".reel.json")
		if raw, err := os.ReadFile(projPath); err == nil {
			var proj authoring.Project
			if err := json.Unmarshal(raw, &proj); err == nil && strings.TrimSpace(proj.ID) != "" {
				projID = proj.ID
			}
		}
		resolvedOut = library.DefaultExportPath(projID, ".mp4")
	}
	resp, err := engine.Render(ctx, projPath, resolvedOut, sink.RenderOptions{
		Codec:   *codec,
		Bitrate: *bitrate,
		Workers: *workers,
	})
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	st := resp.Stats
	fmt.Printf("Rendered %s (%dx%d @ %.2ffps, %d frames, %.2fs, %s, %d bytes in %dms)\n",
		st.OutPath, st.Width, st.Height, st.FPS, st.TotalFrames,
		float64(st.DurationMs)/1000.0, st.Codec, st.FileBytes, st.ElapsedMs)
	return nil
}

func cmdThemes(args []string) error {
	fs := flag.NewFlagSet("themes", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	list := theme.List()
	if *asJSON {
		return writeJSON(map[string]any{"themes": list})
	}
	for _, t := range list {
		fmt.Printf("- %s (%s)\n", t.ID, t.Name)
	}
	return nil
}

func cmdWindows(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("windows", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	resp, err := engine.ListWindows(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	for _, w := range resp.Windows {
		fmt.Printf("PID %-6d  WID %-6d  %-24s  (%s)  %.0fx%.0f @ (%.0f,%.0f)  %s\n",
			w.PID, w.WindowID, w.AppName, w.BundleID, w.W, w.H, w.X, w.Y, w.Title)
	}
	return nil
}

func cmdRecord(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	appName := fs.String("app", "", "target macOS application name (ScreenCaptureKit background window capture)")
	bundleID := fs.String("bundle-id", "", "target macOS bundle identifier")
	pid := fs.Int("pid", 0, "target process ID")
	windowID := fs.Uint("window-id", 0, "target macOS window ID (desktopIndependentWindow)")
	regionStr := fs.String("region", "", "explicit capture region x,y,w,h")
	urlFlag := fs.String("url", "", "target Web URL for headless Chrome/CDP capture")
	cdpWS := fs.String("cdp-ws", "", "existing Chrome DevTools Protocol WebSocket URL")
	viewportStr := fs.String("viewport", "1440x900", "Web capture viewport WxH (e.g. 1440x900)")
	selectorsStr := fs.String("selectors", "", "comma-separated CSS selectors to include in ui_bounds.json")
	scriptPath := fs.String("script", "", "declarative ActionScript JSON file for automated Web/CDP recording")
	durationStr := fs.String("duration", "", "recording duration (e.g. 5s, 10s; optional when --script is set)")
	outDir := fs.String("out", "", "output Take Bundle directory")
	id := fs.String("id", "", "optional take id")
	prodID := fs.String("product-id", "", "optional product id")
	prodName := fs.String("product-name", "", "optional product name")
	prodTag := fs.String("product-tagline", "", "optional product tagline")
	prodAccent := fs.String("product-accent", "", "optional product accent hex color")
	prodRev := fs.String("product-revision", "", "optional product revision")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	if *outDir == "" {
		return fmt.Errorf("usage: reel record [--app <name> | --region x,y,w,h | --url <url>] [--script <actions.json>] [--duration 5s] --out <take-dir> [--json]")
	}
	var actions []capture.ActionStep
	if strings.TrimSpace(*scriptPath) != "" {
		var err error
		actions, err = capture.LoadActionScript(*scriptPath)
		if err != nil {
			return err
		}
	}
	var dur time.Duration
	if strings.TrimSpace(*durationStr) != "" {
		var err error
		dur, err = time.ParseDuration(*durationStr)
		if err != nil || dur <= 0 {
			return fmt.Errorf("invalid --duration %q: %w", *durationStr, err)
		}
	} else if len(actions) == 0 {
		dur = 5 * time.Second
	}

	target := capture.RecordTarget{
		WindowID: uint32(*windowID),
		AppName:  *appName,
		BundleID: *bundleID,
		PID:      *pid,
		URL:      *urlFlag,
		CDPWS:    *cdpWS,
	}
	if *urlFlag != "" || *cdpWS != "" {
		vw, vh, err := capture.ParseViewport(*viewportStr)
		if err != nil {
			return err
		}
		target.ViewportW = vw
		target.ViewportH = vh
		if strings.TrimSpace(*selectorsStr) != "" {
			for _, s := range strings.Split(*selectorsStr, ",") {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					target.Selectors = append(target.Selectors, trimmed)
				}
			}
		}
	}
	if *regionStr != "" {
		reg, err := capture.ParseRegion(*regionStr)
		if err != nil {
			return err
		}
		target.Region = &reg
	}

	var prod *take.ProductMeta
	if *prodID != "" || *prodName != "" {
		prod = &take.ProductMeta{
			ID:          *prodID,
			Name:        *prodName,
			Tagline:     *prodTag,
			AccentColor: *prodAccent,
			Revision:    *prodRev,
		}
	}

	resp, err := engine.Record(ctx, capture.RecordConfig{
		OutDir:   *outDir,
		TakeID:   *id,
		Target:   target,
		Duration: dur,
		Product:  prod,
		Actions:  actions,
	})
	if err != nil {
		if *asJSON && capture.IsPermissionError(err) {
			_ = writeJSON(map[string]any{"error": err})
		}
		return err
	}
	if *asJSON {
		return writeJSON(resp)
	}
	fmt.Printf("Recorded take %q -> %s (%dx%d, %dms, %d events, %d markers)\n",
		resp.Bundle.ID, resp.Bundle.Dir, resp.Bundle.Source.Width, resp.Bundle.Source.Height,
		resp.Bundle.Source.DurationMs, resp.Bundle.EventCount, resp.Bundle.MarkerCount)
	return nil
}

type stringSliceFlag []string

func (s *stringSliceFlag) String() string { return strings.Join(*s, ",") }
func (s *stringSliceFlag) Set(v string) error {
	if strings.TrimSpace(v) != "" {
		*s = append(*s, v)
	}
	return nil
}

func cmdDraft(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("draft", flag.ContinueOnError)
	var takeDirs stringSliceFlag
	fs.Var(&takeDirs, "take", "input Take Bundle directory (repeatable)")
	style := fs.String("style", "keynote", "director style: keynote | social | editorial")
	aspect := fs.String("aspect", "16:9", "aspect ratio: 16:9 | 9:16 | 1:1 | poster (1:1.414)")
	themeID := fs.String("theme", "", "optional theme override (kyoto-paper | studio-dark)")
	wallpaper := fs.String("wallpaper", "", "optional wallpaper image path (defaults to native macOS .heic)")
	title := fs.String("title", "", "optional title override")
	subtitle := fs.String("subtitle", "", "optional subtitle override")
	outPath := fs.String("out", "", "output project.reel.json path")
	asJSON := fs.Bool("json", false, "output structured JSON")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return err
	}
	for _, pos := range fs.Args() {
		if strings.TrimSpace(pos) != "" {
			takeDirs = append(takeDirs, pos)
		}
	}
	if len(takeDirs) == 0 {
		return fmt.Errorf("usage: reel draft --take <dir>... [--style keynote|social|editorial] [--aspect 16:9|9:16|1:1|poster] --out <project.reel.json>")
	}
	if *outPath == "" {
		return fmt.Errorf("draft requires --out <project.reel.json>")
	}

	res, err := draft.Generate(ctx, draft.Options{
		TakeDirs:  takeDirs,
		Style:     draft.NormalizeStyle(*style),
		Aspect:    authoring.NormalizeAspect(*aspect),
		Theme:     *themeID,
		Wallpaper: *wallpaper,
		Title:     *title,
		Subtitle:  *subtitle,
		OutPath:   *outPath,
	})
	if err != nil {
		return err
	}
	if res.ProjectPath != "" {
		_ = library.RecordRecentProject(res.ProjectPath)
	}
	if *asJSON {
		return writeJSON(res)
	}
	fmt.Printf("Drafted %s project (%s, %s) -> %s (%d takes, %d camera cues, %d callouts, %d speed ramps)\n",
		res.Style, res.Aspect, res.Project.Theme, res.ProjectPath,
		res.Summary.TakeCount, res.Summary.CameraCues, res.Summary.Callouts, res.Summary.SpeedRamps)
	return nil
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// reorderFlags allows flags to appear after positional arguments (e.g. "reel compile proj.json --dry-run --json").
func reorderFlags(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				// Only consume next token for non-bool flags
				if !isBoolFlag(a) {
					i++
					flags = append(flags, args[i])
				}
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func isBoolFlag(f string) bool {
	name := strings.TrimLeft(f, "-")
	switch name {
	case "json", "dry-run", "h", "help":
		return true
	}
	return false
}

func printUsage() {
	fmt.Println(`reel - Deterministic product demo & showreel engine

Commands:
  reel ingest --in <media> --out <take-dir> [options] [--json]
  reel inspect take <take-dir> [--json]
  reel analyze <take-dir> [--json]
  reel draft --take <dir>... [--style keynote|social|editorial] [--aspect 16:9|9:16|1:1|poster] --out <project.reel.json> [--json]
  reel compile <project.reel.json> [--dry-run] [--json]
  reel preview-sheet <project.reel.json> --out <path.png> [--json]
  reel still <project.reel.json> --at <ms|frame> --out <path.png> [--json]
  reel render <project.reel.json> --out <path.mp4> [--json]
  reel windows [--json]
  reel record [--app <name> | --region x,y,w,h] --duration 5s --out <take-dir> [--json]
  reel themes [--json]`)
}

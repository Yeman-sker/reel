package draft

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"reel/internal/analyze"
	"reel/pkg/authoring"
	"reel/pkg/take"
	"reel/pkg/theme"
)

type Style string

const (
	StyleKeynote   Style = "keynote"
	StyleSocial    Style = "social"
	StyleEditorial Style = "editorial"
)

func NormalizeStyle(raw string) Style {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "social":
		return StyleSocial
	case "editorial":
		return StyleEditorial
	default:
		return StyleKeynote
	}
}

type Options struct {
	TakeDirs  []string
	Style     Style
	Aspect    authoring.AspectRatio
	Theme     string
	Wallpaper string
	Title     string
	Subtitle  string
	OutPath   string
}

type Result struct {
	Project     *authoring.Project     `json:"project"`
	ProjectPath string                 `json:"project_path,omitempty"`
	Style       Style                  `json:"style"`
	Aspect      authoring.AspectRatio  `json:"aspect"`
	Analyses    []*analyze.TakeAnalysis `json:"analyses"`
	Summary     Summary                `json:"summary"`
}

type Summary struct {
	TakeCount       int    `json:"take_count"`
	CameraCues      int    `json:"camera_cues"`
	Callouts        int    `json:"callouts"`
	SpeedRamps      int    `json:"speed_ramps"`
	Transitions     int    `json:"transitions"`
	PerspectiveTilt bool   `json:"perspective_tilt"`
	Wallpaper       string `json:"wallpaper,omitempty"`
}

type stylePreset struct {
	titleDurMs      int64
	eyebrow         string
	transitionStyle authoring.TransitionStyle
	transitionMs    int64
	baseZoom        float64
	maxZoom         float64
	spotlight       float64
	holdMs          int64
	maxRampRate     float64
	perspectiveTilt bool
	defaultTheme    string
}

func presetFor(s Style) stylePreset {
	switch s {
	case StyleSocial:
		return stylePreset{
			titleDurMs:      900,
			eyebrow:         "QUICK LOOK",
			transitionStyle: authoring.TransitionSlidePush,
			transitionMs:    360,
			baseZoom:        1.48,
			maxZoom:         1.55,
			spotlight:       0.74,
			holdMs:          750,
			maxRampRate:     3.0,
			perspectiveTilt: true,
			defaultTheme:    theme.StudioID,
		}
	case StyleEditorial:
		return stylePreset{
			titleDurMs:      1500,
			eyebrow:         "FEATURE STUDY",
			transitionStyle: authoring.TransitionCrossfade,
			transitionMs:    520,
			baseZoom:        1.36,
			maxZoom:         1.46,
			spotlight:       0.66,
			holdMs:          1150,
			maxRampRate:     2.2,
			perspectiveTilt: false,
			defaultTheme:    theme.KyotoID,
		}
	default: // keynote
		return stylePreset{
			titleDurMs:      1300,
			eyebrow:         "INTRODUCING",
			transitionStyle: authoring.TransitionZoomCut,
			transitionMs:    420,
			baseZoom:        1.44,
			maxZoom:         1.54,
			spotlight:       0.72,
			holdMs:          950,
			maxRampRate:     2.6,
			perspectiveTilt: true,
			defaultTheme:    theme.KyotoID,
		}
	}
}

// DefaultWallpaperPath picks a crisp, existing high-resolution macOS wallpaper
// when the caller did not specify one explicitly.
func DefaultWallpaperPath() string {
	dir := "/System/Library/Desktop Pictures"
	preferred := []string{
		"Mac Purple.heic",
		"Sequoia.heic",
		"Sequoia Sunrise.heic",
		"Sonoma.heic",
		"Sonoma Horizon.heic",
		"Ventura Graphic.heic",
		"Monterey Graphic.heic",
	}
	for _, name := range preferred {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".heic") {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// Generate analyzes one or more Take Bundles and produces a director-grade
// authoring.Project ready for immediate compilation, rendering, or Studio refinement.
func Generate(ctx context.Context, opts Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(opts.TakeDirs) == 0 {
		return nil, fmt.Errorf("draft: at least one take directory is required")
	}

	style := NormalizeStyle(string(opts.Style))
	preset := presetFor(style)
	aspect := authoring.NormalizeAspect(string(opts.Aspect))

	themeID := strings.TrimSpace(opts.Theme)
	if themeID == "" {
		themeID = preset.defaultTheme
	}
	if _, ok := theme.Get(themeID); !ok {
		themeID = theme.DefaultID
	}

	wallpaper := strings.TrimSpace(opts.Wallpaper)
	if wallpaper == "" {
		wallpaper = DefaultWallpaperPath()
	}

	type loadedTake struct {
		alias    string
		dir      string
		bundle   *take.Bundle
		analysis *analyze.TakeAnalysis
	}

	loaded := make([]loadedTake, 0, len(opts.TakeDirs))
	takesMap := make(map[string]string, len(opts.TakeDirs))
	analyses := make([]*analyze.TakeAnalysis, 0, len(opts.TakeDirs))

	var outDir string
	if opts.OutPath != "" {
		if absOut, err := filepath.Abs(opts.OutPath); err == nil {
			outDir = filepath.Dir(absOut)
		}
	}

	for i, rawDir := range opts.TakeDirs {
		absDir, err := filepath.Abs(rawDir)
		if err != nil {
			return nil, fmt.Errorf("draft: resolve take dir %q: %w", rawDir, err)
		}
		b, err := take.Load(absDir)
		if err != nil {
			return nil, fmt.Errorf("draft: load take %q: %w", absDir, err)
		}
		an, err := loadOrAnalyze(ctx, absDir)
		if err != nil {
			return nil, fmt.Errorf("draft: analyze take %q: %w", absDir, err)
		}
		alias := sanitizeID(b.Manifest.ID)
		if alias == "" {
			alias = fmt.Sprintf("take-%d", i+1)
		}
		if _, dup := takesMap[alias]; dup {
			alias = fmt.Sprintf("%s-%d", alias, i+1)
		}
		storedPath := absDir
		if outDir != "" {
			if rel, err := filepath.Rel(outDir, absDir); err == nil && !strings.HasPrefix(rel, ".."+string(filepath.Separator)+".."+string(filepath.Separator)+"..") {
				storedPath = rel
			}
		}
		takesMap[alias] = storedPath
		analyses = append(analyses, an)
		loaded = append(loaded, loadedTake{
			alias:    alias,
			dir:      absDir,
			bundle:   b,
			analysis: an,
		})
	}

	// Derive Title / Subtitle from options or primary Take product metadata
	title := strings.TrimSpace(opts.Title)
	subtitle := strings.TrimSpace(opts.Subtitle)
	firstProd := loaded[0].bundle.Manifest.Product
	if title == "" {
		if firstProd != nil && strings.TrimSpace(firstProd.Name) != "" {
			title = strings.TrimSpace(firstProd.Name)
		} else {
			title = humanizeSlug(loaded[0].bundle.Manifest.ID)
		}
	}
	if subtitle == "" {
		if firstProd != nil && strings.TrimSpace(firstProd.Tagline) != "" {
			subtitle = strings.TrimSpace(firstProd.Tagline)
		} else {
			subtitle = "Automated product walkthrough"
		}
	}

	comp := make([]authoring.Node, 0, len(loaded)*2)

	summary := Summary{
		TakeCount:       len(loaded),
		PerspectiveTilt: preset.perspectiveTilt,
		Wallpaper:       wallpaper,
	}

	for i, lt := range loaded {
		if i > 0 {
			trID := fmt.Sprintf("tr-%d", i)
			comp = append(comp, authoring.Node{
				ID:   trID,
				Kind: authoring.NodeTransition,
				Transition: &authoring.TransitionSpec{
					Style:      preset.transitionStyle,
					DurationMs: preset.transitionMs,
				},
			})
			summary.Transitions++
		}

		durMs := lt.analysis.DurationMs
		if durMs <= 0 {
			durMs = lt.bundle.Manifest.Source.DurationMs
		}
		if durMs <= 0 {
			durMs = 3000
		}

		ramps := buildSpeedRamps(lt.analysis.IdleSpans, durMs, preset.maxRampRate)
		camPath := buildCameraPath(lt.alias, lt.analysis, durMs, preset)

		summary.SpeedRamps += len(ramps)
		summary.CameraCues += len(camPath)

		segNode := authoring.Node{
			ID:   fmt.Sprintf("seg-%s", lt.alias),
			Kind: authoring.NodeSegment,
			Segment: &authoring.SegmentSpec{
				Take:       lt.alias,
				InMs:       0,
				OutMs:      durMs,
				SpeedRamps: ramps,
				CameraPath: camPath,
			},
		}
		if lt.bundle.Manifest.Source.Kind == take.SourceImage {
			segNode.DurationMs = max(durMs, 2600)
			segNode.Segment.OutMs = 0
		}
		comp = append(comp, segNode)
	}

	boolTrue := true
	persp := preset.perspectiveTilt
	projID := sanitizeID(title)
	if projID == "" {
		projID = "reel-draft"
	}
	projID = fmt.Sprintf("%s-%s", projID, style)

	proj := &authoring.Project{
		SchemaVersion:    authoring.SchemaVersion,
		ID:               projID,
		Title:            title,
		Theme:            themeID,
		ShowCursor:       &boolTrue,
		CursorStyle:      "cua",
		ShowRipples:      &boolTrue,
		ShowKeystrokes:   &boolTrue,
		UseProductAccent: &boolTrue,
		PerspectiveTilt:  &persp,
		Wallpaper:        wallpaper,
		Output: authoring.OutputSpec{
			Aspect: aspect,
			FPSNum: 60,
			FPSDen: 1,
		},
		Takes:       takesMap,
		Composition: comp,
	}

	if err := proj.Validate(); err != nil {
		return nil, fmt.Errorf("draft: generated invalid project: %w", err)
	}

	res := &Result{
		Project:  proj,
		Style:    style,
		Aspect:   aspect,
		Analyses: analyses,
		Summary:  summary,
	}

	if opts.OutPath != "" {
		absOut, err := filepath.Abs(opts.OutPath)
		if err != nil {
			return nil, fmt.Errorf("draft: resolve out path: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
			return nil, fmt.Errorf("draft: mkdir %s: %w", filepath.Dir(absOut), err)
		}
		raw, err := json.MarshalIndent(proj, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("draft: marshal project: %w", err)
		}
		raw = append(raw, '\n')
		if err := os.WriteFile(absOut, raw, 0o644); err != nil {
			return nil, fmt.Errorf("draft: write %s: %w", absOut, err)
		}
		res.ProjectPath = absOut
	}

	return res, nil
}

func loadOrAnalyze(ctx context.Context, takeDir string) (*analyze.TakeAnalysis, error) {
	anPath := filepath.Join(takeDir, "telemetry", "analysis.json")
	if raw, err := os.ReadFile(anPath); err == nil && len(raw) > 0 {
		var an analyze.TakeAnalysis
		if err := json.Unmarshal(raw, &an); err == nil && an.DurationMs > 0 {
			an.AnalysisPath = anPath
			return &an, nil
		}
	}
	return analyze.AnalyzeTake(ctx, takeDir)
}

func buildSpeedRamps(idles []analyze.IdleSpan, durMs int64, maxRate float64) []authoring.SpeedRampSpec {
	if len(idles) == 0 || durMs <= 0 {
		return nil
	}
	sorted := make([]analyze.IdleSpan, len(idles))
	copy(sorted, idles)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartMs < sorted[j].StartMs })

	var ramps []authoring.SpeedRampSpec
	var lastEnd int64
	for _, span := range sorted {
		from := span.StartMs
		to := span.EndMs
		if from < lastEnd {
			from = lastEnd
		}
		if to > durMs {
			to = durMs
		}
		if to-from < 700 {
			continue
		}
		rate := span.SuggestedSpeed
		if rate < 2.0 {
			rate = 2.0
		}
		if rate > maxRate {
			rate = maxRate
		}
		if rate > 3.0 {
			rate = 3.0
		}
		rate = math.Round(rate*10) / 10
		ramps = append(ramps, authoring.SpeedRampSpec{
			FromMs: from,
			ToMs:   to,
			Rate:   rate,
		})
		lastEnd = to
	}
	return ramps
}

func buildCameraCues(alias string, an *analyze.TakeAnalysis, durMs int64, preset stylePreset) []authoring.CameraCue {
	const minCueGapMs = 1600

	type candidate struct {
		tMs       int64
		targetUI  string
		focusRect *take.NormalizedRect
		score     float64
	}

	var cands []candidate
	for _, h := range an.Highlights {
		if h.TargetUI == "" && (h.FocusRect == nil || !h.FocusRect.Valid()) {
			continue
		}
		cands = append(cands, candidate{
			tMs:       h.TMs,
			targetUI:  h.TargetUI,
			focusRect: h.FocusRect,
			score:     h.Score,
		})
	}
	if len(cands) == 0 {
		for _, hs := range an.Hotspots {
			if !hs.FocusRect.Valid() {
				continue
			}
			fr := hs.FocusRect
			cands = append(cands, candidate{
				tMs:       hs.TMs,
				targetUI:  hs.TargetUI,
				focusRect: &fr,
				score:     hs.Intensity,
			})
		}
	}
	if len(cands) == 0 {
		return nil
	}

	// Rank by score descending, then pick non-overlapping cues spaced >= 1.6s apart.
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].tMs < cands[j].tMs
	})

	maxCues := int(durMs / 2400)
	if maxCues < 1 {
		maxCues = 1
	}
	if maxCues > 4 {
		maxCues = 4
	}

	var picked []candidate
	for _, c := range cands {
		if len(picked) >= maxCues {
			break
		}
		tooClose := false
		for _, p := range picked {
			diff := c.tMs - p.tMs
			if diff < 0 {
				diff = -diff
			}
			if diff < minCueGapMs {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		picked = append(picked, c)
	}

	// Order chronologically
	sort.Slice(picked, func(i, j int) bool { return picked[i].tMs < picked[j].tMs })

	cues := make([]authoring.CameraCue, 0, len(picked))
	for i, c := range picked {
		atMs := c.tMs - 180
		if atMs < 0 {
			atMs = 0
		}
		holdMs := preset.holdMs
		cueDurMs := holdMs + 650
		if i+1 < len(picked) {
			nextAt := picked[i+1].tMs - 220
			if maxDur := nextAt - atMs - 120; maxDur > 700 && cueDurMs > maxDur {
				cueDurMs = maxDur
				holdMs = max(cueDurMs-500, 350)
			}
		}
		if durMs > 0 && atMs+cueDurMs > durMs {
			cueDurMs = max(durMs-atMs, 600)
			holdMs = min(holdMs, max(cueDurMs-350, 250))
		}

		zoom := preset.baseZoom
		if c.focusRect != nil && c.focusRect.Valid() {
			area := c.focusRect.W * c.focusRect.H
			if area < 0.08 {
				zoom = preset.maxZoom
			} else if area > 0.35 {
				zoom = math.Max(1.35, preset.baseZoom-0.06)
			}
		}
		zoom = math.Round(zoom*100) / 100

		cue := authoring.CameraCue{
			ID:         fmt.Sprintf("cam-%s-%d", alias, i+1),
			At:         fmt.Sprintf("%dms", atMs),
			DurationMs: cueDurMs,
			HoldMs:     holdMs,
			Zoom:       zoom,
			Spotlight:  preset.spotlight,
		}
		if c.targetUI != "" {
			cue.TargetUI = c.targetUI
		} else if c.focusRect != nil {
			fr := *c.focusRect
			cue.FocusRect = &fr
		}
		cues = append(cues, cue)
	}
	return cues
}

// buildCameraPath creates a continuous cinematic camera_path from up to 4 curated
// highlights: slow push-in establish -> tight close-up -> hold-zoom pan-follow -> pull-back settle.
func buildCameraPath(alias string, an *analyze.TakeAnalysis, durMs int64, preset stylePreset) []authoring.CameraPose {
	cues := buildCameraCues(alias, an, durMs, preset)
	if len(cues) == 0 {
		return nil
	}

	poses := make([]authoring.CameraPose, 0, len(cues)+3)
	// Act 1: Establish wide shot (1.00x)
	poses = append(poses, authoring.CameraPose{
		ID:           fmt.Sprintf("pose-%s-establish", alias),
		At:           "0ms",
		TransitionMs: 0,
		HoldMs:       300,
		Zoom:         1.0,
		Center:       &authoring.CameraPoint{X: 0.5, Y: 0.5},
		Spotlight:    0,
		Ease:         "min_jerk",
	})

	// Curated close-up & pan-follow poses (never snapping back to 1.0x between poses)
	var lastEndMs int64 = 300
	for i, c := range cues {
		var atMs int64
		_, _ = fmt.Sscanf(c.At, "%dms", &atMs)
		if i == 0 && atMs >= 1600 {
			// Gentle breathing push-in before the first close-up
			pushAt := atMs - 850
			poses = append(poses, authoring.CameraPose{
				ID:           fmt.Sprintf("pose-%s-breathe", alias),
				At:           fmt.Sprintf("%dms", pushAt),
				TransitionMs: pushAt - 300,
				HoldMs:       0,
				Zoom:         1.06,
				Center:       &authoring.CameraPoint{X: 0.5, Y: 0.5},
				Spotlight:    0,
				Ease:         "min_jerk",
			})
		}

		zoom := c.Zoom
		if i == 0 {
			zoom = math.Max(zoom, 1.62)
		} else {
			zoom = math.Max(zoom, 1.54)
		}
		zoom = math.Round(zoom*100) / 100

		holdMs := max(c.HoldMs, 900)
		if i+1 < len(cues) {
			var nextAt int64
			_, _ = fmt.Sscanf(cues[i+1].At, "%dms", &nextAt)
			if maxHold := nextAt - atMs - 850; maxHold >= 300 && holdMs > maxHold {
				holdMs = maxHold
			}
		}

		pose := authoring.CameraPose{
			ID:           fmt.Sprintf("pose-%s-%d", alias, i+1),
			At:           fmt.Sprintf("%dms", atMs),
			TransitionMs: 850,
			HoldMs:       holdMs,
			Zoom:         zoom,
			Spotlight:    c.Spotlight * 0.72,
			Ease:         "min_jerk",
		}
		if c.TargetUI != "" {
			pose.TargetUI = c.TargetUI
		} else if c.FocusRect != nil {
			fr := *c.FocusRect
			pose.FocusRect = &fr
		}
		poses = append(poses, pose)
		lastEndMs = atMs + holdMs
	}

	// Final Act: Smooth pull-back settle to full 1.00x panorama
	if durMs >= 3000 && lastEndMs+700 < durMs {
		settleAt := durMs - 650
		if settleAt < lastEndMs+650 {
			settleAt = min(durMs, lastEndMs+850)
		}
		poses = append(poses, authoring.CameraPose{
			ID:           fmt.Sprintf("pose-%s-settle", alias),
			At:           fmt.Sprintf("%dms", settleAt),
			TransitionMs: min(1000, max(settleAt-lastEndMs, 550)),
			HoldMs:       max(durMs-settleAt, 0),
			Zoom:         1.0,
			Center:       &authoring.CameraPoint{X: 0.5, Y: 0.5},
			Spotlight:    0,
			Ease:         "min_jerk",
		})
	}
	return poses
}

func buildCallouts(alias string, b *take.Bundle, an *analyze.TakeAnalysis, durMs int64, cues []authoring.CameraCue) []authoring.CalloutSpec {
	const minCalloutGapMs = 2200

	type coCand struct {
		tMs       int64
		title     string
		subtitle  string
		focusRect *take.NormalizedRect
		priority  int
	}

	var cands []coCand
	for _, m := range b.Markers {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		title := strings.TrimSpace(m.Label)
		if title == "" {
			title = humanizeSlug(m.ID)
		}
		var fr *take.NormalizedRect
		if m.UIBounds != nil && m.UIBounds.Valid() {
			cp := *m.UIBounds
			fr = &cp
		}
		cands = append(cands, coCand{
			tMs:       m.TMs,
			title:     title,
			subtitle:  "Key interaction moment",
			focusRect: fr,
			priority:  2,
		})
	}
	if len(cands) < 2 {
		for _, sc := range an.SceneCuts {
			if sc.TMs < 350 || (durMs > 0 && sc.TMs > durMs-500) {
				continue
			}
			cands = append(cands, coCand{
				tMs:      sc.TMs,
				title:    "Live State Transition",
				subtitle: "Instant visual feedback",
				priority: 1,
			})
		}
	}
	if len(cands) == 0 {
		return nil
	}

	sort.Slice(cands, func(i, j int) bool {
		if cands[i].priority != cands[j].priority {
			return cands[i].priority > cands[j].priority
		}
		return cands[i].tMs < cands[j].tMs
	})

	var picked []coCand
	for _, c := range cands {
		if len(picked) >= 3 {
			break
		}
		tooClose := false
		for _, p := range picked {
			diff := c.tMs - p.tMs
			if diff < 0 {
				diff = -diff
			}
			if diff < minCalloutGapMs {
				tooClose = true
				break
			}
		}
		if tooClose {
			continue
		}
		picked = append(picked, c)
	}
	sort.Slice(picked, func(i, j int) bool { return picked[i].tMs < picked[j].tMs })

	callouts := make([]authoring.CalloutSpec, 0, len(picked))
	for i, c := range picked {
		pos := chooseCalloutPosition(c.tMs, c.focusRect, an.Hotspots, cues)
		coDur := int64(1750)
		if durMs > 0 && c.tMs+coDur > durMs {
			coDur = max(durMs-c.tMs, 750)
		}
		callouts = append(callouts, authoring.CalloutSpec{
			ID:         fmt.Sprintf("co-%s-%d", alias, i+1),
			At:         fmt.Sprintf("%dms", c.tMs),
			DurationMs: coDur,
			Title:      c.title,
			Subtitle:   c.subtitle,
			Position:   pos,
		})
	}
	return callouts
}

// chooseCalloutPosition avoids overlapping the active focus/hotspot quadrant.
func chooseCalloutPosition(tMs int64, explicit *take.NormalizedRect, hotspots []analyze.Hotspot, cues []authoring.CameraCue) string {
	var rect *take.NormalizedRect
	if explicit != nil && explicit.Valid() {
		rect = explicit
	}
	if rect == nil {
		bestDist := int64(1800)
		for i := range hotspots {
			d := hotspots[i].TMs - tMs
			if d < 0 {
				d = -d
			}
			if d < bestDist && hotspots[i].FocusRect.Valid() {
				bestDist = d
				cp := hotspots[i].FocusRect
				rect = &cp
			}
		}
	}
	if rect == nil {
		for i := range cues {
			if cues[i].FocusRect != nil && cues[i].FocusRect.Valid() {
				rect = cues[i].FocusRect
				break
			}
		}
	}
	if rect == nil {
		return "bottom"
	}
	cx, cy := rect.Center()
	if cy > 0.62 {
		return "top"
	}
	if cx > 0.55 {
		return "bottom_left"
	}
	return "bottom"
}

func sanitizeID(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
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

func humanizeSlug(s string) string {
	parts := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	if len(parts) == 0 {
		return "Product Demo"
	}
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}

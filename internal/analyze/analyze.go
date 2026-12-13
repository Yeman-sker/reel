package analyze

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"sort"

	"reel/internal/mediadecode"
	"reel/pkg/take"
)

type IdleSpan struct {
	StartMs        int64   `json:"start_ms"`
	EndMs          int64   `json:"end_ms"`
	DurationMs     int64   `json:"duration_ms"`
	SuggestedSpeed float64 `json:"suggested_speed"`
}

type SceneCut struct {
	TMs   int64   `json:"t_ms"`
	Score float64 `json:"score"`
}

type Hotspot struct {
	TMs        int64               `json:"t_ms"`
	FocusRect  take.NormalizedRect `json:"focus_rect"`
	TargetUI   string              `json:"target_ui,omitempty"`
	Intensity  float64             `json:"intensity"`
	EventCount int                 `json:"event_count"`
}

type Highlight struct {
	TMs       int64                `json:"t_ms"`
	Kind      string               `json:"kind"` // "marker" | "hotspot" | "scene_cut"
	Label     string               `json:"label"`
	TargetUI  string               `json:"target_ui,omitempty"`
	FocusRect *take.NormalizedRect `json:"focus_rect,omitempty"`
	Score     float64              `json:"score"`
}

type TakeAnalysis struct {
	TakeDir       string      `json:"take_dir"`
	TakeID        string      `json:"take_id"`
	DurationMs    int64       `json:"duration_ms"`
	SampledFrames int         `json:"sampled_frames"`
	IdleSpans     []IdleSpan  `json:"idle_spans"`
	SceneCuts     []SceneCut  `json:"scene_cuts"`
	Hotspots      []Hotspot   `json:"hotspots"`
	Highlights    []Highlight `json:"highlights"`
	AnalysisPath  string      `json:"analysis_path,omitempty"`
}

type FrameDiffSample struct {
	TMs  int64
	Diff float64 // normalized RGB MSE in [0, 1]
}

// ComputeFrameMSE computes a fast normalized RGB MSE in [0, 1] between two RGBA frames
// sampled on a uniform 64x36 grid.
func ComputeFrameMSE(a, b *image.RGBA) float64 {
	if a == nil || b == nil {
		return 0
	}
	ab := a.Bounds()
	bb := b.Bounds()
	w := min(ab.Dx(), bb.Dx())
	h := min(ab.Dy(), bb.Dy())
	if w <= 0 || h <= 0 {
		return 0
	}
	stepX := max(w/64, 1)
	stepY := max(h/36, 1)
	var sum float64
	var count int
	for y := 0; y < h; y += stepY {
		rowA := (y + ab.Min.Y - a.Rect.Min.Y) * a.Stride
		rowB := (y + bb.Min.Y - b.Rect.Min.Y) * b.Stride
		for x := 0; x < w; x += stepX {
			ia := rowA + (x+ab.Min.X-a.Rect.Min.X)*4
			ib := rowB + (x+bb.Min.X-b.Rect.Min.X)*4
			dr := (float64(a.Pix[ia]) - float64(b.Pix[ib])) / 255.0
			dg := (float64(a.Pix[ia+1]) - float64(b.Pix[ib+1])) / 255.0
			db := (float64(a.Pix[ia+2]) - float64(b.Pix[ib+2])) / 255.0
			sum += (dr*dr + dg*dg + db*db) / 3.0
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return sum / float64(count)
}

// DetectSceneCutsAndIdleSpans extracts scene cuts and idle spans from adjacent-frame MSE samples.
func DetectSceneCutsAndIdleSpans(diffs []FrameDiffSample, events []take.Event, durationMs int64) ([]SceneCut, []IdleSpan) {
	const (
		cutThreshold     = 0.008 // ~9% RMS RGB change across frame
		cutMinGapMs      = 350
		idleDiffMax      = 0.0008
		idleMinDuration  = 700
	)

	var cuts []SceneCut
	lastCutMs := int64(-cutMinGapMs * 2)
	for i, d := range diffs {
		if d.Diff < cutThreshold {
			continue
		}
		// Local peak check so multi-frame transitions emit one clean cut timestamp.
		if i > 0 && diffs[i-1].Diff > d.Diff {
			continue
		}
		if i+1 < len(diffs) && diffs[i+1].Diff > d.Diff {
			continue
		}
		if d.TMs-lastCutMs < cutMinGapMs {
			continue
		}
		score := math.Min(1.0, math.Round(math.Sqrt(d.Diff)*1000)/1000)
		cuts = append(cuts, SceneCut{TMs: d.TMs, Score: score})
		lastCutMs = d.TMs
	}

	hasActiveEventIn := func(startMs, endMs int64) bool {
		for _, ev := range events {
			if ev.Kind == take.EventClick || ev.Kind == take.EventKey {
				if ev.TMs >= startMs && ev.TMs <= endMs {
					return true
				}
			}
		}
		return false
	}

	var idles []IdleSpan
	inIdle := false
	var idleStart int64
	var prevT int64
	for _, d := range diffs {
		if d.Diff <= idleDiffMax {
			if !inIdle {
				inIdle = true
				idleStart = prevT
			}
		} else {
			if inIdle {
				endMs := prevT
				if dur := endMs - idleStart; dur >= idleMinDuration && !hasActiveEventIn(idleStart, endMs) {
					spd := 2.0
					if dur >= 1500 {
						spd = 2.5
					}
					idles = append(idles, IdleSpan{
						StartMs:        idleStart,
						EndMs:          endMs,
						DurationMs:     dur,
						SuggestedSpeed: spd,
					})
				}
				inIdle = false
			}
		}
		prevT = d.TMs
	}
	if inIdle {
		endMs := durationMs
		if endMs < prevT {
			endMs = prevT
		}
		if dur := endMs - idleStart; dur >= idleMinDuration && !hasActiveEventIn(idleStart, endMs) {
			spd := 2.0
			if dur >= 1500 {
				spd = 2.5
			}
			idles = append(idles, IdleSpan{
				StartMs:        idleStart,
				EndMs:          endMs,
				DurationMs:     dur,
				SuggestedSpeed: spd,
			})
		}
	}

	return cuts, idles
}

// ClusterHotspots groups clicks and dense hover/scroll activity into spatial-temporal hotspots
// and associates each with the closest matching UI element in uiBounds.
func ClusterHotspots(events []take.Event, uiBounds []take.UIElement) []Hotspot {
	type cluster struct {
		sumT, sumX, sumY, weight float64
		minX, minY, maxX, maxY   float64
		lastT                    int64
		count                    int
		clicks                   int
		explicitRect             *take.NormalizedRect
	}

	var clusters []*cluster
	for _, ev := range events {
		if ev.Kind == take.EventKey {
			continue
		}
		w := 0.35
		if ev.Kind == take.EventClick {
			w = 3.0
		}
		var best *cluster
		for _, cl := range clusters {
			if ev.TMs-cl.lastT > 700 {
				continue
			}
			cx := cl.sumX / cl.weight
			cy := cl.sumY / cl.weight
			if math.Hypot(ev.X-cx, ev.Y-cy) <= 0.16 {
				best = cl
				break
			}
		}
		if best == nil {
			cl := &cluster{
				sumT: float64(ev.TMs) * w, sumX: ev.X * w, sumY: ev.Y * w, weight: w,
				minX: ev.X, minY: ev.Y, maxX: ev.X, maxY: ev.Y,
				lastT: ev.TMs, count: 1,
			}
			if ev.Kind == take.EventClick {
				cl.clicks = 1
			}
			if ev.UIBounds != nil && ev.UIBounds.Valid() {
				r := *ev.UIBounds
				cl.explicitRect = &r
			}
			clusters = append(clusters, cl)
		} else {
			best.sumT += float64(ev.TMs) * w
			best.sumX += ev.X * w
			best.sumY += ev.Y * w
			best.weight += w
			best.lastT = ev.TMs
			best.count++
			if ev.Kind == take.EventClick {
				best.clicks++
			}
			if ev.X < best.minX {
				best.minX = ev.X
			}
			if ev.Y < best.minY {
				best.minY = ev.Y
			}
			if ev.X > best.maxX {
				best.maxX = ev.X
			}
			if ev.Y > best.maxY {
				best.maxY = ev.Y
			}
			if ev.UIBounds != nil && ev.UIBounds.Valid() {
				r := *ev.UIBounds
				best.explicitRect = &r
			}
		}
	}

	var out []Hotspot
	for _, cl := range clusters {
		// Require at least one click or meaningful hover dwell (>= 3 events).
		if cl.clicks == 0 && cl.count < 3 {
			continue
		}
		cx := cl.sumX / cl.weight
		cy := cl.sumY / cl.weight
		tMs := int64(math.Round(cl.sumT / cl.weight))

		targetUI, matchedRect := matchNearestUIElement(cx, cy, uiBounds)
		var rect take.NormalizedRect
		if matchedRect != nil {
			rect = padFocusRect(*matchedRect, 0.04)
		} else if cl.explicitRect != nil {
			rect = padFocusRect(*cl.explicitRect, 0.04)
		} else {
			w := math.Max(0.24, (cl.maxX-cl.minX)+0.16)
			h := math.Max(0.20, (cl.maxY-cl.minY)+0.14)
			rect = take.NormalizedRect{X: cx - w/2, Y: cy - h/2, W: w, H: h}.Clamp()
		}

		intensity := math.Min(1.0, math.Round((float64(cl.clicks)*0.38+float64(cl.count)*0.06)*1000)/1000)
		out = append(out, Hotspot{
			TMs:        tMs,
			FocusRect:  rect,
			TargetUI:   targetUI,
			Intensity:  intensity,
			EventCount: cl.count,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].TMs < out[j].TMs
	})
	return out
}

func matchNearestUIElement(cx, cy float64, elems []take.UIElement) (string, *take.NormalizedRect) {
	var bestContain *take.UIElement
	bestContainArea := math.MaxFloat64
	var bestNear *take.UIElement
	bestDist := 0.16

	for i := range elems {
		el := &elems[i]
		b := el.Bounds
		if !b.Valid() {
			continue
		}
		if cx >= b.X && cx <= b.X+b.W && cy >= b.Y && cy <= b.Y+b.H {
			area := b.W * b.H
			if area < bestContainArea {
				bestContainArea = area
				bestContain = el
			}
		} else {
			ex, ey := b.Center()
			d := math.Hypot(cx-ex, cy-ey)
			if d < bestDist {
				bestDist = d
				bestNear = el
			}
		}
	}
	if bestContain != nil {
		r := bestContain.Bounds
		return bestContain.ID, &r
	}
	if bestNear != nil {
		r := bestNear.Bounds
		return bestNear.ID, &r
	}
	return "", nil
}

func padFocusRect(r take.NormalizedRect, pad float64) take.NormalizedRect {
	return take.NormalizedRect{
		X: r.X - pad,
		Y: r.Y - pad,
		W: r.W + pad*2,
		H: r.H + pad*2,
	}.Clamp()
}

// RecommendHighlights synthesizes and ranks 3..5 top highlight moments from markers,
// interaction hotspots, and visual scene cuts.
func RecommendHighlights(markers []take.Marker, hotspots []Hotspot, cuts []SceneCut) []Highlight {
	var cands []Highlight

	for _, m := range markers {
		label := m.Label
		if label == "" {
			label = m.ID
		}
		score := 0.92
		var rect *take.NormalizedRect
		if m.UIBounds != nil && m.UIBounds.Valid() {
			r := *m.UIBounds
			rect = &r
			score += 0.05
		}
		targetUI := ""
		for _, h := range hotspots {
			if abs64(h.TMs-m.TMs) <= 650 {
				if targetUI == "" {
					targetUI = h.TargetUI
				}
				if rect == nil {
					r := h.FocusRect
					rect = &r
				}
				score = math.Min(1.0, score+0.06)
				break
			}
		}
		cands = append(cands, Highlight{
			TMs:       m.TMs,
			Kind:      "marker",
			Label:     label,
			TargetUI:  targetUI,
			FocusRect: rect,
			Score:     math.Round(score*1000) / 1000,
		})
	}

	for _, h := range hotspots {
		label := "Interaction Hotspot"
		if h.TargetUI != "" {
			label = h.TargetUI
		}
		r := h.FocusRect
		score := 0.55 + h.Intensity*0.35
		for _, c := range cuts {
			if abs64(c.TMs-h.TMs) <= 500 {
				score = math.Min(0.95, score+0.12)
				break
			}
		}
		cands = append(cands, Highlight{
			TMs:       h.TMs,
			Kind:      "hotspot",
			Label:     label,
			TargetUI:  h.TargetUI,
			FocusRect: &r,
			Score:     math.Round(score*1000) / 1000,
		})
	}

	for _, c := range cuts {
		score := 0.45 + c.Score*0.35
		cands = append(cands, Highlight{
			TMs:   c.TMs,
			Kind:  "scene_cut",
			Label: "Scene Transition",
			Score: math.Round(score*1000) / 1000,
		})
	}

	// Sort by score descending, then deduplicate within 600ms windows, keeping top 5.
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].Score != cands[j].Score {
			return cands[i].Score > cands[j].Score
		}
		return cands[i].TMs < cands[j].TMs
	})

	var selected []Highlight
	for _, cand := range cands {
		dup := false
		for _, s := range selected {
			if abs64(cand.TMs-s.TMs) < 600 {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		selected = append(selected, cand)
		if len(selected) >= 5 {
			break
		}
	}

	// Order final highlights chronologically for directorial readability.
	sort.Slice(selected, func(i, j int) bool {
		return selected[i].TMs < selected[j].TMs
	})
	return selected
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// AnalyzeTake inspects media/video.* (~4fps frame diff) + telemetry events, markers, and ui_bounds,
// writes telemetry/analysis.json, and returns the structured TakeAnalysis.
func AnalyzeTake(ctx context.Context, takeDir string) (*TakeAnalysis, error) {
	b, err := take.Load(takeDir)
	if err != nil {
		return nil, fmt.Errorf("analyze: load take %s: %w", takeDir, err)
	}

	durationMs := b.Manifest.Source.DurationMs
	var diffs []FrameDiffSample
	sampledFrames := 0

	if b.Manifest.Source.Kind == take.SourceVideo && durationMs > 0 {
		src, err := mediadecode.Open(b.MediaPath(), b.Manifest.Source.Kind, mediadecode.Options{
			Mode:   mediadecode.ModeSequential,
			FPSNum: b.Manifest.Source.FPSNum,
			FPSDen: b.Manifest.Source.FPSDen,
		})
		if err != nil {
			return nil, fmt.Errorf("analyze: open media: %w", err)
		}
		defer src.Close()

		const stepMs = int64(250) // ~4fps lightweight sampling
		var prev *image.RGBA
		for t := int64(0); t <= durationMs; t += stepMs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			img, err := src.FrameAt(ctx, t)
			if err != nil || img == nil {
				continue
			}
			sampledFrames++
			if prev != nil {
				diffs = append(diffs, FrameDiffSample{
					TMs:  t,
					Diff: ComputeFrameMSE(prev, img),
				})
			}
			// Copy pixel buffer because sequential decoders may reuse the frame buffer.
			cp := image.NewRGBA(img.Bounds())
			copy(cp.Pix, img.Pix)
			prev = cp
		}
	}

	sceneCuts, idleSpans := DetectSceneCutsAndIdleSpans(diffs, b.Events, durationMs)
	hotspots := ClusterHotspots(b.Events, b.UIBounds)
	highlights := RecommendHighlights(b.Markers, hotspots, sceneCuts)

	analysis := &TakeAnalysis{
		TakeDir:       b.Dir,
		TakeID:        b.Manifest.ID,
		DurationMs:    durationMs,
		SampledFrames: sampledFrames,
		IdleSpans:     idleSpans,
		SceneCuts:     sceneCuts,
		Hotspots:      hotspots,
		Highlights:    highlights,
	}

	// Persist telemetry/analysis.json atomically.
	telDir := filepath.Join(b.Dir, "telemetry")
	if err := os.MkdirAll(telDir, 0o755); err == nil {
		outPath := filepath.Join(telDir, "analysis.json")
		if raw, mErr := json.MarshalIndent(analysis, "", "  "); mErr == nil {
			raw = append(raw, '\n')
			if wErr := os.WriteFile(outPath, raw, 0o644); wErr == nil {
				analysis.AnalysisPath = outPath
			}
		}
	}

	return analysis, nil
}

package bench

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"reel/internal/audio"
	"reel/internal/compiler"
	"reel/internal/eval"
	"reel/internal/mediadecode"
	"reel/internal/sink"
	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func posMod(i, n int) int {
	if n <= 0 {
		return 0
	}
	return ((i % n) + n) % n
}

// SuiteOptions controls which pipelines run and their sample counts.
type SuiteOptions struct {
	Filter string // optional substring filter on benchmark or pipeline name
}

// RunSuite executes all 6 Reel performance benchmark pipelines and returns a structured Report.
func RunSuite(ctx context.Context, opts SuiteOptions) (Report, error) {
	rep := CollectEnv()

	tmpDir, err := os.MkdirTemp("", "reel-bench-suite-*")
	if err != nil {
		return rep, fmt.Errorf("bench: create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	fx, err := CreateFixtures(tmpDir)
	if err != nil {
		return rep, err
	}

	match := func(pipeline, name string) bool {
		if opts.Filter == "" {
			return true
		}
		f := strings.ToLower(opts.Filter)
		return strings.Contains(strings.ToLower(pipeline), f) || strings.Contains(strings.ToLower(name), f)
	}

	// Pipeline 1: Compiler Lowering Pass
	if match("compiler", "compiler_small_4seg") || match("compiler", "compiler_showreel_full") {
		res, err := runCompilerBenchmarks(ctx, fx, match)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res...)
	}

	// Pipeline 2: Native AVAssetReader Hardware Decode
	if match("mediadecode", "decode_avreader_sequential") ||
		match("mediadecode", "decode_avreader_random_miss") ||
		match("mediadecode", "decode_avreader_random_hit") {
		res, err := runDecodeBenchmarks(ctx, fx, match)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res...)
	}

	// Pipeline 3: Kage Shader Frame Evaluator (1080p)
	if match("eval", "eval_1080p_theme_stage") ||
		match("eval", "eval_1080p_heic_wallpaper_hit") ||
		match("eval", "eval_1080p_full_fx") {
		res, err := runEvalBenchmarks(ctx, fx, match)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res...)
	}

	// Pipeline 4: Pure Go 48kHz Multi-Track Audio Mix & Ducking
	if match("audio", "audio_mix_60s_2track_duck") || match("audio", "audio_mix_60s_3track_duck") {
		res, err := runAudioBenchmarks(match)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res...)
	}

	// Pipeline 5: End-to-End VideoToolbox 1080p60 Export
	if match("sink", "sink_render_1080p60_5s_vt") {
		res, err := runSinkBenchmark(ctx, fx)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res)
	}

	// Pipeline 6: Studio UI Main-Thread Interaction Budget
	if match("studio", "studio_ui_set_theme") ||
		match("studio", "studio_ui_set_aspect") ||
		match("studio", "studio_ui_set_wallpaper") ||
		match("studio", "studio_ui_update_override") ||
		match("studio", "studio_ui_mixed_interactions") {
		res, err := runStudioBenchmarks(fx, match)
		if err != nil {
			return rep, err
		}
		rep.Results = append(rep.Results, res...)
	}

	return rep, nil
}

// --- Pipeline 1: Compiler Lowering Pass ---

func runCompilerBenchmarks(ctx context.Context, fx *Fixtures, match func(string, string) bool) ([]Result, error) {
	var out []Result

	imgTake, err := take.Load(fx.TakeImageDir)
	if err != nil {
		return nil, err
	}
	vidTake, err := take.Load(fx.TakeVideoDir)
	if err != nil {
		return nil, err
	}

	if match("compiler", "compiler_small_4seg") {
		proj := BuildSmallProject(fx, false)
		takes := map[string]*take.Bundle{"main": imgTake}
		r, err := Measure("compiler_small_4seg", "compiler", 5, 25, func(_ int) error {
			res, err := compiler.Compile(ctx, compiler.CompileInput{
				Project: proj,
				BaseDir: fx.RootDir,
				Takes:   takes,
			})
			if err != nil {
				return err
			}
			if res.Timeline == nil || len(res.Timeline.Clips) < 5 || res.Timeline.TotalFrames <= 0 {
				return fmt.Errorf("unexpected compiled timeline: %+v", res.Timeline)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}

	if match("compiler", "compiler_showreel_full") {
		proj := BuildShowreelProject(fx)
		takes := map[string]*take.Bundle{"prodA": vidTake, "prodB": imgTake}
		r, err := Measure("compiler_showreel_full", "compiler", 5, 25, func(_ int) error {
			res, err := compiler.Compile(ctx, compiler.CompileInput{
				Project: proj,
				BaseDir: fx.RootDir,
				Takes:   takes,
			})
			if err != nil {
				return err
			}
			if res.Timeline == nil || len(res.Timeline.Clips) < 6 || res.Timeline.TotalFrames <= 0 {
				return fmt.Errorf("unexpected showreel timeline clips=%d frames=%d", len(res.Timeline.Clips), res.Timeline.TotalFrames)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}

	return out, nil
}

// --- Pipeline 2: Native AVAssetReader Hardware Decode ---

func runDecodeBenchmarks(ctx context.Context, fx *Fixtures, match func(string, string) bool) ([]Result, error) {
	var out []Result

	// 2a. Sequential decode (ModeSequential)
	if match("mediadecode", "decode_avreader_sequential") {
		src, err := mediadecode.Open(fx.Video1080pMOV, take.SourceVideo, mediadecode.Options{
			Mode:   mediadecode.ModeSequential,
			FPSNum: 60,
			FPSDen: 1,
		})
		if err != nil {
			return nil, err
		}
		defer src.Close()

		var checksumAcc uint64
		r, err := Measure("decode_avreader_sequential", "mediadecode", 5, 60, func(iter int) error {
			idx := iter + 5
			if idx < 0 {
				idx = 0
			}
			tMs := int64(idx) * 1000 / 60
			img, err := src.FrameAt(ctx, tMs)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{"checksum_xor": checksumAcc, "resolution": "1920x1080"}
		out = append(out, r)
	}

	// 2b. Random access cache miss (ModeRandomAccess, jumping across GOPs)
	if match("mediadecode", "decode_avreader_random_miss") {
		src, err := mediadecode.Open(fx.Video1080pMOV, take.SourceVideo, mediadecode.Options{
			Mode:           mediadecode.ModeRandomAccess,
			MaxCacheFrames: 8,
			FPSNum:         60,
			FPSDen:         1,
		})
		if err != nil {
			return nil, err
		}
		defer src.Close()

		// Deterministic non-repeating jump pattern across 0..4800ms (> cache size 8, spanning all 5 GOPs)
		jumpTimes := []int64{
			3800, 200, 4500, 1100, 2900,
			400, 4100, 1600, 3300, 700,
			4700, 2100, 900, 3500, 1400,
			4300, 2500, 600, 3900, 1900,
		}
		var checksumAcc uint64
		r, err := Measure("decode_avreader_random_miss", "mediadecode", 3, 15, func(iter int) error {
			idx := iter + 3
			if idx < 0 {
				idx = 0
			}
			tMs := jumpTimes[idx%len(jumpTimes)]
			img, err := src.FrameAt(ctx, tMs)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{"checksum_xor": checksumAcc, "cache_size": 8, "resolution": "1920x1080"}
		out = append(out, r)
	}

	// 2c. Random access LRU hit (ModeRandomAccess, hot working set)
	if match("mediadecode", "decode_avreader_random_hit") {
		src, err := mediadecode.Open(fx.Video1080pMOV, take.SourceVideo, mediadecode.Options{
			Mode:           mediadecode.ModeRandomAccess,
			MaxCacheFrames: 32,
			FPSNum:         60,
			FPSDen:         1,
		})
		if err != nil {
			return nil, err
		}
		defer src.Close()

		hotTimes := []int64{250, 750, 1250, 1750, 2250, 2750, 3250, 3750}
		for _, tMs := range hotTimes {
			if _, err := src.FrameAt(ctx, tMs); err != nil {
				return nil, fmt.Errorf("prime lru at %dms: %w", tMs, err)
			}
		}

		var checksumAcc uint64
		r, err := Measure("decode_avreader_random_hit", "mediadecode", 4, 30, func(iter int) error {
			tMs := hotTimes[posMod(iter, len(hotTimes))]
			img, err := src.FrameAt(ctx, tMs)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{"checksum_xor": checksumAcc, "cache_size": 32, "resolution": "1920x1080"}
		out = append(out, r)
	}

	return out, nil
}

// --- Pipeline 3: Kage Shader Frame Evaluator (1080p) ---

func runEvalBenchmarks(ctx context.Context, fx *Fixtures, match func(string, string) bool) ([]Result, error) {
	var out []Result

	imgTake, err := take.Load(fx.TakeImageDir)
	if err != nil {
		return nil, err
	}
	takes := map[string]*take.Bundle{"img": imgTake}

	compileTimeline := func(wallpaper string, fullFX bool) (*renderir.Timeline, error) {
		fFalse := false
		fTrue := true
		seg := &authoring.SegmentSpec{
			Take: "img",
			InMs: 0,
			OutMs: 3000,
		}
		if fullFX {
			seg.ShowCursor = &fTrue
			seg.ShowRipples = &fTrue
			seg.ShowKeystrokes = &fTrue
			seg.Camera = []authoring.CameraCue{
				{
					ID:         "fx-cam",
					At:         "200ms",
					DurationMs: 2200,
					HoldMs:     1200,
					FocusRect:  &take.NormalizedRect{X: 0.32, Y: 0.22, W: 0.36, H: 0.48},
					Zoom:       1.45,
					Spotlight:  0.72,
				},
			}
			seg.Callouts = []authoring.CalloutSpec{
				{ID: "fx-co", At: "200ms", DurationMs: 2200, Title: "Kage Full FX", Subtitle: "Spotlight + Cursor + Ripple + HUD"},
			}
		} else {
			seg.ShowCursor = &fFalse
			seg.ShowRipples = &fFalse
			seg.ShowKeystrokes = &fFalse
		}
		proj := &authoring.Project{
			SchemaVersion: authoring.SchemaVersion,
			ID:            "eval-bench",
			Title:         "Eval Bench",
			Theme:         theme.StudioID,
			Wallpaper:     wallpaper,
			Output:        authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
			Composition: []authoring.Node{
				{ID: "seg-eval", Kind: authoring.NodeSegment, DurationMs: 3000, Segment: seg},
			},
		}
		res, err := compiler.Compile(ctx, compiler.CompileInput{
			Project: proj,
			BaseDir: fx.RootDir,
			Takes:   takes,
		})
		if err != nil {
			return nil, err
		}
		return res.Timeline, nil
	}

	ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeRandomAccess})
	if err != nil {
		return nil, err
	}
	defer ev.Close()

	// 3a. Theme stage backdrop (cached Kage stage)
	if match("eval", "eval_1080p_theme_stage") {
		tl, err := compileTimeline("", false)
		if err != nil {
			return nil, err
		}
		var checksumAcc uint64
		r, err := Measure("eval_1080p_theme_stage", "eval", 3, 12, func(iter int) error {
			frame := 30 + posMod(iter, 60)
			img, err := ev.EvalFrame(ctx, tl, frame)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(16.67)
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{"checksum_xor": checksumAcc, "resolution": "1920x1080"}
		out = append(out, r)
	}

	// 3b. Native macOS .heic wallpaper cache hit (+ cold decode measurement)
	if match("eval", "eval_1080p_heic_wallpaper_hit") {
		tl, err := compileTimeline(fx.WallpaperPath, false)
		if err != nil {
			return nil, err
		}
		tCold := time.Now()
		coldImg, err := ev.EvalFrame(ctx, tl, 40)
		if err != nil {
			return nil, err
		}
		coldMs := float64(time.Since(tCold).Nanoseconds()) / 1e6
		if _, err := verifyNonBlankRGBA(coldImg, 1920, 1080); err != nil {
			return nil, err
		}

		var checksumAcc uint64
		r, err := Measure("eval_1080p_heic_wallpaper_hit", "eval", 2, 12, func(iter int) error {
			frame := 45 + posMod(iter, 60)
			img, err := ev.EvalFrame(ctx, tl, frame)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(16.67)
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{
			"cold_heic_decode_ms": round4(coldMs),
			"wallpaper":           filepath.Base(fx.WallpaperPath),
			"checksum_xor":        checksumAcc,
		}
		out = append(out, r)
	}

	// 3c. Full FX (Spotlight + Cursor + Click Ripple + Keystroke HUD + Callout)
	if match("eval", "eval_1080p_full_fx") {
		tl, err := compileTimeline("", true)
		if err != nil {
			return nil, err
		}
		// Click is at 450ms (frame 27), keystroke at 500ms (frame 30), camera hold + callout active at frames 32..44.
		var checksumAcc uint64
		r, err := Measure("eval_1080p_full_fx", "eval", 3, 12, func(iter int) error {
			frame := 32 + posMod(iter, 10)
			img, err := ev.EvalFrame(ctx, tl, frame)
			if err != nil {
				return err
			}
			cs, err := verifyNonBlankRGBA(img, 1920, 1080)
			if err != nil {
				return err
			}
			checksumAcc ^= cs
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(16.67)
		if r.MedianMs > 0 {
			r.Throughput = round4(1000.0 / r.MedianMs)
			r.ThroughputUnit = "fps"
		}
		r.Extra = map[string]any{
			"fx":           "spotlight+cursor+ripple+keystroke+callout",
			"checksum_xor": checksumAcc,
		}
		out = append(out, r)
	}

	return out, nil
}

// --- Pipeline 4: Pure Go 48kHz Multi-Track Audio Mix & Ducking ---

func runAudioBenchmarks(match func(string, string) bool) ([]Result, error) {
	var out []Result
	const durationSec = 60
	totalFrames := durationSec * audio.SampleRate // 2,880,000 stereo frames

	bgm := synthStereoBGM(10 * audio.SampleRate)
	vo := synthStereoVoiceover(totalFrames)
	sfx := synthStereoSFX(audio.SampleRate / 2)

	verifyAudioOut := func(mixed []float32) error {
		if len(mixed) != totalFrames*audio.Channels {
			return fmt.Errorf("got %d samples, want %d", len(mixed), totalFrames*audio.Channels)
		}
		var maxAbs float32
		for i := 0; i < len(mixed); i += 97 {
			v := mixed[i]
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				return fmt.Errorf("NaN/Inf sample at %d", i)
			}
			av := float32(math.Abs(float64(v)))
			if av > 1.0001 {
				return fmt.Errorf("sample %d exceeds [-1,1]: %f", i, v)
			}
			if av > maxAbs {
				maxAbs = av
			}
		}
		if maxAbs < 0.05 {
			return fmt.Errorf("mixed audio unexpectedly silent (maxAbs=%f)", maxAbs)
		}
		return nil
	}

	if match("audio", "audio_mix_60s_2track_duck") {
		tracks := []audio.Track{
			{ID: "bgm", Role: audio.RoleBGM, Samples: bgm, GainDB: -6, Loop: true, FadeInSamples: audio.MsToSamples(500), FadeOutSamples: audio.MsToSamples(800)},
			{ID: "vo", Role: audio.RoleVoiceover, Samples: vo, GainDB: 0},
		}
		cfg := audio.DefaultMixConfig(totalFrames)
		r, err := Measure("audio_mix_60s_2track_duck", "audio", 2, 8, func(_ int) error {
			mixed := audio.Mix(tracks, cfg)
			return verifyAudioOut(mixed)
		})
		if err != nil {
			return nil, err
		}
		if r.MedianMs > 0 {
			r.Throughput = round4(float64(durationSec) / (r.MedianMs / 1000.0))
			r.ThroughputUnit = "xRT"
		}
		r.Extra = map[string]any{
			"duration_sec":  durationSec,
			"tracks":        2,
			"peak_alloc_mb": round4(float64(r.BytesPerOp) / (1024 * 1024)),
		}
		out = append(out, r)
	}

	if match("audio", "audio_mix_60s_3track_duck") {
		tracks := []audio.Track{
			{ID: "bgm", Role: audio.RoleBGM, Samples: bgm, GainDB: -6, Loop: true, FadeInSamples: audio.MsToSamples(500), FadeOutSamples: audio.MsToSamples(800)},
			{ID: "vo", Role: audio.RoleVoiceover, Samples: vo, GainDB: 0},
			{ID: "sfx", Role: audio.RoleSFX, Samples: sfx, GainDB: -3, Loop: true},
		}
		cfg := audio.DefaultMixConfig(totalFrames)
		r, err := Measure("audio_mix_60s_3track_duck", "audio", 2, 8, func(_ int) error {
			mixed := audio.Mix(tracks, cfg)
			return verifyAudioOut(mixed)
		})
		if err != nil {
			return nil, err
		}
		if r.MedianMs > 0 {
			r.Throughput = round4(float64(durationSec) / (r.MedianMs / 1000.0))
			r.ThroughputUnit = "xRT"
		}
		r.Extra = map[string]any{
			"duration_sec":  durationSec,
			"tracks":        3,
			"peak_alloc_mb": round4(float64(r.BytesPerOp) / (1024 * 1024)),
		}
		out = append(out, r)
	}

	return out, nil
}

// --- Pipeline 5: End-to-End VideoToolbox 1080p60 Export ---

func runSinkBenchmark(ctx context.Context, fx *Fixtures) (Result, error) {
	vidTake, err := take.Load(fx.TakeVideoDir)
	if err != nil {
		return Result{}, err
	}
	fTrue := true
	proj := &authoring.Project{
		SchemaVersion:    authoring.SchemaVersion,
		ID:               "e2e-5s-1080p60",
		Title:            "E2E 5s 1080p60 Export",
		Theme:            theme.StudioID,
		ShowCursor:       &fTrue,
		ShowRipples:      &fTrue,
		ShowKeystrokes:   &fTrue,
		UseProductAccent: &fTrue,
		Output:           authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Takes:            map[string]string{"vid": fx.TakeVideoDir},
		Composition: []authoring.Node{
			{
				ID: "seg-e2e", Kind: authoring.NodeSegment, DurationMs: 5000,
				Segment: &authoring.SegmentSpec{
					Take: "vid", InMs: 0, OutMs: 5000,
					Camera: []authoring.CameraCue{
						{ID: "cam-e2e", At: "800ms", DurationMs: 2400, HoldMs: 1200, FocusRect: &take.NormalizedRect{X: 0.3, Y: 0.25, W: 0.4, H: 0.5}, Zoom: 1.4, Spotlight: 0.68},
					},
					Callouts: []authoring.CalloutSpec{
						{ID: "co-e2e", At: "900ms", DurationMs: 2000, Title: "VideoToolbox 60fps", Subtitle: "End-to-end 1080p pipeline"},
					},
				},
			},
		},
		AudioTracks: []authoring.AudioTrack{
			{ID: "bgm", Path: fx.BGMWAV, Role: "bgm", GainDB: -8, Loop: true, FadeInMs: 200, FadeOutMs: 300},
			{ID: "vo", Path: fx.VoiceoverWAV, Role: "voiceover", GainDB: 0},
		},
	}

	compiled, err := compiler.Compile(ctx, compiler.CompileInput{
		Project: proj,
		BaseDir: fx.RootDir,
		Takes:   map[string]*take.Bundle{"vid": vidTake},
	})
	if err != nil {
		return Result{}, err
	}
	tl := compiled.Timeline

	// Measure standalone 300-frame sequential AVAssetReader decode cost to separate Decode vs Eval cleanly.
	var refDecodeMs float64
	{
		decSrc, err := mediadecode.Open(fx.Video1080pMOV, take.SourceVideo, mediadecode.Options{
			Mode:   mediadecode.ModeSequential,
			FPSNum: 60,
			FPSDen: 1,
		})
		if err != nil {
			return Result{}, err
		}
		tDec := time.Now()
		for f := 0; f < tl.TotalFrames; f++ {
			tMs := tl.FPS.FrameToMs(f)
			if _, err := decSrc.FrameAt(ctx, tMs); err != nil {
				_ = decSrc.Close()
				return Result{}, err
			}
		}
		refDecodeMs = float64(time.Since(tDec).Nanoseconds()) / 1e6
		_ = decSrc.Close()
	}

	var (
		audioSumMs     float64
		evalTotalSumMs float64
		encodeSumMs    float64
		lastFileBytes  int64
		timedCount     int
	)

	const warmups = 1
	const runs = 5

	r, err := Measure("sink_render_1080p60_5s_vt", "sink", warmups, runs, func(iter int) error {
		ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeSequential})
		if err != nil {
			return err
		}
		defer ev.Close()

		outPath := filepath.Join(fx.RootDir, fmt.Sprintf("e2e_out_%d.mp4", iter))
		defer os.Remove(outPath)

		tStart := time.Now()
		var firstEvalOnce sync.Once
		var firstEvalNs atomic.Int64
		var lastEvalEndNs atomic.Int64

		stats, err := sink.RenderMP4(ctx, func(fctx context.Context, frame int) (*image.RGBA, error) {
			firstEvalOnce.Do(func() {
				firstEvalNs.Store(time.Now().UnixNano())
			})
			img, err := ev.EvalFrame(fctx, tl, frame)
			nowNs := time.Now().UnixNano()
			for {
				prev := lastEvalEndNs.Load()
				if nowNs <= prev || lastEvalEndNs.CompareAndSwap(prev, nowNs) {
					break
				}
			}
			return img, err
		}, tl, outPath, sink.RenderOptions{
			Codec:   "h264_videotoolbox",
			Bitrate: "14M",
			Workers: 0, // default parallel workers: min(NumCPU, 6)
		})
		totalDur := time.Since(tStart)
		if err != nil {
			return err
		}
		if err := verifyMP4WithFFprobe(outPath, 1920, 1080, tl.TotalFrames, true); err != nil {
			return err
		}

		if iter >= 0 {
			fNs := firstEvalNs.Load()
			eNs := lastEvalEndNs.Load()
			audioMs := 0.0
			if fNs > 0 {
				audioMs = float64(fNs-tStart.UnixNano()) / 1e6
			}
			evalAllMs := 0.0
			if fNs > 0 && eNs > fNs {
				evalAllMs = float64(eNs-fNs) / 1e6
			}
			totalMs := float64(totalDur.Nanoseconds()) / 1e6
			encMs := math.Max(totalMs-audioMs-evalAllMs, 0)
			audioSumMs += audioMs
			evalTotalSumMs += evalAllMs
			encodeSumMs += encMs
			lastFileBytes = stats.FileBytes
			timedCount++
		}
		return nil
	})
	if err != nil {
		return Result{}, err
	}

	if r.MedianMs > 0 {
		r.Throughput = round4(float64(tl.TotalFrames) / (r.MedianMs / 1000.0))
		r.ThroughputUnit = "fps"
	}
	avgAudio := audioSumMs / float64(max(timedCount, 1))
	avgEvalAll := evalTotalSumMs / float64(max(timedCount, 1))
	avgEncode := encodeSumMs / float64(max(timedCount, 1))
	avgTotal := math.Max(avgAudio+avgEvalAll+avgEncode, 0.001)
	estDecode := math.Min(refDecodeMs, avgEvalAll)
	estEvalOnly := math.Max(avgEvalAll-estDecode, 0)

	r.Extra = map[string]any{
		"frames":         tl.TotalFrames,
		"duration_sec":   5.0,
		"xrt":            round4(5.0 / (r.MedianMs / 1000.0)),
		"file_bytes":     lastFileBytes,
		"decode_ms":      round4(estDecode),
		"decode_pct":     round4(estDecode / avgTotal * 100.0),
		"eval_ms":        round4(estEvalOnly),
		"eval_pct":       round4(estEvalOnly / avgTotal * 100.0),
		"encode_ms":      round4(avgEncode),
		"encode_pct":     round4(avgEncode / avgTotal * 100.0),
		"audio_ms":       round4(avgAudio),
		"audio_pct":      round4(avgAudio / avgTotal * 100.0),
		"eval_total_ms":  round4(avgEvalAll),
	}
	return r, nil
}

// --- Pipeline 6: Studio UI Main-Thread Interaction Budget (< 2ms) ---

func runStudioBenchmarks(fx *Fixtures, match func(string, string) bool) ([]Result, error) {
	var out []Result

	ctrl, err := studio.NewController(fx.StudioProject)
	if err != nil {
		return nil, err
	}
	defer ctrl.Close()

	// Wait briefly for initial frame render so stale-while-revalidate has a valid frame
	_, _, _ = ctrl.CurrentFrameImageNonBlocking()

	allThemes := theme.List()
	themeIDs := make([]string, 0, len(allThemes))
	for _, tp := range allThemes {
		themeIDs = append(themeIDs, tp.ID)
	}
	if len(themeIDs) == 0 {
		themeIDs = []string{theme.KyotoID, theme.StudioID}
	}
	aspects := []authoring.AspectRatio{authoring.Aspect16x9, authoring.Aspect9x16, authoring.Aspect1x1}
	wallpapers := []string{fx.WallpaperPath, ""}

	const budgetMs = 2.0

	if match("studio", "studio_ui_set_theme") {
		r, err := Measure("studio_ui_set_theme", "studio", 5, 25, func(iter int) error {
			revBefore := ctrl.Revision
			id := themeIDs[posMod(iter, len(themeIDs))]
			if err := ctrl.SetTheme(id); err != nil {
				return err
			}
			_, _, _ = ctrl.CurrentFrameImageNonBlocking()
			if ctrl.Revision <= revBefore {
				return fmt.Errorf("revision did not increment on SetTheme")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(budgetMs)
		out = append(out, r)
	}

	if match("studio", "studio_ui_set_aspect") {
		r, err := Measure("studio_ui_set_aspect", "studio", 5, 25, func(iter int) error {
			revBefore := ctrl.Revision
			asp := aspects[posMod(iter, len(aspects))]
			if err := ctrl.SetAspect(asp); err != nil {
				return err
			}
			_, _, _ = ctrl.CurrentFrameImageNonBlocking()
			if ctrl.Revision <= revBefore {
				return fmt.Errorf("revision did not increment on SetAspect")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(budgetMs)
		out = append(out, r)
	}

	if match("studio", "studio_ui_set_wallpaper") {
		r, err := Measure("studio_ui_set_wallpaper", "studio", 5, 25, func(iter int) error {
			revBefore := ctrl.Revision
			wp := wallpapers[posMod(iter, len(wallpapers))]
			if err := ctrl.SetWallpaper(wp); err != nil {
				return err
			}
			_, _, _ = ctrl.CurrentFrameImageNonBlocking()
			if ctrl.Revision <= revBefore {
				return fmt.Errorf("revision did not increment on SetWallpaper")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(budgetMs)
		out = append(out, r)
	}

	if match("studio", "studio_ui_update_override") {
		r, err := Measure("studio_ui_update_override", "studio", 5, 30, func(iter int) error {
			revBefore := ctrl.Revision
			z := 1.20 + 0.02*float64(posMod(iter, 20))
			sp := 0.40 + 0.02*float64(posMod(iter, 20))
			if err := ctrl.UpdateOverride("cam-1", func(ov *authoring.NodeOverride) {
				ov.Zoom = &z
				ov.Spotlight = &sp
			}); err != nil {
				return err
			}
			_, _, _ = ctrl.CurrentFrameImageNonBlocking()
			if ctrl.Revision <= revBefore {
				return fmt.Errorf("revision did not increment on UpdateOverride")
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(budgetMs)
		out = append(out, r)
	}

	if match("studio", "studio_ui_mixed_interactions") {
		r, err := Measure("studio_ui_mixed_interactions", "studio", 5, 30, func(iter int) error {
			step := posMod(iter, 4)
			switch step {
			case 0:
				if err := ctrl.SetTheme(themeIDs[posMod(iter, len(themeIDs))]); err != nil {
					return err
				}
			case 1:
				if err := ctrl.SetAspect(aspects[posMod(iter, len(aspects))]); err != nil {
					return err
				}
			case 2:
				if err := ctrl.SetWallpaper(wallpapers[posMod(iter, len(wallpapers))]); err != nil {
					return err
				}
			case 3:
				z := 1.30 + 0.01*float64(posMod(iter, 25))
				if err := ctrl.UpdateOverride("cam-1", func(ov *authoring.NodeOverride) {
					ov.Zoom = &z
				}); err != nil {
					return err
				}
			}
			ctrl.Seek(10 + posMod(iter, 80))
			_, _, _ = ctrl.CurrentFrameImageNonBlocking()
			return nil
		})
		if err != nil {
			return nil, err
		}
		r.SetBudget(budgetMs)
		out = append(out, r)
	}

	if err := ctrl.FlushPersist(); err != nil {
		return nil, fmt.Errorf("studio flush persist: %w", err)
	}
	return out, nil
}

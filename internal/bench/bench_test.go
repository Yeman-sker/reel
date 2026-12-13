package bench

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"reel/internal/audio"
	"reel/internal/compiler"
	"reel/pkg/take"
)

func TestComputePercentiles(t *testing.T) {
	samples := []time.Duration{
		10 * time.Millisecond,
		20 * time.Millisecond,
		30 * time.Millisecond,
		40 * time.Millisecond,
		50 * time.Millisecond,
	}
	med, p95, p99, minV, maxV, meanV := ComputePercentiles(samples)
	if med != 30 || minV != 10 || maxV != 50 || meanV != 30 {
		t.Fatalf("unexpected percentiles: med=%v min=%v max=%v mean=%v", med, minV, maxV, meanV)
	}
	if p95 < 45 || p99 < p95 || p99 > 50 {
		t.Fatalf("unexpected tail percentiles: p95=%v p99=%v", p95, p99)
	}
}

func TestCompareReportsRegressionGate(t *testing.T) {
	oldRep := Report{
		Results: []Result{
			{Name: "fast_op", MedianMs: 10.0},
			{Name: "slow_op", MedianMs: 20.0},
			{Name: "tiny_op", MedianMs: 0.01},
		},
	}
	newRep := Report{
		Results: []Result{
			{Name: "fast_op", MedianMs: 10.5},  // +5% -> OK
			{Name: "slow_op", MedianMs: 24.0},  // +20% -> REGRESSED
			{Name: "tiny_op", MedianMs: 0.015}, // +50% but <0.02ms jitter -> OK
		},
	}
	regs, failed := CompareReports(oldRep, newRep, 10.0)
	if !failed {
		t.Fatal("expected regression gate to fail for +20% regression on slow_op")
	}
	if len(regs) != 3 {
		t.Fatalf("got %d comparisons, want 3", len(regs))
	}
	if regs[0].Regressed || !regs[1].Regressed || regs[2].Regressed {
		t.Fatalf("unexpected regression flags: %+v", regs)
	}
}

// TestBenchmarkSuite is the entrypoint invoked by scripts/bench.sh when REEL_BENCH_RUN=1.
// During normal `go test ./...`, it skips automatically so unit test runs remain fast.
func TestBenchmarkSuite(t *testing.T) {
	if os.Getenv("REEL_BENCH_RUN") != "1" {
		t.Skip("set REEL_BENCH_RUN=1 (or run ./scripts/bench.sh) to execute full performance benchmark suite")
	}

	opts := SuiteOptions{
		Filter: os.Getenv("REEL_BENCH_FILTER"),
	}
	rep, err := RunSuite(context.Background(), opts)
	if err != nil {
		t.Fatalf("RunSuite failed: %v", err)
	}

	// Print human-readable summary table
	fmt.Printf("\n=== Reel Performance Benchmark Suite ===\n")
	fmt.Printf("Env: %s (%d CPUs) | %s %s/%s | commit=%s (%s)\n", rep.CPU, rep.NumCPU, rep.GoVersion, rep.OS, rep.Arch, rep.GitCommit, rep.GitBranch)
	fmt.Printf("Load: %s\n\n", rep.LoadAvg)
	fmt.Printf("%-32s %9s %9s %9s %9s %9s %10s %9s %14s %s\n",
		"Benchmark", "Median", "P95", "P99", "Min", "Max", "B/op", "allocs", "Throughput", "Budget")
	fmt.Printf("%s\n", "-------------------------------------------------------------------------------------------------------------------------------------------")
	for _, r := range rep.Results {
		tp := "-"
		if r.Throughput > 0 {
			tp = fmt.Sprintf("%.2f %s", r.Throughput, r.ThroughputUnit)
		}
		budget := "-"
		if r.WithinBudget != nil {
			status := "PASS"
			if !*r.WithinBudget {
				status = "OVER"
			}
			budget = fmt.Sprintf("%s (<%.2fms)", status, r.BudgetMs)
		}
		fmt.Printf("%-32s %7.3fms %7.3fms %7.3fms %7.3fms %7.3fms %10d %9d %14s %s\n",
			r.Name, r.MedianMs, r.P95Ms, r.P99Ms, r.MinMs, r.MaxMs, r.BytesPerOp, r.AllocsPerOp, tp, budget)
	}
	fmt.Println()

	// Print E2E breakdown if present
	for _, r := range rep.Results {
		if r.Name == "sink_render_1080p60_5s_vt" && r.Extra != nil {
			fmt.Printf("E2E 1080p60 5s Breakdown (300 frames, xRT=%.2fx, size=%v bytes):\n", r.Extra["xrt"], r.Extra["file_bytes"])
			fmt.Printf("  Decode (est): %.1fms (%.1f%%)\n", r.Extra["decode_ms"], r.Extra["decode_pct"])
			fmt.Printf("  Eval   (est): %.1fms (%.1f%%)\n", r.Extra["eval_ms"], r.Extra["eval_pct"])
			fmt.Printf("  Encode (VT):  %.1fms (%.1f%%)\n", r.Extra["encode_ms"], r.Extra["encode_pct"])
			fmt.Printf("  Audio  (mix): %.1fms (%.1f%%)\n\n", r.Extra["audio_ms"], r.Extra["audio_pct"])
		}
	}

	if jsonPath := os.Getenv("REEL_BENCH_JSON"); jsonPath != "" {
		if err := WriteReport(jsonPath, rep); err != nil {
			t.Fatalf("WriteReport(%s) failed: %v", jsonPath, err)
		}
		fmt.Printf("Saved JSON baseline to %s\n", jsonPath)
	}

	if comparePath := os.Getenv("REEL_BENCH_COMPARE"); comparePath != "" {
		oldRep, err := ReadReport(comparePath)
		if err != nil {
			t.Fatalf("ReadReport(%s) failed: %v", comparePath, err)
		}
		threshold := 10.0
		if s := os.Getenv("REEL_BENCH_THRESHOLD"); s != "" {
			if v, err := strconv.ParseFloat(s, 64); err == nil && v > 0 {
				threshold = v
			}
		}
		regs, failed := CompareReports(oldRep, rep, threshold)
		fmt.Printf("\n=== Regression Gate (threshold > %.1f%% vs %s) ===\n", threshold, comparePath)
		for _, g := range regs {
			mark := "OK"
			if g.Regressed {
				mark = "REGRESSION"
			}
			fmt.Printf("  %-32s %8.3fms -> %8.3fms (%+6.2f%%) [%s]\n",
				g.Name, g.OldMedianMs, g.NewMedianMs, g.DeltaPct, mark)
		}
		if failed {
			t.Fatalf("performance regression > %.1f%% detected against %s", threshold, comparePath)
		}
	}
}

// --- Native Go testing.B Benchmarks (usable with `go test -bench=. -benchmem ./internal/bench`) ---

func BenchmarkCompilerSmall4Seg(b *testing.B) {
	fx, err := CreateFixtures(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	imgTake, err := take.Load(fx.TakeImageDir)
	if err != nil {
		b.Fatal(err)
	}
	proj := BuildSmallProject(fx, false)
	takes := map[string]*take.Bundle{"main": imgTake}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := compiler.Compile(ctx, compiler.CompileInput{
			Project: proj,
			BaseDir: fx.RootDir,
			Takes:   takes,
		})
		if err != nil || res.Timeline.TotalFrames <= 0 {
			b.Fatalf("Compile failed: %v", err)
		}
	}
}

func BenchmarkCompilerShowreelFull(b *testing.B) {
	fx, err := CreateFixtures(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	imgTake, err := take.Load(fx.TakeImageDir)
	if err != nil {
		b.Fatal(err)
	}
	vidTake, err := take.Load(fx.TakeVideoDir)
	if err != nil {
		b.Fatal(err)
	}
	proj := BuildShowreelProject(fx)
	takes := map[string]*take.Bundle{"prodA": vidTake, "prodB": imgTake}
	ctx := context.Background()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := compiler.Compile(ctx, compiler.CompileInput{
			Project: proj,
			BaseDir: fx.RootDir,
			Takes:   takes,
		})
		if err != nil || res.Timeline.TotalFrames <= 0 {
			b.Fatalf("Compile failed: %v", err)
		}
	}
}

func BenchmarkAudioMix60s3TrackDuck(b *testing.B) {
	totalFrames := 60 * audio.SampleRate
	tracks := []audio.Track{
		{ID: "bgm", Role: audio.RoleBGM, Samples: synthStereoBGM(10 * audio.SampleRate), GainDB: -6, Loop: true},
		{ID: "vo", Role: audio.RoleVoiceover, Samples: synthStereoVoiceover(totalFrames), GainDB: 0},
		{ID: "sfx", Role: audio.RoleSFX, Samples: synthStereoSFX(audio.SampleRate / 2), GainDB: -3, Loop: true},
	}
	cfg := audio.DefaultMixConfig(totalFrames)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := audio.Mix(tracks, cfg)
		if len(out) != totalFrames*audio.Channels {
			b.Fatalf("unexpected len %d", len(out))
		}
	}
}

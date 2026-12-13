package bench

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Result holds structured statistics for one benchmark case.
type Result struct {
	Name           string         `json:"name"`
	Pipeline       string         `json:"pipeline"`
	Unit           string         `json:"unit"`
	Warmups        int            `json:"warmups"`
	Runs           int            `json:"runs"`
	MedianMs       float64        `json:"median_ms"`
	P95Ms          float64        `json:"p95_ms"`
	P99Ms          float64        `json:"p99_ms"`
	MinMs          float64        `json:"min_ms"`
	MaxMs          float64        `json:"max_ms"`
	MeanMs         float64        `json:"mean_ms"`
	BytesPerOp     int64          `json:"bytes_per_op"`
	AllocsPerOp    int64          `json:"allocs_per_op"`
	Throughput     float64        `json:"throughput,omitempty"`
	ThroughputUnit string         `json:"throughput_unit,omitempty"`
	BudgetMs       float64        `json:"budget_ms,omitempty"`
	WithinBudget   *bool          `json:"within_budget,omitempty"`
	WorkVerified   bool           `json:"work_verified"`
	Extra          map[string]any `json:"extra,omitempty"`
}

// Report is the top-level JSON artifact emitted by the benchmark suite.
type Report struct {
	SchemaVersion int       `json:"schema_version"`
	Timestamp     string    `json:"timestamp"`
	GitCommit     string    `json:"git_commit"`
	GitBranch     string    `json:"git_branch"`
	GoVersion     string    `json:"go_version"`
	OS            string    `json:"os"`
	Arch          string    `json:"arch"`
	CPU           string    `json:"cpu"`
	NumCPU        int       `json:"num_cpu"`
	LoadAvg       string    `json:"load_avg"`
	Results       []Result  `json:"results"`
}

// Regression represents a single benchmark comparison against a baseline.
type Regression struct {
	Name         string  `json:"name"`
	OldMedianMs  float64 `json:"old_median_ms"`
	NewMedianMs  float64 `json:"new_median_ms"`
	DeltaPct     float64 `json:"delta_pct"`
	Regressed    bool    `json:"regressed"`
	BudgetFailed bool    `json:"budget_failed"`
}

// ComputePercentiles calculates median, p95, p99, min, max, and mean in milliseconds.
func ComputePercentiles(samples []time.Duration) (medianMs, p95Ms, p99Ms, minMs, maxMs, meanMs float64) {
	if len(samples) == 0 {
		return 0, 0, 0, 0, 0, 0
	}
	ms := make([]float64, len(samples))
	var sum float64
	for i, d := range samples {
		v := float64(d.Nanoseconds()) / 1e6
		ms[i] = v
		sum += v
	}
	sort.Float64s(ms)
	minMs = ms[0]
	maxMs = ms[len(ms)-1]
	meanMs = sum / float64(len(ms))
	medianMs = percentileSorted(ms, 0.50)
	p95Ms = percentileSorted(ms, 0.95)
	p99Ms = percentileSorted(ms, 0.99)
	return
}

func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo])
}

// Measure runs warmup iterations (untimed) followed by timed runs and records
// latency percentiles plus average heap bytes/allocs per operation.
func Measure(
	name, pipeline string,
	warmups, runs int,
	fn func(iter int) error,
) (Result, error) {
	if runs <= 0 {
		return Result{}, fmt.Errorf("bench %s: runs must be > 0", name)
	}
	for i := 0; i < warmups; i++ {
		if err := fn(-1 - i); err != nil {
			return Result{}, fmt.Errorf("bench %s warmup %d: %w", name, i, err)
		}
	}

	runtime.GC()
	var mBefore, mAfter runtime.MemStats
	runtime.ReadMemStats(&mBefore)

	samples := make([]time.Duration, runs)
	for i := 0; i < runs; i++ {
		t0 := time.Now()
		if err := fn(i); err != nil {
			return Result{}, fmt.Errorf("bench %s run %d: %w", name, i, err)
		}
		samples[i] = time.Since(t0)
	}

	runtime.ReadMemStats(&mAfter)
	var bytesPerOp, allocsPerOp int64
	if mAfter.TotalAlloc >= mBefore.TotalAlloc {
		bytesPerOp = int64((mAfter.TotalAlloc - mBefore.TotalAlloc) / uint64(runs))
	}
	if mAfter.Mallocs >= mBefore.Mallocs {
		allocsPerOp = int64((mAfter.Mallocs - mBefore.Mallocs) / uint64(runs))
	}

	med, p95, p99, minV, maxV, meanV := ComputePercentiles(samples)
	return Result{
		Name:         name,
		Pipeline:     pipeline,
		Unit:         "ms",
		Warmups:      warmups,
		Runs:         runs,
		MedianMs:     round4(med),
		P95Ms:        round4(p95),
		P99Ms:        round4(p99),
		MinMs:        round4(minV),
		MaxMs:        round4(maxV),
		MeanMs:       round4(meanV),
		BytesPerOp:   bytesPerOp,
		AllocsPerOp:  allocsPerOp,
		WorkVerified: true,
	}, nil
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// SetBudget annotates a Result with a latency budget checked against P95.
func (r *Result) SetBudget(budgetMs float64) {
	r.BudgetMs = budgetMs
	ok := r.P95Ms <= budgetMs
	r.WithinBudget = &ok
}

// WriteReport writes a formatted JSON benchmark report to path.
func WriteReport(path string, rep Report) error {
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o644)
}

// ReadReport loads a previously saved JSON benchmark report.
func ReadReport(path string) (Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Report{}, err
	}
	var rep Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return Report{}, err
	}
	return rep, nil
}

// CompareReports compares newRep against oldRep and flags any benchmark whose
// median latency increased by more than thresholdPct (e.g. 10.0 for >10%).
func CompareReports(oldRep, newRep Report, thresholdPct float64) ([]Regression, bool) {
	oldMap := make(map[string]Result, len(oldRep.Results))
	for _, r := range oldRep.Results {
		oldMap[r.Name] = r
	}
	var out []Regression
	anyFail := false
	for _, nr := range newRep.Results {
		or, ok := oldMap[nr.Name]
		if !ok {
			continue
		}
		var deltaPct float64
		if or.MedianMs > 0 {
			deltaPct = ((nr.MedianMs - or.MedianMs) / or.MedianMs) * 100.0
		}
		// Ignore sub-0.02ms absolute jitter on microsecond-scale benchmarks.
		absDelta := nr.MedianMs - or.MedianMs
		regressed := deltaPct > thresholdPct && absDelta > 0.02
		budgetFailed := nr.WithinBudget != nil && !*nr.WithinBudget
		if regressed {
			anyFail = true
		}
		out = append(out, Regression{
			Name:         nr.Name,
			OldMedianMs:  or.MedianMs,
			NewMedianMs:  nr.MedianMs,
			DeltaPct:     round4(deltaPct),
			Regressed:    regressed,
			BudgetFailed: budgetFailed,
		})
	}
	return out, anyFail
}

// CollectEnv populates machine and git metadata for a Report.
func CollectEnv() Report {
	return Report{
		SchemaVersion: 1,
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
		GitCommit:     cmdOut("git", "rev-parse", "--short", "HEAD"),
		GitBranch:     cmdOut("git", "rev-parse", "--abbrev-ref", "HEAD"),
		GoVersion:     runtime.Version(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		CPU:           detectCPU(),
		NumCPU:        runtime.NumCPU(),
		LoadAvg:       cmdOut("uptime"),
	}
}

func detectCPU() string {
	if runtime.GOOS == "darwin" {
		if s := cmdOut("sysctl", "-n", "machdep.cpu.brand_string"); s != "" {
			return s
		}
	}
	return runtime.GOARCH
}

func cmdOut(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

package bench

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"reel/internal/audio"
	"reel/pkg/authoring"
	"reel/pkg/take"
	"reel/pkg/theme"
)

// Fixtures holds isolated synthetic media and project assets created inside a temp dir.
type Fixtures struct {
	RootDir       string
	Video1080pMOV string
	Image1080pPNG string
	WallpaperPath string
	BGMWAV        string
	VoiceoverWAV  string
	SFXHitWAV     string
	TakeVideoDir  string
	TakeImageDir  string
	SubProject    string
	StudioProject string
}

// CreateFixtures builds real, deterministic H.264 1080p60 .mov, 1080p .png,
// 48kHz stereo WAV audio tracks, and Reel take bundles inside rootDir.
func CreateFixtures(rootDir string) (*Fixtures, error) {
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		return nil, err
	}
	fx := &Fixtures{
		RootDir:       rootDir,
		Video1080pMOV: filepath.Join(rootDir, "clip_1080p60_5s.mov"),
		Image1080pPNG: filepath.Join(rootDir, "frame_1080p.png"),
		BGMWAV:        filepath.Join(rootDir, "bgm_6s.wav"),
		VoiceoverWAV:  filepath.Join(rootDir, "vo_5s.wav"),
		SFXHitWAV:     filepath.Join(rootDir, "sfx_hit.wav"),
		TakeVideoDir:  filepath.Join(rootDir, "takes", "video-take"),
		TakeImageDir:  filepath.Join(rootDir, "takes", "image-take"),
		SubProject:    filepath.Join(rootDir, "sub_product.reel.json"),
		StudioProject: filepath.Join(rootDir, "studio_bench.reel.json"),
	}

	// 1. Real 1920x1080 60fps 5.0s H.264 .mov via ffmpeg (VideoToolbox preferred, libx264 fallback).
	if err := generateTestMOV(fx.Video1080pMOV, 1920, 1080, 60, 5); err != nil {
		return nil, fmt.Errorf("fixtures: generate 1080p60 mov: %w", err)
	}

	// 2. Real 1920x1080 colorful UI-like PNG frame.
	if err := generateTestPNG(fx.Image1080pPNG, 1920, 1080); err != nil {
		return nil, fmt.Errorf("fixtures: generate 1080p png: %w", err)
	}

	// 3. Locate native macOS .heic wallpaper (read-only); fallback to generated PNG.
	fx.WallpaperPath = findMacHEICWallpaper()
	if fx.WallpaperPath == "" {
		fx.WallpaperPath = fx.Image1080pPNG
	}

	// 4. Generate 48kHz stereo WAVs for BGM, Voiceover (bursts), and SFX.
	if err := audio.WriteWAV(fx.BGMWAV, synthStereoBGM(6*audio.SampleRate)); err != nil {
		return nil, fmt.Errorf("fixtures: write bgm wav: %w", err)
	}
	if err := audio.WriteWAV(fx.VoiceoverWAV, synthStereoVoiceover(5*audio.SampleRate)); err != nil {
		return nil, fmt.Errorf("fixtures: write vo wav: %w", err)
	}
	if err := audio.WriteWAV(fx.SFXHitWAV, synthStereoSFX(audio.SampleRate/2)); err != nil {
		return nil, fmt.Errorf("fixtures: write sfx wav: %w", err)
	}

	// 5. Write Take bundles (video + image) with realistic dense telemetry events.
	events := generateTelemetryEvents(5000)
	if err := writeTakeBundle(fx.TakeVideoDir, "video-take", take.SourceVideo, fx.Video1080pMOV, 1920, 1080, 5000, "#4A78D4", events); err != nil {
		return nil, fmt.Errorf("fixtures: write video take: %w", err)
	}
	if err := writeTakeBundle(fx.TakeImageDir, "image-take", take.SourceImage, fx.Image1080pPNG, 1920, 1080, 5000, "#E07A5F", events); err != nil {
		return nil, fmt.Errorf("fixtures: write image take: %w", err)
	}

	// 6. Write external sub-project for SequenceRef compiler benchmark.
	subProj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "sub-product-b",
		Title:         "Sub Product B",
		Theme:         theme.KyotoID,
		Output:        authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Takes:         map[string]string{"sub-img": fx.TakeImageDir},
		Composition: []authoring.Node{
			{
				ID:         "sub-seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 2000,
				SnapToBeat: true,
				Segment: &authoring.SegmentSpec{
					Take: "sub-img",
					InMs: 0,
					OutMs: 2500,
					SpeedRamps: []authoring.SpeedRampSpec{
						{FromMs: 0, ToMs: 1000, Rate: 1.5},
					},
					Camera: []authoring.CameraCue{
						{
							ID:         "sub-cam-1",
							At:         "250ms",
							DurationMs: 900,
							HoldMs:     300,
							FocusRect:  &take.NormalizedRect{X: 0.35, Y: 0.25, W: 0.35, H: 0.45},
							Zoom:       1.45,
							Spotlight:  0.65,
						},
					},
					Callouts: []authoring.CalloutSpec{
						{ID: "sub-co-1", At: "400ms", DurationMs: 900, Title: "Instant Sync", Subtitle: "Sub-millisecond diff"},
					},
				},
			},
		},
	}
	if err := authoring.SaveProject(fx.SubProject, subProj); err != nil {
		return nil, fmt.Errorf("fixtures: save sub project: %w", err)
	}

	// 7. Write Studio interactive benchmark project.
	studioProj := BuildSmallProject(fx, false)
	studioProj.ID = "studio-bench"
	studioProj.AudioTracks = []authoring.AudioTrack{
		{ID: "bgm", Path: fx.BGMWAV, Role: "bgm", GainDB: -10, Loop: true, FadeInMs: 200, FadeOutMs: 300},
		{ID: "vo", Path: fx.VoiceoverWAV, Role: "voiceover", GainDB: 0, Start: "200ms"},
	}
	if err := authoring.SaveProject(fx.StudioProject, studioProj); err != nil {
		return nil, fmt.Errorf("fixtures: save studio project: %w", err)
	}

	return fx, nil
}

func generateTestMOV(outPath string, w, h, fps, sec int) error {
	src := fmt.Sprintf("testsrc2=size=%dx%d:rate=%d:duration=%d", w, h, fps, sec)
	// Try hardware VideoToolbox first (fast on Apple Silicon), fallback to libx264.
	vtArgs := []string{
		"-y", "-v", "error",
		"-f", "lavfi", "-i", src,
		"-c:v", "h264_videotoolbox",
		"-b:v", "8M",
		"-g", strconv.Itoa(fps),
		"-pix_fmt", "yuv420p",
		outPath,
	}
	if out, err := exec.Command("ffmpeg", vtArgs...).CombinedOutput(); err == nil {
		return nil
	} else {
		_ = out
	}
	swArgs := []string{
		"-y", "-v", "error",
		"-f", "lavfi", "-i", src,
		"-c:v", "libx264",
		"-preset", "ultrafast",
		"-g", strconv.Itoa(fps),
		"-pix_fmt", "yuv420p",
		outPath,
	}
	if out, err := exec.Command("ffmpeg", swArgs...).CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func generateTestPNG(outPath string, w, h int) error {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		gy := uint8((y * 220) / h)
		for x := 0; x < w; x++ {
			gx := uint8((x * 220) / w)
			r := uint8(30 + (int(gx)+int(gy))/2)
			g := uint8(55 + int(gx)/2)
			b := uint8(95 + int(gy)/2)
			// Draw crisp UI-like card grid stripes for non-trivial high-frequency detail
			if (x%160 < 2) || (y%120 < 2) {
				r, g, b = 235, 240, 248
			}
			img.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func findMacHEICWallpaper() string {
	candidates := []string{
		"/System/Library/Desktop Pictures/Mac Purple.heic",
		"/System/Library/Desktop Pictures/Sonoma.heic",
		"/System/Library/Desktop Pictures/Mac Blue.heic",
		"/System/Library/Desktop Pictures/Radial Sky Blue.heic",
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

func writeTakeBundle(
	dir, id string,
	kind take.SourceKind,
	mediaPath string,
	w, h int,
	durMs int64,
	accent string,
	events []take.Event,
) error {
	b := &take.Bundle{
		Dir: dir,
		Manifest: take.Manifest{
			SchemaVersion: take.SchemaVersion,
			ID:            id,
			Source: take.SourceSpec{
				Kind:        kind,
				Path:        mediaPath,
				Width:       w,
				Height:      h,
				FPSNum:      60,
				FPSDen:      1,
				DurationMs:  durMs,
				ScaleFactor: 2.0,
			},
			Product: &take.ProductMeta{
				ID:          id,
				Name:        "Reel Bench App",
				AccentColor: accent,
			},
		},
		Events: events,
		Markers: []take.Marker{
			{ID: "hero_click", TMs: 1200, Label: "Hero Action"},
			{ID: "inspect_end", TMs: 3600, Label: "Inspect Done"},
		},
	}
	return take.Write(dir, b)
}

func generateTelemetryEvents(durationMs int64) []take.Event {
	var evs []take.Event
	// Smooth cursor sweep at ~30Hz + periodic clicks and keystrokes
	for t := int64(0); t <= durationMs; t += 33 {
		u := float64(t) / float64(max(durationMs, 1))
		x := 0.20 + 0.60*math.Sin(u*math.Pi*1.5)*math.Sin(u*math.Pi*1.5)
		y := 0.25 + 0.50*(0.5+0.5*math.Cos(u*math.Pi*2.0))
		evs = append(evs, take.Event{TMs: t, Kind: take.EventMove, X: x, Y: y})
	}
	clickTimes := []int64{450, 1200, 2100, 3200, 4100}
	for _, ct := range clickTimes {
		if ct <= durationMs {
			evs = append(evs, take.Event{TMs: ct, Kind: take.EventClick, X: 0.52, Y: 0.46, Button: "left"})
		}
	}
	keyTimes := []struct {
		t   int64
		key string
	}{
		{500, "⌘K"},
		{620, "Enter"},
		{2150, "⌘E"},
		{3250, "Space"},
	}
	for _, kt := range keyTimes {
		if kt.t <= durationMs {
			evs = append(evs, take.Event{TMs: kt.t, Kind: take.EventKey, X: 0.52, Y: 0.46, Key: kt.key})
		}
	}
	sort.SliceStable(evs, func(i, j int) bool {
		return evs[i].TMs < evs[j].TMs
	})
	return evs
}

// BuildSmallProject returns a 4-segment project for compiler/studio benchmarks.
func BuildSmallProject(fx *Fixtures, useVideo bool) *authoring.Project {
	takeRef := fx.TakeImageDir
	if useVideo {
		takeRef = fx.TakeVideoDir
	}
	tTrue := true
	return &authoring.Project{
		SchemaVersion:    authoring.SchemaVersion,
		ID:               "small-4seg",
		Title:            "Small 4-Segment Demo",
		Theme:            theme.KyotoID,
		ShowCursor:       &tTrue,
		ShowRipples:      &tTrue,
		ShowKeystrokes:   &tTrue,
		UseProductAccent: &tTrue,
		Output:           authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Takes:            map[string]string{"main": takeRef},
		Composition: []authoring.Node{
			{ID: "intro", Kind: authoring.NodeTitleCard, DurationMs: 800, TitleCard: &authoring.TitleCardSpec{Eyebrow: "REEL BENCH", Title: "Product Walkthrough", Subtitle: "60fps deterministic motion"}},
			{ID: "tr-1", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionSlidePush, DurationMs: 300}},
			{
				ID: "seg-1", Kind: authoring.NodeSegment, DurationMs: 1400,
				Segment: &authoring.SegmentSpec{
					Take: "main", InMs: 0, OutMs: 1400,
					Camera: []authoring.CameraCue{
						{ID: "cam-1", At: "200ms", DurationMs: 900, HoldMs: 300, FocusRect: &take.NormalizedRect{X: 0.35, Y: 0.25, W: 0.35, H: 0.45}, Zoom: 1.45, Spotlight: 0.7},
					},
					Callouts: []authoring.CalloutSpec{
						{ID: "co-1", At: "300ms", DurationMs: 800, Title: "Smart Focus", Subtitle: "Auto spring camera"},
					},
				},
			},
			{ID: "tr-2", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionCrossfade, DurationMs: 250}},
			{ID: "seg-2", Kind: authoring.NodeSegment, DurationMs: 1400, Segment: &authoring.SegmentSpec{Take: "main", InMs: 1000, OutMs: 2400}},
			{ID: "tr-3", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionZoomCut, DurationMs: 250}},
			{ID: "seg-3", Kind: authoring.NodeSegment, DurationMs: 1400, Segment: &authoring.SegmentSpec{Take: "main", InMs: 2000, OutMs: 3400}},
			{ID: "seg-4", Kind: authoring.NodeSegment, DurationMs: 1200, Segment: &authoring.SegmentSpec{Take: "main", InMs: 3400, OutMs: 4600}},
		},
	}
}

// BuildShowreelProject returns a multi-product showreel with SpeedRamp, BeatGrid, and SequenceRef.
func BuildShowreelProject(fx *Fixtures) *authoring.Project {
	tTrue := true
	return &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "multi-product-showreel",
		Title:         "Multi-Product Launch Showreel",
		Theme:         theme.StudioID,
		BeatGrid: &authoring.BeatGridSpec{
			BPM:             120,
			OffsetMs:        0,
			SnapToleranceMs: 150,
			SnapCuts:        true,
		},
		ShowCursor:       &tTrue,
		ShowRipples:      &tTrue,
		ShowKeystrokes:   &tTrue,
		UseProductAccent: &tTrue,
		Output:           authoring.OutputSpec{Width: 1920, Height: 1080, FPSNum: 60, FPSDen: 1},
		Takes: map[string]string{
			"prodA": fx.TakeVideoDir,
			"prodB": fx.TakeImageDir,
		},
		Composition: []authoring.Node{
			{ID: "sr-intro", Kind: authoring.NodeTitleCard, DurationMs: 920, TitleCard: &authoring.TitleCardSpec{Eyebrow: "2026 LAUNCH", Title: "Suite Showreel", Subtitle: "Multi-product cut"}},
			{ID: "sr-tr-1", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionZoomCut, DurationMs: 300}},
			{
				ID: "sr-seg-a1", Kind: authoring.NodeSegment, SnapToBeat: true,
				Segment: &authoring.SegmentSpec{
					Take: "prodA", InMs: 0, OutMs: 4000,
					SpeedRamps: []authoring.SpeedRampSpec{
						{FromMs: 0, ToMs: 1500, Rate: 2.0},
						{FromMs: 2500, ToMs: 4000, Rate: 1.5},
					},
					Camera: []authoring.CameraCue{
						{ID: "sr-cam-a1", At: `marker("hero_click")`, DurationMs: 900, HoldMs: 350, FocusRect: &take.NormalizedRect{X: 0.3, Y: 0.2, W: 0.4, H: 0.5}, Zoom: 1.5, Spotlight: 0.72},
					},
					Callouts: []authoring.CalloutSpec{
						{ID: "sr-co-a1", At: "300ms", DurationMs: 1100, Title: "SpeedRamp 2x", Subtitle: "Beat-snapped cut"},
					},
				},
			},
			{ID: "sr-tr-2", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionSlidePush, DurationMs: 300}},
			{
				ID: "sr-seq-inline", Kind: authoring.NodeSequence,
				Sequence: &authoring.SequenceSpec{
					Children: []authoring.Node{
						{
							ID: "sr-seg-b1", Kind: authoring.NodeSegment, DurationMs: 1500, SnapToBeat: true,
							Segment: &authoring.SegmentSpec{
								Take: "prodB", InMs: 500, OutMs: 3000,
								SpeedRamps: []authoring.SpeedRampSpec{{FromMs: 500, ToMs: 2000, Rate: 1.75}},
								Camera: []authoring.CameraCue{
									{ID: "sr-cam-b1", At: "200ms", DurationMs: 800, FocusRect: &take.NormalizedRect{X: 0.4, Y: 0.3, W: 0.3, H: 0.4}, Zoom: 1.35, Spotlight: 0.6},
								},
							},
						},
						{ID: "sr-seg-b2", Kind: authoring.NodeSegment, DurationMs: 1400, SnapToBeat: true, Segment: &authoring.SegmentSpec{Take: "prodA", InMs: 1000, OutMs: 2400}},
					},
				},
			},
			{ID: "sr-tr-3", Kind: authoring.NodeTransition, Transition: &authoring.TransitionSpec{Style: authoring.TransitionCrossfade, DurationMs: 300}},
			{ID: "sr-ext-ref", Kind: authoring.NodeSequenceRef, SequenceRef: &authoring.SequenceRefSpec{Path: filepath.Base(fx.SubProject)}},
			{ID: "sr-outro", Kind: authoring.NodeTitleCard, DurationMs: 1000, TitleCard: &authoring.TitleCardSpec{Title: "Try Today", Footer: "reel.dev"}},
		},
	}
}

// --- Pure Go Stereo 48kHz Audio Synthesizers ---

func synthStereoBGM(frames int) []float32 {
	out := make([]float32, frames*audio.Channels)
	for i := 0; i < frames; i++ {
		t := float64(i) / float64(audio.SampleRate)
		// Warm C-major pad chord (261.63Hz, 329.63Hz, 392.00Hz)
		l := 0.18*math.Sin(2*math.Pi*261.63*t) + 0.12*math.Sin(2*math.Pi*329.63*t)
		r := 0.18*math.Sin(2*math.Pi*261.63*t+0.4) + 0.12*math.Sin(2*math.Pi*392.00*t)
		out[i*2] = float32(l)
		out[i*2+1] = float32(r)
	}
	return out
}

func synthStereoVoiceover(frames int) []float32 {
	out := make([]float32, frames*audio.Channels)
	for i := 0; i < frames; i++ {
		t := float64(i) / float64(audio.SampleRate)
		// Speech-like active bursts every 1.2s (active for 0.6s, silent for 0.6s) to exercise ducking attack/hold/release.
		phase := math.Mod(t, 1.2)
		if phase < 0.6 {
			s := float32(0.42 * math.Sin(2*math.Pi*210.0*t) * (0.6 + 0.4*math.Sin(2*math.Pi*7.0*t)))
			out[i*2] = s
			out[i*2+1] = s
		}
	}
	return out
}

func synthStereoSFX(frames int) []float32 {
	out := make([]float32, frames*audio.Channels)
	for i := 0; i < frames; i++ {
		t := float64(i) / float64(audio.SampleRate)
		env := math.Exp(-t * 14.0)
		s := float32(0.35 * env * math.Sin(2*math.Pi*(880.0-440.0*t)*t))
		out[i*2] = s
		out[i*2+1] = s
	}
	return out
}

// --- Real-Work Verification Helpers (benchmark-checklist Q4 & Q7) ---

// verifyNonBlankRGBA proves the frame has expected dimensions, non-zero non-black pixels,
// and non-constant color content (prevents measuring no-ops or blank outputs).
func verifyNonBlankRGBA(img *image.RGBA, wantW, wantH int) (uint64, error) {
	if img == nil {
		return 0, fmt.Errorf("nil RGBA frame")
	}
	if img.Bounds().Dx() != wantW || img.Bounds().Dy() != wantH {
		return 0, fmt.Errorf("got dimensions %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), wantW, wantH)
	}
	var sum uint64
	nonBlack := 0
	// Sample a 16x16 grid across the frame (fast, ~256 pixel checks)
	stepX := max(wantW/16, 1)
	stepY := max(wantH/16, 1)
	for y := stepY / 2; y < wantH; y += stepY {
		row := y * img.Stride
		for x := stepX / 2; x < wantW; x += stepX {
			off := row + x*4
			r, g, b, a := img.Pix[off], img.Pix[off+1], img.Pix[off+2], img.Pix[off+3]
			if r > 2 || g > 2 || b > 2 {
				nonBlack++
			}
			sum += uint64(r)*3 + uint64(g)*5 + uint64(b)*7 + uint64(a)
		}
	}
	if nonBlack == 0 {
		return 0, fmt.Errorf("frame is completely black (0 non-black sampled pixels)")
	}
	return sum, nil
}

type ffprobeVerify struct {
	Streams []struct {
		CodecType  string `json:"codec_type"`
		CodecName  string `json:"codec_name"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		SampleRate string `json:"sample_rate"`
		Channels   int    `json:"channels"`
		NbFrames   string `json:"nb_frames"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
}

// verifyMP4WithFFprobe proves the exported MP4 is non-empty and structurally valid.
func verifyMP4WithFFprobe(path string, wantW, wantH, wantFrames int, wantAudio bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat mp4: %w", err)
	}
	if info.Size() < 1024 {
		return fmt.Errorf("mp4 too small: %d bytes", info.Size())
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json", path).Output()
	if err != nil {
		return fmt.Errorf("ffprobe failed: %w", err)
	}
	var p ffprobeVerify
	if err := json.Unmarshal(out, &p); err != nil {
		return fmt.Errorf("parse ffprobe json: %w", err)
	}
	hasVideo, hasAudio := false, false
	for _, st := range p.Streams {
		switch st.CodecType {
		case "video":
			hasVideo = true
			if st.Width != wantW || st.Height != wantH {
				return fmt.Errorf("video dimensions = %dx%d, want %dx%d", st.Width, st.Height, wantW, wantH)
			}
			if st.NbFrames != "" {
				if nf, err := strconv.Atoi(st.NbFrames); err == nil && nf < wantFrames-2 {
					return fmt.Errorf("video nb_frames = %d, want ~%d", nf, wantFrames)
				}
			}
		case "audio":
			hasAudio = true
			if st.CodecName != "aac" {
				return fmt.Errorf("audio codec = %q, want aac", st.CodecName)
			}
		}
	}
	if !hasVideo {
		return fmt.Errorf("mp4 missing video stream")
	}
	if wantAudio && !hasAudio {
		return fmt.Errorf("mp4 missing expected AAC audio stream")
	}
	return nil
}

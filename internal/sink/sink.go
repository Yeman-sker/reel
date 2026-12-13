package sink

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"reel/internal/audio"
	"reel/internal/mediadecode"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

type RenderOptions struct {
	Codec    string // "h264_videotoolbox" (default), "hevc_videotoolbox", "libx264"
	Bitrate  string // e.g. "14M"
	Workers  int    // parallel frame evaluators (<=0 defaults to min(runtime.NumCPU(), 6))
	Progress func(done, total int)
}

var rgbaPackPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0)
		return &b
	},
}

type RenderStats struct {
	OutPath     string  `json:"out_path"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	FPS         float64 `json:"fps"`
	TotalFrames int     `json:"total_frames"`
	DurationMs  int64   `json:"duration_ms"`
	Codec       string  `json:"codec"`
	ElapsedMs   int64   `json:"elapsed_ms"`
	FileBytes   int64   `json:"file_bytes"`
}

func WritePNG(img image.Image, outPath string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("sink: mkdir %s: %w", filepath.Dir(outPath), err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("sink: create %s: %w", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		return fmt.Errorf("sink: encode png %s: %w", outPath, err)
	}
	return nil
}

func WriteJPEG(img image.Image, outPath string, quality int) error {
	if quality <= 0 || quality > 100 {
		quality = 88
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("sink: mkdir %s: %w", filepath.Dir(outPath), err)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("sink: create %s: %w", outPath, err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: quality}); err != nil {
		return fmt.Errorf("sink: encode jpeg %s: %w", outPath, err)
	}
	return nil
}

func RenderMP4(
	ctx context.Context,
	evalFrame func(ctx context.Context, frame int) (*image.RGBA, error),
	tl *renderir.Timeline,
	outPath string,
	opts RenderOptions,
) (*RenderStats, error) {
	if tl == nil || tl.TotalFrames <= 0 {
		return nil, fmt.Errorf("sink: empty timeline")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("sink: mkdir output: %w", err)
	}
	codec := opts.Codec
	if codec == "" {
		codec = "h264_videotoolbox"
	}
	bitrate := opts.Bitrate
	if bitrate == "" {
		bitrate = "14M"
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = min(runtime.NumCPU(), 6)
		if workers < 1 {
			workers = 1
		}
	}

	start := time.Now()
	fpsStr := fmt.Sprintf("%d/%d", tl.FPS.Num, max(tl.FPS.Den, 1))
	sizeStr := fmt.Sprintf("%dx%d", tl.Width, tl.Height)

	args := []string{
		"-y",
		"-v", "error",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", sizeStr,
		"-r", fpsStr,
		"-i", "pipe:0",
	}

	// Mix multi-track 48kHz audio (BGM + SFX + Voiceover with smooth ducking) into temp WAV
	hasAudio := false
	var tempAudioWAV string
	if len(tl.AudioMix) > 0 {
		pack, ok := theme.Get(tl.ThemeID)
		if !ok {
			pack = theme.MustGet(theme.DefaultID)
		}
		var tracks []audio.Track
		for _, ac := range tl.AudioMix {
			if ac.Path == "" {
				continue
			}
			var pcm []float32
			if ac.Path == audio.BuiltinClickSFX {
				pcm = audio.SynthesizeClickSFX()
			} else {
				if _, err := os.Stat(ac.Path); err != nil {
					continue
				}
				var err error
				pcm, err = audio.DecodeFileToPCM48k(ctx, ac.Path)
				if err != nil {
					return nil, fmt.Errorf("sink: decode audio track %q: %w", ac.ID, err)
				}
			}
			startMs := tl.FPS.FrameToMs(ac.StartFrame)
			endMs := tl.FPS.FrameToMs(ac.EndFrame)
			tracks = append(tracks, audio.Track{
				ID:             ac.ID,
				Role:           audio.Role(ac.Role),
				Samples:        pcm,
				StartSample:    audio.MsToSamples(startMs),
				EndSample:      audio.MsToSamples(endMs),
				GainDB:         ac.GainDB,
				FadeInSamples:  audio.MsToSamples(ac.FadeInMs),
				FadeOutSamples: audio.MsToSamples(ac.FadeOutMs),
				Loop:           ac.Loop,
			})
		}
		if len(tracks) > 0 {
			mixCfg := audio.DefaultMixConfig(audio.MsToSamples(tl.DurationMs))
			mixCfg.MasterGainDB = pack.Audio.MasterGainDB
			mixCfg.DuckDB = pack.Audio.MusicDuckDB
			mixed := audio.Mix(tracks, mixCfg)
			tmpFile, err := os.CreateTemp("", "reel-mix-*.wav")
			if err != nil {
				return nil, fmt.Errorf("sink: create temp audio wav: %w", err)
			}
			tempAudioWAV = tmpFile.Name()
			_ = tmpFile.Close()
			defer os.Remove(tempAudioWAV)
			if err := audio.WriteWAV(tempAudioWAV, mixed); err != nil {
				return nil, fmt.Errorf("sink: write temp audio wav: %w", err)
			}
			args = append(args, "-i", tempAudioWAV, "-shortest")
			hasAudio = true
		}
	}

	args = append(args,
		"-c:v", codec,
		"-b:v", bitrate,
		"-pix_fmt", "yuv420p",
		"-r", fpsStr,
		"-movflags", "+faststart",
	)
	if hasAudio {
		args = append(args, "-c:a", "aac", "-ar", "48000", "-ac", "2", "-b:a", "192k")
	} else {
		args = append(args, "-an")
	}
	args = append(args, outPath)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("sink: ffmpeg stdin pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sink: start ffmpeg: %w", err)
	}

	writeFrame := func(img *image.RGBA) error {
		expectedStride := tl.Width * 4
		frameBytes := expectedStride * tl.Height
		if img.Stride == expectedStride && img.Bounds().Dx() == tl.Width && img.Bounds().Dy() == tl.Height {
			_, err := stdin.Write(img.Pix[:frameBytes])
			return err
		}
		bufPtr := rgbaPackPool.Get().(*[]byte)
		buf := *bufPtr
		if cap(buf) < frameBytes {
			buf = make([]byte, frameBytes)
		} else {
			buf = buf[:frameBytes]
		}
		for y := 0; y < tl.Height; y++ {
			off := y * img.Stride
			copy(buf[y*expectedStride:(y+1)*expectedStride], img.Pix[off:off+expectedStride])
		}
		_, err := stdin.Write(buf)
		*bufPtr = buf
		rgbaPackPool.Put(bufPtr)
		return err
	}

	var pipeErr error
	if workers == 1 {
		for f := 0; f < tl.TotalFrames; f++ {
			img, err := evalFrame(ctx, f)
			if err != nil {
				pipeErr = fmt.Errorf("sink: eval frame %d: %w", f, err)
				break
			}
			if err := writeFrame(img); err != nil {
				pipeErr = fmt.Errorf("sink: write frame %d: %w", f, err)
				break
			}
			if opts.Progress != nil {
				opts.Progress(f+1, tl.TotalFrames)
			}
		}
	} else {
		pipeErr = renderParallelOrdered(ctx, tl.TotalFrames, workers, evalFrame, writeFrame, opts.Progress)
	}

	_ = stdin.Close()
	waitErr := cmd.Wait()
	if pipeErr != nil {
		return nil, pipeErr
	}
	if waitErr != nil {
		return nil, fmt.Errorf("sink: ffmpeg encode failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}

	info, err := os.Stat(outPath)
	if err != nil {
		return nil, fmt.Errorf("sink: stat output %s: %w", outPath, err)
	}

	return &RenderStats{
		OutPath:     outPath,
		Width:       tl.Width,
		Height:      tl.Height,
		FPS:         tl.FPS.FPS(),
		TotalFrames: tl.TotalFrames,
		DurationMs:  tl.DurationMs,
		Codec:       codec,
		ElapsedMs:   time.Since(start).Milliseconds(),
		FileBytes:   info.Size(),
	}, nil
}

type orderedFrame struct {
	idx int
	img *image.RGBA
	err error
}

func renderParallelOrdered(
	ctx context.Context,
	total int,
	workers int,
	evalFrame func(ctx context.Context, frame int) (*image.RGBA, error),
	writeFrame func(img *image.RGBA) error,
	progress func(done, total int),
) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobs := make(chan int, workers*2)
	results := make(chan orderedFrame, workers*2)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() != nil {
					return
				}
				img, err := evalFrame(ctx, f)
				select {
				case results <- orderedFrame{idx: f, img: img, err: err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for f := 0; f < total; f++ {
			select {
			case jobs <- f:
			case <-ctx.Done():
				return
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	pending := make(map[int]*image.RGBA)
	nextWrite := 0
	for res := range results {
		if res.err != nil {
			cancel()
			return fmt.Errorf("sink: eval frame %d: %w", res.idx, res.err)
		}
		pending[res.idx] = res.img
		for {
			img, ok := pending[nextWrite]
			if !ok {
				break
			}
			delete(pending, nextWrite)
			if err := writeFrame(img); err != nil {
				cancel()
				return fmt.Errorf("sink: write frame %d: %w", nextWrite, err)
			}
			nextWrite++
			if progress != nil {
				progress(nextWrite, total)
			}
		}
	}
	if nextWrite < total {
		return fmt.Errorf("sink: incomplete render (%d/%d frames)", nextWrite, total)
	}
	return nil
}

// RenderPreviewSheet samples semantic keyframes of tl and renders an annotated contact-sheet PNG.
func RenderPreviewSheet(
	ctx context.Context,
	evalFrame func(ctx context.Context, frame int) (*image.RGBA, error),
	tl *renderir.Timeline,
	outPath string,
) ([]renderir.SamplePoint, error) {
	if tl == nil {
		return nil, fmt.Errorf("sink: nil timeline")
	}
	samples := tl.SemanticSamples
	if len(samples) == 0 && tl.TotalFrames > 0 {
		samples = []renderir.SamplePoint{{
			NodeID: "frame.0",
			Label:  "Frame 0",
			Kind:   renderir.SampleSegment,
			Frame:  0,
			TimeMs: 0,
		}}
	}

	bitmaps := make([]*ui.Bitmap, len(samples))
	for i, sp := range samples {
		img, err := evalFrame(ctx, sp.Frame)
		if err != nil {
			return nil, fmt.Errorf("sink: preview-sheet frame %d (%s): %w", sp.Frame, sp.NodeID, err)
		}
		bitmaps[i] = ui.NewBitmap(img)
	}

	pack, ok := theme.Get(tl.ThemeID)
	if !ok {
		pack = theme.MustGet(theme.DefaultID)
	}

	cols := 3
	if len(samples) <= 2 {
		cols = max(len(samples), 1)
	}
	rows := int(math.Ceil(float64(len(samples)) / float64(cols)))

	tileW := 560
	tileH := int(math.Round(float64(tileW) * float64(tl.Height) / float64(max(tl.Width, 1))))
	captionH := 62
	gap := 24
	pad := 32
	headerH := 76

	sheetW := pad*2 + cols*tileW + (cols-1)*gap
	sheetH := headerH + pad + rows*(tileH+captionH) + (rows-1)*gap + pad

	board := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			// Clean studio board background
			p.Fill(r, ui.RGB(20, 24, 31), 0)

			// Header bar
			headerText := fmt.Sprintf("REEL PREVIEW SHEET  |  %s", tl.Title)
			p.RichText(float32(pad), 22, float32(sheetW-pad*2), ui.Span{
				Text:   headerText,
				Size:   24,
				Weight: 700,
				Color:  ui.RGB(242, 245, 250),
			})
			metaText := fmt.Sprintf(
				"Theme: %s   |   %dx%d @ %.2f fps   |   Duration: %.2fs (%d frames)   |   %d semantic samples",
				pack.ID, tl.Width, tl.Height, tl.FPS.FPS(), float64(tl.DurationMs)/1000.0, tl.TotalFrames, len(samples),
			)
			p.RichText(float32(pad), 52, float32(sheetW-pad*2), ui.Span{
				Text:   metaText,
				Size:   14,
				Weight: 400,
				Color:  ui.RGB(148, 163, 184),
			})
			p.Line(float32(pad), float32(headerH), float32(sheetW-pad), float32(headerH), 1, ui.RGBA(255, 255, 255, 0.12))

			for i, sp := range samples {
				row := i / cols
				col := i % cols
				x := float32(pad + col*(tileW+gap))
				y := float32(headerH + pad/2 + row*(tileH+captionH+gap))

				cardRect := ui.Rect{X: x, Y: y, W: float32(tileW), H: float32(tileH + captionH)}
				p.Fill(cardRect, ui.RGB(30, 36, 46), 12)
				p.Stroke(cardRect, ui.RGBA(255, 255, 255, 0.12), 12, 1)

				imgRect := ui.Rect{X: x, Y: y, W: float32(tileW), H: float32(tileH)}
				p.Clip(imgRect, 12, func() {
					p.Image(bitmaps[i], imgRect, ui.Contain)
				})

				// Caption bar
				ts := formatTimestamp(sp.TimeMs)
				topLine := fmt.Sprintf("#%d  %s  [%s]", i+1, sp.NodeID, sp.Kind)
				p.RichText(x+14, y+float32(tileH)+10, float32(tileW-28), ui.Span{
					Text:   topLine,
					Size:   15,
					Weight: 600,
					Color:  ui.RGB(125, 211, 252),
				})
				botLine := fmt.Sprintf("%s   |   %s  (f%d)", sp.Label, ts, sp.Frame)
				p.RichText(x+14, y+float32(tileH)+33, float32(tileW-28), ui.Span{
					Text:   botLine,
					Size:   13,
					Weight: 400,
					Color:  ui.RGB(203, 213, 225),
				})
			}
		})
	}, sheetW, sheetH, 1)

	if err := WritePNG(board, outPath); err != nil {
		return nil, err
	}
	return samples, nil
}

// RenderContactSheet creates proxy/contact-sheet.jpg for a Take Bundle.
func RenderContactSheet(ctx context.Context, mediaPath string, spec take.SourceSpec, outPath string) error {
	src, err := mediadecode.Open(mediaPath, spec.Kind, mediadecode.Options{
		Mode:   mediadecode.ModeRandomAccess,
		FPSNum: spec.FPSNum,
		FPSDen: spec.FPSDen,
	})
	if err != nil {
		return fmt.Errorf("sink: open media for contact sheet: %w", err)
	}
	defer src.Close()

	var timestamps []int64
	if spec.Kind == take.SourceImage || spec.DurationMs <= 0 {
		timestamps = []int64{0}
	} else {
		count := 6
		if spec.DurationMs < 1500 {
			count = 3
		}
		for i := 0; i < count; i++ {
			t := int64(math.Round(float64(i) * float64(spec.DurationMs) / float64(count)))
			timestamps = append(timestamps, t)
		}
	}

	bitmaps := make([]*ui.Bitmap, len(timestamps))
	for i, t := range timestamps {
		img, err := src.FrameAt(ctx, t)
		if err != nil {
			return fmt.Errorf("sink: decode contact-sheet frame at %dms: %w", t, err)
		}
		bitmaps[i] = ui.NewBitmap(img)
	}

	cols := min(3, len(timestamps))
	rows := int(math.Ceil(float64(len(timestamps)) / float64(cols)))
	tileW := 420
	tileH := int(math.Round(float64(tileW) * float64(spec.Height) / float64(max(spec.Width, 1))))
	if tileH > 320 {
		tileH = 320
		tileW = int(math.Round(float64(tileH) * float64(spec.Width) / float64(max(spec.Height, 1))))
	}
	capH := 34
	gap := 16
	pad := 20
	sheetW := pad*2 + cols*tileW + (cols-1)*gap
	sheetH := pad*2 + rows*(tileH+capH) + (rows-1)*gap

	sheet := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.RGB(24, 28, 36), 0)
			for i, t := range timestamps {
				row := i / cols
				col := i % cols
				x := float32(pad + col*(tileW+gap))
				y := float32(pad + row*(tileH+capH+gap))
				p.Image(bitmaps[i], ui.Rect{X: x, Y: y, W: float32(tileW), H: float32(tileH)}, ui.Contain)
				p.RichText(x+4, y+float32(tileH)+8, float32(tileW-8), ui.Span{
					Text:   fmt.Sprintf("%s  (%dx%d)", formatTimestamp(t), spec.Width, spec.Height),
					Size:   13,
					Weight: 500,
					Color:  ui.RGB(203, 213, 225),
				})
			}
		})
	}, sheetW, sheetH, 1)

	return WriteJPEG(sheet, outPath, 86)
}

func formatTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	mins := ms / 60000
	secs := float64(ms%60000) / 1000.0
	return fmt.Sprintf("%02d:%05.2f", mins, secs)
}

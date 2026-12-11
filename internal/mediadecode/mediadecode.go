package mediadecode

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"reel/pkg/take"
)

type Mode string

const (
	ModeSequential   Mode = "sequential"
	ModeRandomAccess Mode = "random_access"
)

type Options struct {
	Mode           Mode
	MaxCacheFrames int
	FPSNum         int
	FPSDen         int
}

type FrameSource interface {
	FrameAt(ctx context.Context, timeMs int64) (*image.RGBA, error)
	Size() (w, h int)
	DurationMs() int64
	Mode() Mode
	Close() error
}

func Open(path string, kind take.SourceKind, opts Options) (FrameSource, error) {
	if opts.Mode == "" {
		opts.Mode = ModeRandomAccess
	}
	if opts.MaxCacheFrames <= 0 {
		opts.MaxCacheFrames = 32
	}
	switch kind {
	case take.SourceImage:
		return openImageSource(path, opts.Mode)
	case take.SourceVideo:
		return openPlatformVideoSource(path, opts)
	default:
		return nil, fmt.Errorf("mediadecode: unsupported source kind %q", kind)
	}
}

// ProbeMedia inspects an image or video file and returns a populated SourceSpec.
func ProbeMedia(path string) (take.SourceSpec, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png", ".jpg", ".jpeg":
		f, err := os.Open(path)
		if err != nil {
			return take.SourceSpec{}, fmt.Errorf("mediadecode: open %s: %w", path, err)
		}
		defer f.Close()
		cfg, _, err := image.DecodeConfig(f)
		if err != nil {
			return take.SourceSpec{}, fmt.Errorf("mediadecode: decode image config %s: %w", path, err)
		}
		return take.SourceSpec{
			Kind:        take.SourceImage,
			Path:        path,
			Width:       cfg.Width,
			Height:      cfg.Height,
			FPSNum:      60,
			FPSDen:      1,
			DurationMs:  0,
			ScaleFactor: 2.0,
		}, nil
	case ".mp4", ".mov", ".m4v", ".mkv", ".webm":
		return probeVideoFFprobe(path)
	default:
		// Try image decode first, then ffprobe
		if f, err := os.Open(path); err == nil {
			cfg, _, decErr := image.DecodeConfig(f)
			f.Close()
			if decErr == nil {
				return take.SourceSpec{
					Kind:        take.SourceImage,
					Path:        path,
					Width:       cfg.Width,
					Height:      cfg.Height,
					FPSNum:      60,
					FPSDen:      1,
					ScaleFactor: 2.0,
				}, nil
			}
		}
		return probeVideoFFprobe(path)
	}
}

type ffprobeOutput struct {
	Streams []struct {
		CodecType    string `json:"codec_type"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		RFrameRate   string `json:"r_frame_rate"`
		Duration     string `json:"duration"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func probeVideoFFprobe(path string) (take.SourceSpec, error) {
	cmd := exec.Command("ffprobe",
		"-v", "error",
		"-show_streams",
		"-show_format",
		"-of", "json",
		path,
	)
	out, err := cmd.Output()
	if err != nil {
		return take.SourceSpec{}, fmt.Errorf("mediadecode: ffprobe %s: %w", path, err)
	}
	var parsed ffprobeOutput
	if err := json.Unmarshal(out, &parsed); err != nil {
		return take.SourceSpec{}, fmt.Errorf("mediadecode: parse ffprobe output: %w", err)
	}

	var spec take.SourceSpec
	spec.Kind = take.SourceVideo
	spec.Path = path
	spec.ScaleFactor = 1.0
	foundVideo := false

	for _, st := range parsed.Streams {
		switch st.CodecType {
		case "video":
			if !foundVideo {
				foundVideo = true
				spec.Width = st.Width
				spec.Height = st.Height
				num, den := parseRational(st.AvgFrameRate)
				if num <= 0 {
					num, den = parseRational(st.RFrameRate)
				}
				if num <= 0 {
					num, den = 60, 1
				}
				spec.FPSNum = num
				spec.FPSDen = den
				if st.Duration != "" {
					if sec, err := strconv.ParseFloat(st.Duration, 64); err == nil && sec > 0 {
						spec.DurationMs = int64(math.Round(sec * 1000))
					}
				}
			}
		case "audio":
			spec.HasAudio = true
		}
	}
	if !foundVideo {
		return take.SourceSpec{}, fmt.Errorf("mediadecode: no video stream in %s", path)
	}
	if spec.DurationMs <= 0 && parsed.Format.Duration != "" {
		if sec, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && sec > 0 {
			spec.DurationMs = int64(math.Round(sec * 1000))
		}
	}
	return spec, nil
}

func parseRational(s string) (int, int) {
	parts := strings.Split(strings.TrimSpace(s), "/")
	if len(parts) != 2 {
		return 0, 0
	}
	n, err1 := strconv.Atoi(parts[0])
	d, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return 0, 0
	}
	return n, d
}

// --- Static Image FrameSource ---

type imageSource struct {
	img  *image.RGBA
	mode Mode
}

func openImageSource(path string, mode Mode) (FrameSource, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("mediadecode: open image %s: %w", path, err)
	}
	defer f.Close()
	decoded, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("mediadecode: decode image %s: %w", path, err)
	}
	rgba := toRGBA(decoded)
	return &imageSource{img: rgba, mode: mode}, nil
}

func (s *imageSource) FrameAt(_ context.Context, _ int64) (*image.RGBA, error) {
	return s.img, nil
}

func (s *imageSource) Size() (int, int)  { return s.img.Bounds().Dx(), s.img.Bounds().Dy() }
func (s *imageSource) DurationMs() int64 { return 0 }
func (s *imageSource) Mode() Mode        { return s.mode }
func (s *imageSource) Close() error      { return nil }

func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Rect.Min == (image.Point{}) {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

// --- Video FrameSource (Sequential pipe + RandomAccess LRU) ---

type lruEntry struct {
	frameIdx int64
	img      *image.RGBA
}

type videoSource struct {
	path       string
	spec       take.SourceSpec
	mode       Mode
	fps        float64
	maxCache   int
	mu         sync.Mutex
	lruList    *list.List
	lruMap     map[int64]*list.Element
	seqCmd     *exec.Cmd
	seqStdout  io.ReadCloser
	seqIdx     int64
	seqCurrent *image.RGBA
}

func openFFmpegVideoSource(path string, opts Options) (FrameSource, error) {
	spec, err := probeVideoFFprobe(path)
	if err != nil {
		return nil, err
	}
	fps := float64(spec.FPSNum) / float64(max(spec.FPSDen, 1))
	if opts.FPSNum > 0 && opts.FPSDen > 0 {
		fps = float64(opts.FPSNum) / float64(opts.FPSDen)
	}
	if fps <= 0 {
		fps = 60.0
	}
	return &videoSource{
		path:     path,
		spec:     spec,
		mode:     opts.Mode,
		fps:      fps,
		maxCache: opts.MaxCacheFrames,
		lruList:  list.New(),
		lruMap:   make(map[int64]*list.Element, opts.MaxCacheFrames),
		seqIdx:   -1,
	}, nil
}

func (v *videoSource) Size() (int, int)  { return v.spec.Width, v.spec.Height }
func (v *videoSource) DurationMs() int64 { return v.spec.DurationMs }
func (v *videoSource) Mode() Mode        { return v.mode }

func (v *videoSource) FrameAt(ctx context.Context, timeMs int64) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if timeMs < 0 {
		timeMs = 0
	}
	if v.spec.DurationMs > 0 && timeMs >= v.spec.DurationMs {
		timeMs = max(v.spec.DurationMs-1, 0)
	}
	targetIdx := int64(math.Floor(float64(timeMs) * v.fps / 1000.0))

	v.mu.Lock()
	defer v.mu.Unlock()

	if v.mode == ModeSequential {
		return v.frameSequentialLocked(ctx, targetIdx)
	}
	return v.frameRandomLocked(ctx, targetIdx)
}

func (v *videoSource) frameSequentialLocked(ctx context.Context, targetIdx int64) (*image.RGBA, error) {
	if targetIdx == v.seqIdx && v.seqCurrent != nil {
		return v.seqCurrent, nil
	}
	if v.seqCmd == nil || targetIdx < v.seqIdx {
		v.closeSeqLocked()
		if err := v.startSeqLocked(ctx); err != nil {
			return nil, err
		}
	}

	frameBytes := v.spec.Width * v.spec.Height * 4
	for v.seqIdx < targetIdx {
		buf := make([]byte, frameBytes)
		_, err := io.ReadFull(v.seqStdout, buf)
		if err != nil {
			if v.seqCurrent != nil && (err == io.EOF || err == io.ErrUnexpectedEOF) {
				// Clamp to last decoded frame at EOF
				return v.seqCurrent, nil
			}
			v.closeSeqLocked()
			return nil, fmt.Errorf("mediadecode: sequential read frame %d: %w", v.seqIdx+1, err)
		}
		v.seqIdx++
		v.seqCurrent = &image.RGBA{
			Pix:    buf,
			Stride: v.spec.Width * 4,
			Rect:   image.Rect(0, 0, v.spec.Width, v.spec.Height),
		}
	}
	if v.seqCurrent == nil {
		return nil, fmt.Errorf("mediadecode: no frame decoded for index %d", targetIdx)
	}
	return v.seqCurrent, nil
}

func (v *videoSource) startSeqLocked(ctx context.Context) error {
	fpsArg := fmt.Sprintf("%.6f", v.fps)
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-v", "error",
		"-i", v.path,
		"-vf", "fps="+fpsArg,
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-",
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("mediadecode: seq stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("mediadecode: start seq ffmpeg: %w", err)
	}
	v.seqCmd = cmd
	v.seqStdout = stdout
	v.seqIdx = -1
	v.seqCurrent = nil
	return nil
}

func (v *videoSource) closeSeqLocked() {
	if v.seqStdout != nil {
		_ = v.seqStdout.Close()
		v.seqStdout = nil
	}
	if v.seqCmd != nil {
		if v.seqCmd.Process != nil {
			_ = v.seqCmd.Process.Kill()
		}
		_ = v.seqCmd.Wait()
		v.seqCmd = nil
	}
	v.seqIdx = -1
	v.seqCurrent = nil
}

func (v *videoSource) frameRandomLocked(ctx context.Context, targetIdx int64) (*image.RGBA, error) {
	if elem, ok := v.lruMap[targetIdx]; ok {
		v.lruList.MoveToFront(elem)
		return elem.Value.(*lruEntry).img, nil
	}

	sec := float64(targetIdx) / v.fps
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-v", "error",
		"-ss", fmt.Sprintf("%.6f", sec),
		"-i", v.path,
		"-frames:v", "1",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-",
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	frameBytes := v.spec.Width * v.spec.Height * 4
	if err != nil || len(out) < frameBytes {
		// Retry slightly earlier if we landed past last keyframe/frame
		fallbackSec := math.Max(0, sec-0.05)
		cmd2 := exec.CommandContext(ctx, "ffmpeg",
			"-v", "error",
			"-ss", fmt.Sprintf("%.6f", fallbackSec),
			"-i", v.path,
			"-frames:v", "1",
			"-f", "rawvideo",
			"-pix_fmt", "rgba",
			"-",
		)
		out2, err2 := cmd2.Output()
		if err2 != nil || len(out2) < frameBytes {
			return nil, fmt.Errorf("mediadecode: random decode at %.3fs failed: %v (%s)", sec, err, strings.TrimSpace(stderr.String()))
		}
		out = out2
	}

	img := &image.RGBA{
		Pix:    out[:frameBytes],
		Stride: v.spec.Width * 4,
		Rect:   image.Rect(0, 0, v.spec.Width, v.spec.Height),
	}

	elem := v.lruList.PushFront(&lruEntry{frameIdx: targetIdx, img: img})
	v.lruMap[targetIdx] = elem
	for v.lruList.Len() > v.maxCache {
		back := v.lruList.Back()
		if back == nil {
			break
		}
		v.lruList.Remove(back)
		delete(v.lruMap, back.Value.(*lruEntry).frameIdx)
	}
	return img, nil
}

func (v *videoSource) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closeSeqLocked()
	v.lruList.Init()
	clear(v.lruMap)
	return nil
}

package eval

import (
	"context"
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"

	"reel/internal/mediadecode"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

type Options struct {
	DecodeMode mediadecode.Mode
}

type stageCacheKey struct {
	themeID   string
	accentHex string
	w, h      int
}

type wallpaperCacheKey struct {
	path string
	w, h int
}

type Evaluator struct {
	opts           Options
	mu             sync.Mutex
	sources        map[string]mediadecode.FrameSource
	stageCache     map[stageCacheKey]*ui.Bitmap
	wallpaperCache map[wallpaperCacheKey]*ui.Bitmap
	spotlightCache map[spotlightCacheKey]*ui.Bitmap
	cursorCache    map[cursorSpriteKey]*cursorSprite
	glowCache      map[uint32]*ui.Bitmap
}

func NewEvaluator(opts Options) (*Evaluator, error) {
	if err := initShaders(); err != nil {
		return nil, fmt.Errorf("eval: compile Kage shaders: %w", err)
	}
	if opts.DecodeMode == "" {
		opts.DecodeMode = mediadecode.ModeRandomAccess
	}
	return &Evaluator{
		opts:           opts,
		sources:        make(map[string]mediadecode.FrameSource),
		stageCache:     make(map[stageCacheKey]*ui.Bitmap),
		wallpaperCache: make(map[wallpaperCacheKey]*ui.Bitmap),
		spotlightCache: make(map[spotlightCacheKey]*ui.Bitmap),
		cursorCache:    make(map[cursorSpriteKey]*cursorSprite),
		glowCache:      make(map[uint32]*ui.Bitmap),
	}, nil
}

func (e *Evaluator) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	var firstErr error
	for k, s := range e.sources {
		if err := s.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(e.sources, k)
	}
	return firstErr
}

func (e *Evaluator) getSource(seg *renderir.SegmentClip, fps renderir.Rational) (mediadecode.FrameSource, error) {
	key := fmt.Sprintf("%s|%s", seg.SourceKind, seg.SourcePath)
	e.mu.Lock()
	if src, ok := e.sources[key]; ok {
		e.mu.Unlock()
		return src, nil
	}
	e.mu.Unlock()

	src, err := mediadecode.Open(seg.SourcePath, seg.SourceKind, mediadecode.Options{
		Mode:   e.opts.DecodeMode,
		FPSNum: fps.Num,
		FPSDen: fps.Den,
	})
	if err != nil {
		return nil, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if existing, ok := e.sources[key]; ok {
		_ = src.Close()
		return existing, nil
	}
	e.sources[key] = src
	return src, nil
}

func (e *Evaluator) getStageBitmap(pack theme.Pack, accentHex string, w, h int) *ui.Bitmap {
	key := stageCacheKey{themeID: pack.ID, accentHex: accentHex, w: w, h: h}
	e.mu.Lock()
	if bm, ok := e.stageCache[key]; ok {
		e.mu.Unlock()
		return bm
	}
	e.mu.Unlock()

	// Render procedural stage backdrop at half resolution in pure Go and cache
	// permanently per (theme, accent, w, h) so every frame does a fast L2-friendly blit.
	bm := renderStageBitmap(pack, max(w/2, 1), max(h/2, 1))
	e.mu.Lock()
	e.stageCache[key] = bm
	e.mu.Unlock()
	return bm
}

func (e *Evaluator) getWallpaperBitmap(path string, w, h int) *ui.Bitmap {
	if path == "" || w <= 0 || h <= 0 {
		return nil
	}
	key := wallpaperCacheKey{path: path, w: w, h: h}
	e.mu.Lock()
	if bm, ok := e.wallpaperCache[key]; ok {
		e.mu.Unlock()
		return bm
	}
	e.mu.Unlock()

	rgba, err := DecodeWallpaperCover(path, w, h)
	if err != nil || rgba == nil {
		return nil
	}
	bm := ui.NewBitmap(rgba)
	e.mu.Lock()
	if e.wallpaperCache == nil {
		e.wallpaperCache = make(map[wallpaperCacheKey]*ui.Bitmap)
	}
	e.wallpaperCache[key] = bm
	e.mu.Unlock()
	return bm
}

// EvalFrame deterministically renders the given frame index of Timeline into an *image.RGBA.
func (e *Evaluator) EvalFrame(ctx context.Context, tl *renderir.Timeline, frame int) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if tl == nil {
		return nil, fmt.Errorf("eval: nil timeline")
	}
	if frame < 0 {
		frame = 0
	}
	if tl.TotalFrames > 0 && frame >= tl.TotalFrames {
		frame = tl.TotalFrames - 1
	}

	pack, ok := theme.Get(tl.ThemeID)
	if !ok {
		pack = theme.MustGet(theme.DefaultID)
	}

	// Find active transition (if any) and active clips
	var activeTrans *renderir.TransitionClip
	for i := range tl.Transitions {
		tr := &tl.Transitions[i]
		if frame >= tr.StartFrame && frame < tr.EndFrame {
			activeTrans = tr
			break
		}
	}

	var activeClips []*renderir.Clip
	for i := range tl.Clips {
		c := &tl.Clips[i]
		if frame >= c.StartFrame && frame < c.EndFrame {
			activeClips = append(activeClips, c)
		}
	}

	// Pre-decode any segment media frames needed for this frame
	segBitmaps := make(map[string]*ui.Bitmap, len(activeClips))
	for _, c := range activeClips {
		if c.Kind != renderir.ClipSegment || c.Segment == nil {
			continue
		}
		src, err := e.getSource(c.Segment, tl.FPS)
		if err != nil {
			return nil, fmt.Errorf("eval: open source for clip %q: %w", c.ID, err)
		}
		localFrames := frame - c.StartFrame
		localMs := tl.FPS.FrameToMs(localFrames)
		sourceMs := c.Segment.OutputMsToSourceMs(float64(localMs))
		rgba, err := src.FrameAt(ctx, sourceMs)
		if err != nil {
			return nil, fmt.Errorf("eval: decode frame %d (source %dms) for clip %q: %w", frame, sourceMs, c.ID, err)
		}
		segBitmaps[c.ID] = ui.NewBitmap(rgba)
	}

	// Resolve per-segment product accent color for stage backdrop harmonization
	activeAccent := ""
	stagePack := pack
	if len(activeClips) > 0 {
		topClip := activeClips[len(activeClips)-1]
		if topClip.Segment != nil && topClip.Segment.AccentColor != "" {
			if col, ok := theme.ParseHexColor(topClip.Segment.AccentColor); ok {
				stagePack = pack.WithAccent(col)
				activeAccent = topClip.Segment.AccentColor
			}
		}
	}
	var stageBM *ui.Bitmap
	if tl.Wallpaper != "" {
		stageBM = e.getWallpaperBitmap(tl.Wallpaper, tl.Width, tl.Height)
	}
	if stageBM == nil {
		stageBM = e.getStageBitmap(stagePack, activeAccent, tl.Width, tl.Height)
	}

	// Render full frame via mygo/ui
	out := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			// 1. Procedural Kage stage backdrop
			p.Image(stageBM, r, ui.FillBox)

			// 2. Render active clips (with transition blending if overlapping)
			if activeTrans != nil && len(activeClips) >= 2 {
				fromClip := findClipByID(activeClips, activeTrans.FromClipID)
				toClip := findClipByID(activeClips, activeTrans.ToClipID)
				if fromClip != nil && toClip != nil {
					rawP := float64(frame-activeTrans.StartFrame) / float64(max(activeTrans.EndFrame-activeTrans.StartFrame, 1))
					t := smoothstep(0, 1, rawP)
					e.drawTransitionPair(p, r, pack, tl, frame, activeTrans.Style, t, fromClip, toClip, segBitmaps)
					return
				}
			}

			if len(activeClips) > 0 {
				// Draw the topmost (last) active clip
				clip := activeClips[len(activeClips)-1]
				e.drawClip(p, r, pack, tl, frame, clip, segBitmaps[clip.ID], 1.0, 0)
			}
		})
	}, tl.Width, tl.Height, 1)

	return out, nil
}

func findClipByID(clips []*renderir.Clip, id string) *renderir.Clip {
	for _, c := range clips {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (e *Evaluator) drawTransitionPair(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	tl *renderir.Timeline,
	frame int,
	style string,
	t float64,
	fromClip, toClip *renderir.Clip,
	bitmaps map[string]*ui.Bitmap,
) {
	switch style {
	case "slide_left":
		shift := float32(t) * stage.W
		e.drawClip(p, stage, pack, tl, frame, fromClip, bitmaps[fromClip.ID], float32(1-t*0.35), -shift*0.4)
		e.drawClip(p, stage, pack, tl, frame, toClip, bitmaps[toClip.ID], float32(smoothstep(0, 0.35, t)), stage.W-shift)
	case "slide_push":
		// Spring-eased cinematic horizontal push: outgoing pushes left while incoming pushes cleanly in from right
		springT := clamp01(EvalSpring(t*0.9, pack.Motion.OverlaySpring))
		shift := float32(springT) * stage.W
		e.drawClip(p, stage, pack, tl, frame, fromClip, bitmaps[fromClip.ID], float32(1.0-0.18*springT), -shift)
		e.drawClip(p, stage, pack, tl, frame, toClip, bitmaps[toClip.ID], 1.0, stage.W-shift)
	case "zoom_cut":
		// Energetic keynote zoom-in transition: outgoing zooms subtly forward & fades, incoming settles into 1.0x
		springT := clamp01(EvalSpring(t*0.95, pack.Motion.OverlaySpring))
		outScale := float32(1.0 + 0.08*springT)
		inScale := float32(0.92 + 0.08*springT)
		cx, cy := stage.W*0.5, stage.H*0.5
		p.Transform(ui.Scaling(outScale, outScale), cx, cy, func() {
			e.drawClip(p, stage, pack, tl, frame, fromClip, bitmaps[fromClip.ID], float32(1.0-t), 0)
		})
		p.Transform(ui.Scaling(inScale, inScale), cx, cy, func() {
			e.drawClip(p, stage, pack, tl, frame, toClip, bitmaps[toClip.ID], float32(t), 0)
		})
	default:
		// crossfade / zoom_blur
		e.drawClip(p, stage, pack, tl, frame, fromClip, bitmaps[fromClip.ID], float32(1-t), 0)
		e.drawClip(p, stage, pack, tl, frame, toClip, bitmaps[toClip.ID], float32(t), 0)
	}
}

func (e *Evaluator) drawClip(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	tl *renderir.Timeline,
	frame int,
	clip *renderir.Clip,
	bm *ui.Bitmap,
	alpha float32,
	offsetX float32,
) {
	if alpha <= 0.005 {
		return
	}
	var tr ui.Transform
	if offsetX != 0 {
		tr = ui.Translation(offsetX, 0)
	}
	p.Transform(tr, 0, 0, func() {
		switch clip.Kind {
		case renderir.ClipTitleCard:
			if clip.TitleCard != nil {
				drawTitleCard(p, stage, pack, tl, frame, clip, alpha)
			}
		case renderir.ClipSegment:
			if clip.Segment != nil && bm != nil {
				e.drawSegment(p, stage, pack, tl, frame, clip, bm, alpha)
			}
		}
	})
}

// evalStaggerElement evaluates a staggered damped-spring entrance (+14px -> 0px + alpha)
// at delaySec seconds into a clip, multiplied by the clip's exit envelope.
func evalStaggerElement(localSec, delaySec, exit, clipAlpha float64, sp theme.SpringSpec) (alpha float64, offsetY float32) {
	t := localSec - delaySec
	if t <= 0 {
		return 0, 14.0
	}
	s := EvalSpring(t, sp)
	alpha = clamp01(clipAlpha * clamp01(s) * exit)
	offsetY = float32((1.0 - s) * 14.0)
	return alpha, offsetY
}

func drawTitleCard(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	tl *renderir.Timeline,
	frame int,
	clip *renderir.Clip,
	clipAlpha float32,
) {
	tc := clip.TitleCard
	fps := tl.FPS.FPS()
	localSec := float64(frame-clip.StartFrame) / max(fps, 1)
	remSec := float64(clip.EndFrame-frame) / max(fps, 1)

	exit := smoothstep(0.0, 0.28, remSec)
	ca := float64(clipAlpha)
	sp := pack.Motion.OverlaySpring

	const staggerSec = 0.060 // 60ms stagger: eyebrow -> title -> subtitle -> footer
	ebAlpha, ebY := evalStaggerElement(localSec, 0.0, exit, ca, sp)
	titleAlpha, titleY := evalStaggerElement(localSec, staggerSec, exit, ca, sp)
	subAlpha, subY := evalStaggerElement(localSec, staggerSec*2, exit, ca, sp)
	footAlpha, footY := evalStaggerElement(localSec, staggerSec*3, exit, ca, sp)

	centerX := stage.W * 0.5
	centerY := stage.H * 0.48

	typeScale := float32(1.0)
	if stage.W < 1200 {
		// Portrait / 1:√2 poster canvas: scale headline slightly so long titles breathe cleanly
		typeScale = 0.84
	}

	// Subtle horizontal architectural accent line (tracks eyebrow spring)
	if ebAlpha > 0.01 {
		accentCol := toUIColor(pack.Stage.Accent, ebAlpha)
		barW := float32(56 * clamp01(EvalSpring(localSec, sp)))
		p.Fill(ui.Rect{X: centerX - barW/2, Y: centerY - 118 + ebY, W: barW, H: 3.5}, accentCol, 2)
	}

	// Eyebrow (stagger 0ms)
	if tc.Eyebrow != "" && ebAlpha > 0.01 {
		ebSpan := ui.Span{
			Text:   tc.Eyebrow,
			Size:   float32(pack.Typography.EyebrowSize),
			Weight: 600,
			Color:  toUIColor(pack.Stage.Accent, ebAlpha),
		}
		ew, _ := p.MeasureText(stage.W*0.76, ebSpan)
		p.RichText(centerX-ew/2, centerY-94+ebY, ew+8, ebSpan)
	}

	// Main Hero Title (stagger 60ms)
	var th float32
	if titleAlpha > 0.01 {
		titleSpan := ui.Span{
			Text:   tc.Title,
			Size:   float32(pack.Typography.TitleSize) * typeScale,
			Weight: 700,
			Color:  toUIColor(pack.Typography.InkPrimary, titleAlpha),
		}
		tw, measuredH := p.MeasureText(stage.W*0.80, titleSpan)
		th = measuredH
		p.RichText(centerX-tw/2, centerY-th/2+titleY, tw+16, titleSpan)
	}

	// Subtitle (stagger 120ms)
	if tc.Subtitle != "" && subAlpha > 0.01 {
		subSpan := ui.Span{
			Text:   tc.Subtitle,
			Size:   float32(pack.Typography.SubtitleSize) * typeScale,
			Weight: 400,
			Color:  toUIColor(pack.Typography.InkSecondary, subAlpha*0.92),
		}
		sw, _ := p.MeasureText(stage.W*0.74, subSpan)
		if th == 0 {
			th = float32(pack.Typography.TitleSize) * typeScale * 1.15
		}
		p.RichText(centerX-sw/2, centerY+th/2+18+subY, sw+16, subSpan)
	}

	// Footer metadata (stagger 180ms)
	if tc.Footer != "" && footAlpha > 0.01 {
		fSpan := ui.Span{
			Text:   tc.Footer,
			Size:   15,
			Weight: 500,
			Color:  toUIColor(pack.Typography.InkMuted, footAlpha*0.85),
		}
		fw, _ := p.MeasureText(stage.W*0.76, fSpan)
		p.RichText(centerX-fw/2, stage.H-74+footY*0.6, fw+16, fSpan)
	}
}

type cameraState struct {
	zoom      float64
	focusX    float64 // normalized [0,1] in source
	focusY    float64
	focusRect take.NormalizedRect
	spotlight float64
}

func isContinuousCameraTrack(track []renderir.CameraKeyframe) bool {
	return len(track) > 0 && track[0].Continuous
}

func evalCameraEase(ease string, t float64) float64 {
	t = clamp01(t)
	switch ease {
	case "linear":
		return t
	case "smoothstep":
		return t * t * (3.0 - 2.0*t)
	default: // "min_jerk": zero initial/final velocity & acceleration (cinema gimbal)
		return t * t * t * (10.0 + t*(-15.0+6.0*t))
	}
}

func keyframeToCameraState(kf renderir.CameraKeyframe) cameraState {
	cx, cy := kf.CenterX, kf.CenterY
	if cx == 0 && cy == 0 && kf.FocusRect.Valid() {
		cx, cy = kf.FocusRect.Center()
	}
	return cameraState{
		zoom:      max(kf.Zoom, 1.0),
		focusX:    clamp01(cx),
		focusY:    clamp01(cy),
		focusRect: kf.FocusRect,
		spotlight: clamp01(kf.Spotlight),
	}
}

func interpCameraState(from, to cameraState, e float64) cameraState {
	rect := to.focusRect
	if from.spotlight > 0.01 && to.spotlight > 0.01 && from.focusRect.Valid() && to.focusRect.Valid() {
		rect = take.NormalizedRect{
			X: lerp(from.focusRect.X, to.focusRect.X, e),
			Y: lerp(from.focusRect.Y, to.focusRect.Y, e),
			W: lerp(from.focusRect.W, to.focusRect.W, e),
			H: lerp(from.focusRect.H, to.focusRect.H, e),
		}
	} else if to.spotlight <= 0.01 && from.spotlight > 0.01 {
		rect = from.focusRect
	}
	return cameraState{
		zoom:      lerp(from.zoom, to.zoom, e),
		focusX:    lerp(from.focusX, to.focusX, e),
		focusY:    lerp(from.focusY, to.focusY, e),
		focusRect: rect,
		spotlight: lerp(from.spotlight, to.spotlight, e),
	}
}

func evalContinuousCameraState(track []renderir.CameraKeyframe, frame int) cameraState {
	neutral := cameraState{
		zoom:      1.0,
		focusX:    0.5,
		focusY:    0.5,
		focusRect: take.NormalizedRect{X: 0, Y: 0, W: 1, H: 1},
		spotlight: 0,
	}
	if len(track) == 0 {
		return neutral
	}

	prev := neutral
	for i, kf := range track {
		cur := keyframeToCameraState(kf)
		if i == 0 && kf.StartFrame == kf.PeakFrame {
			prev = cur
		}
		if frame < kf.StartFrame {
			return prev
		}
		if frame < kf.PeakFrame {
			span := max(kf.PeakFrame-kf.StartFrame, 1)
			t := float64(frame-kf.StartFrame) / float64(span)
			return interpCameraState(prev, cur, evalCameraEase(kf.Ease, t))
		}
		if frame <= kf.HoldEnd {
			return cur
		}
		prev = cur
	}
	return prev
}

func evalCameraState(seg *renderir.SegmentClip, fps float64, sp theme.SpringSpec, frame int) cameraState {
	if isContinuousCameraTrack(seg.CameraTrack) {
		return evalContinuousCameraState(seg.CameraTrack, frame)
	}

	st := cameraState{
		zoom:      1.0,
		focusX:    0.5,
		focusY:    0.5,
		focusRect: take.NormalizedRect{X: 0, Y: 0, W: 1, H: 1},
		spotlight: 0,
	}

	for _, cam := range seg.CameraTrack {
		if frame < cam.StartFrame || frame > cam.EndFrame {
			continue
		}
		var weight float64
		switch {
		case frame <= cam.PeakFrame:
			dt := float64(frame-cam.StartFrame) / max(fps, 1)
			weight = clamp01(EvalSpring(dt, sp))
		case frame <= cam.HoldEnd:
			weight = 1.0
		default:
			remSpan := max(cam.EndFrame-cam.HoldEnd, 1)
			t := float64(frame-cam.HoldEnd) / float64(remSpan)
			weight = 1.0 - smoothstep(0, 1, t)
		}
		cx, cy := cam.FocusRect.Center()
		st.zoom = lerp(1.0, max(cam.Zoom, 1.0), weight)
		st.focusX = lerp(0.5, cx, weight)
		st.focusY = lerp(0.5, cy, weight)
		st.focusRect = cam.FocusRect
		st.spotlight = cam.Spotlight * weight
		break
	}
	return st
}

// PerspectiveTiltState holds restrained optical 3D tilt angles (strictly <= 3.5°; <= 2.8° for continuous choreography)
// and coupled depth shadow offsets for a segment frame.
type PerspectiveTiltState struct {
	YawDeg       float64
	PitchDeg     float64
	ShadowShiftX float64
	ShadowShiftY float64
}

// ComputePerspectiveTilt derives a restrained micro-3D optical tilt
// smoothly coupled to camera pan velocity and zoom progress.
func ComputePerspectiveTilt(seg *renderir.SegmentClip, fps float64, sp theme.SpringSpec, clipStart, frame int) PerspectiveTiltState {
	if seg == nil || !seg.PerspectiveTilt {
		return PerspectiveTiltState{}
	}
	cur := evalCameraState(seg, fps, sp, frame)
	prev := evalCameraState(seg, fps, sp, max(frame-1, clipStart))

	vx := (cur.focusX - prev.focusX) * max(fps, 1)
	vy := (cur.focusY - prev.focusY) * max(fps, 1)
	zProg := clamp01((cur.zoom - 1.0) / 0.55)

	if isContinuousCameraTrack(seg.CameraTrack) {
		// Continuous choreography: couple tilt primarily to real pan velocity (<= 2.8°),
		// returning cleanly to near-level poise during static holds.
		velYaw := clampRange(vx*3.8, -2.5, 2.5)
		velPitch := clampRange(-vy*3.0, -2.2, 2.2)
		localSec := float64(max(frame-clipStart, 0)) / max(fps, 1)
		restWeight := 1.0 - zProg
		breatheYaw := math.Sin(localSec*0.70) * 0.35 * restWeight
		breathePitch := math.Cos(localSec*0.55) * 0.20 * restWeight

		yaw := clampRange(velYaw+breatheYaw, -2.8, 2.8)
		pitch := clampRange(velPitch+breathePitch, -2.8, 2.8)
		return PerspectiveTiltState{
			YawDeg:       yaw,
			PitchDeg:     pitch,
			ShadowShiftX: -yaw * 4.2,
			ShadowShiftY: pitch * 3.2,
		}
	}

	offsetYaw := (cur.focusX - 0.5) * 4.2 * zProg
	velYaw := clampRange(vx*2.0, -1.6, 1.6)
	offsetPitch := -(cur.focusY - 0.5) * 3.0 * zProg
	velPitch := clampRange(-vy*1.5, -1.2, 1.2)

	// Gentle architectural wide-shot breathing sway (<= 0.85°) when camera is resting
	localSec := float64(max(frame-clipStart, 0)) / max(fps, 1)
	restWeight := 1.0 - zProg
	breatheYaw := math.Sin(localSec*0.85) * 0.85 * restWeight
	breathePitch := math.Cos(localSec*0.65) * 0.40 * restWeight

	yaw := clampRange(offsetYaw+velYaw+breatheYaw, -3.5, 3.5)
	pitch := clampRange(offsetPitch+velPitch+breathePitch, -3.5, 3.5)

	return PerspectiveTiltState{
		YawDeg:       yaw,
		PitchDeg:     pitch,
		ShadowShiftX: -yaw * 4.2,
		ShadowShiftY: pitch * 3.2,
	}
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (e *Evaluator) drawSegment(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	tl *renderir.Timeline,
	frame int,
	clip *renderir.Clip,
	bm *ui.Bitmap,
	clipAlpha float32,
) {
	seg := clip.Segment
	if seg.AccentColor != "" {
		if col, ok := theme.ParseHexColor(seg.AccentColor); ok {
			pack = pack.WithAccent(col)
		}
	}
	fps := tl.FPS.FPS()
	cam := evalCameraState(seg, fps, pack.Motion.CameraSpring, frame)
	tilt := ComputePerspectiveTilt(seg, fps, pack.Motion.CameraSpring, clip.StartFrame, frame)

	// Base frame rect in stage coordinates
	fr := ui.Rect{
		X: float32(seg.FrameRect.X),
		Y: float32(seg.FrameRect.Y),
		W: float32(seg.FrameRect.W),
		H: float32(seg.FrameRect.H),
	}
	radius := float32(seg.CornerRadius)
	a := float64(clipAlpha)

	// Subtle multi-layer soft ambient + contact shadows beneath the window frame,
	// dynamically shifted with optical perspective tilt for convincing depth.
	shadowCol := pack.Frame.ShadowColor
	p.Shadow(fr, radius, float32(tilt.ShadowShiftX), float32(pack.Frame.ShadowOffsetY+tilt.ShadowShiftY), 52, 4, toUIColor(shadowCol, pack.Frame.ShadowAmbient*a))
	p.Shadow(fr, radius, float32(tilt.ShadowShiftX*0.45), float32(pack.Frame.ShadowOffsetY*0.35+tilt.ShadowShiftY*0.45), 18, 0, toUIColor(shadowCol, pack.Frame.ShadowContact*a))

	// Compute zoomed source crop rect (clamped so no empty edge ever shows inside the frame)
	srcW := float64(seg.SourceWidth)
	srcH := float64(seg.SourceHeight)
	crop := ComputeCameraCrop(srcW, srcH, cam.focusX, cam.focusY, cam.zoom)

	srcRect := ui.Rect{
		X: float32(crop.X),
		Y: float32(crop.Y),
		W: float32(crop.W),
		H: float32(crop.H),
	}

	drawWindow := func() {
		// Clipped rounded window content
		p.Clip(fr, radius, func() {
			var imgOpts ui.ImageOptions
			if clipAlpha < 0.999 {
				imgOpts.Tint = ui.RGBA(255, 255, 255, clipAlpha)
			}
			p.ImageRegion(bm, srcRect, fr, imgOpts)

			// Optional spotlight dimming outside active focus_rect
			if cam.spotlight > 0.01 && cam.focusRect.Valid() {
				dimAlpha := pack.Frame.SpotlightOpacity * cam.spotlight * a
				if dimAlpha > 0.01 {
					proj := ProjectFocusToFrame(
						cam.focusRect,
						srcW,
						srcH,
						crop,
						renderir.Rect{X: 0, Y: 0, W: float64(fr.W), H: float64(fr.H)},
						pack.Frame.SpotlightFeather,
					)
					if proj.W > 0 && proj.H > 0 {
						e.drawSpotlightOverlay(
							p,
							fr,
							proj.X+proj.W/2,
							proj.Y+proj.H/2,
							proj.W/2,
							proj.H/2,
							float32(pack.Frame.SpotlightFeather),
							float32(dimAlpha),
						)
					}
				}
			}

			// Subtle inner top highlight
			p.Stroke(fr, toUIColor(pack.Frame.InnerHighlight, 0.45*a), radius, 1)

			// Telemetry visuals inside the clipped window frame: click impact FX + 4x supersampled vector cursor
			drawClickRipples(p, seg, crop, fr, pack, fps, frame, clipAlpha)
			e.drawVectorCursor(p, stage, seg, crop, fr, fps, frame, clipAlpha)
		})

		// Crisp outer 1px hairline border
		p.Stroke(fr, toUIColor(pack.Frame.BorderColor, a), radius, float32(pack.Frame.BorderWidth))
	}

	if seg.PerspectiveTilt && (math.Abs(tilt.YawDeg) > 0.02 || math.Abs(tilt.PitchDeg) > 0.02) {
		cx := fr.X + fr.W*0.5
		cy := fr.Y + fr.H*0.5
		// Small-angle (<= 3.5°) optical perspective approximation via 2D affine foreshortening +
		// subtle shear/roll stays on mygo/ui's fast affine rasterizer (avoiding slow per-pixel
		// CPU projective homography) while preserving crisp edges and coupled depth shadow shift.
		yawRad := tilt.YawDeg * math.Pi / 180.0
		pitchRad := tilt.PitchDeg * math.Pi / 180.0
		sx := float32(math.Cos(yawRad))
		sy := float32(math.Cos(pitchRad))
		skewX := float32(tilt.PitchDeg * 0.22)
		skewY := float32(tilt.YawDeg * 0.28)
		roll := float32(tilt.YawDeg * 0.16)
		tOpt := ui.Scaling(sx, sy).Then(ui.Skewing(skewX, skewY)).Then(ui.Rotation(roll))
		p.Transform(tOpt, cx, cy, drawWindow)
	} else {
		drawWindow()
	}

	// Draw active Callout overlays (bottom / bottom_left) and Keystroke HUD (inside window bottom_right safe zone)
	for _, co := range seg.Callouts {
		if frame < co.StartFrame || frame >= co.EndFrame {
			continue
		}
		drawCallout(p, stage, pack, fps, frame, co, clipAlpha)
	}
	drawKeystrokeHUDs(p, stage, fr, pack, fps, frame, seg.KeystrokeHUDs, clipAlpha)
}

// ComputeCameraCrop returns the clamped source pixel rect visible at (focusX, focusY, zoom).
func ComputeCameraCrop(srcW, srcH, focusX, focusY, zoom float64) renderir.Rect {
	if zoom < 1.0 {
		zoom = 1.0
	}
	cropW := srcW / zoom
	cropH := srcH / zoom
	cropX := focusX*srcW - cropW/2
	cropY := focusY*srcH - cropH/2
	if cropX < 0 {
		cropX = 0
	}
	if cropY < 0 {
		cropY = 0
	}
	if cropX+cropW > srcW {
		cropX = srcW - cropW
	}
	if cropY+cropH > srcH {
		cropY = srcH - cropH
	}
	return renderir.Rect{X: cropX, Y: cropY, W: cropW, H: cropH}
}

// ProjectFocusToFrame projects a normalized [0,1]x[0,1] source focus rect through
// the exact camera crop transform into frame-local coordinates [0, frame.W]x[0, frame.H],
// clamping to the visible window bounds and suppressing edge-feather bleed when an edge
// is flush with the cropped frame boundary.
func ProjectFocusToFrame(focus take.NormalizedRect, srcW, srcH float64, crop renderir.Rect, frame renderir.Rect, feather float64) renderir.Rect {
	if crop.W <= 0 || crop.H <= 0 || frame.W <= 0 || frame.H <= 0 {
		return renderir.Rect{}
	}
	x0 := (focus.X*srcW - crop.X) / crop.W * frame.W
	x1 := ((focus.X+focus.W)*srcW - crop.X) / crop.W * frame.W
	y0 := (focus.Y*srcH - crop.Y) / crop.H * frame.H
	y1 := ((focus.Y+focus.H)*srcH - crop.Y) / crop.H * frame.H

	// Clamp to visible frame interior
	x0 = math.Max(0, math.Min(frame.W, x0))
	x1 = math.Max(0, math.Min(frame.W, x1))
	y0 = math.Max(0, math.Min(frame.H, y0))
	y1 = math.Max(0, math.Min(frame.H, y1))
	if x1 <= x0 || y1 <= y0 {
		return renderir.Rect{}
	}

	// Suppress thin gray feather/radius strip when focus touches a frame border
	const edgeSnap = 2.0
	pad := math.Max(feather, 0) + 16.0
	if x0 <= edgeSnap {
		x0 -= pad
	}
	if x1 >= frame.W-edgeSnap {
		x1 += pad
	}
	if y0 <= edgeSnap {
		y0 -= pad
	}
	if y1 >= frame.H-edgeSnap {
		y1 += pad
	}
	return renderir.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func (e *Evaluator) drawSpotlightOverlay(p *ui.Painter, fr ui.Rect, cx, cy, hw, hh float64, feather, dimAlpha float32) {
	sw := max(int(math.Round(float64(fr.W)/2)), 16)
	sh := max(int(math.Round(float64(fr.H)/2)), 16)
	scaleX := float64(sw) / float64(fr.W)
	scaleY := float64(sh) / float64(fr.H)

	scx := cx * scaleX
	scy := cy * scaleY
	shw := hw * scaleX
	shh := hh * scaleY
	srad := 16.0 * scaleX
	sfea := float64(feather) * scaleX

	key := spotlightCacheKey{
		sw:       sw,
		sh:       sh,
		cx2:      int(math.Round(scx * 2)),
		cy2:      int(math.Round(scy * 2)),
		hw2:      int(math.Round(shw * 2)),
		hh2:      int(math.Round(shh * 2)),
		feather2: int(math.Round(sfea * 2)),
		dim255:   int(math.Round(float64(dimAlpha) * 255)),
	}

	e.mu.Lock()
	bm := e.spotlightCache[key]
	e.mu.Unlock()

	if bm == nil {
		bm = renderSpotlightBitmap(sw, sh, scx, scy, shw, shh, srad, sfea, float64(dimAlpha))
		e.mu.Lock()
		if e.spotlightCache == nil {
			e.spotlightCache = make(map[spotlightCacheKey]*ui.Bitmap, 16)
		}
		if len(e.spotlightCache) >= 16 {
			clear(e.spotlightCache)
		}
		e.spotlightCache[key] = bm
		e.mu.Unlock()
	}

	p.Image(bm, fr, ui.FillBox)
}

func drawCallout(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	fps float64,
	frame int,
	co renderir.CalloutClip,
	clipAlpha float32,
) {
	localSec := float64(frame-co.StartFrame) / max(fps, 1)
	remSec := float64(co.EndFrame-frame) / max(fps, 1)

	enter := EvalSpring(localSec, pack.Motion.OverlaySpring)
	exit := smoothstep(0.0, 0.25, remSec)
	a := clamp01(float64(clipAlpha) * clamp01(enter) * exit)
	if a <= 0.01 {
		return
	}

	titleSpan := ui.Span{
		Text:   co.Title,
		Size:   float32(pack.Typography.CalloutTitle),
		Weight: 600,
		Color:  toUIColor(pack.Typography.InkPrimary, a),
	}
	maxTextW := stage.W * 0.52
	if stage.W < 1200 {
		maxTextW = stage.W * 0.72
	}
	tw, th := p.MeasureText(maxTextW, titleSpan)

	var subSpan ui.Span
	var sw, sh float32
	if co.Subtitle != "" {
		subSpan = ui.Span{
			Text:   co.Subtitle,
			Size:   float32(pack.Typography.CalloutSub),
			Weight: 400,
			Color:  toUIColor(pack.Typography.InkSecondary, a*0.92),
		}
		sw, sh = p.MeasureText(maxTextW, subSpan)
	}

	padX := float32(24)
	padY := float32(16)
	accentGap := float32(14)
	contentW := max(tw, sw)
	contentH := th
	if co.Subtitle != "" {
		contentH += 5 + sh
	}
	cardW := contentW + padX*2 + accentGap + 4
	cardH := contentH + padY*2

	slideY := float32((1.0-enter)*16.0 + (1.0-exit)*10.0)
	var cardX, cardY float32
	switch co.Position {
	case "top":
		cardX = (stage.W - cardW) / 2
		cardY = 36 - slideY
	case "bottom_left":
		cardX = float32(float64(stage.W)*pack.Stage.SafeMarginX) + 12
		if cardX+cardW > stage.W-24 {
			cardX = (stage.W - cardW) / 2
		}
		cardY = stage.H - cardH - 42 + slideY
	default: // "bottom"
		cardX = (stage.W - cardW) / 2
		cardY = stage.H - cardH - 40 + slideY
	}

	cardRect := ui.Rect{X: cardX, Y: cardY, W: cardW, H: cardH}
	p.Shadow(cardRect, 16, 0, 10, 28, 0, toUIColor(pack.Frame.ShadowColor, pack.Frame.ShadowAmbient*0.85*a))
	p.Fill(cardRect, toUIColor(pack.Typography.CardBg, a), 16)
	p.Stroke(cardRect, toUIColor(pack.Typography.CardBorder, a), 16, 1)

	// Vertical glacier-blue accent bar
	p.Fill(ui.Rect{
		X: cardX + padX - 4,
		Y: cardY + padY + 2,
		W: 4,
		H: contentH - 4,
	}, toUIColor(pack.Stage.Accent, a), 2)

	textX := cardX + padX + accentGap
	textY := cardY + padY
	p.RichText(textX, textY, contentW+12, titleSpan)
	if co.Subtitle != "" {
		p.RichText(textX, textY+th+5, contentW+12, subSpan)
	}
}

func toUIColor(c theme.Color, alphaMul float64) ui.Color {
	a := clamp01((float64(c.A) / 255.0) * alphaMul)
	return ui.RGBA(c.R, c.G, c.B, float32(a))
}

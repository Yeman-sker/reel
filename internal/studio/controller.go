package studio

import (
	"container/list"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"reel/internal/audio"
	"reel/internal/compiler"
	"reel/internal/eval"
	"reel/internal/mediadecode"
	"reel/internal/sink"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

type NodeSummary struct {
	ID         string
	Label      string
	Kind       string // "title_card", "segment", "camera_cue", "callout", "transition"
	StartFrame int
	EndFrame   int
	Anchor     int
	ParentID   string
}

type frameKey struct {
	rev   uint64
	frame int
}

type frameEntry struct {
	key frameKey
	img *image.RGBA
}

type renderReq struct {
	rev    uint64
	frame  int
	tl     *renderir.Timeline
	isMain bool
}

type cachedTake struct {
	absPath     string
	manifestMod time.Time
	eventsMod   time.Time
	markersMod  time.Time
	checkedAt   time.Time
	bundle      *take.Bundle
}

type Controller struct {
	mu     sync.Mutex
	evalMu sync.Mutex

	ProjectPath string
	Project     *authoring.Project
	Timeline    *renderir.Timeline
	Diagnostics []renderir.Diagnostic
	Revision    uint64

	CurrentFrame     int
	Playing          bool
	Muted            bool
	ShowFocusOverlay bool
	ShowDiagnostics  bool
	SelectedNodeID   string

	DragActive      bool
	DragHandle      FocusHandle
	DragInitialRect take.NormalizedRect
	DragPreviewRect take.NormalizedRect
	DragStartNormX  float64
	DragStartNormY  float64

	Exporting      bool
	ExportProgress float64
	ExportStatus   string

	evaluator   *eval.Evaluator
	audioPlayer AudioPreviewer
	takeCache   map[string]cachedTake
	lastAudioFP string
	audioFPSet  bool
	cacheMax    int
	cacheList   *list.List
	cacheMap    map[frameKey]*list.Element

	// Stale-while-revalidate async frame renderer (keeps UI clicks < 1ms).
	lastRenderedFrame *image.RGBA
	lastRenderedRev   uint64
	pendingRender     *renderReq
	pendingThumbs     map[frameKey]*renderReq
	onFrameReady      func()
	renderCtx         context.Context
	renderCancel      context.CancelFunc
	renderWake        chan struct{}
	renderWg          sync.WaitGroup

	// Serialized async atomic persistence queue with FlushPersist().
	persistPending []byte
	persistGen     uint64
	persistDoneGen uint64
	persistErr     error
	persistClosed  bool
	persistCond    *sync.Cond
	persistWake    chan struct{}
	persistStop    chan struct{}
	persistWg      sync.WaitGroup
}

func NewController(projectPath string) (*Controller, error) {
	absPath, err := filepath.Abs(projectPath)
	if err != nil {
		return nil, fmt.Errorf("studio: resolve project path: %w", err)
	}
	proj, err := authoring.LoadProject(absPath)
	if err != nil {
		return nil, err
	}
	ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeRandomAccess})
	if err != nil {
		return nil, err
	}

	rctx, rcancel := context.WithCancel(context.Background())
	c := &Controller{
		ProjectPath:      absPath,
		Project:          proj,
		ShowFocusOverlay: true,
		evaluator:        ev,
		audioPlayer:      newPlatformAudioPreview(),
		takeCache:        make(map[string]cachedTake),
		cacheMax:         48,
		cacheList:        list.New(),
		cacheMap:         make(map[frameKey]*list.Element, 48),
		pendingThumbs:    make(map[frameKey]*renderReq),
		renderCtx:        rctx,
		renderCancel:     rcancel,
		renderWake:       make(chan struct{}, 1),
		persistWake:      make(chan struct{}, 1),
		persistStop:      make(chan struct{}),
	}
	c.persistCond = sync.NewCond(&c.mu)
	if err := c.recompileLocked(); err != nil {
		rcancel()
		_ = ev.Close()
		return nil, err
	}
	c.renderWg.Add(1)
	go c.renderWorker()
	c.persistWg.Add(1)
	go c.persistWorker()
	if c.Timeline != nil && len(c.Timeline.Clips) > 0 {
		// Default to the first segment if present so the initial preview showcases the app frame.
		c.SelectedNodeID = c.Timeline.Clips[0].ID
		for _, cl := range c.Timeline.Clips {
			if cl.Kind == renderir.ClipSegment {
				c.SelectedNodeID = cl.ID
				c.CurrentFrame = cl.StartFrame + min((cl.EndFrame-cl.StartFrame)/2, 45)
				break
			}
		}
	}
	return c, nil
}

func (c *Controller) Close() error {
	_ = c.FlushPersist()

	c.mu.Lock()
	alreadyClosed := c.persistClosed
	c.persistClosed = true
	c.persistCond.Broadcast()
	c.mu.Unlock()

	if !alreadyClosed {
		close(c.persistStop)
		c.persistWg.Wait()
		if c.renderCancel != nil {
			c.renderCancel()
		}
		c.renderWg.Wait()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.audioPlayer != nil {
		_ = c.audioPlayer.Close()
		c.audioPlayer = nil
	}
	if c.evaluator != nil {
		ev := c.evaluator
		c.evaluator = nil
		c.evalMu.Lock()
		err := ev.Close()
		c.evalMu.Unlock()
		return err
	}
	return nil
}

// SetOnFrameReady registers a callback invoked whenever an async rendered frame lands in cache.
func (c *Controller) SetOnFrameReady(fn func()) {
	c.mu.Lock()
	c.onFrameReady = fn
	c.mu.Unlock()
}

func statModTime(path string) time.Time {
	if fi, err := os.Stat(path); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

func (c *Controller) loadCachedTakesLocked() map[string]*take.Bundle {
	if c.Project == nil || len(c.Project.Takes) == 0 {
		return nil
	}
	if c.takeCache == nil {
		c.takeCache = make(map[string]cachedTake, len(c.Project.Takes))
	}
	baseDir := filepath.Dir(c.ProjectPath)
	now := time.Now()
	out := make(map[string]*take.Bundle, len(c.Project.Takes))
	for alias, relPath := range c.Project.Takes {
		p := relPath
		if !filepath.IsAbs(p) && baseDir != "" {
			p = filepath.Join(baseDir, p)
		}
		absP, err := filepath.Abs(p)
		if err != nil {
			absP = p
		}
		if entry, ok := c.takeCache[alias]; ok && entry.absPath == absP && entry.bundle != nil {
			// Skip filesystem stat syscalls on rapid UI ticks (within 1s TTL).
			if now.Sub(entry.checkedAt) < time.Second {
				out[alias] = entry.bundle
				continue
			}
			mMod := statModTime(filepath.Join(absP, "manifest.json"))
			eMod := statModTime(filepath.Join(absP, "telemetry", "events.jsonl"))
			kMod := statModTime(filepath.Join(absP, "telemetry", "markers.json"))
			if mMod.Equal(entry.manifestMod) && eMod.Equal(entry.eventsMod) && kMod.Equal(entry.markersMod) {
				entry.checkedAt = now
				c.takeCache[alias] = entry
				out[alias] = entry.bundle
				continue
			}
		}
		b, err := take.Load(absP)
		if err != nil {
			// Let compiler.Compile report the exact structured error.
			continue
		}
		c.takeCache[alias] = cachedTake{
			absPath:     absP,
			manifestMod: statModTime(filepath.Join(absP, "manifest.json")),
			eventsMod:   statModTime(filepath.Join(absP, "telemetry", "events.jsonl")),
			markersMod:  statModTime(filepath.Join(absP, "telemetry", "markers.json")),
			checkedAt:   now,
			bundle:      b,
		}
		out[alias] = b
	}
	// Evict removed aliases
	for alias := range c.takeCache {
		if _, ok := c.Project.Takes[alias]; !ok {
			delete(c.takeCache, alias)
		}
	}
	return out
}

func audioMixFingerprint(tl *renderir.Timeline) string {
	if tl == nil || len(tl.AudioMix) == 0 || tl.DurationMs <= 0 {
		return "empty"
	}
	var sb strings.Builder
	sb.Grow(64 + len(tl.AudioMix)*64)
	sb.WriteString(strconv.FormatInt(tl.DurationMs, 10))
	sb.WriteByte('|')
	sb.WriteString(strconv.Itoa(tl.FPS.Num))
	sb.WriteByte('/')
	sb.WriteString(strconv.Itoa(tl.FPS.Den))
	for _, ac := range tl.AudioMix {
		sb.WriteByte(';')
		sb.WriteString(ac.ID)
		sb.WriteByte(',')
		sb.WriteString(ac.Role)
		sb.WriteByte(',')
		sb.WriteString(ac.Path)
		sb.WriteByte(',')
		sb.WriteString(strconv.Itoa(ac.StartFrame))
		sb.WriteByte('-')
		sb.WriteString(strconv.Itoa(ac.EndFrame))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatFloat(ac.GainDB, 'f', 3, 64))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatInt(ac.FadeInMs, 10))
		sb.WriteByte(',')
		sb.WriteString(strconv.FormatInt(ac.FadeOutMs, 10))
		sb.WriteByte(',')
		if ac.Loop {
			sb.WriteByte('1')
		} else {
			sb.WriteByte('0')
		}
	}
	return sb.String()
}

func (c *Controller) recompileLocked() error {
	preloaded := c.loadCachedTakesLocked()
	res, err := compiler.Compile(context.Background(), compiler.CompileInput{
		Project: c.Project,
		BaseDir: filepath.Dir(c.ProjectPath),
		Takes:   preloaded,
	})
	if err != nil {
		return err
	}
	c.Timeline = res.Timeline
	c.Diagnostics = res.Diagnostics
	c.Revision++
	c.cacheList.Init()
	clear(c.cacheMap)
	clear(c.pendingThumbs)
	if c.Timeline != nil && c.Timeline.TotalFrames > 0 {
		if c.CurrentFrame >= c.Timeline.TotalFrames {
			c.CurrentFrame = c.Timeline.TotalFrames - 1
		}
		if c.CurrentFrame < 0 {
			c.CurrentFrame = 0
		}
	} else {
		c.CurrentFrame = 0
	}
	if c.audioPlayer != nil {
		fp := audioMixFingerprint(c.Timeline)
		if !c.audioFPSet || fp != c.lastAudioFP {
			c.lastAudioFP = fp
			c.audioFPSet = true
			go c.refreshAudioMixAsync(c.Revision, c.Timeline)
		}
	}
	return nil
}

func (c *Controller) refreshAudioMixAsync(rev uint64, tl *renderir.Timeline) {
	if tl == nil || len(tl.AudioMix) == 0 || tl.DurationMs <= 0 {
		c.mu.Lock()
		if c.Revision == rev && c.audioPlayer != nil {
			c.audioPlayer.LoadPCM(nil)
		}
		c.mu.Unlock()
		return
	}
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
			pcm, err = audio.DecodeFileToPCM48k(context.Background(), ac.Path)
			if err != nil {
				continue
			}
		}
		tracks = append(tracks, audio.Track{
			ID:             ac.ID,
			Role:           audio.Role(ac.Role),
			Samples:        pcm,
			StartSample:    audio.MsToSamples(tl.FPS.FrameToMs(ac.StartFrame)),
			EndSample:      audio.MsToSamples(tl.FPS.FrameToMs(ac.EndFrame)),
			GainDB:         ac.GainDB,
			FadeInSamples:  audio.MsToSamples(ac.FadeInMs),
			FadeOutSamples: audio.MsToSamples(ac.FadeOutMs),
			Loop:           ac.Loop,
		})
	}
	var mixed []float32
	if len(tracks) > 0 {
		cfg := audio.DefaultMixConfig(audio.MsToSamples(tl.DurationMs))
		cfg.MasterGainDB = pack.Audio.MasterGainDB
		cfg.DuckDB = pack.Audio.MusicDuckDB
		mixed = audio.Mix(tracks, cfg)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Revision != rev || c.audioPlayer == nil {
		return
	}
	c.audioPlayer.LoadPCM(mixed)
	c.audioPlayer.SetMuted(c.Muted)
	if c.Playing && len(mixed) > 0 {
		c.audioPlayer.PlayFrom(audio.MsToSamples(tl.FPS.FrameToMs(c.CurrentFrame)))
	}
}

func (c *Controller) writeAtomicRaw(raw []byte) error {
	dir := filepath.Dir(c.ProjectPath)
	tmp, err := os.CreateTemp(dir, ".project.reel.*.tmp")
	if err != nil {
		return fmt.Errorf("studio: create temp save file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, c.ProjectPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("studio: atomic rename project: %w", err)
	}
	return nil
}

// enqueuePersistLocked snapshots Project JSON in memory and queues an async atomic disk write
// so UI mutations (SetTheme/SetAspect/UpdateOverride) never block on filesystem I/O.
func (c *Controller) enqueuePersistLocked() error {
	if c.Project.SchemaVersion == 0 {
		c.Project.SchemaVersion = authoring.SchemaVersion
	}
	raw, err := json.MarshalIndent(c.Project, "", "  ")
	if err != nil {
		return fmt.Errorf("studio: encode project: %w", err)
	}
	raw = append(raw, '\n')
	c.persistPending = raw
	c.persistGen++
	select {
	case c.persistWake <- struct{}{}:
	default:
	}
	return nil
}

func (c *Controller) persistWorker() {
	defer c.persistWg.Done()
	for {
		c.mu.Lock()
		raw := c.persistPending
		gen := c.persistGen
		c.persistPending = nil
		c.mu.Unlock()

		if raw != nil {
			err := c.writeAtomicRaw(raw)
			c.mu.Lock()
			c.persistErr = err
			if gen > c.persistDoneGen {
				c.persistDoneGen = gen
			}
			c.persistCond.Broadcast()
			c.mu.Unlock()
			continue
		}

		select {
		case <-c.persistWake:
		case <-c.persistStop:
			// Drain any final pending write before exiting.
			c.mu.Lock()
			finalRaw := c.persistPending
			finalGen := c.persistGen
			c.persistPending = nil
			c.mu.Unlock()
			if finalRaw != nil {
				err := c.writeAtomicRaw(finalRaw)
				c.mu.Lock()
				c.persistErr = err
				if finalGen > c.persistDoneGen {
					c.persistDoneGen = finalGen
				}
				c.persistCond.Broadcast()
				c.mu.Unlock()
			}
			return
		}
	}
}

// FlushPersist blocks until all queued async project.reel.json writes have completed atomically.
func (c *Controller) FlushPersist() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	target := c.persistGen
	for c.persistDoneGen < target && !c.persistClosed {
		c.persistCond.Wait()
	}
	return c.persistErr
}

func (c *Controller) Seek(frame int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Timeline == nil || c.Timeline.TotalFrames <= 0 {
		c.CurrentFrame = 0
		return 0
	}
	if frame < 0 {
		frame = 0
	}
	if frame >= c.Timeline.TotalFrames {
		frame = c.Timeline.TotalFrames - 1
	}
	c.CurrentFrame = frame
	if c.Playing && c.audioPlayer != nil && c.Timeline != nil {
		c.audioPlayer.PlayFrom(audio.MsToSamples(c.Timeline.FPS.FrameToMs(frame)))
	}
	return frame
}

func (c *Controller) Step(delta int) int {
	c.mu.Lock()
	cur := c.CurrentFrame
	c.mu.Unlock()
	return c.Seek(cur + delta)
}

func (c *Controller) TogglePlay() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Playing = !c.Playing
	if c.audioPlayer != nil && c.Timeline != nil {
		if c.Playing {
			c.audioPlayer.SetMuted(c.Muted)
			c.audioPlayer.PlayFrom(audio.MsToSamples(c.Timeline.FPS.FrameToMs(c.CurrentFrame)))
		} else {
			c.audioPlayer.Pause()
		}
	}
	return c.Playing
}

func (c *Controller) ToggleMute() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Muted = !c.Muted
	if c.audioPlayer != nil {
		c.audioPlayer.SetMuted(c.Muted)
	}
	return c.Muted
}

func (c *Controller) AdvancePlaybackFrame() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.Playing || c.Timeline == nil || c.Timeline.TotalFrames <= 0 {
		return false
	}
	c.CurrentFrame++
	if c.CurrentFrame >= c.Timeline.TotalFrames {
		c.CurrentFrame = 0
		if c.audioPlayer != nil {
			c.audioPlayer.PlayFrom(0)
		}
	}
	return true
}

func (c *Controller) SelectNode(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range c.nodesLocked() {
		if n.ID == id {
			c.SelectedNodeID = id
			if c.Timeline != nil && c.Timeline.TotalFrames > 0 {
				f := n.Anchor
				if f < 0 {
					f = 0
				}
				if f >= c.Timeline.TotalFrames {
					f = c.Timeline.TotalFrames - 1
				}
				c.CurrentFrame = f
			}
			return true
		}
	}
	return false
}

func (c *Controller) SelectedNode() (NodeSummary, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range c.nodesLocked() {
		if n.ID == c.SelectedNodeID {
			return n, true
		}
	}
	return NodeSummary{}, false
}

func (c *Controller) Nodes() []NodeSummary {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nodesLocked()
}

func (c *Controller) nodesLocked() []NodeSummary {
	if c.Timeline == nil {
		return nil
	}
	var out []NodeSummary
	for _, cl := range c.Timeline.Clips {
		mid := cl.StartFrame + (cl.EndFrame-cl.StartFrame)/2
		label := cl.ID
		if cl.TitleCard != nil && cl.TitleCard.Title != "" {
			label = cl.TitleCard.Title
		}
		out = append(out, NodeSummary{
			ID:         cl.ID,
			Label:      label,
			Kind:       string(cl.Kind),
			StartFrame: cl.StartFrame,
			EndFrame:   cl.EndFrame,
			Anchor:     mid,
		})
		if cl.Segment != nil {
			for _, cam := range cl.Segment.CameraTrack {
				peak := cam.PeakFrame
				if cam.HoldEnd > cam.PeakFrame {
					peak = cam.PeakFrame + (cam.HoldEnd-cam.PeakFrame)/2
				}
				out = append(out, NodeSummary{
					ID:         cam.ID,
					Label:      fmt.Sprintf("%s (%.2fx)", cam.ID, cam.Zoom),
					Kind:       "camera_cue",
					StartFrame: cam.StartFrame,
					EndFrame:   cam.EndFrame,
					Anchor:     peak,
					ParentID:   cl.ID,
				})
			}
			for _, co := range cl.Segment.Callouts {
				out = append(out, NodeSummary{
					ID:         co.ID,
					Label:      co.Title,
					Kind:       "callout",
					StartFrame: co.StartFrame,
					EndFrame:   co.EndFrame,
					Anchor:     co.StartFrame + (co.EndFrame-co.StartFrame)/2,
					ParentID:   cl.ID,
				})
			}
		}
	}
	return out
}

func (c *Controller) SetTheme(themeID string) error {
	if _, ok := theme.Get(themeID); !ok {
		return fmt.Errorf("studio: unknown theme %q", themeID)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Project.Theme = themeID
	if err := c.enqueuePersistLocked(); err != nil {
		return err
	}
	return c.recompileLocked()
}

func (c *Controller) SetAspect(aspect authoring.AspectRatio) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Project.Output.Aspect = aspect
	c.Project.Output.Width = 0
	c.Project.Output.Height = 0
	if err := c.enqueuePersistLocked(); err != nil {
		return err
	}
	return c.recompileLocked()
}

func (c *Controller) SetWallpaper(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Project.Wallpaper = path
	if err := c.enqueuePersistLocked(); err != nil {
		return err
	}
	return c.recompileLocked()
}

func (c *Controller) UpdateOverride(nodeID string, mut func(ov *authoring.NodeOverride)) error {
	if nodeID == "" {
		return fmt.Errorf("studio: empty node id")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Project.Overrides == nil {
		c.Project.Overrides = make(map[string]authoring.NodeOverride)
	}
	ov := c.Project.Overrides[nodeID]
	mut(&ov)
	c.Project.Overrides[nodeID] = ov
	if err := c.enqueuePersistLocked(); err != nil {
		return err
	}
	return c.recompileLocked()
}

func (c *Controller) ResetOverride(nodeID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Project.Overrides == nil {
		return nil
	}
	delete(c.Project.Overrides, nodeID)
	if err := c.enqueuePersistLocked(); err != nil {
		return err
	}
	return c.recompileLocked()
}

func (c *Controller) HasOverride(nodeID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Project.Overrides == nil {
		return false
	}
	_, ok := c.Project.Overrides[nodeID]
	return ok
}

func (c *Controller) OverrideFor(nodeID string) authoring.NodeOverride {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Project.Overrides == nil {
		return authoring.NodeOverride{}
	}
	return c.Project.Overrides[nodeID]
}

// SelectedCameraKeyframe returns the compiled CameraKeyframe + parent SegmentClip
// if the currently selected node is a camera_cue.
func (c *Controller) SelectedCameraKeyframe() (*renderir.SegmentClip, *renderir.CameraKeyframe, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Timeline == nil {
		return nil, nil, false
	}
	for i := range c.Timeline.Clips {
		cl := &c.Timeline.Clips[i]
		if cl.Segment == nil {
			continue
		}
		for j := range cl.Segment.CameraTrack {
			if cl.Segment.CameraTrack[j].ID == c.SelectedNodeID {
				return cl.Segment, &cl.Segment.CameraTrack[j], true
			}
		}
	}
	return nil, nil, false
}

// ActiveFocusGuideStageRect returns the projected focus guide rectangle in stage pixel coordinates
// when a camera cue is selected and ShowFocusOverlay is enabled.
func (c *Controller) ActiveFocusGuideStageRect() (renderir.Rect, bool) {
	c.mu.Lock()
	show := c.ShowFocusOverlay
	dragging := c.DragActive
	previewRect := c.DragPreviewRect
	c.mu.Unlock()
	if !show {
		return renderir.Rect{}, false
	}
	seg, cam, ok := c.SelectedCameraKeyframe()
	if !ok || !cam.FocusRect.Valid() {
		return renderir.Rect{}, false
	}
	displayRect := cam.FocusRect
	if dragging && previewRect.Valid() {
		displayRect = previewRect
	}
	cx, cy := cam.FocusRect.Center()
	srcW := float64(seg.SourceWidth)
	srcH := float64(seg.SourceHeight)
	crop := eval.ComputeCameraCrop(srcW, srcH, cx, cy, cam.Zoom)
	local := eval.ProjectFocusToFrame(
		displayRect,
		srcW,
		srcH,
		crop,
		renderir.Rect{X: 0, Y: 0, W: seg.FrameRect.W, H: seg.FrameRect.H},
		0,
	)
	// Clamp back inside FrameRect for clean visual guide brackets
	x0 := math.Max(0, local.X)
	y0 := math.Max(0, local.Y)
	x1 := math.Min(seg.FrameRect.W, local.X+local.W)
	y1 := math.Min(seg.FrameRect.H, local.Y+local.H)
	if x1 <= x0 || y1 <= y0 {
		return renderir.Rect{}, false
	}
	return renderir.Rect{
		X: seg.FrameRect.X + x0,
		Y: seg.FrameRect.Y + y0,
		W: x1 - x0,
		H: y1 - y0,
	}, true
}

func (c *Controller) storeFrameLocked(key frameKey, img *image.RGBA, isMain bool) {
	if c.Revision == key.rev {
		if elem, ok := c.cacheMap[key]; ok {
			elem.Value.(*frameEntry).img = img
			c.cacheList.MoveToFront(elem)
		} else {
			elem := c.cacheList.PushFront(&frameEntry{key: key, img: img})
			c.cacheMap[key] = elem
			for c.cacheList.Len() > c.cacheMax {
				back := c.cacheList.Back()
				if back == nil {
					break
				}
				c.cacheList.Remove(back)
				delete(c.cacheMap, back.Value.(*frameEntry).key)
			}
		}
	}
	if isMain && img != nil {
		c.lastRenderedFrame = img
		c.lastRenderedRev = key.rev
	}
}

func (c *Controller) renderWorker() {
	defer c.renderWg.Done()
	for {
		c.mu.Lock()
		// Main viewport frame always takes priority over filmstrip thumbnails.
		var req *renderReq
		if c.pendingRender != nil {
			req = c.pendingRender
			c.pendingRender = nil
		} else if len(c.pendingThumbs) > 0 {
			for k, tr := range c.pendingThumbs {
				delete(c.pendingThumbs, k)
				req = tr
				break
			}
		}
		curRev := c.Revision
		c.mu.Unlock()

		if req != nil {
			if req.rev != curRev || req.tl == nil {
				continue
			}
			c.evalMu.Lock()
			ev := c.evaluator
			var img *image.RGBA
			var err error
			if ev != nil {
				img, err = ev.EvalFrame(c.renderCtx, req.tl, req.frame)
			}
			c.evalMu.Unlock()

			if err == nil && img != nil {
				c.mu.Lock()
				c.storeFrameLocked(frameKey{rev: req.rev, frame: req.frame}, img, req.isMain)
				cb := c.onFrameReady
				c.mu.Unlock()
				if cb != nil {
					cb()
				}
			}
			continue
		}

		select {
		case <-c.renderWake:
		case <-c.renderCtx.Done():
			return
		}
	}
}

// FrameImageNonBlocking implements Stale-While-Revalidate: returns immediately on cache hit,
// or returns lastRenderedFrame while coalescing an async background render for (Revision, frame).
func (c *Controller) FrameImageNonBlocking(frame int) (*image.RGBA, uint64, bool) {
	c.mu.Lock()
	tl := c.Timeline
	rev := c.Revision
	key := frameKey{rev: rev, frame: frame}
	if elem, ok := c.cacheMap[key]; ok {
		c.cacheList.MoveToFront(elem)
		img := elem.Value.(*frameEntry).img
		c.lastRenderedFrame = img
		c.lastRenderedRev = rev
		c.mu.Unlock()
		return img, rev, true
	}
	if tl != nil {
		c.pendingRender = &renderReq{rev: rev, frame: frame, tl: tl, isMain: true}
		select {
		case c.renderWake <- struct{}{}:
		default:
		}
	}
	stale := c.lastRenderedFrame
	staleRev := c.lastRenderedRev
	c.mu.Unlock()
	return stale, staleRev, false
}

// CurrentFrameImageNonBlocking is the zero-blocking UI viewport entry point.
func (c *Controller) CurrentFrameImageNonBlocking() (*image.RGBA, uint64, bool) {
	c.mu.Lock()
	frame := c.CurrentFrame
	c.mu.Unlock()
	return c.FrameImageNonBlocking(frame)
}

// ThumbImageNonBlocking returns a cached thumbnail immediately or schedules a low-priority
// background render without ever blocking the UI main thread.
func (c *Controller) ThumbImageNonBlocking(frame int) (*image.RGBA, uint64, bool) {
	c.mu.Lock()
	tl := c.Timeline
	rev := c.Revision
	key := frameKey{rev: rev, frame: frame}
	if elem, ok := c.cacheMap[key]; ok {
		c.cacheList.MoveToFront(elem)
		img := elem.Value.(*frameEntry).img
		c.mu.Unlock()
		return img, rev, true
	}
	if tl != nil {
		c.pendingThumbs[key] = &renderReq{rev: rev, frame: frame, tl: tl, isMain: false}
		select {
		case c.renderWake <- struct{}{}:
		default:
		}
	}
	c.mu.Unlock()
	return nil, rev, false
}

func (c *Controller) FrameImage(ctx context.Context, frame int) (*image.RGBA, uint64, error) {
	c.mu.Lock()
	tl := c.Timeline
	rev := c.Revision
	key := frameKey{rev: rev, frame: frame}
	if elem, ok := c.cacheMap[key]; ok {
		c.cacheList.MoveToFront(elem)
		img := elem.Value.(*frameEntry).img
		c.mu.Unlock()
		return img, rev, nil
	}
	c.mu.Unlock()

	if tl == nil {
		return nil, rev, fmt.Errorf("studio: nil timeline")
	}
	c.evalMu.Lock()
	ev := c.evaluator
	if ev == nil {
		c.evalMu.Unlock()
		return nil, rev, fmt.Errorf("studio: controller closed")
	}
	img, err := ev.EvalFrame(ctx, tl, frame)
	c.evalMu.Unlock()
	if err != nil {
		return nil, rev, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeFrameLocked(key, img, true)
	return img, rev, nil
}

func (c *Controller) FormatTimecode(frame int) string {
	c.mu.Lock()
	tl := c.Timeline
	c.mu.Unlock()
	if tl == nil {
		return "00:00.00"
	}
	ms := tl.FPS.FrameToMs(frame)
	if ms < 0 {
		ms = 0
	}
	mins := ms / 60000
	secs := float64(ms%60000) / 1000.0
	return fmt.Sprintf("%02d:%05.2f", mins, secs)
}

func (c *Controller) ExportStill(ctx context.Context, outPath string) error {
	c.mu.Lock()
	frame := c.CurrentFrame
	c.mu.Unlock()
	img, _, err := c.FrameImage(ctx, frame)
	if err != nil {
		return err
	}
	if err := sink.WritePNG(img, outPath); err != nil {
		return err
	}
	c.mu.Lock()
	c.ExportStatus = fmt.Sprintf("已导出 Still 封面 · %s", filepath.Base(outPath))
	c.mu.Unlock()
	return nil
}

func (c *Controller) ExportPreviewSheet(ctx context.Context, outPath string) error {
	c.mu.Lock()
	tl := c.Timeline
	c.mu.Unlock()
	_, err := sink.RenderPreviewSheet(ctx, func(ctx context.Context, frame int) (*image.RGBA, error) {
		img, _, err := c.FrameImage(ctx, frame)
		return img, err
	}, tl, outPath)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.ExportStatus = fmt.Sprintf("已生成 Preview Sheet · %s", filepath.Base(outPath))
	c.mu.Unlock()
	return nil
}

func (c *Controller) ExportMP4Async(outPath string, onNotify func()) {
	c.mu.Lock()
	if c.Exporting || c.Timeline == nil {
		c.mu.Unlock()
		return
	}
	tl := c.Timeline
	c.Exporting = true
	c.ExportProgress = 0
	c.ExportStatus = "正在导出 MP4…"
	c.mu.Unlock()
	if onNotify != nil {
		onNotify()
	}

	go func() {
		ev, err := eval.NewEvaluator(eval.Options{DecodeMode: mediadecode.ModeSequential})
		if err != nil {
			c.mu.Lock()
			c.Exporting = false
			c.ExportStatus = fmt.Sprintf("导出失败：%v", err)
			c.mu.Unlock()
			if onNotify != nil {
				onNotify()
			}
			return
		}
		defer ev.Close()

		stats, err := sink.RenderMP4(context.Background(), func(ctx context.Context, frame int) (*image.RGBA, error) {
			return ev.EvalFrame(ctx, tl, frame)
		}, tl, outPath, sink.RenderOptions{
			Codec: "h264_videotoolbox",
			Progress: func(done, total int) {
				if done%10 == 0 || done == total {
					c.mu.Lock()
					c.ExportProgress = float64(done) / float64(max(total, 1))
					c.ExportStatus = fmt.Sprintf("导出 MP4 中 %d/%d (%.0f%%)", done, total, c.ExportProgress*100)
					c.mu.Unlock()
					if onNotify != nil {
						onNotify()
					}
				}
			},
		})

		c.mu.Lock()
		c.Exporting = false
		if err != nil {
			c.ExportStatus = fmt.Sprintf("导出失败：%v", err)
		} else {
			c.ExportProgress = 1
			c.ExportStatus = fmt.Sprintf("MP4 导出完成 · %s (%.1f MB)", filepath.Base(stats.OutPath), float64(stats.FileBytes)/(1024*1024))
		}
		c.mu.Unlock()
		if onNotify != nil {
			onNotify()
		}
	}()
}

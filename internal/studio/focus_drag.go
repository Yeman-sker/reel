package studio

import (
	"math"

	"reel/internal/eval"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
)

type FocusHandle int

const (
	HandleNone FocusHandle = iota
	HandleMove
	HandleTL
	HandleTR
	HandleBL
	HandleBR
)

const minFocusSpan = 0.12

// ViewportTransform captures the exact mapping between viewport-local coordinates,
// stage pixels, and normalized [0,1]x[0,1] source media coordinates.
type ViewportTransform struct {
	StageW    float64
	StageH    float64
	DstRect   renderir.Rect // fitted stage rect inside viewport-local coords
	FrameRect renderir.Rect // segment window rect inside stage pixels
	SrcW      float64
	SrcH      float64
	Crop      renderir.Rect // active camera crop rect in source pixels
}

// ViewportToSourceNormalized maps a viewport-local point (vx, vy) inversely through
// DstRect -> Stage -> FrameRect -> CameraCrop -> normalized [0,1]x[0,1] source coordinates.
func ViewportToSourceNormalized(vx, vy float64, vt ViewportTransform) (nx, ny float64, ok bool) {
	if vt.DstRect.W <= 0 || vt.DstRect.H <= 0 || vt.FrameRect.W <= 0 || vt.FrameRect.H <= 0 || vt.SrcW <= 0 || vt.SrcH <= 0 {
		return 0, 0, false
	}
	// Viewport-local -> stage pixel coords
	sx := (vx - vt.DstRect.X) / vt.DstRect.W * vt.StageW
	sy := (vy - vt.DstRect.Y) / vt.DstRect.H * vt.StageH

	// Stage -> frame-local [0,1]
	fu := (sx - vt.FrameRect.X) / vt.FrameRect.W
	fv := (sy - vt.FrameRect.Y) / vt.FrameRect.H

	// Frame-local -> source pixels -> normalized [0,1]
	srcX := vt.Crop.X + fu*vt.Crop.W
	srcY := vt.Crop.Y + fv*vt.Crop.H
	return srcX / vt.SrcW, srcY / vt.SrcH, true
}

// HitTestFocusHandle tests whether viewport-local point (vx, vy) hits one of the
// four corner resize handles or the interior of guideRect.
func HitTestFocusHandle(vx, vy float64, guide renderir.Rect, hitRadius float64) FocusHandle {
	if guide.W <= 0 || guide.H <= 0 {
		return HandleNone
	}
	if hitRadius <= 0 {
		hitRadius = 12
	}
	corners := []struct {
		h    FocusHandle
		x, y float64
	}{
		{HandleTL, guide.X, guide.Y},
		{HandleTR, guide.X + guide.W, guide.Y},
		{HandleBL, guide.X, guide.Y + guide.H},
		{HandleBR, guide.X + guide.W, guide.Y + guide.H},
	}
	for _, c := range corners {
		if math.Hypot(vx-c.x, vy-c.y) <= hitRadius {
			return c.h
		}
	}
	if vx >= guide.X && vx <= guide.X+guide.W && vy >= guide.Y && vy <= guide.Y+guide.H {
		return HandleMove
	}
	return HandleNone
}

// ApplyFocusDrag applies a normalized delta (dx, dy) to initial using the active handle,
// enforcing minimum focus size and strict [0,1]x[0,1] boundary clamping.
func ApplyFocusDrag(initial take.NormalizedRect, handle FocusHandle, dx, dy float64) take.NormalizedRect {
	x0 := initial.X
	y0 := initial.Y
	x1 := initial.X + initial.W
	y1 := initial.Y + initial.H

	switch handle {
	case HandleMove:
		w := x1 - x0
		h := y1 - y0
		nx := clampF(x0+dx, 0, 1.0-w)
		ny := clampF(y0+dy, 0, 1.0-h)
		return roundRect(take.NormalizedRect{X: nx, Y: ny, W: w, H: h})
	case HandleTL:
		x0 = clampF(x0+dx, 0, x1-minFocusSpan)
		y0 = clampF(y0+dy, 0, y1-minFocusSpan)
	case HandleTR:
		x1 = clampF(x1+dx, x0+minFocusSpan, 1.0)
		y0 = clampF(y0+dy, 0, y1-minFocusSpan)
	case HandleBL:
		x0 = clampF(x0+dx, 0, x1-minFocusSpan)
		y1 = clampF(y1+dy, y0+minFocusSpan, 1.0)
	case HandleBR:
		x1 = clampF(x1+dx, x0+minFocusSpan, 1.0)
		y1 = clampF(y1+dy, y0+minFocusSpan, 1.0)
	default:
		return initial
	}
	return roundRect(take.NormalizedRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}).Clamp()
}

// ActiveViewportTransform builds the ViewportTransform for the currently selected camera cue.
func (c *Controller) ActiveViewportTransform(dstRect renderir.Rect) (ViewportTransform, bool) {
	c.mu.Lock()
	tl := c.Timeline
	c.mu.Unlock()
	if tl == nil {
		return ViewportTransform{}, false
	}
	seg, cam, ok := c.SelectedCameraKeyframe()
	if !ok {
		return ViewportTransform{}, false
	}
	cx, cy := cam.FocusRect.Center()
	srcW := float64(seg.SourceWidth)
	srcH := float64(seg.SourceHeight)
	crop := eval.ComputeCameraCrop(srcW, srcH, cx, cy, cam.Zoom)
	return ViewportTransform{
		StageW:    float64(tl.Width),
		StageH:    float64(tl.Height),
		DstRect:   dstRect,
		FrameRect: seg.FrameRect,
		SrcW:      srcW,
		SrcH:      srcH,
		Crop:      crop,
	}, true
}

// BeginFocusDrag starts an interactive viewport drag on the currently selected Camera Cue.
func (c *Controller) BeginFocusDrag(handle FocusHandle, startNormX, startNormY float64) bool {
	if handle == HandleNone {
		return false
	}
	_, cam, ok := c.SelectedCameraKeyframe()
	if !ok || !cam.FocusRect.Valid() {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.DragActive = true
	c.DragHandle = handle
	c.DragInitialRect = cam.FocusRect
	c.DragPreviewRect = cam.FocusRect
	c.DragStartNormX = startNormX
	c.DragStartNormY = startNormY
	return true
}

// UpdateFocusDrag updates the live preview focus rect during a drag without touching disk.
func (c *Controller) UpdateFocusDrag(curNormX, curNormY float64) (take.NormalizedRect, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.DragActive {
		return take.NormalizedRect{}, false
	}
	dx := curNormX - c.DragStartNormX
	dy := curNormY - c.DragStartNormY
	c.DragPreviewRect = ApplyFocusDrag(c.DragInitialRect, c.DragHandle, dx, dy)
	return c.DragPreviewRect, true
}

// EndFocusDrag finishes the drag and atomically persists the updated focus_rect into
// project.reel.json overrides[nodeID], triggering a clean recompile.
func (c *Controller) EndFocusDrag() error {
	c.mu.Lock()
	if !c.DragActive {
		c.mu.Unlock()
		return nil
	}
	nodeID := c.SelectedNodeID
	finalRect := c.DragPreviewRect
	c.DragActive = false
	c.DragHandle = HandleNone
	c.mu.Unlock()

	return c.UpdateOverride(nodeID, func(ov *authoring.NodeOverride) {
		r := finalRect
		ov.FocusRect = &r
	})
}

func roundRect(r take.NormalizedRect) take.NormalizedRect {
	return take.NormalizedRect{
		X: math.Round(r.X*1000) / 1000,
		Y: math.Round(r.Y*1000) / 1000,
		W: math.Round(r.W*1000) / 1000,
		H: math.Round(r.H*1000) / 1000,
	}
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

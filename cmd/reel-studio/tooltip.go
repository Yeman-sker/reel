package main

import (
	"github.com/egoist/mygo/ui"
)

type tooltipPlacement int

const (
	tipBelow tooltipPlacement = iota
	tipAbove
)

type tooltipItem struct {
	id        string
	text      string
	shortcut  string
	anchor    ui.Rect
	placement tooltipPlacement
}

var (
	colTooltipBg     = ui.RGBA(35, 30, 51, 0.94)
	colTooltipRim    = ui.RGBA(255, 255, 255, 0.14)
	colTooltipShadow = ui.RGBA(18, 15, 28, 0.22)
	colTooltipText   = ui.RGB(255, 255, 255)
	colKeycapBg      = ui.RGBA(207, 194, 234, 0.18)
	colKeycapBorder  = ui.RGBA(207, 194, 234, 0.32)
	colKeycapText    = ui.RGB(238, 233, 250)
)

func (a *studioApp) resetFrameTooltips() {
	a.mu.Lock()
	a.frameTooltips = a.frameTooltips[:0]
	a.mu.Unlock()
}

func (a *studioApp) isForcedTooltip(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.forcedTooltips {
		if f == id {
			return true
		}
	}
	return false
}

// registerTooltip queues a tooltip to be painted in the top-most PassThrough overlay.
func (a *studioApp) registerTooltip(id, text, shortcut string, anchor ui.Rect, placement tooltipPlacement) {
	if text == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.frameTooltips {
		if a.frameTooltips[i].id == id {
			a.frameTooltips[i] = tooltipItem{id: id, text: text, shortcut: shortcut, anchor: anchor, placement: placement}
			return
		}
	}
	a.frameTooltips = append(a.frameTooltips, tooltipItem{
		id:        id,
		text:      text,
		shortcut:  shortcut,
		anchor:    anchor,
		placement: placement,
	})
}

func (a *studioApp) drawActiveTooltips(p *ui.Painter, bounds ui.Rect) {
	a.mu.Lock()
	items := make([]tooltipItem, len(a.frameTooltips))
	copy(items, a.frameTooltips)
	a.mu.Unlock()

	for _, it := range items {
		drawSingleTooltip(p, bounds, it)
	}
}

func drawSingleTooltip(p *ui.Painter, bounds ui.Rect, it tooltipItem) {
	textSpan := ui.Span{
		Text:   it.text,
		Size:   10.5,
		Weight: 400,
		Color:  colTooltipText,
		Font:   fontUI,
	}
	tw, th := p.MeasureText(320, textSpan)

	var kw, kh float32
	var keySpan ui.Span
	hasKey := it.shortcut != ""
	if hasKey {
		keySpan = ui.Span{
			Text:     it.shortcut,
			Size:     9.5,
			Weight:   500,
			Color:    colKeycapText,
			Font:     fontMono,
			Features: "tnum",
		}
		kw, kh = p.MeasureText(120, keySpan)
	}

	const (
		padX    float32 = 9
		padY    float32 = 5
		gapKey  float32 = 7
		keyPadX float32 = 5
		keyPadY float32 = 1.5
		gap     float32 = 6
		margin  float32 = 10
		rad     float32 = radiusControl // 7px
	)

	boxW := padX*2 + tw
	contentH := th
	if hasKey {
		boxW += gapKey + kw + keyPadX*2
		if kh+keyPadY*2 > contentH {
			contentH = kh + keyPadY*2
		}
	}
	boxH := padY*2 + contentH

	// Horizontal center on anchor, clamped strictly inside window safe bounds
	x := it.anchor.X + (it.anchor.W-boxW)*0.5
	if x < bounds.X+margin {
		x = bounds.X + margin
	}
	if x+boxW > bounds.X+bounds.W-margin {
		x = bounds.X + bounds.W - margin - boxW
	}

	// Vertical placement 6px above or below anchor, auto-flip if out of bounds
	var y float32
	if it.placement == tipAbove {
		y = it.anchor.Y - gap - boxH
		if y < bounds.Y+margin {
			y = it.anchor.Y + it.anchor.H + gap
		}
	} else {
		y = it.anchor.Y + it.anchor.H + gap
		if y+boxH > bounds.Y+bounds.H-margin {
			y = it.anchor.Y - gap - boxH
		}
	}

	box := ui.Rect{X: x, Y: y, W: boxW, H: boxH}
	p.Shadow(box, rad, 0, 4, 12, 0, colTooltipShadow)
	p.Fill(box, colTooltipBg, rad)
	inner := ui.Rect{X: box.X + 0.5, Y: box.Y + 0.5, W: max(box.W-1, 0), H: max(box.H-1, 0)}
	p.Stroke(inner, colTooltipRim, max(rad-0.5, 0), 0.5)

	// Optical vertical centering (-1.5px compensates for CoreText/PingFang top leading)
	textY := box.Y + (box.H-th)*0.5 - 1.5
	p.RichText(box.X+padX, textY, tw+2, textSpan)

	if hasKey {
		kx := box.X + padX + tw + gapKey
		kBoxH := kh + keyPadY*2
		kBoxW := kw + keyPadX*2
		kBox := ui.Rect{X: kx, Y: box.Y + (box.H-kBoxH)*0.5, W: kBoxW, H: kBoxH}
		p.Fill(kBox, colKeycapBg, 4)
		p.Stroke(kBox, colKeycapBorder, 4, 0.5)
		p.RichText(kBox.X+keyPadX, kBox.Y+(kBox.H-kh)*0.5-1.0, kw+2, keySpan)
	}
}

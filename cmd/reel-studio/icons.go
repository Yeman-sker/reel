package main

import (
	"github.com/egoist/mygo/ui"
)

// Crisp pure-vector icons drawn with ui.Path so they render razor-sharp at 2x Retina.

func drawIconPlay(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.34
	var path ui.Path
	path.MoveTo(cx-s*0.55, cy-s*0.85)
	path.LineTo(cx+s*0.95, cy)
	path.LineTo(cx-s*0.55, cy+s*0.85)
	path.Close()
	p.FillPath(&path, col)
}

func drawIconPause(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.32
	bw := s * 0.42
	bh := s * 1.55
	p.Fill(ui.Rect{X: cx - s*0.62, Y: cy - bh/2, W: bw, H: bh}, col, 1.5)
	p.Fill(ui.Rect{X: cx + s*0.20, Y: cy - bh/2, W: bw, H: bh}, col, 1.5)
}

func drawIconStepPrev(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.28
	p.Fill(ui.Rect{X: cx - s*0.95, Y: cy - s*0.85, W: 2.0, H: s * 1.7}, col, 1)
	var path ui.Path
	path.MoveTo(cx+s*0.85, cy-s*0.82)
	path.LineTo(cx-s*0.55, cy)
	path.LineTo(cx+s*0.85, cy+s*0.82)
	path.Close()
	p.FillPath(&path, col)
}

func drawIconStepNext(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.28
	p.Fill(ui.Rect{X: cx + s*0.75, Y: cy - s*0.85, W: 2.0, H: s * 1.7}, col, 1)
	var path ui.Path
	path.MoveTo(cx-s*0.85, cy-s*0.82)
	path.LineTo(cx+s*0.55, cy)
	path.LineTo(cx-s*0.85, cy+s*0.82)
	path.Close()
	p.FillPath(&path, col)
}

func drawIconVolume(p *ui.Painter, r ui.Rect, muted bool, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.30

	var body ui.Path
	body.MoveTo(cx-s*1.0, cy-s*0.38)
	body.LineTo(cx-s*0.42, cy-s*0.38)
	body.LineTo(cx+s*0.18, cy-s*0.92)
	body.LineTo(cx+s*0.18, cy+s*0.92)
	body.LineTo(cx-s*0.42, cy+s*0.38)
	body.LineTo(cx-s*1.0, cy+s*0.38)
	body.Close()
	p.FillPath(&body, col)

	if muted {
		p.Line(cx+s*0.48, cy-s*0.42, cx+s*1.12, cy+s*0.42, 1.7, col)
		p.Line(cx+s*1.12, cy-s*0.42, cx+s*0.48, cy+s*0.42, 1.7, col)
	} else {
		var w1 ui.Path
		w1.MoveTo(cx+s*0.52, cy-s*0.42)
		w1.QuadTo(cx+s*0.86, cy, cx+s*0.52, cy+s*0.42)
		p.StrokePath(&w1, 1.6, col)

		var w2 ui.Path
		w2.MoveTo(cx+s*0.84, cy-s*0.72)
		w2.QuadTo(cx+s*1.32, cy, cx+s*0.84, cy+s*0.72)
		p.StrokePath(&w2, 1.5, ui.RGBA(col.R, col.G, col.B, 0.55))
	}
}

func drawIconViewfinder(p *ui.Painter, r ui.Rect, active bool, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.32
	box := ui.Rect{X: cx - s, Y: cy - s*0.82, W: s * 2, H: s * 1.64}
	drawCornerBracketsThin(p, box, s*0.55, 1.7, col)
	if active {
		p.Fill(ui.Rect{X: cx - 2.2, Y: cy - 2.2, W: 4.4, H: 4.4}, colPondDeep, 2.2)
	} else {
		p.Fill(ui.Rect{X: cx - 1.8, Y: cy - 1.8, W: 3.6, H: 3.6}, col, 1.8)
	}
}

func drawIconStill(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.34
	frame := ui.Rect{X: cx - s, Y: cy - s*0.78, W: s * 2, H: s * 1.56}
	p.Stroke(frame, col, 3, 1.5)
	p.Fill(ui.Rect{X: frame.X + s*0.35, Y: frame.Y + s*0.32, W: 3.2, H: 3.2}, colPondMid, 1.6)
	var mtn ui.Path
	mtn.MoveTo(frame.X+2.5, frame.Y+frame.H-2.5)
	mtn.LineTo(frame.X+frame.W*0.42, frame.Y+frame.H*0.45)
	mtn.LineTo(frame.X+frame.W*0.66, frame.Y+frame.H*0.72)
	mtn.LineTo(frame.X+frame.W*0.80, frame.Y+frame.H*0.54)
	mtn.LineTo(frame.X+frame.W-2.5, frame.Y+frame.H-2.5)
	p.StrokePath(&mtn, 1.4, col)
}

func drawIconGrid(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.30
	cell := s * 0.82
	gap := s * 0.30
	x0 := cx - cell - gap/2
	y0 := cy - cell - gap/2
	p.Stroke(ui.Rect{X: x0, Y: y0, W: cell, H: cell}, col, 2, 1.5)
	p.Stroke(ui.Rect{X: x0 + cell + gap, Y: y0, W: cell, H: cell}, col, 2, 1.5)
	p.Stroke(ui.Rect{X: x0, Y: y0 + cell + gap, W: cell, H: cell}, col, 2, 1.5)
	p.Fill(ui.Rect{X: x0 + cell + gap, Y: y0 + cell + gap, W: cell, H: cell}, colPondMist, 2)
	p.Stroke(ui.Rect{X: x0 + cell + gap, Y: y0 + cell + gap, W: cell, H: cell}, colPondMid, 2, 1.4)
}

func drawIconExport(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.34
	// Upward arrow
	p.Line(cx, cy-s*0.95, cx, cy+s*0.25, 1.7, col)
	var head ui.Path
	head.MoveTo(cx-s*0.48, cy-s*0.42)
	head.LineTo(cx, cy-s*0.95)
	head.LineTo(cx+s*0.48, cy-s*0.42)
	p.StrokePath(&head, 1.7, col)
	// Tray
	var tray ui.Path
	tray.MoveTo(cx-s*0.85, cy+s*0.12)
	tray.LineTo(cx-s*0.85, cy+s*0.82)
	tray.LineTo(cx+s*0.85, cy+s*0.82)
	tray.LineTo(cx+s*0.85, cy+s*0.12)
	p.StrokePath(&tray, 1.6, col)
}

func drawIconSliders(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.34
	for i, frac := range []float32{0.68, 0.32, 0.58} {
		y := cy + float32(i-1)*s*0.66
		p.Line(cx-s, y, cx+s, y, 1.4, col)
		kx := cx - s + frac*s*2
		p.Fill(ui.Rect{X: kx - 2.4, Y: y - 2.4, W: 4.8, H: 4.8}, colGlassSolid, 2.4)
		p.Stroke(ui.Rect{X: kx - 2.4, Y: y - 2.4, W: 4.8, H: 4.8}, col, 2.4, 1.4)
	}
}

func drawIconReset(p *ui.Painter, r ui.Rect, col ui.Color) {
	cx := r.X + r.W*0.5
	cy := r.Y + r.H*0.5
	s := min(r.W, r.H) * 0.32
	var arc ui.Path
	arc.MoveTo(cx-s*0.75, cy-s*0.20)
	arc.QuadTo(cx, cy-s*1.1, cx+s*0.75, cy-s*0.15)
	arc.QuadTo(cx+s*0.85, cy+s*0.85, cx-s*0.15, cy+s*0.85)
	p.StrokePath(&arc, 1.5, col)
	var arrow ui.Path
	arrow.MoveTo(cx-s*0.95, cy-s*0.55)
	arrow.LineTo(cx-s*0.75, cy-s*0.12)
	arrow.LineTo(cx-s*0.32, cy-s*0.32)
	p.StrokePath(&arrow, 1.5, col)
}

func drawCornerBracketsThin(p *ui.Painter, r ui.Rect, arm, width float32, col ui.Color) {
	drawCornerBracketsRounded(p, r, arm, width, radiusMicro, col)
}

func drawCornerBracketsRounded(p *ui.Painter, r ui.Rect, arm, width, cornerR float32, col ui.Color) {
	if arm > r.W/3 {
		arm = r.W / 3
	}
	if arm > r.H/3 {
		arm = r.H / 3
	}
	cr := min(cornerR, arm*0.45)

	// Top-left
	var tl ui.Path
	tl.MoveTo(r.X, r.Y+arm)
	tl.LineTo(r.X, r.Y+cr)
	tl.QuadTo(r.X, r.Y, r.X+cr, r.Y)
	tl.LineTo(r.X+arm, r.Y)
	p.StrokePath(&tl, width, col)

	// Top-right
	var tr ui.Path
	tr.MoveTo(r.X+r.W-arm, r.Y)
	tr.LineTo(r.X+r.W-cr, r.Y)
	tr.QuadTo(r.X+r.W, r.Y, r.X+r.W, r.Y+cr)
	tr.LineTo(r.X+r.W, r.Y+arm)
	p.StrokePath(&tr, width, col)

	// Bottom-left
	var bl ui.Path
	bl.MoveTo(r.X, r.Y+r.H-arm)
	bl.LineTo(r.X, r.Y+r.H-cr)
	bl.QuadTo(r.X, r.Y+r.H, r.X+cr, r.Y+r.H)
	bl.LineTo(r.X+arm, r.Y+r.H)
	p.StrokePath(&bl, width, col)

	// Bottom-right
	var br ui.Path
	br.MoveTo(r.X+r.W-arm, r.Y+r.H)
	br.LineTo(r.X+r.W-cr, r.Y+r.H)
	br.QuadTo(r.X+r.W, r.Y+r.H, r.X+r.W, r.Y+r.H-cr)
	br.LineTo(r.X+r.W, r.Y+r.H-arm)
	p.StrokePath(&br, width, col)
}

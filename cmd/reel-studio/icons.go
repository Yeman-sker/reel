package main

import (
	"github.com/egoist/mygo/ui"
)

// Viewport optical focus-guide corner brackets (UI icons live in kubai_icons.go).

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

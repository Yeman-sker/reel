package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Liquid Precision (Scheme A) unified button tokens
var (
	colBtnIconIdle     = ui.Hex("#4F4D63")             // Crisp neutral icon color
	colBtnGhostHoverBg = ui.Hex("#F3EFFA")             // Mist Lilac hover surface
	colBtnGhostHoverBd = ui.RGBA(142, 114, 200, 0.22)  // Hover hairline
	colBtnActiveBg     = ui.Hex("#EFEAF9")             // Toggle-on surface
	colBtnActiveBd     = ui.RGBA(107, 79, 168, 0.30)   // Toggle-on hairline
	colBtnActiveTopRim = ui.RGBA(255, 255, 255, 0.55)  // Top specular rim on active toggle
	colBtnUtilBg       = ui.RGBA(243, 239, 250, 0.88)  // Soft tinted utility normal bg
	colBtnUtilHoverBg  = ui.Hex("#EAE1F8")             // Soft tinted utility hover bg
	colBtnUtilHoverBd  = ui.RGBA(107, 79, 168, 0.38)   // Soft tinted utility hover border
	colSegWellBg       = ui.RGBA(38, 33, 51, 0.052)    // Recessed segmented outer well
	colSegWellInsetTop = ui.RGBA(30, 28, 40, 0.06)     // 1px top inset shadow for physical depth
	colSegActiveBorder = ui.RGBA(38, 33, 51, 0.07)     // Active white card border
	colSegActiveShadow = ui.RGBA(34, 28, 52, 0.09)     // Active white card lift shadow
	colPillBg          = ui.RGBA(255, 255, 255, 0.84)  // Project pill normal bg
	colPillBorder      = ui.RGBA(38, 33, 51, 0.075)    // Project pill border
	colPillHoverBorder = ui.RGBA(142, 114, 200, 0.28)  // Project pill hover border
	colStatusGreenHalo = ui.RGBA(52, 199, 134, 0.18)   // Soft green glow ring
	colStatusAmberHalo = ui.RGBA(216, 154, 62, 0.20)   // Soft amber glow ring
)

// 1. Primary CTA Button (Welcome "打开项目" 32px & Topbar "导出" 26x26)
// Linear precision #5B55B4 flat solid, 1px deeper border, 1px crisp cool-white top highlight,
// and subtle neutral micro-shadow with hover lift & 0.5px press sink.
func drawPrimaryCTAButton(p *ui.Painter, r ui.Rect, rad float32, hovered, pressed bool) {
	box := r
	shadowY := float32(1.5)
	shadowBlur := float32(4.5)
	fill := colIrisCTA
	border := colIrisCTABorder

	switch {
	case pressed:
		box.Y += 0.5
		shadowY = 0.5
		shadowBlur = 2.0
		fill = colIrisCTAPressed
	case hovered:
		shadowY = 2.5
		shadowBlur = 7.0
		fill = colIrisCTAHover
		border = colIrisCTABorderHover
	}

	p.Shadow(box, rad, 0, shadowY, shadowBlur, 0, colIrisCTAShadow)
	p.Fill(box, fill, rad)
	p.Clip(box, rad, func() {
		p.Line(box.X+1, box.Y+1.25, box.X+box.W-1, box.Y+1.25, 1.0, colIrisCTATopHighlight)
	})
	p.Stroke(box, border, rad, 1.0)
}

// centerSquareRect centers a size×size viewBox inside r for crisp 24×24 Kubai icons.
func centerSquareRect(r ui.Rect, size float32) ui.Rect {
	return ui.Rect{
		X: r.X + (r.W-size)*0.5,
		Y: r.Y + (r.H-size)*0.5,
		W: size,
		H: size,
	}
}

// 2. Ghost / Toggle Icon Button (Topbar Still/Grid 26x26 & Transport 5 buttons 24x24)
// Transparent frameless idle -> Mist Lilac glass on hover -> persistent tinted rim when toggled on.
func (a *studioApp) ghostToggleIconBtn(
	c *ui.Context,
	size, rad, iconSize float32,
	iconName string,
	tipID, tipText, tipKey string,
	placement tooltipPlacement,
	active bool,
) ui.Element {
	el := ui.Box(c).Size(size, size).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		box := r
		if pressed {
			box.Y += 0.5
		}
		iconCol := colBtnIconIdle
		switch {
		case active:
			bg := colBtnActiveBg
			if hovered {
				bg = colBtnUtilHoverBg
			}
			p.Fill(box, bg, rad)
			p.Clip(box, rad, func() {
				p.Line(box.X+1, box.Y+1.0, box.X+box.W-1, box.Y+1.0, 1.0, colBtnActiveTopRim)
			})
			p.Stroke(box, colBtnActiveBd, rad, 1.0)
			iconCol = colIrisCTA
		case hovered:
			p.Fill(box, colBtnGhostHoverBg, rad)
			p.Stroke(box, colBtnGhostHoverBd, rad, 1.0)
			iconCol = colIrisCTA
		}
		progress := a.iconAnims.Progress(tipID, iconName, hovered)
		drawKubaiIcon(p, iconName, centerSquareRect(box, iconSize), iconCol, progress, hovered || active)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, tipKey, r, placement)
		}
	})
}

// 3. Soft Tinted Utility Button (Inspector 24x24 Reset icon button)
func (a *studioApp) softUtilityIconBtn(
	c *ui.Context,
	size, rad, iconSize float32,
	iconName string,
	tipID, tipText string,
) ui.Element {
	el := ui.Box(c).Size(size, size).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		box := r
		if pressed {
			box.Y += 0.5
		}
		bg := colBtnUtilBg
		bd := colBtnGhostHoverBd
		iconCol := colIrisDeep
		if hovered {
			bg = colBtnUtilHoverBg
			bd = colBtnUtilHoverBd
			iconCol = colIrisCTA
		}
		p.Fill(box, bg, rad)
		p.Stroke(box, bd, rad, 1.0)
		progress := a.iconAnims.Progress(tipID, iconName, hovered)
		drawKubaiIcon(p, iconName, centerSquareRect(box, iconSize), iconCol, progress, hovered)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, "", r, tipBelow)
		}
	})
}

// 4. Recessed Segmented Control (Outer well with 1px top inset shadow + floating white active card)
func (a *studioApp) recessedSegmentWell(
	c *ui.Context,
	tipID, tipText string,
	children func(),
) {
	well := ui.Row(c).
		FillWidth().
		Height(26).
		Padding(3).
		Gap(3).
		AlignItems(ui.Center)
	hovered := well.Hovered()
	well.Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, colSegWellBg, radiusIconBtn)
		// 1px subtle top inset shadow for recessed physical groove feel
		p.Clip(r, radiusIconBtn, func() {
			p.Line(r.X+1, r.Y+0.75, r.X+r.W-1, r.Y+0.75, 1.0, colSegWellInsetTop)
		})
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, "", r, tipBelow)
		}
	}).Children(children)
}

func (a *studioApp) recessedSegmentItem(c *ui.Context, label string, active bool, font string) ui.Element {
	el := ui.Row(c).
		Grow(1).
		Height(20).
		Justify(ui.Center).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	return el.
		Draw(func(p *ui.Painter, r ui.Rect) {
			if active {
				p.Shadow(r, radiusSegItem, 0, 1.5, 5, 0, colSegActiveShadow)
				p.Fill(r, colGlassSolid, radiusSegItem)
				p.Stroke(r, colSegActiveBorder, radiusSegItem, 1.0)
			}
		}).
		Children(func() {
			col := colInkSecondary
			w := 400
			if active {
				col = colInkPrimary
				w = 500
			} else if hovered {
				col = colInkPrimary
			}
			t := ui.Text(c, label).Font(font).FontSize(10.5).FontWeight(w).TextColor(col).SingleLine()
			if font == fontMono {
				t.FontFeatures("tnum")
			}
		})
}

// 5a. Interactive Project Pill (Topbar ● Halcyon -> hover crisp white + iris hairline -> click opens project)
func (a *studioApp) projectPillBtn(
	c *ui.Context,
	shortTitle, tipText string,
	hasDiag bool,
) ui.Element {
	el := ui.Row(c).
		Height(26).
		Padding(0, 10).
		AlignItems(ui.Center).
		Gap(7).
		Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	dotCol := colStatusGreen
	haloCol := colStatusGreenHalo
	if hasDiag {
		dotCol = colStatusAmber
		haloCol = colStatusAmberHalo
	}
	return el.
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := r
			if pressed {
				box.Y += 0.5
			}
			bg := colPillBg
			bd := colPillBorder
			if hovered {
				bg = colGlassSolid
				bd = colPillHoverBorder
			}
			p.Shadow(box, radiusBrand, 0, 2, 7, 0, colShadowContact)
			p.Fill(box, bg, radiusBrand)
			p.Clip(box, radiusBrand, func() {
				p.Line(box.X+1, box.Y+1.0, box.X+box.W-1, box.Y+1.0, 1.0, colGlassRim)
			})
			p.Stroke(box, bd, radiusBrand, 1.0)
			if hovered || a.isForcedTooltip("brand-pill") {
				a.registerTooltip("brand-pill", tipText, "", r, tipBelow)
			}
		}).
		Children(func() {
			ui.Box(c).Size(10, 10).Draw(func(p *ui.Painter, r ui.Rect) {
				cx := r.X + r.W*0.5
				cy := r.Y + r.H*0.5
				p.Fill(ui.Rect{X: cx - 5, Y: cy - 5, W: 10, H: 10}, haloCol, 5)
				p.Fill(ui.Rect{X: cx - 3, Y: cy - 3, W: 6, H: 6}, dotCol, 3)
			})
			ui.Text(c, shortTitle).Font(fontDisplay).FontSize(11.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
		})
}

// 5b. Interactive Timecode Pill (Transport 00:03.67 <-> f220 / 360 click toggle)
func formatTransportReadout(tc string, currentFrame, totalFrames int, showFrames bool) (primary, secondary string) {
	if showFrames {
		return fmt.Sprintf("f%d", currentFrame), fmt.Sprintf(" / %d", totalFrames)
	}
	if dot := strings.IndexByte(tc, '.'); dot >= 0 {
		return tc[:dot], tc[dot:]
	}
	return tc, ""
}

func (a *studioApp) timecodePillBtn(
	c *ui.Context,
	primary, secondary string,
) ui.Element {
	el := ui.Row(c).
		Height(22).
		Padding(0, 7).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	pressed := el.Pressed()
	return el.
		Draw(func(p *ui.Painter, r ui.Rect) {
			box := r
			if pressed {
				box.Y += 0.5
			}
			if hovered {
				p.Fill(box, colBtnGhostHoverBg, radiusSegItem)
				p.Stroke(box, colBtnGhostHoverBd, radiusSegItem, 1.0)
			}
			if hovered || a.isForcedTooltip("tr-timecode") {
				a.registerTooltip("tr-timecode", "点击切换时间码 / 帧号", "", r, tipAbove)
			}
		}).
		Children(func() {
			ui.Text(c, primary).Font(fontMono).FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(colInkPrimary).SingleLine()
			if secondary != "" {
				ui.Text(c, secondary).Font(fontMono).FontSize(11).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()
			}
		})
}

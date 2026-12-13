package eval

import (
	"math"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"

	"reel/pkg/renderir"
	"reel/pkg/theme"
)

type KeystrokeHUDMode string

const (
	HUDModeKeycaps KeystrokeHUDMode = "keycaps"
	HUDModeTyping  KeystrokeHUDMode = "typing"
)

type KeycapSpec struct {
	Label      string
	IsModifier bool
	WidthMul   float32 // 1.0 = square 34x34px, >1.0 = wide key (Space/Return/Esc/Shift)
}

type KeystrokeHUDLayout struct {
	Mode       KeystrokeHUDMode
	Keycaps    []KeycapSpec
	TypingText string
}

// KeycapMotionState holds the physical entrance, key-travel depression, and exit state.
type KeycapMotionState struct {
	Alpha     float64 // [0, 1]
	Scale     float32 // entrance 0.88 -> 1.03 -> 1.00, exit 1.00 -> 0.94
	OffsetY   float32 // entrance +8px -> 0px
	PressPx   float32 // physical keycap face depression 0 -> 2.0px -> 0px (at 1080p)
	SkirtPx   float32 // 3D bottom key skirt thickness 2.5px -> 0.8px -> 2.5px (at 1080p)
}

// EvalKeycapMotion computes the physical entrance spring (0-140ms), keycap depression
// (0-45ms press 2.0px, skirt 2.5->0.8px; 45-140ms crisp rebound), and gentle exit (last 180ms).
func EvalKeycapMotion(elapsedMs, remMs float64) KeycapMotionState {
	if elapsedMs < 0 || remMs <= 0 {
		return KeycapMotionState{}
	}
	// Alpha envelope
	enterAlpha := clamp01(elapsedMs / 55.0)
	exitAlpha := smoothstep(0.0, 180.0, remMs)
	alpha := enterAlpha * exitAlpha

	// Container entrance spring (0-140ms): scale 0.88 -> 1.03 -> 1.00, dy +8px -> 0px
	var scale float64 = 1.0
	var offsetY float64 = 0.0
	if elapsedMs < 140.0 {
		u := elapsedMs / 140.0
		if u < 0.55 {
			t := u / 0.55
			e := 1.0 - (1.0-t)*(1.0-t)
			scale = 0.88 + 0.15*e // 0.88 -> 1.03
			offsetY = 8.0 * (1.0 - e)
		} else {
			t := (u - 0.55) / 0.45
			s := t * t * (3.0 - 2.0*t)
			scale = 1.03 - 0.03*s // 1.03 -> 1.00
		}
	}
	if remMs < 180.0 {
		u := 1.0 - remMs/180.0
		scale *= (1.0 - 0.06*u*u) // gentle 1.00 -> 0.94 shrink on exit
	}

	// Physical keycap travel (0-140ms):
	// 0->45ms rapid press down 2.0px (skirt 2.5->0.8px), 45->140ms crisp rebound
	var pressFrac float64
	if elapsedMs < 45.0 {
		t := elapsedMs / 45.0
		pressFrac = 1.0 - (1.0-t)*(1.0-t)
	} else if elapsedMs < 140.0 {
		t := (elapsedMs - 45.0) / 95.0
		s := t * t * (3.0 - 2.0*t)
		pressFrac = 1.0 - s
	}

	pressPx := float32(2.0 * pressFrac)
	skirtPx := float32(2.5 - 1.7*pressFrac)

	return KeycapMotionState{
		Alpha:   alpha,
		Scale:   float32(scale),
		OffsetY: float32(offsetY),
		PressPx: pressPx,
		SkirtPx: skirtPx,
	}
}

// ParseKeystrokeHUD classifies raw keystroke text into either discrete physical keycaps
// (shortcuts like "⌘⇧P", "Cmd+K", "Space", "Esc", "←") or a continuous typing pill ("Halcyon").
func ParseKeystrokeHUD(raw string) KeystrokeHUDLayout {
	s := strings.TrimSpace(raw)
	if s == "" {
		return KeystrokeHUDLayout{}
	}

	// Normalize legacy double-spaced single letters (e.g. "H  a  l  c  y  o  n" -> "Halcyon")
	if fields := strings.Fields(s); len(fields) >= 2 {
		allSinglePlain := true
		for _, f := range fields {
			r := []rune(f)
			if len(r) != 1 || isModSymbol(r[0]) || isSpecialSymbol(r[0]) {
				allSinglePlain = false
				break
			}
		}
		if allSinglePlain {
			return KeystrokeHUDLayout{
				Mode:       HUDModeTyping,
				TypingText: strings.Join(fields, ""),
			}
		}
	}

	// Explicit '+' chord notation (e.g. "Cmd+Shift+P", "Ctrl+C", "Opt+Space")
	if strings.Contains(s, "+") && len(s) > 1 {
		parts := strings.Split(s, "+")
		var caps []KeycapSpec
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			caps = append(caps, normalizeKeycapToken(p))
		}
		if len(caps) > 0 {
			return KeystrokeHUDLayout{Mode: HUDModeKeycaps, Keycaps: caps}
		}
	}

	// Check if string contains macOS modifier/special symbols (e.g. "⌘E", "⌘⇧P", "←", "⎋")
	runes := []rune(s)
	hasSymbol := false
	for _, r := range runes {
		if isModSymbol(r) || isSpecialSymbol(r) {
			hasSymbol = true
			break
		}
	}
	if hasSymbol {
		var caps []KeycapSpec
		var buf []rune
		flushBuf := func() {
			if len(buf) > 0 {
				tok := strings.TrimSpace(string(buf))
				if tok != "" {
					caps = append(caps, normalizeKeycapToken(tok))
				}
				buf = buf[:0]
			}
		}
		for _, r := range runes {
			if isModSymbol(r) || isSpecialSymbol(r) {
				flushBuf()
				caps = append(caps, normalizeKeycapToken(string(r)))
			} else if unicode.IsSpace(r) {
				flushBuf()
			} else {
				buf = append(buf, r)
			}
		}
		flushBuf()
		if len(caps) > 0 {
			return KeystrokeHUDLayout{Mode: HUDModeKeycaps, Keycaps: caps}
		}
	}

	// Check named standalone keys ("Space", "Esc", "Return", "Enter", "Tab", "Shift", "Left", ...)
	if capSpec, ok := lookupNamedKey(s); ok {
		return KeystrokeHUDLayout{Mode: HUDModeKeycaps, Keycaps: []KeycapSpec{capSpec}}
	}

	// Single character key press -> single crisp square keycap
	if len(runes) == 1 {
		return KeystrokeHUDLayout{
			Mode:    HUDModeKeycaps,
			Keycaps: []KeycapSpec{{Label: strings.ToUpper(s), WidthMul: 1.0}},
		}
	}

	// Multi-character plain text -> refined frosted typing pill
	return KeystrokeHUDLayout{
		Mode:       HUDModeTyping,
		TypingText: s,
	}
}

func isModSymbol(r rune) bool {
	return r == '⌘' || r == '⇧' || r == '⌥' || r == '⌃'
}

func isSpecialSymbol(r rune) bool {
	return r == '↵' || r == '⌫' || r == '⎋' || r == '⇥' || r == '←' || r == '→' || r == '↑' || r == '↓'
}

func lookupNamedKey(tok string) (KeycapSpec, bool) {
	switch strings.ToLower(strings.TrimSpace(tok)) {
	case "cmd", "command", "meta", "super", "⌘":
		return KeycapSpec{Label: "⌘", IsModifier: true, WidthMul: 1.0}, true
	case "shift", "⇧":
		return KeycapSpec{Label: "⇧", IsModifier: true, WidthMul: 1.15}, true
	case "opt", "option", "alt", "⌥":
		return KeycapSpec{Label: "⌥", IsModifier: true, WidthMul: 1.0}, true
	case "ctrl", "control", "⌃":
		return KeycapSpec{Label: "⌃", IsModifier: true, WidthMul: 1.0}, true
	case "space", "spacebar":
		return KeycapSpec{Label: "Space", WidthMul: 2.25}, true
	case "esc", "escape", "⎋":
		return KeycapSpec{Label: "⎋", WidthMul: 1.24}, true
	case "return", "enter", "↵":
		return KeycapSpec{Label: "↵", WidthMul: 1.40}, true
	case "backspace", "delete", "del", "⌫":
		return KeycapSpec{Label: "⌫", WidthMul: 1.28}, true
	case "tab", "⇥":
		return KeycapSpec{Label: "⇥", WidthMul: 1.24}, true
	case "left", "arrowleft", "←":
		return KeycapSpec{Label: "←", WidthMul: 1.0}, true
	case "right", "arrowright", "→":
		return KeycapSpec{Label: "→", WidthMul: 1.0}, true
	case "up", "arrowup", "↑":
		return KeycapSpec{Label: "↑", WidthMul: 1.0}, true
	case "down", "arrowdown", "↓":
		return KeycapSpec{Label: "↓", WidthMul: 1.0}, true
	}
	return KeycapSpec{}, false
}

func normalizeKeycapToken(tok string) KeycapSpec {
	if spec, ok := lookupNamedKey(tok); ok {
		return spec
	}
	r := []rune(strings.TrimSpace(tok))
	if len(r) == 1 {
		return KeycapSpec{Label: strings.ToUpper(string(r)), WidthMul: 1.0}
	}
	return KeycapSpec{Label: strings.TrimSpace(tok), WidthMul: 1.45}
}

// drawVectorModifierIcon draws crisp, weight-matched vector macOS modifier symbols
// (⌘, ⇧, ⌥, ⌃) centered strictly at (cx, cy) so their stroke sharpness matches SF Pro letters 1:1.
func drawVectorModifierIcon(p *ui.Painter, label string, cx, cy, scale float32, col ui.Color) bool {
	sw := 1.60 * scale
	switch label {
	case "⌘":
		// Classic macOS Command cloverleaf: crisp open center square + 4 open rounded corner loops
		cmdSW := 1.45 * scale
		h := 2.65 * scale  // half center square
		lr := 2.15 * scale // open corner loop radius
		var bars ui.Path
		bars.Cap(ui.RoundCap).Join(ui.RoundJoin)
		bars.MoveTo(cx-h-lr, cy-h)
		bars.LineTo(cx+h+lr, cy-h)
		bars.MoveTo(cx-h-lr, cy+h)
		bars.LineTo(cx+h+lr, cy+h)
		bars.MoveTo(cx-h, cy-h-lr)
		bars.LineTo(cx-h, cy+h+lr)
		bars.MoveTo(cx+h, cy-h-lr)
		bars.LineTo(cx+h, cy+h+lr)
		p.StrokePath(&bars, cmdSW, col)

		corners := [][2]float32{
			{cx - h - lr, cy - h - lr},
			{cx + h + lr, cy - h - lr},
			{cx - h - lr, cy + h + lr},
			{cx + h + lr, cy + h + lr},
		}
		for _, c := range corners {
			var lp ui.Path
			lp.Circle(c[0], c[1], lr)
			p.StrokePath(&lp, cmdSW, col)
		}
		return true

	case "⇧":
		// Clean hollow macOS Shift arrow centered optically at (cx, cy)
		var sh ui.Path
		sh.Cap(ui.RoundCap).Join(ui.RoundJoin)
		sh.MoveTo(cx, cy-5.6*scale)
		sh.LineTo(cx+5.5*scale, cy+0.2*scale)
		sh.LineTo(cx+2.4*scale, cy+0.2*scale)
		sh.LineTo(cx+2.4*scale, cy+5.4*scale)
		sh.LineTo(cx-2.4*scale, cy+5.4*scale)
		sh.LineTo(cx-2.4*scale, cy+0.2*scale)
		sh.LineTo(cx-5.5*scale, cy+0.2*scale)
		sh.Close()
		p.StrokePath(&sh, sw, col)
		return true

	case "⌥":
		// Clean macOS Option switch + top-right bar
		var opt ui.Path
		opt.Cap(ui.RoundCap).Join(ui.RoundJoin)
		opt.MoveTo(cx-6.0*scale, cy-4.2*scale)
		opt.LineTo(cx-2.0*scale, cy-4.2*scale)
		opt.LineTo(cx+2.2*scale, cy+4.2*scale)
		opt.LineTo(cx+6.0*scale, cy+4.2*scale)
		opt.MoveTo(cx+1.6*scale, cy-4.2*scale)
		opt.LineTo(cx+6.0*scale, cy-4.2*scale)
		p.StrokePath(&opt, sw, col)
		return true

	case "⌃":
		// Clean macOS Control upward chevron
		var ctrl ui.Path
		ctrl.Cap(ui.RoundCap).Join(ui.RoundJoin)
		ctrl.MoveTo(cx-4.8*scale, cy+2.4*scale)
		ctrl.LineTo(cx, cy-3.2*scale)
		ctrl.LineTo(cx+4.8*scale, cy+2.4*scale)
		p.StrokePath(&ctrl, sw, col)
		return true
	}
	return false
}

// computeHUDAnchor returns the right-bottom anchor point strictly inside the application
// window fr (20px breathing margin from right & bottom edges), or cleanly outside below fr
// if the window is too short — never straddling fr's border.
func computeHUDAnchor(stage, fr ui.Rect, hudW, hudH, scale float32) (x, y float32) {
	inset := 20.0 * scale
	if fr.W > hudW+inset*2 && fr.H > hudH+inset*2 && fr.H >= 200*scale {
		return fr.X + fr.W - inset - hudW, fr.Y + fr.H - inset - hudH
	}
	// Fallback for tiny windows: place cleanly outside below fr with generous gap
	x = fr.X + fr.W - hudW
	if x < 16*scale {
		x = stage.W - 24*scale - hudW
	}
	y = fr.Y + fr.H + 16*scale
	if y+hudH > stage.H-16*scale {
		y = stage.H - 20*scale - hudH
	}
	return x, y
}

// drawKeystrokeHUDs renders Apple Magic Keyboard / KeyCastr Pro-grade 3D physical keycaps
// for shortcuts and a refined frosted typing pill for continuous text input, strictly inside
// the window's bottom-right safe area (zero border straddling).
func drawKeystrokeHUDs(
	p *ui.Painter,
	stage ui.Rect,
	fr ui.Rect,
	pack theme.Pack,
	fps float64,
	frame int,
	huds []renderir.KeystrokeHUD,
	clipAlpha float32,
) {
	if len(huds) == 0 {
		return
	}
	scale := float32(max(float64(stage.H)/1080.0, 0.5))
	isDark := pack.Stage.BgTop.R < 80 && pack.Stage.BgTop.G < 80 && pack.Stage.BgTop.B < 80
	invFPSMs := 1000.0 / max(fps, 1.0)

	// Pick the latest active HUD so overlapping bursts never stack messily
	var active *renderir.KeystrokeHUD
	for i := range huds {
		if frame >= huds[i].StartFrame && frame < huds[i].EndFrame {
			active = &huds[i]
		}
	}
	if active == nil {
		return
	}

	elapsedMs := float64(frame-active.StartFrame) * invFPSMs
	remMs := float64(active.EndFrame-frame) * invFPSMs
	mot := EvalKeycapMotion(elapsedMs, remMs)
	a := clamp01(float64(clipAlpha) * mot.Alpha)
	if a <= 0.01 {
		return
	}

	layout := ParseKeystrokeHUD(active.Keys)
	if layout.Mode == "" {
		return
	}

	if layout.Mode == HUDModeTyping {
		drawTypingPillHUD(p, stage, fr, pack, isDark, scale, layout.TypingText, elapsedMs, mot, a)
		return
	}
	drawPhysicalKeycapsHUD(p, stage, fr, pack, isDark, scale, layout.Keycaps, mot, a)
}

func drawPhysicalKeycapsHUD(
	p *ui.Painter,
	stage ui.Rect,
	fr ui.Rect,
	pack theme.Pack,
	isDark bool,
	scale float32,
	caps []KeycapSpec,
	mot KeycapMotionState,
	a float64,
) {
	if len(caps) == 0 {
		return
	}
	effScale := scale * mot.Scale
	keySize := 34.0 * effScale
	gap := 6.0 * effScale
	radius := 8.0 * effScale
	skirtBase := 2.5 * effScale

	// Compute total independent keycap row width (no marshmallow outer tray!)
	widths := make([]float32, len(caps))
	var rowW float32
	for i, kc := range caps {
		w := keySize * kc.WidthMul
		if w < keySize {
			w = keySize
		}
		widths[i] = w
		rowW += w
		if i > 0 {
			rowW += gap
		}
	}

	rowH := keySize + skirtBase
	baseRowW := rowW / max(mot.Scale, 0.01)
	baseRowH := (34.0 + 2.5) * scale
	anchorX, anchorY := computeHUDAnchor(stage, fr, baseRowW, baseRowH, scale)
	baseCenterX := anchorX + baseRowW*0.5
	baseCenterY := anchorY + baseRowH*0.5 + mot.OffsetY*scale

	curX := baseCenterX - rowW*0.5
	baseY := baseCenterY - rowH*0.5

	pressY := mot.PressPx * effScale
	skirtH := mot.SkirtPx * effScale

	for i, kc := range caps {
		kw := widths[i]
		bottomY := baseY + keySize + skirtBase
		faceY := baseY + pressY
		skirtRect := ui.Rect{
			X: curX,
			Y: faceY,
			W: kw,
			H: max(bottomY-faceY, keySize+skirtH),
		}
		faceRect := ui.Rect{
			X: curX,
			Y: faceY,
			W: kw,
			H: keySize,
		}

		if isDark {
			// Crisp layered grounded contact shadow (zero bloated outer tray, zero heavy blur)
			p.Fill(ui.Rect{X: skirtRect.X - 0.5*effScale, Y: skirtRect.Y + 3.0*effScale, W: skirtRect.W + 1.0*effScale, H: skirtRect.H}, ui.RGBA(0, 0, 0, float32(0.18*a)), radius+1.0*effScale)
			p.Fill(ui.Rect{X: skirtRect.X, Y: skirtRect.Y + 1.5*effScale, W: skirtRect.W, H: skirtRect.H}, ui.RGBA(0, 0, 0, float32(0.36*a)), radius)
			// Deep obsidian 3D bottom skirt (#0E0D15)
			p.Fill(skirtRect, ui.RGBA(14, 13, 21, float32(0.99*a)), radius)
			// Anodized dark charcoal key face (#262532)
			p.Fill(faceRect, ui.RGBA(38, 37, 50, float32(0.99*a)), radius)
			// Clean subtle rounded outer contour (zero harsh horizontal top bar!)
			p.Stroke(faceRect, ui.RGBA(255, 255, 255, float32(0.12*a)), radius, 1.0)
		} else {
			// Clean layered grounded contact shadow under floating physical keycap
			p.Fill(ui.Rect{X: skirtRect.X - 0.5*effScale, Y: skirtRect.Y + 3.2*effScale, W: skirtRect.W + 1.0*effScale, H: skirtRect.H}, ui.RGBA(24, 22, 38, float32(0.07*a)), radius+1.0*effScale)
			p.Fill(ui.Rect{X: skirtRect.X, Y: skirtRect.Y + 1.6*effScale, W: skirtRect.W, H: skirtRect.H}, ui.RGBA(24, 22, 38, float32(0.13*a)), radius)
			// Distinct porcelain-stone 3D bottom skirt (#D4D0E2)
			p.Fill(skirtRect, ui.RGBA(212, 208, 226, float32(0.99*a)), radius)
			// Pure porcelain white key face (#FFFFFF)
			p.Fill(faceRect, ui.RGBA(255, 255, 255, float32(0.99*a)), radius)
			// Crisp 1px refined keycap outline (zero horizontal top bar!)
			p.Stroke(faceRect, ui.RGBA(28, 26, 38, float32(0.14*a)), radius, 1.0)
		}

		// Legend color (crisp contrast in both themes)
		var textCol ui.Color
		if kc.IsModifier {
			if isDark {
				ac := pack.Stage.Accent
				r := uint8(min(int(float64(ac.R)*0.62+255*0.38), 255))
				g := uint8(min(int(float64(ac.G)*0.62+255*0.38), 255))
				b := uint8(min(int(float64(ac.B)*0.62+255*0.38), 255))
				textCol = ui.RGBA(r, g, b, float32(0.98*a))
			} else {
				textCol = toUIColor(pack.Stage.Accent, 0.95*a)
			}
		} else if isDark {
			textCol = ui.RGBA(248, 248, 252, float32(0.98*a))
		} else {
			textCol = ui.RGBA(28, 26, 38, float32(0.98*a))
		}

		// Pure vector modifier symbols (⌘, ⇧, ⌥, ⌃) for 1:1 sharpness with SF Pro letters
		if kc.IsModifier && drawVectorModifierIcon(p, kc.Label, faceRect.X+kw*0.5, faceRect.Y+keySize*0.5, effScale, textCol) {
			curX += kw + gap
			continue
		}

		fontSize := float32(15.5) * effScale
		weight := 600
		if len([]rune(kc.Label)) > 1 {
			fontSize = float32(12.5) * effScale
		}
		span := ui.Span{
			Text:   kc.Label,
			Size:   fontSize,
			Weight: weight,
			Color:  textCol,
		}
		tw, th := p.MeasureText(kw, span)
		tx := faceRect.X + (kw-tw)*0.5
		ty := faceRect.Y + (keySize-th)*0.5 - 1.5*effScale
		p.RichText(tx, ty, tw+4, span)

		curX += kw + gap
	}
}

func drawTypingPillHUD(
	p *ui.Painter,
	stage ui.Rect,
	fr ui.Rect,
	pack theme.Pack,
	isDark bool,
	scale float32,
	text string,
	elapsedMs float64,
	mot KeycapMotionState,
	a float64,
) {
	effScale := scale * mot.Scale
	fontSize := float32(15.0) * effScale
	var textCol ui.Color
	if isDark {
		textCol = ui.RGBA(248, 248, 252, float32(0.96*a))
	} else {
		textCol = ui.RGBA(28, 26, 38, float32(0.96*a))
	}
	span := ui.Span{
		Text:   text,
		Size:   fontSize,
		Weight: 500,
		Color:  textCol,
	}
	tw, th := p.MeasureText(stage.W*0.42, span)

	// Strictly symmetrical left & right padding:
	// [padX] [dot 6px] [gapDot 7px] [text tw] [gapCaret 4px] [caret 1.5px] [padX]
	padX := 13.0 * effScale
	dotSize := 6.0 * effScale
	gapDot := 7.0 * effScale
	gapCaret := 4.0 * effScale
	caretW := 1.5 * effScale
	pillH := 34.0 * effScale
	pillW := padX + dotSize + gapDot + tw + gapCaret + caretW + padX
	radius := pillH * 0.5

	basePillH := 34.0 * scale
	basePillW := pillW / max(mot.Scale, 0.01)
	anchorX, anchorY := computeHUDAnchor(stage, fr, basePillW, basePillH, scale)
	pillX := (anchorX + basePillW*0.5) - pillW*0.5
	pillY := (anchorY + basePillH*0.5 + mot.OffsetY*scale) - pillH*0.5

	rect := ui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}
	if isDark {
		p.Fill(ui.Rect{X: rect.X, Y: rect.Y + 2.5*effScale, W: rect.W, H: rect.H}, ui.RGBA(0, 0, 0, float32(0.32*a)), radius)
		p.Fill(rect, ui.RGBA(34, 33, 46, float32(0.94*a)), radius)
		p.Stroke(rect, ui.RGBA(255, 255, 255, float32(0.12*a)), radius, 1.0)
	} else {
		p.Fill(ui.Rect{X: rect.X, Y: rect.Y + 2.5*effScale, W: rect.W, H: rect.H}, ui.RGBA(24, 22, 38, float32(0.11*a)), radius)
		p.Fill(rect, ui.RGBA(255, 255, 255, float32(0.96*a)), radius)
		p.Stroke(rect, ui.RGBA(28, 26, 38, float32(0.13*a)), radius, 1.0)
	}

	// Left tiny product-accent dot
	p.Fill(ui.Rect{
		X: pillX + padX,
		Y: pillY + (pillH-dotSize)*0.5,
		W: dotSize,
		H: dotSize,
	}, toUIColor(pack.Stage.Accent, 0.95*a), dotSize*0.5)

	// Optically centered typing text
	textX := pillX + padX + dotSize + gapDot
	textY := pillY + (pillH-th)*0.5 - 1.5*effScale
	p.RichText(textX, textY, tw+6, span)

	// Right delicate blinking input caret (1.5px wide, 12.5px tall — crisp & restrained)
	caretBlink := 0.35 + 0.65*math.Abs(math.Cos(elapsedMs*math.Pi/500.0))
	caretH := 12.5 * effScale
	p.Fill(ui.Rect{
		X: textX + tw + gapCaret,
		Y: pillY + (pillH-caretH)*0.5,
		W: caretW,
		H: caretH,
	}, toUIColor(pack.Stage.Accent, caretBlink*a), caretW*0.5)
}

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

// drawKeystrokeHUDs renders Apple Magic Keyboard / KeyCastr Pro-grade 3D physical keycaps
// for shortcuts and a refined frosted typing pill for continuous text input.
func drawKeystrokeHUDs(
	p *ui.Painter,
	stage ui.Rect,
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
	marginX := float32(float64(stage.W)*pack.Stage.SafeMarginX) + 12*scale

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
		drawTypingPillHUD(p, stage, pack, isDark, scale, marginX, layout.TypingText, elapsedMs, mot, a)
		return
	}
	drawPhysicalKeycapsHUD(p, stage, pack, isDark, scale, marginX, layout.Keycaps, mot, a)
}

func drawPhysicalKeycapsHUD(
	p *ui.Painter,
	stage ui.Rect,
	pack theme.Pack,
	isDark bool,
	scale float32,
	marginX float32,
	caps []KeycapSpec,
	mot KeycapMotionState,
	a float64,
) {
	if len(caps) == 0 {
		return
	}
	effScale := scale * mot.Scale
	keySize := 34.0 * effScale
	gap := 5.0 * effScale
	trayPad := 6.0 * effScale
	radius := 8.0 * effScale
	trayRadius := 12.0 * effScale

	// Compute total keycap row width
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

	skirtBase := float32(2.5) * effScale
	trayW := rowW + trayPad*2
	trayH := keySize + skirtBase + trayPad*2

	// Anchor center so entrance/exit scale expands symmetrically without p.Transform overhead
	baseKeySize := 34.0 * scale
	baseTrayH := baseKeySize + 2.5*scale + 12.0*scale
	baseTrayW := trayW / max(mot.Scale, 0.01)
	baseCenterX := stage.W - marginX - baseTrayW*0.5
	baseCenterY := stage.H - baseTrayH*0.5 - 38*scale + mot.OffsetY*scale
	trayX := baseCenterX - trayW*0.5
	trayY := baseCenterY - trayH*0.5

	trayRect := ui.Rect{X: trayX, Y: trayY, W: trayW, H: trayH}
	// Subtle frosted bottom tray for universal readability over any wallpaper or UI
	if isDark {
		p.Shadow(trayRect, trayRadius, 0, 8*effScale, 20*effScale, 0, ui.RGBA(0, 0, 0, float32(0.45*a)))
		p.Fill(trayRect, ui.RGBA(20, 19, 28, float32(0.74*a)), trayRadius)
		p.Stroke(trayRect, ui.RGBA(255, 255, 255, float32(0.11*a)), trayRadius, 1.0)
	} else {
		p.Shadow(trayRect, trayRadius, 0, 8*effScale, 20*effScale, 0, ui.RGBA(24, 22, 38, float32(0.14*a)))
		p.Fill(trayRect, ui.RGBA(248, 247, 252, float32(0.76*a)), trayRadius)
		p.Stroke(trayRect, ui.RGBA(28, 26, 38, float32(0.08*a)), trayRadius, 1.0)
	}

	pressY := mot.PressPx * effScale
	skirtH := mot.SkirtPx * effScale

	curX := trayX + trayPad
	baseY := trayY + trayPad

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
			p.Fill(ui.Rect{X: skirtRect.X, Y: skirtRect.Y + 1.5*effScale, W: skirtRect.W, H: skirtRect.H}, ui.RGBA(0, 0, 0, float32(0.38*a)), radius)
			p.Fill(skirtRect, ui.RGBA(17, 16, 24, float32(0.99*a)), radius)
			p.Fill(faceRect, ui.RGBA(38, 37, 50, float32(0.99*a)), radius)
			p.Stroke(faceRect, ui.RGBA(68, 66, 86, float32(0.85*a)), radius, 1.0)
			p.Fill(ui.Rect{
				X: faceRect.X + radius*0.65,
				Y: faceRect.Y + 0.8*effScale,
				W: max(faceRect.W-radius*1.3, 4),
				H: 1.0 * effScale,
			}, ui.RGBA(255, 255, 255, float32(0.16*a)), 0.5*effScale)
		} else {
			p.Fill(ui.Rect{X: skirtRect.X, Y: skirtRect.Y + 1.5*effScale, W: skirtRect.W, H: skirtRect.H}, ui.RGBA(24, 22, 38, float32(0.11*a)), radius)
			p.Fill(skirtRect, ui.RGBA(220, 217, 230, float32(0.99*a)), radius)
			p.Fill(faceRect, ui.RGBA(255, 255, 255, float32(0.99*a)), radius)
			p.Stroke(faceRect, ui.RGBA(210, 207, 224, float32(0.95*a)), radius, 1.0)
			p.Fill(ui.Rect{
				X: faceRect.X + radius*0.65,
				Y: faceRect.Y + 0.8*effScale,
				W: max(faceRect.W-radius*1.3, 4),
				H: 1.0 * effScale,
			}, ui.RGBA(255, 255, 255, float32(0.95*a)), 0.5*effScale)
		}

		// Keycap legend typography with strict 1:1 optical vertical centering
		fontSize := float32(15.5) * effScale
		weight := 600
		if len([]rune(kc.Label)) > 1 {
			fontSize = float32(12.5) * effScale
		} else if kc.IsModifier {
			fontSize = float32(16.0) * effScale
			weight = 500
		}

		var textCol ui.Color
		if kc.IsModifier {
			if isDark {
				// Lift modifier accent 38% toward white on dark anodized keycaps for crisp contrast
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
	pack theme.Pack,
	isDark bool,
	scale float32,
	marginX float32,
	text string,
	elapsedMs float64,
	mot KeycapMotionState,
	a float64,
) {
	effScale := scale * mot.Scale
	fontSize := float32(15.5) * effScale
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

	padX := 14.0 * effScale
	dotW := 14.0 * effScale
	caretW := 8.0 * effScale
	pillH := 36.0 * effScale
	pillW := padX + dotW + tw + caretW + padX
	radius := pillH * 0.5

	basePillH := 36.0 * scale
	basePillW := pillW / max(mot.Scale, 0.01)
	pillX := (stage.W - marginX - basePillW*0.5) - pillW*0.5
	pillY := (stage.H - basePillH*0.5 - 40*scale + mot.OffsetY*scale) - pillH*0.5

	rect := ui.Rect{X: pillX, Y: pillY, W: pillW, H: pillH}
	if isDark {
		p.Shadow(rect, radius, 0, 8*effScale, 20*effScale, 0, ui.RGBA(0, 0, 0, float32(0.42*a)))
		p.Fill(rect, ui.RGBA(34, 33, 46, float32(0.90*a)), radius)
		p.Stroke(rect, ui.RGBA(255, 255, 255, float32(0.14*a)), radius, 1.0)
	} else {
		p.Shadow(rect, radius, 0, 8*effScale, 20*effScale, 0, ui.RGBA(24, 22, 38, float32(0.13*a)))
		p.Fill(rect, ui.RGBA(255, 255, 255, float32(0.92*a)), radius)
		p.Stroke(rect, ui.RGBA(28, 26, 38, float32(0.10*a)), radius, 1.0)
	}

	// Left tiny product-accent breathing dot
	dotSize := 6.0 * effScale
	p.Fill(ui.Rect{
		X: pillX + padX,
		Y: pillY + (pillH-dotSize)*0.5,
		W: dotSize,
		H: dotSize,
	}, toUIColor(pack.Stage.Accent, 0.95*a), dotSize*0.5)

	// Optically centered typing text
	textX := pillX + padX + dotW
	textY := pillY + (pillH-th)*0.5 - 1.5*effScale
	p.RichText(textX, textY, tw+6, span)

	// Right soft blinking input caret (~2Hz sine modulation)
	caretBlink := 0.35 + 0.65*math.Abs(math.Cos(elapsedMs*math.Pi/500.0))
	caretH := 15.0 * effScale
	p.Fill(ui.Rect{
		X: textX + tw + 4.0*effScale,
		Y: pillY + (pillH-caretH)*0.5,
		W: 1.6 * effScale,
		H: caretH,
	}, toUIColor(pack.Stage.Accent, caretBlink*a), 0.8*effScale)
}

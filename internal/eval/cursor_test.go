package eval

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/internal/compiler"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func TestFigmaCursorColorPriorityAndCompile(t *testing.T) {
	// 1. Explicit cursor_color wins over accent_color
	c1 := ResolveFigmaCursorColor(&renderir.SegmentClip{
		CursorColor: "#5B5CE6",
		AccentColor: "#3D6CE8",
	})
	if c1.R != 0x5B || c1.G != 0x5C || c1.B != 0xE6 {
		t.Fatalf("expected #5B5CE6, got %+v", c1)
	}

	// 2. Product accent_color fallback
	c2 := ResolveFigmaCursorColor(&renderir.SegmentClip{
		AccentColor: "#3D6CE8",
	})
	if c2.R != 0x3D || c2.G != 0x6C || c2.B != 0xE8 {
		t.Fatalf("expected #3D6CE8, got %+v", c2)
	}

	// 3. Signature Figma deep ink fallback (#18181B)
	c3 := ResolveFigmaCursorColor(&renderir.SegmentClip{})
	if c3.R != 24 || c3.G != 24 || c3.B != 27 {
		t.Fatalf("expected #18181B, got %+v", c3)
	}

	// 4. End-to-end compile & eval with Figma cursor + label pill + tip-anchored press scale
	tmp := t.TempDir()
	takeDir := filepath.Join(tmp, "t1")
	_ = os.MkdirAll(filepath.Join(takeDir, "media"), 0o755)
	_ = os.MkdirAll(filepath.Join(takeDir, "telemetry"), 0o755)

	srcImg := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 640; x++ {
			srcImg.Set(x, y, color.RGBA{R: 245, G: 245, B: 248, A: 255})
		}
	}
	f, _ := os.Create(filepath.Join(takeDir, "media", "frame.png"))
	_ = png.Encode(f, srcImg)
	_ = f.Close()

	_ = os.WriteFile(filepath.Join(takeDir, "manifest.json"), []byte(`{
		"schema_version": 1,
		"id": "t1",
		"source": {"kind": "image", "path": "media/frame.png", "width": 640, "height": 400, "duration_ms": 2000, "fps_num": 60, "fps_den": 1},
		"product": {"id": "halcyon", "name": "Halcyon", "accent_color": "#3D6CE8"}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(takeDir, "telemetry", "events.jsonl"), []byte(
		`{"t_ms":100,"kind":"move","x":0.40,"y":0.40}`+"\n"+
			`{"t_ms":400,"kind":"click","x":0.50,"y":0.50}`+"\n",
	), 0o644)

	proj := &authoring.Project{
		SchemaVersion: authoring.SchemaVersion,
		ID:            "cursor-test",
		Title:         "Cursor Test",
		Theme:         theme.KyotoID,
		CursorStyle:   "figma",
		CursorLabel:   "Reel",
		Output:        authoring.OutputSpec{Width: 960, Height: 540, FPSNum: 60, FPSDen: 1},
		Takes:         map[string]string{"t1": takeDir},
		Composition: []authoring.Node{
			{
				ID:         "seg-1",
				Kind:       authoring.NodeSegment,
				DurationMs: 1200,
				Segment:    &authoring.SegmentSpec{Take: "t1"},
			},
			{
				ID:         "seg-2",
				Kind:       authoring.NodeSegment,
				DurationMs: 600,
				Segment: &authoring.SegmentSpec{
					Take:        "t1",
					CursorStyle: "macos",
					CursorColor: "#111111",
					CursorLabel: "",
				},
			},
		},
	}

	res, err := compiler.Compile(context.Background(), compiler.CompileInput{Project: proj})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	seg1 := res.Timeline.Clips[0].Segment
	if seg1.CursorStyle != "figma" || seg1.CursorColor != "#3D6CE8" || seg1.CursorLabel != "Reel" {
		t.Fatalf("unexpected seg1 cursor settings: style=%q color=%q label=%q", seg1.CursorStyle, seg1.CursorColor, seg1.CursorLabel)
	}
	seg2 := res.Timeline.Clips[1].Segment
	if seg2.CursorStyle != "macos" {
		t.Fatalf("expected seg2 override style=macos, got %q", seg2.CursorStyle)
	}

	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()

	// Render at click moment (frame 25 ~ 416ms) for Figma cursor + label pill
	img, err := ev.EvalFrame(context.Background(), res.Timeline, 25)
	if err != nil {
		t.Fatalf("EvalFrame figma cursor failed: %v", err)
	}
	if img.Bounds().Dx() != 960 || img.Bounds().Dy() != 540 {
		t.Fatalf("unexpected dimensions %v", img.Bounds())
	}

	// Verify tip-anchored scaling invariance: buildRoundedPolyPath keeps v0 at (ox, oy)
	p1 := buildRoundedPolyPath(100, 200, 1.48, [][2]float32{{0, 0}, {5.4, 17.8}, {8.9, 11.4}, {16.4, 10.6}}, []float32{0.55, 1.05, 0.95, 1.05})
	p2 := buildRoundedPolyPath(100, 200, 1.48*0.86, [][2]float32{{0, 0}, {5.4, 17.8}, {8.9, 11.4}, {16.4, 10.6}}, []float32{0.55, 1.05, 0.95, 1.05})
	b1, b2 := p1.Bounds(), p2.Bounds()
	if b1.X < 99.5 || b1.X > 101.0 || b2.X < 99.5 || b2.X > 101.0 {
		t.Fatalf("tip X drifted under click compression: b1=%+v b2=%+v", b1, b2)
	}
	if b1.Y < 199.5 || b1.Y > 201.0 || b2.Y < 199.5 || b2.Y > 201.0 {
		t.Fatalf("tip Y drifted under click compression: b1=%+v b2=%+v", b1, b2)
	}

	_ = take.SourceImage
}

func TestClickPressCurveAndStyles(t *testing.T) {
	// Verify 3-stage tactile press curve: 0ms=1.0, 45ms=0.78, 130ms=1.04, 220ms=1.0
	if got := compiler.EvalClickPressScale(0); got != 1.0 {
		t.Fatalf("t=0ms: got %.3f, want 1.0", got)
	}
	if got := compiler.EvalClickPressScale(44.9); got < 0.77 || got > 0.79 {
		t.Fatalf("t=45ms: got %.3f, want ~0.78", got)
	}
	if got := compiler.EvalClickPressScale(129.9); got < 1.03 || got > 1.05 {
		t.Fatalf("t=130ms: got %.3f, want ~1.04", got)
	}
	if got := compiler.EvalClickPressScale(220.0); got != 1.0 {
		t.Fatalf("t=220ms: got %.3f, want 1.0", got)
	}

	// Verify all 4 click styles + click_sfx compile and evaluate cleanly
	tmp := t.TempDir()
	takeDir := filepath.Join(tmp, "t1")
	_ = os.MkdirAll(filepath.Join(takeDir, "media"), 0o755)
	_ = os.MkdirAll(filepath.Join(takeDir, "telemetry"), 0o755)

	srcImg := image.NewRGBA(image.Rect(0, 0, 640, 400))
	f, _ := os.Create(filepath.Join(takeDir, "media", "frame.png"))
	_ = png.Encode(f, srcImg)
	_ = f.Close()
	_ = os.WriteFile(filepath.Join(takeDir, "manifest.json"), []byte(`{
		"schema_version": 1, "id": "t1",
		"source": {"kind": "image", "path": "media/frame.png", "width": 640, "height": 400, "duration_ms": 1000, "fps_num": 60, "fps_den": 1}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(takeDir, "telemetry", "events.jsonl"), []byte(
		`{"t_ms":200,"kind":"click","x":0.5,"y":0.5}`+"\n",
	), 0o644)

	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()

	sfxOn := true
	for _, style := range []string{"shutter", "detent", "pulse", "ripple"} {
		proj := &authoring.Project{
			SchemaVersion: authoring.SchemaVersion,
			ID:            "click-" + style,
			Title:         "Click " + style,
			ClickStyle:    style,
			ClickSFX:      &sfxOn,
			Output:        authoring.OutputSpec{Width: 640, Height: 360, FPSNum: 60, FPSDen: 1},
			Takes:         map[string]string{"t1": takeDir},
			Composition: []authoring.Node{
				{ID: "seg1", Kind: authoring.NodeSegment, DurationMs: 800, Segment: &authoring.SegmentSpec{Take: "t1"}},
			},
		}
		res, err := compiler.Compile(context.Background(), compiler.CompileInput{Project: proj})
		if err != nil {
			t.Fatalf("Compile(%s) failed: %v", style, err)
		}
		if res.Timeline.Clips[0].Segment.ClickStyle != style {
			t.Fatalf("got click_style=%q, want %q", res.Timeline.Clips[0].Segment.ClickStyle, style)
		}
		if len(res.Timeline.AudioMix) != 1 || res.Timeline.AudioMix[0].Path != "builtin://click-sfx" {
			t.Fatalf("style %s: expected 1 builtin click-sfx track, got %+v", style, res.Timeline.AudioMix)
		}
		// Render at impact peak (+3 frames ~ 50ms) and mid-burst (+6 frames ~ 100ms)
		for _, frame := range []int{13, 16, 20} {
			if _, err := ev.EvalFrame(context.Background(), res.Timeline, frame); err != nil {
				t.Fatalf("EvalFrame(%s, f=%d) failed: %v", style, frame, err)
			}
		}
	}
}

func TestCuaCursorContourHotspotAndDefaultColor(t *testing.T) {
	// 1. Default Cua fill color priority: cursor_color > accent_color > #5EC0E8
	cDef := ResolveCursorColor(&renderir.SegmentClip{CursorStyle: "cua"})
	if cDef.R != 0x5E || cDef.G != 0xC0 || cDef.B != 0xE8 {
		t.Fatalf("expected Cua default #5EC0E8, got %+v", cDef)
	}
	cAcc := ResolveCursorColor(&renderir.SegmentClip{CursorStyle: "cua", AccentColor: "#5B55B4"})
	if cAcc.R != 0x5B || cAcc.G != 0x55 || cAcc.B != 0xB4 {
		t.Fatalf("expected accent #5B55B4, got %+v", cAcc)
	}
	cExp := ResolveCursorColor(&renderir.SegmentClip{CursorStyle: "cua", AccentColor: "#5B55B4", CursorColor: "#112233"})
	if cExp.R != 0x11 || cExp.G != 0x22 || cExp.B != 0x33 {
		t.Fatalf("expected explicit #112233, got %+v", cExp)
	}

	// 2. Official Cua cubic Bézier contour closes cleanly and starts at hotspot (55,30) -> (0,0)
	contour := buildCuaCursorContour(42.0 / 128.0)
	if len(contour) < 40 {
		t.Fatalf("expected dense cubic Bézier contour, got %d points", len(contour))
	}
	if contour[0][0] != 0 || contour[0][1] != 0 {
		t.Fatalf("expected Cua hotspot (55,30) mapped to (0,0), got %+v", contour[0])
	}

	// 3. Sprite generation for Cua default + pointer + text + label pill succeeds and caches cleanly
	for _, shape := range []string{"arrow", "pointer", "text"} {
		sp := renderCursorSprite("cua", shape, CuaDefaultColor, "Reel", 32)
		if sp == nil || sp.bm == nil || sp.w <= 24 || sp.h <= 24 {
			t.Fatalf("unexpected Cua sprite (%s): %+v", shape, sp)
		}
	}
}

func TestCuaMagnetGlowSpeedGlowAndAutoShape(t *testing.T) {
	tmp := t.TempDir()
	takeDir := filepath.Join(tmp, "t-cua")
	_ = os.MkdirAll(filepath.Join(takeDir, "media"), 0o755)
	_ = os.MkdirAll(filepath.Join(takeDir, "telemetry"), 0o755)

	srcImg := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	f, _ := os.Create(filepath.Join(takeDir, "media", "frame.png"))
	_ = png.Encode(f, srcImg)
	_ = f.Close()

	_ = os.WriteFile(filepath.Join(takeDir, "manifest.json"), []byte(`{
		"schema_version": 1, "id": "t-cua",
		"source": {"kind": "image", "path": "media/frame.png", "width": 1280, "height": 720, "duration_ms": 3000, "fps_num": 60, "fps_den": 1}
	}`), 0o644)
	_ = os.WriteFile(filepath.Join(takeDir, "telemetry", "ui_bounds.json"), []byte(`[
		{"id":"btn-go","tag":"button","role":"button","bounds":{"x":0.15,"y":0.10,"w":0.12,"h":0.06}},
		{"id":"inp-search","tag":"input","role":"textbox","bounds":{"x":0.65,"y":0.10,"w":0.20,"h":0.06}}
	]`), 0o644)
	_ = os.WriteFile(filepath.Join(takeDir, "telemetry", "events.jsonl"), []byte(
		`{"t_ms":100,"kind":"move","x":0.50,"y":0.60}`+"\n"+
			`{"t_ms":800,"kind":"click","x":0.20,"y":0.13,"ui_bounds":{"x":0.15,"y":0.10,"w":0.12,"h":0.06}}`+"\n"+
			`{"t_ms":1700,"kind":"click","x":0.75,"y":0.13,"ui_bounds":{"x":0.65,"y":0.10,"w":0.20,"h":0.06}}`+"\n"+
			`{"t_ms":1900,"kind":"key","key":"H"}`+"\n",
	), 0o644)

	badgeOn := true
	proj := &authoring.Project{
		SchemaVersion:     authoring.SchemaVersion,
		ID:                "cua-all-fx",
		Title:             "Cua All FX",
		CursorStyle:       "cua",
		CursorMotion:      "signature_arc",
		CursorActionBadge: &badgeOn,
		Output:            authoring.OutputSpec{Width: 1280, Height: 720, FPSNum: 60, FPSDen: 1},
		Takes:             map[string]string{"t": takeDir},
		Composition: []authoring.Node{
			{ID: "seg1", Kind: authoring.NodeSegment, DurationMs: 2600, Segment: &authoring.SegmentSpec{Take: "t"}},
		},
	}

	res, err := compiler.Compile(context.Background(), compiler.CompileInput{Project: proj})
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	seg := res.Timeline.Clips[0].Segment
	var sawMagnet, sawSpeedGlow, sawPointer, sawText, sawClickBadge, sawTypeBadge bool
	for _, pt := range seg.CursorTrack {
		if pt.MagnetRect != nil && pt.MagnetGlow > 0.5 {
			sawMagnet = true
		}
		if pt.SpeedNorm > 0.4 && (pt.VelX != 0 || pt.VelY != 0) {
			sawSpeedGlow = true
		}
		if pt.Shape == "pointer" {
			sawPointer = true
		}
		if pt.Shape == "text" {
			sawText = true
		}
		if pt.ActionLabel == "Click" {
			sawClickBadge = true
		}
		if pt.ActionLabel == "Type" {
			sawTypeBadge = true
		}
	}
	if !sawMagnet || !sawSpeedGlow || !sawPointer || !sawText || !sawClickBadge || !sawTypeBadge {
		t.Fatalf("missing expected Cua features: magnet=%v speed=%v pointer=%v text=%v clickBadge=%v typeBadge=%v",
			sawMagnet, sawSpeedGlow, sawPointer, sawText, sawClickBadge, sawTypeBadge)
	}

	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	for _, frame := range []int{24, 48, 80, 114} {
		if _, err := ev.EvalFrame(context.Background(), res.Timeline, frame); err != nil {
			t.Fatalf("EvalFrame(%d) failed: %v", frame, err)
		}
	}
}

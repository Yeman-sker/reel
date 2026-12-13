package eval

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

func TestParseKeystrokeHUDShortcutsAndTyping(t *testing.T) {
	// 1. Multi-modifier macOS symbol chord "⌘⇧P" -> 3 independent keycaps
	l1 := ParseKeystrokeHUD("⌘⇧P")
	if l1.Mode != HUDModeKeycaps || len(l1.Keycaps) != 3 {
		t.Fatalf("⌘⇧P: got %+v", l1)
	}
	if l1.Keycaps[0].Label != "⌘" || !l1.Keycaps[0].IsModifier ||
		l1.Keycaps[1].Label != "⇧" || !l1.Keycaps[1].IsModifier ||
		l1.Keycaps[2].Label != "P" || l1.Keycaps[2].IsModifier {
		t.Fatalf("⌘⇧P unexpected keycaps: %+v", l1.Keycaps)
	}

	// 2. Plus-delimited chord "Cmd+K" -> [⌘, K]
	l2 := ParseKeystrokeHUD("Cmd+K")
	if l2.Mode != HUDModeKeycaps || len(l2.Keycaps) != 2 || l2.Keycaps[0].Label != "⌘" || l2.Keycaps[1].Label != "K" {
		t.Fatalf("Cmd+K: got %+v", l2)
	}

	// 3. Wide named key "Space" -> wide keycap
	l3 := ParseKeystrokeHUD("Space")
	if l3.Mode != HUDModeKeycaps || len(l3.Keycaps) != 1 || l3.Keycaps[0].Label != "Space" || l3.Keycaps[0].WidthMul <= 1.8 {
		t.Fatalf("Space: got %+v", l3)
	}

	// 4. Named special keys normalize cleanly
	for raw, want := range map[string]string{
		"Esc": "⎋", "Return": "↵", "Backspace": "⌫", "Tab": "⇥", "Left": "←",
	} {
		l := ParseKeystrokeHUD(raw)
		if l.Mode != HUDModeKeycaps || len(l.Keycaps) != 1 || l.Keycaps[0].Label != want {
			t.Fatalf("%s: got %+v, want %q", raw, l, want)
		}
	}

	// 5. Continuous typing ("Halcyon" and legacy "H  a  l  c  y  o  n") -> typing pill
	for _, raw := range []string{"Halcyon", "H  a  l  c  y  o  n"} {
		l := ParseKeystrokeHUD(raw)
		if l.Mode != HUDModeTyping || l.TypingText != "Halcyon" {
			t.Fatalf("%q: expected typing pill Halcyon, got %+v", raw, l)
		}
	}
}

func TestEvalKeycapMotionPhysicalTravel(t *testing.T) {
	// At t=44ms (bottom of press): depressed ~2.0px, skirt compressed to ~0.8px
	peak := EvalKeycapMotion(44.0, 700.0)
	if peak.PressPx < 1.9 || peak.PressPx > 2.05 {
		t.Fatalf("expected ~2.0px press depression at 44ms, got %.2f", peak.PressPx)
	}
	if peak.SkirtPx < 0.75 || peak.SkirtPx > 0.95 {
		t.Fatalf("expected ~0.8px skirt at 44ms, got %.2f", peak.SkirtPx)
	}

	// At t=200ms (settled): press=0, full skirt=2.5px, scale=1.0
	rest := EvalKeycapMotion(200.0, 500.0)
	if rest.PressPx != 0 || rest.SkirtPx != 2.5 || rest.Scale != 1.0 || rest.Alpha != 1.0 {
		t.Fatalf("unexpected settled state: %+v", rest)
	}

	// Near exit (rem=40ms): fading & gently scaling down
	exit := EvalKeycapMotion(800.0, 40.0)
	if exit.Alpha >= 0.5 || exit.Scale >= 0.99 {
		t.Fatalf("expected exit fade & micro-shrink, got %+v", exit)
	}
}

func TestKeystrokeHUDRenderBothThemes(t *testing.T) {
	tmp := t.TempDir()
	imgPath := filepath.Join(tmp, "bg.png")
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	_ = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 320, 180)))
	_ = f.Close()

	ev, err := NewEvaluator(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()

	for _, themeID := range []string{theme.KyotoID, theme.StudioID} {
		tl := &renderir.Timeline{
			ProjectID:   "hud-test-" + themeID,
			ThemeID:     themeID,
			Width:       1920,
			Height:      1080,
			FPS:         renderir.Rational{Num: 60, Den: 1},
			TotalFrames: 180,
			DurationMs:  3000,
			Clips: []renderir.Clip{
				{
					ID:         "seg1",
					Kind:       renderir.ClipSegment,
					StartFrame: 0,
					EndFrame:   180,
					Segment: &renderir.SegmentClip{
						SourcePath:   imgPath,
						SourceKind:   take.SourceImage,
						SourceWidth:  320,
						SourceHeight: 180,
						FrameRect:    renderir.Rect{X: 160, Y: 90, W: 1600, H: 900},
						CornerRadius: 18,
						KeystrokeHUDs: []renderir.KeystrokeHUD{
							{StartFrame: 0, EndFrame: 60, Keys: "⌘⇧P"},
							{StartFrame: 60, EndFrame: 120, Keys: "Space"},
							{StartFrame: 120, EndFrame: 180, Keys: "Halcyon"},
						},
					},
				},
			},
		}
		for _, fr := range []int{3, 25, 70, 140} {
			if _, err := ev.EvalFrame(context.Background(), tl, fr); err != nil {
				t.Fatalf("EvalFrame(%s, f=%d) failed: %v", themeID, fr, err)
			}
		}
	}
}

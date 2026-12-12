package theme

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const (
	DefaultID = "kyoto-paper"
	PondID    = "pond-paper"
	KyotoID   = "kyoto-paper"
	StudioID  = "studio-dark"
)

type Color struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
	A uint8 `json:"a"`
}

func RGBA(r, g, b, a uint8) Color {
	return Color{R: r, G: g, B: b, A: a}
}

func RGB(r, g, b uint8) Color {
	return Color{R: r, G: g, B: b, A: 255}
}

func ParseHexColor(hex string) (Color, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) != 6 && len(s) != 8 {
		return Color{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return Color{}, false
	}
	if len(s) == 6 {
		return RGBA(uint8(v>>16), uint8((v>>8)&0xff), uint8(v&0xff), 255), true
	}
	return RGBA(uint8(v>>24), uint8((v>>16)&0xff), uint8((v>>8)&0xff), uint8(v&0xff)), true
}

// WithAccent returns a copy of Pack harmonized to a product's accent color.
func (p Pack) WithAccent(accent Color) Pack {
	out := p
	out.Stage.Accent = accent
	out.Stage.AccentSoft = RGBA(accent.R, accent.G, accent.B, 42)
	out.Stage.SparkAccent = accent
	if out.Stage.DarkAppearance {
		out.Stage.GlowColor = RGBA(accent.R, accent.G, accent.B, 255)
		out.Stage.GlowSecondary = out.Stage.GlowColor
	} else {
		// Soft pastel mix with warm white for paper glow
		r := uint8((int(accent.R)*45 + 245*55) / 100)
		g := uint8((int(accent.G)*45 + 244*55) / 100)
		b := uint8((int(accent.B)*45 + 240*55) / 100)
		out.Stage.GlowColor = RGBA(r, g, b, 255)
		out.Stage.GlowSecondary = out.Stage.GlowColor
	}
	return out
}

func (c Color) Vec4() [4]float32 {
	a := float32(c.A) / 255.0
	return [4]float32{
		(float32(c.R) / 255.0) * a,
		(float32(c.G) / 255.0) * a,
		(float32(c.B) / 255.0) * a,
		a,
	}
}

func (c Color) StraightVec4() [4]float32 {
	return [4]float32{
		float32(c.R) / 255.0,
		float32(c.G) / 255.0,
		float32(c.B) / 255.0,
		float32(c.A) / 255.0,
	}
}

type StageSpec struct {
	BgTop          Color   `json:"bg_top"`
	BgBottom       Color   `json:"bg_bottom"`
	GlowColor      Color   `json:"glow_color"`
	GlowSecondary  Color   `json:"glow_secondary,omitempty"`
	GlowStrength   float64 `json:"glow_strength"`
	GrainStrength  float64 `json:"grain_strength"`
	Vignette       float64 `json:"vignette"`
	SafeMarginX    float64 `json:"safe_margin_x"`
	SafeMarginY    float64 `json:"safe_margin_y"`
	Accent         Color   `json:"accent"`
	AccentSoft     Color   `json:"accent_soft"`
	SparkAccent    Color   `json:"spark_accent,omitempty"`
	Hairline       Color   `json:"hairline"`
	DarkAppearance bool    `json:"dark_appearance"`
}

type FrameSpec struct {
	CornerRadius     float64 `json:"corner_radius"`
	BorderWidth      float64 `json:"border_width"`
	BorderColor      Color   `json:"border_color"`
	InnerHighlight   Color   `json:"inner_highlight"`
	ShadowColor      Color   `json:"shadow_color"`
	ShadowAmbient    float64 `json:"shadow_ambient"`
	ShadowContact    float64 `json:"shadow_contact"`
	ShadowOffsetY    float64 `json:"shadow_offset_y"`
	TiltDeg          float64 `json:"tilt_deg"`
	SpotlightOpacity float64 `json:"spotlight_opacity"`
	SpotlightFeather float64 `json:"spotlight_feather"`
}

type SpringSpec struct {
	Stiffness float64 `json:"stiffness"`
	Damping   float64 `json:"damping"`
	Mass      float64 `json:"mass"`
}

type MotionSpec struct {
	CameraSpring        SpringSpec `json:"camera_spring"`
	OverlaySpring       SpringSpec `json:"overlay_spring"`
	DefaultTransitionMs int64      `json:"default_transition_ms"`
}

type TypographySpec struct {
	TitleSize    float64 `json:"title_size"`
	SubtitleSize float64 `json:"subtitle_size"`
	EyebrowSize  float64 `json:"eyebrow_size"`
	CalloutTitle float64 `json:"callout_title"`
	CalloutSub   float64 `json:"callout_sub"`
	InkPrimary   Color   `json:"ink_primary"`
	InkSecondary Color   `json:"ink_secondary"`
	InkMuted     Color   `json:"ink_muted"`
	CardBg       Color   `json:"card_bg"`
	CardBorder   Color   `json:"card_border"`
}

type AudioSpec struct {
	MasterGainDB float64 `json:"master_gain_db"`
	MusicDuckDB  float64 `json:"music_duck_db"`
	SFXGainDB    float64 `json:"sfx_gain_db"`
}

type Pack struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Stage      StageSpec      `json:"stage"`
	Frame      FrameSpec      `json:"frame"`
	Motion     MotionSpec     `json:"motion"`
	Typography TypographySpec `json:"typography"`
	Audio      AudioSpec      `json:"audio"`
}

var registry = map[string]Pack{
	PondID: {
		ID:   PondID,
		Name: "Pond Paper",
		Stage: StageSpec{
			BgTop:          RGB(246, 245, 239),         // #F6F5EF warm cotton paper
			BgBottom:       RGB(241, 240, 232),         // #F1F0E8
			GlowColor:      RGBA(221, 240, 246, 255),   // #DDF0F6 watercolor sky-teal wash
			GlowSecondary:  RGBA(238, 244, 216, 255),   // #EEF4D8 tender lotus-leaf green wash
			GlowStrength:   0.56,
			GrainStrength:  0.018,
			Vignette:       0.08,
			SafeMarginX:    0.065,
			SafeMarginY:    0.075,
			Accent:         RGB(53, 124, 153),          // #357C99 lake teal callout accent
			AccentSoft:     RGBA(53, 124, 153, 38),
			SparkAccent:    RGB(200, 90, 58),           // #C85A3A 1% warm maple-red spark
			Hairline:       RGBA(36, 36, 32, 26),       // rgba(36,36,32,0.10) pencil gray
			DarkAppearance: false,
		},
		Frame: FrameSpec{
			CornerRadius:     20,
			BorderWidth:      1.2,
			BorderColor:      RGBA(36, 36, 32, 28),
			InnerHighlight:   RGBA(255, 255, 252, 190),
			ShadowColor:      RGBA(36, 36, 32, 255),
			ShadowAmbient:    0.13,
			ShadowContact:    0.18,
			ShadowOffsetY:    20,
			TiltDeg:          0,
			SpotlightOpacity: 0.40,
			SpotlightFeather: 32,
		},
		Motion: MotionSpec{
			CameraSpring:        SpringSpec{Stiffness: 175, Damping: 25, Mass: 1.0},
			OverlaySpring:       SpringSpec{Stiffness: 215, Damping: 26, Mass: 1.0},
			DefaultTransitionMs: 400,
		},
		Typography: TypographySpec{
			TitleSize:    74,
			SubtitleSize: 28,
			EyebrowSize:  18,
			CalloutTitle: 24,
			CalloutSub:   17,
			InkPrimary:   RGB(36, 36, 32),              // #242420 warm charcoal pencil
			InkSecondary: RGB(100, 99, 92),             // #64635C
			InkMuted:     RGB(150, 148, 139),           // #96948B
			CardBg:       RGBA(255, 255, 252, 240),     // rice-paper white
			CardBorder:   RGBA(36, 36, 32, 26),         // rgba(36,36,32,0.10)
		},
		Audio: AudioSpec{
			MasterGainDB: -1.0,
			MusicDuckDB:  -12.0,
			SFXGainDB:    -6.0,
		},
	},
	KyotoID: {
		ID:   KyotoID,
		Name: "Kyoto Paper",
		Stage: StageSpec{
			BgTop:          RGB(246, 243, 236),
			BgBottom:       RGB(233, 228, 217),
			GlowColor:      RGBA(186, 217, 235, 255),
			GlowStrength:   0.38,
			GrainStrength:  0.022,
			Vignette:       0.12,
			SafeMarginX:    0.065,
			SafeMarginY:    0.075,
			Accent:         RGB(39, 108, 148),
			AccentSoft:     RGBA(39, 108, 148, 36),
			Hairline:       RGBA(28, 36, 46, 26),
			DarkAppearance: false,
		},
		Frame: FrameSpec{
			CornerRadius:     20,
			BorderWidth:      1.25,
			BorderColor:      RGBA(28, 36, 46, 32),
			InnerHighlight:   RGBA(255, 255, 255, 165),
			ShadowColor:      RGBA(20, 29, 41, 255),
			ShadowAmbient:    0.16,
			ShadowContact:    0.22,
			ShadowOffsetY:    22,
			TiltDeg:          0,
			SpotlightOpacity: 0.42,
			SpotlightFeather: 32,
		},
		Motion: MotionSpec{
			CameraSpring:        SpringSpec{Stiffness: 170, Damping: 24, Mass: 1.0},
			OverlaySpring:       SpringSpec{Stiffness: 210, Damping: 26, Mass: 1.0},
			DefaultTransitionMs: 420,
		},
		Typography: TypographySpec{
			TitleSize:    74,
			SubtitleSize: 28,
			EyebrowSize:  18,
			CalloutTitle: 24,
			CalloutSub:   17,
			InkPrimary:   RGB(24, 31, 40),
			InkSecondary: RGB(72, 83, 96),
			InkMuted:     RGB(116, 127, 140),
			CardBg:       RGBA(251, 249, 244, 236),
			CardBorder:   RGBA(28, 36, 46, 30),
		},
		Audio: AudioSpec{
			MasterGainDB: -1.0,
			MusicDuckDB:  -12.0,
			SFXGainDB:    -6.0,
		},
	},
	StudioID: {
		ID:   StudioID,
		Name: "Studio Dark",
		Stage: StageSpec{
			BgTop:          RGB(12, 16, 24),
			BgBottom:       RGB(20, 27, 40),
			GlowColor:      RGBA(56, 130, 212, 255),
			GlowStrength:   0.32,
			GrainStrength:  0.018,
			Vignette:       0.28,
			SafeMarginX:    0.065,
			SafeMarginY:    0.075,
			Accent:         RGB(92, 200, 255),
			AccentSoft:     RGBA(92, 200, 255, 42),
			Hairline:       RGBA(255, 255, 255, 34),
			DarkAppearance: true,
		},
		Frame: FrameSpec{
			CornerRadius:     20,
			BorderWidth:      1.25,
			BorderColor:      RGBA(255, 255, 255, 42),
			InnerHighlight:   RGBA(255, 255, 255, 70),
			ShadowColor:      RGBA(0, 0, 0, 255),
			ShadowAmbient:    0.42,
			ShadowContact:    0.55,
			ShadowOffsetY:    28,
			TiltDeg:          0,
			SpotlightOpacity: 0.56,
			SpotlightFeather: 36,
		},
		Motion: MotionSpec{
			CameraSpring:        SpringSpec{Stiffness: 200, Damping: 26, Mass: 1.0},
			OverlaySpring:       SpringSpec{Stiffness: 230, Damping: 27, Mass: 1.0},
			DefaultTransitionMs: 380,
		},
		Typography: TypographySpec{
			TitleSize:    76,
			SubtitleSize: 28,
			EyebrowSize:  18,
			CalloutTitle: 24,
			CalloutSub:   17,
			InkPrimary:   RGB(244, 247, 252),
			InkSecondary: RGB(166, 180, 198),
			InkMuted:     RGB(115, 130, 152),
			CardBg:       RGBA(18, 24, 36, 232),
			CardBorder:   RGBA(255, 255, 255, 38),
		},
		Audio: AudioSpec{
			MasterGainDB: -1.0,
			MusicDuckDB:  -10.0,
			SFXGainDB:    -5.0,
		},
	},
}

func Get(id string) (Pack, bool) {
	if id == "" {
		id = DefaultID
	}
	p, ok := registry[id]
	return p, ok
}

func MustGet(id string) Pack {
	p, ok := Get(id)
	if !ok {
		panic(fmt.Sprintf("theme: unknown theme %q", id))
	}
	return p
}

func List() []Pack {
	keys := make([]string, 0, len(registry))
	for k := range registry {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]Pack, 0, len(keys))
	for _, k := range keys {
		out = append(out, registry[k])
	}
	return out
}

package renderir

import (
	"math"

	"reel/pkg/take"
)

type Rational struct {
	Num int `json:"num"`
	Den int `json:"den"`
}

func (r Rational) FPS() float64 {
	if r.Den <= 0 {
		return float64(r.Num)
	}
	return float64(r.Num) / float64(r.Den)
}

func (r Rational) MsToFrame(ms int64) int {
	fps := r.FPS()
	if fps <= 0 {
		return 0
	}
	return int(math.Round(float64(ms) * fps / 1000.0))
}

func (r Rational) FrameToMs(frame int) int64 {
	fps := r.FPS()
	if fps <= 0 {
		return 0
	}
	return int64(math.Round(float64(frame) * 1000.0 / fps))
}

type Rect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type ClipKind string

const (
	ClipTitleCard ClipKind = "title_card"
	ClipSegment   ClipKind = "segment"
)

type FocusSource string

const (
	FocusExplicitRect  FocusSource = "explicit_rect"
	FocusUIBounds      FocusSource = "ui_bounds"
	FocusCursorCluster FocusSource = "cursor_cluster"
	FocusFullViewport  FocusSource = "full_viewport"
)

type TitleCardClip struct {
	Eyebrow  string `json:"eyebrow,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Footer   string `json:"footer,omitempty"`
}

type CameraKeyframe struct {
	ID          string              `json:"id"`
	StartFrame  int                 `json:"start_frame"`
	PeakFrame   int                 `json:"peak_frame"`
	HoldEnd     int                 `json:"hold_end_frame"`
	EndFrame    int                 `json:"end_frame"`
	FocusRect   take.NormalizedRect `json:"focus_rect"`
	FocusSource FocusSource         `json:"focus_source"`
	Zoom        float64             `json:"zoom"`
	Spotlight   float64             `json:"spotlight"`
	Continuous  bool                `json:"continuous,omitempty"`
	CenterX     float64             `json:"center_x,omitempty"`
	CenterY     float64             `json:"center_y,omitempty"`
	Ease        string              `json:"ease,omitempty"`
}

type CalloutClip struct {
	ID         string `json:"id"`
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle,omitempty"`
	Position   string `json:"position"`
}

type SpeedSegment struct {
	OutStartMs float64 `json:"out_start_ms"`
	OutEndMs   float64 `json:"out_end_ms"`
	SrcStartMs float64 `json:"src_start_ms"`
	SrcEndMs   float64 `json:"src_end_ms"`
	Rate       float64 `json:"rate"`
}

type TrailPoint struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Alpha float64 `json:"alpha"`
}

type CursorPoint struct {
	Frame       int                  `json:"frame"`
	X           float64              `json:"x"`
	Y           float64              `json:"y"`
	Opacity     float64              `json:"opacity"`
	PressScale  float64              `json:"press_scale"`
	HeadingRad  float64              `json:"heading_rad,omitempty"`
	SpeedNorm   float64              `json:"speed_norm,omitempty"`
	VelX        float64              `json:"vel_x,omitempty"`
	VelY        float64              `json:"vel_y,omitempty"`
	Shape       string               `json:"shape,omitempty"`        // "arrow" | "pointer" | "text"
	ActionLabel string               `json:"action_label,omitempty"` // "Click" | "Type" | "Scroll" | "Hover"
	MagnetRect  *take.NormalizedRect `json:"magnet_rect,omitempty"`
	MagnetGlow  float64              `json:"magnet_glow,omitempty"`
	Trail       []TrailPoint         `json:"trail,omitempty"`
}

type ClickRipple struct {
	Frame          int     `json:"frame"`
	DurationFrames int     `json:"duration_frames"`
	X              float64 `json:"x"`
	Y              float64 `json:"y"`
}

type KeystrokeHUD struct {
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
	Keys       string `json:"keys"`
}

type SegmentClip struct {
	TakeID        string           `json:"take_id"`
	TakeDir       string           `json:"take_dir"`
	SourcePath    string           `json:"source_path"`
	SourceKind    take.SourceKind  `json:"source_kind"`
	SourceWidth   int              `json:"source_width"`
	SourceHeight  int              `json:"source_height"`
	SourceInMs    int64            `json:"source_in_ms"`
	PlaybackRate  float64          `json:"playback_rate"`
	SpeedSegments []SpeedSegment   `json:"speed_segments,omitempty"`
	AccentColor   string           `json:"accent_color,omitempty"`
	FrameRect       Rect             `json:"frame_rect"`
	CornerRadius    float64          `json:"corner_radius"`
	Scale           float64          `json:"scale"`
	PerspectiveTilt bool             `json:"perspective_tilt,omitempty"`
	CameraTrack     []CameraKeyframe `json:"camera_track,omitempty"`
	Callouts        []CalloutClip    `json:"callouts,omitempty"`
	CursorStyle     string           `json:"cursor_style,omitempty"`
	CursorColor     string           `json:"cursor_color,omitempty"`
	CursorLabel     string           `json:"cursor_label,omitempty"`
	CursorMotion    string           `json:"cursor_motion,omitempty"`
	CursorTrail     bool             `json:"cursor_trail,omitempty"`
	CursorHeading     string           `json:"cursor_heading,omitempty"`
	CursorAutoShape   bool             `json:"cursor_auto_shape,omitempty"`
	CursorActionBadge bool             `json:"cursor_action_badge,omitempty"`
	CursorTrack       []CursorPoint    `json:"cursor_track,omitempty"`
	ClickStyle      string           `json:"click_style,omitempty"`
	ClickRipples    []ClickRipple    `json:"click_ripples,omitempty"`
	KeystrokeHUDs []KeystrokeHUD   `json:"keystroke_huds,omitempty"`
}

// OutputMsToSourceMs maps segment-local output milliseconds to source media milliseconds
// using piecewise SpeedSegments when present, or linear PlaybackRate otherwise.
func (s *SegmentClip) OutputMsToSourceMs(localOutMs float64) int64 {
	if localOutMs < 0 {
		localOutMs = 0
	}
	if len(s.SpeedSegments) > 0 {
		for _, seg := range s.SpeedSegments {
			if localOutMs <= seg.OutEndMs || seg == s.SpeedSegments[len(s.SpeedSegments)-1] {
				span := seg.OutEndMs - seg.OutStartMs
				if span <= 0 {
					return int64(math.Round(seg.SrcStartMs))
				}
				t := (localOutMs - seg.OutStartMs) / span
				if t < 0 {
					t = 0
				}
				if t > 1 {
					t = 1
				}
				return int64(math.Round(seg.SrcStartMs + t*(seg.SrcEndMs-seg.SrcStartMs)))
			}
		}
	}
	rate := s.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	return s.SourceInMs + int64(math.Round(localOutMs*rate))
}

type Clip struct {
	ID         string         `json:"id"`
	Kind       ClipKind       `json:"kind"`
	StartFrame int            `json:"start_frame"`
	EndFrame   int            `json:"end_frame"`
	TitleCard  *TitleCardClip `json:"title_card,omitempty"`
	Segment    *SegmentClip   `json:"segment,omitempty"`
}

type TransitionClip struct {
	ID         string `json:"id"`
	Style      string `json:"style"`
	StartFrame int    `json:"start_frame"`
	EndFrame   int    `json:"end_frame"`
	FromClipID string `json:"from_clip_id"`
	ToClipID   string `json:"to_clip_id"`
}

type AudioClip struct {
	ID         string  `json:"id"`
	Path       string  `json:"path"`
	Role       string  `json:"role,omitempty"`
	StartFrame int     `json:"start_frame"`
	EndFrame   int     `json:"end_frame"`
	GainDB     float64 `json:"gain_db"`
	FadeInMs   int64   `json:"fade_in_ms,omitempty"`
	FadeOutMs  int64   `json:"fade_out_ms,omitempty"`
	Loop       bool    `json:"loop,omitempty"`
}

type SampleKind string

const (
	SampleTitle        SampleKind = "title"
	SampleCameraPeak   SampleKind = "camera_peak"
	SampleCallout      SampleKind = "callout"
	SampleCursorRipple SampleKind = "cursor_ripple"
	SampleKeystroke    SampleKind = "keystroke"
	SampleTransition   SampleKind = "transition"
	SampleSegment      SampleKind = "segment"
	SampleEnd          SampleKind = "end"
)

type SamplePoint struct {
	NodeID string     `json:"node_id"`
	Label  string     `json:"label"`
	Kind   SampleKind `json:"kind"`
	Frame  int        `json:"frame"`
	TimeMs int64      `json:"time_ms"`
}

type DiagnosticSeverity string

const (
	SeverityError   DiagnosticSeverity = "error"
	SeverityWarning DiagnosticSeverity = "warning"
	SeverityInfo    DiagnosticSeverity = "info"
)

type Diagnostic struct {
	Severity DiagnosticSeverity `json:"severity"`
	Code     string             `json:"code"`
	NodeID   string             `json:"node_id,omitempty"`
	Message  string             `json:"message"`
}

type Timeline struct {
	ProjectID       string           `json:"project_id"`
	Title           string           `json:"title"`
	ThemeID         string           `json:"theme_id"`
	Wallpaper       string           `json:"wallpaper,omitempty"`
	Width           int              `json:"width"`
	Height          int              `json:"height"`
	FPS             Rational         `json:"fps"`
	TotalFrames     int              `json:"total_frames"`
	DurationMs      int64            `json:"duration_ms"`
	SafeArea        Rect             `json:"safe_area"`
	Clips           []Clip           `json:"clips"`
	Transitions     []TransitionClip `json:"transitions,omitempty"`
	AudioMix        []AudioClip      `json:"audio_mix,omitempty"`
	SemanticSamples []SamplePoint    `json:"semantic_samples,omitempty"`
}

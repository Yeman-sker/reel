package authoring

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"reel/pkg/take"
)

const SchemaVersion = 1

type AspectRatio string

const (
	Aspect16x9   AspectRatio = "16:9"
	Aspect9x16   AspectRatio = "9:16"
	Aspect1x1    AspectRatio = "1:1"
	AspectPoster AspectRatio = "poster" // 1:√2 ISO print poster ratio (1080x1530)
)

// NormalizeAspect maps user-facing aspect ratio aliases (including "1:1.414", "1:sqrt2", "poster")
// to a canonical AspectRatio.
func NormalizeAspect(raw string) AspectRatio {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "9:16":
		return Aspect9x16
	case "1:1":
		return Aspect1x1
	case "poster", "1:1.414", "1:sqrt2", "1:√2", "a4":
		return AspectPoster
	default:
		return Aspect16x9
	}
}

type OutputSpec struct {
	Width  int         `json:"width,omitempty"`
	Height int         `json:"height,omitempty"`
	FPSNum int         `json:"fps_num,omitempty"`
	FPSDen int         `json:"fps_den,omitempty"`
	Aspect AspectRatio `json:"aspect,omitempty"`
	Codec  string      `json:"codec,omitempty"`
}

func (o OutputSpec) Resolved() (w, h, fpsNum, fpsDen int) {
	fpsNum = o.FPSNum
	fpsDen = o.FPSDen
	if fpsNum <= 0 {
		fpsNum = 60
	}
	if fpsDen <= 0 {
		fpsDen = 1
	}
	if o.Width > 0 && o.Height > 0 {
		return o.Width, o.Height, fpsNum, fpsDen
	}
	switch NormalizeAspect(string(o.Aspect)) {
	case Aspect9x16:
		return 1080, 1920, fpsNum, fpsDen
	case Aspect1x1:
		return 1080, 1080, fpsNum, fpsDen
	case AspectPoster:
		return 1080, 1530, fpsNum, fpsDen
	default:
		return 1920, 1080, fpsNum, fpsDen
	}
}

type NodeKind string

const (
	NodeTitleCard   NodeKind = "title_card"
	NodeSegment     NodeKind = "segment"
	NodeTransition  NodeKind = "transition"
	NodeSequence    NodeKind = "sequence"
	NodeSequenceRef NodeKind = "sequence_ref"
)

type TitleCardSpec struct {
	Eyebrow  string `json:"eyebrow,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Footer   string `json:"footer,omitempty"`
}

type CameraCue struct {
	ID         string               `json:"id"`
	At         string               `json:"at,omitempty"`
	DurationMs int64                `json:"duration_ms"`
	HoldMs     int64                `json:"hold_ms,omitempty"`
	FocusRect  *take.NormalizedRect `json:"focus_rect,omitempty"`
	TargetUI   string               `json:"target_ui,omitempty"`
	MarkerID   string               `json:"marker_id,omitempty"`
	Zoom       float64              `json:"zoom,omitempty"`
	Spotlight  float64              `json:"spotlight,omitempty"`
}

// CameraPoint is a normalized [0,1]x[0,1] composition center for continuous camera choreography.
type CameraPoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CameraPose defines one continuous cinematography keyframe in a segment's camera_path.
// Adjacent poses transition directly from pose-to-pose without snapping back to 1.0x.
type CameraPose struct {
	ID           string               `json:"id"`
	At           string               `json:"at,omitempty"`
	HoldMs       int64                `json:"hold_ms,omitempty"`
	TransitionMs int64                `json:"transition_ms,omitempty"` // default 800ms
	Zoom         float64              `json:"zoom,omitempty"`          // default 1.0
	Center       *CameraPoint         `json:"center,omitempty"`
	FocusRect    *take.NormalizedRect `json:"focus_rect,omitempty"`
	TargetUI     string               `json:"target_ui,omitempty"`
	MarkerID     string               `json:"marker_id,omitempty"`
	Spotlight    float64              `json:"spotlight,omitempty"`
	Ease         string               `json:"ease,omitempty"` // "min_jerk" (default) | "smoothstep" | "linear"
}

type CalloutSpec struct {
	ID         string `json:"id"`
	At         string `json:"at,omitempty"`
	DurationMs int64  `json:"duration_ms"`
	Title      string `json:"title"`
	Subtitle   string `json:"subtitle,omitempty"`
	Position   string `json:"position,omitempty"`
}

type SpeedRampSpec struct {
	FromMs int64   `json:"from_ms"`
	ToMs   int64   `json:"to_ms"`
	Rate   float64 `json:"rate"`
}

type SegmentSpec struct {
	Take             string          `json:"take"`
	InMs             int64           `json:"in_ms,omitempty"`
	OutMs            int64           `json:"out_ms,omitempty"`
	PlaybackRate     float64         `json:"playback_rate,omitempty"`
	SpeedRamps       []SpeedRampSpec `json:"speed_ramps,omitempty"`
	ShowCursor       *bool           `json:"show_cursor,omitempty"`
	CursorStyle      string          `json:"cursor_style,omitempty"`
	CursorColor      string          `json:"cursor_color,omitempty"`
	CursorLabel      string          `json:"cursor_label,omitempty"`
	CursorMotion     string          `json:"cursor_motion,omitempty"`
	CursorTrail      *bool           `json:"cursor_trail,omitempty"`
	CursorHeading     string          `json:"cursor_heading,omitempty"`
	CursorAutoShape   *bool           `json:"cursor_auto_shape,omitempty"`
	CursorActionBadge *bool           `json:"cursor_action_badge,omitempty"`
	ShowRipples      *bool           `json:"show_ripples,omitempty"`
	ClickStyle       string          `json:"click_style,omitempty"`
	ClickSFX         *bool           `json:"click_sfx,omitempty"`
	ShowKeystrokes   *bool           `json:"show_keystrokes,omitempty"`
	UseProductAccent *bool           `json:"use_product_accent,omitempty"`
	PerspectiveTilt  *bool           `json:"perspective_tilt,omitempty"`
	Camera           []CameraCue     `json:"camera,omitempty"`
	CameraPath       []CameraPose    `json:"camera_path,omitempty"`
	Callouts         []CalloutSpec   `json:"callouts,omitempty"`
}

type TransitionStyle string

const (
	TransitionCrossfade TransitionStyle = "crossfade"
	TransitionSlideLeft TransitionStyle = "slide_left"
	TransitionSlidePush TransitionStyle = "slide_push"
	TransitionZoomBlur  TransitionStyle = "zoom_blur"
	TransitionZoomCut   TransitionStyle = "zoom_cut"
)

type TransitionSpec struct {
	Style      TransitionStyle `json:"style"`
	DurationMs int64           `json:"duration_ms,omitempty"`
}

type SequenceSpec struct {
	Children []Node `json:"children"`
}

type SequenceRefSpec struct {
	Path string `json:"path"`
}

type Node struct {
	ID          string           `json:"id"`
	Kind        NodeKind         `json:"kind"`
	Start       string           `json:"start,omitempty"`
	DurationMs  int64            `json:"duration_ms,omitempty"`
	SnapToBeat  bool             `json:"snap_to_beat,omitempty"`
	TitleCard   *TitleCardSpec   `json:"title_card,omitempty"`
	Segment     *SegmentSpec     `json:"segment,omitempty"`
	Transition  *TransitionSpec  `json:"transition,omitempty"`
	Sequence    *SequenceSpec    `json:"sequence,omitempty"`
	SequenceRef *SequenceRefSpec `json:"sequence_ref,omitempty"`
}

type BeatGridSpec struct {
	BPM             float64 `json:"bpm,omitempty"`
	OffsetMs        int64   `json:"offset_ms,omitempty"`
	BeatsMs         []int64 `json:"beats_ms,omitempty"`
	SnapToleranceMs int64   `json:"snap_tolerance_ms,omitempty"`
	SnapCuts        bool    `json:"snap_cuts,omitempty"`
}

type AudioTrack struct {
	ID         string  `json:"id"`
	Path       string  `json:"path"`
	Role       string  `json:"role,omitempty"` // "bgm" (default), "sfx", "voiceover"
	Start      string  `json:"start,omitempty"`
	DurationMs int64   `json:"duration_ms,omitempty"`
	GainDB     float64 `json:"gain_db,omitempty"`
	FadeInMs   int64   `json:"fade_in_ms,omitempty"`
	FadeOutMs  int64   `json:"fade_out_ms,omitempty"`
	Loop       bool    `json:"loop,omitempty"`
}

type NodeOverride struct {
	Scale        *float64             `json:"scale,omitempty"`
	FocusRect    *take.NormalizedRect `json:"focus_rect,omitempty"`
	StartDeltaMs *int64               `json:"start_delta_ms,omitempty"`
	EndDeltaMs   *int64               `json:"end_delta_ms,omitempty"`
	Zoom         *float64             `json:"zoom,omitempty"`
	Spotlight    *float64             `json:"spotlight,omitempty"`
	Title        *string              `json:"title,omitempty"`
	Subtitle     *string              `json:"subtitle,omitempty"`
	Disabled     *bool                `json:"disabled,omitempty"`
}

type Project struct {
	SchemaVersion    int                     `json:"schema_version"`
	ID               string                  `json:"id"`
	Title            string                  `json:"title"`
	Theme            string                  `json:"theme,omitempty"`
	BPM              float64                 `json:"bpm,omitempty"`
	BeatGrid         *BeatGridSpec           `json:"beat_grid,omitempty"`
	ShowCursor       *bool                   `json:"show_cursor,omitempty"`
	CursorStyle      string                  `json:"cursor_style,omitempty"`
	CursorColor      string                  `json:"cursor_color,omitempty"`
	CursorLabel      string                  `json:"cursor_label,omitempty"`
	CursorMotion     string                  `json:"cursor_motion,omitempty"`
	CursorTrail      *bool                   `json:"cursor_trail,omitempty"`
	CursorHeading     string                  `json:"cursor_heading,omitempty"`
	CursorAutoShape   *bool                   `json:"cursor_auto_shape,omitempty"`
	CursorActionBadge *bool                   `json:"cursor_action_badge,omitempty"`
	ShowRipples      *bool                   `json:"show_ripples,omitempty"`
	ClickStyle       string                  `json:"click_style,omitempty"`
	ClickSFX         *bool                   `json:"click_sfx,omitempty"`
	ShowKeystrokes   *bool                   `json:"show_keystrokes,omitempty"`
	UseProductAccent *bool                   `json:"use_product_accent,omitempty"`
	PerspectiveTilt  *bool                   `json:"perspective_tilt,omitempty"`
	Wallpaper        string                  `json:"wallpaper,omitempty"`
	Output           OutputSpec              `json:"output"`
	Takes            map[string]string       `json:"takes"`
	Composition      []Node                  `json:"composition"`
	AudioTracks      []AudioTrack            `json:"audio_tracks,omitempty"`
	Overrides        map[string]NodeOverride `json:"overrides,omitempty"`
}

func (p *Project) Validate() error {
	if p.SchemaVersion != 0 && p.SchemaVersion != SchemaVersion {
		return fmt.Errorf("authoring: unsupported schema_version %d (want %d)", p.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("authoring: project.id is required")
	}
	if len(p.Composition) == 0 {
		return errors.New("authoring: composition must not be empty")
	}
	seen := make(map[string]struct{})
	return validateNodes(p.Composition, seen)
}

func validateNodes(nodes []Node, seen map[string]struct{}) error {
	for i, n := range nodes {
		if strings.TrimSpace(n.ID) == "" {
			return fmt.Errorf("authoring: node[%d] missing id", i)
		}
		if _, dup := seen[n.ID]; dup {
			return fmt.Errorf("authoring: duplicate node id %q", n.ID)
		}
		seen[n.ID] = struct{}{}
		switch n.Kind {
		case NodeTitleCard:
			if n.TitleCard == nil {
				return fmt.Errorf("authoring: title_card node %q missing title_card spec", n.ID)
			}
		case NodeSegment:
			if n.Segment == nil {
				return fmt.Errorf("authoring: segment node %q missing segment spec", n.ID)
			}
			for j, cue := range n.Segment.Camera {
				if cue.ID != "" {
					if _, dup := seen[cue.ID]; dup {
						return fmt.Errorf("authoring: duplicate camera cue id %q", cue.ID)
					}
					seen[cue.ID] = struct{}{}
				} else if cue.DurationMs < 0 {
					return fmt.Errorf("authoring: segment %q camera[%d] negative duration", n.ID, j)
				}
			}
			for _, co := range n.Segment.Callouts {
				if co.ID != "" {
					if _, dup := seen[co.ID]; dup {
						return fmt.Errorf("authoring: duplicate callout id %q", co.ID)
					}
					seen[co.ID] = struct{}{}
				}
			}
		case NodeTransition:
			if n.Transition == nil {
				return fmt.Errorf("authoring: transition node %q missing transition spec", n.ID)
			}
		case NodeSequence:
			if n.Sequence == nil {
				return fmt.Errorf("authoring: sequence node %q missing sequence spec", n.ID)
			}
			if err := validateNodes(n.Sequence.Children, seen); err != nil {
				return err
			}
		case NodeSequenceRef:
			if n.SequenceRef == nil || strings.TrimSpace(n.SequenceRef.Path) == "" {
				return fmt.Errorf("authoring: sequence_ref node %q missing sequence_ref.path", n.ID)
			}
		default:
			return fmt.Errorf("authoring: node %q unknown kind %q", n.ID, n.Kind)
		}
	}
	return nil
}

func LoadProject(path string) (*Project, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("authoring: read %s: %w", path, err)
	}
	var p Project
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("authoring: decode %s: %w", path, err)
	}
	if p.SchemaVersion == 0 {
		p.SchemaVersion = SchemaVersion
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &p, nil
}

func SaveProject(path string, p *Project) error {
	if p.SchemaVersion == 0 {
		p.SchemaVersion = SchemaVersion
	}
	if err := p.Validate(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("authoring: encode project: %w", err)
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o644)
}

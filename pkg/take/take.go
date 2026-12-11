package take

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const SchemaVersion = 1

type SourceKind string

const (
	SourceImage SourceKind = "image"
	SourceVideo SourceKind = "video"
)

type NormalizedRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r NormalizedRect) Valid() bool {
	if r.W <= 0 || r.H <= 0 {
		return false
	}
	if r.X < 0 || r.Y < 0 || r.X > 1 || r.Y > 1 {
		return false
	}
	if r.X+r.W > 1.0001 || r.Y+r.H > 1.0001 {
		return false
	}
	return true
}

func (r NormalizedRect) Clamp() NormalizedRect {
	x := clamp01(r.X)
	y := clamp01(r.Y)
	w := r.W
	h := r.H
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	if x+w > 1 {
		w = 1 - x
	}
	if y+h > 1 {
		h = 1 - y
	}
	return NormalizedRect{X: x, Y: y, W: w, H: h}
}

func (r NormalizedRect) Center() (float64, float64) {
	return r.X + r.W/2, r.Y + r.H/2
}

type SourceSpec struct {
	Kind        SourceKind `json:"kind"`
	Path        string     `json:"path"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	FPSNum      int        `json:"fps_num,omitempty"`
	FPSDen      int        `json:"fps_den,omitempty"`
	DurationMs  int64      `json:"duration_ms"`
	ScaleFactor float64    `json:"scale_factor,omitempty"`
	HasAudio    bool       `json:"has_audio,omitempty"`
	AudioPath   string     `json:"audio_path,omitempty"`
}

type ProductMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Tagline     string `json:"tagline,omitempty"`
	AccentColor string `json:"accent_color,omitempty"`
	Revision    string `json:"revision,omitempty"`
}

type ProxyMeta struct {
	ContactSheet string `json:"contact_sheet,omitempty"`
}

type Manifest struct {
	SchemaVersion int          `json:"schema_version"`
	ID            string       `json:"id"`
	CreatedAt     string       `json:"created_at"`
	Source        SourceSpec   `json:"source"`
	Product       *ProductMeta `json:"product,omitempty"`
	Proxy         ProxyMeta    `json:"proxy,omitempty"`
}

type EventKind string

const (
	EventMove   EventKind = "move"
	EventClick  EventKind = "click"
	EventScroll EventKind = "scroll"
	EventKey    EventKind = "key"
)

type Event struct {
	TMs      int64           `json:"t_ms"`
	Kind     EventKind       `json:"kind"`
	X        float64         `json:"x"`
	Y        float64         `json:"y"`
	Button   string          `json:"button,omitempty"`
	Key      string          `json:"key,omitempty"`
	UIBounds *NormalizedRect `json:"ui_bounds,omitempty"`
}

type Marker struct {
	ID       string          `json:"id"`
	TMs      int64           `json:"t_ms"`
	Label    string          `json:"label,omitempty"`
	UIBounds *NormalizedRect `json:"ui_bounds,omitempty"`
	Note     string          `json:"note,omitempty"`
}

type UIElement struct {
	ID       string         `json:"id"`
	Role     string         `json:"role,omitempty"`
	Tag      string         `json:"tag,omitempty"`
	Text     string         `json:"text,omitempty"`
	Selector string         `json:"selector,omitempty"`
	Bounds   NormalizedRect `json:"bounds"`
}

type Bundle struct {
	Dir      string      `json:"dir"`
	Manifest Manifest    `json:"manifest"`
	Events   []Event     `json:"events,omitempty"`
	Markers  []Marker    `json:"markers,omitempty"`
	UIBounds []UIElement `json:"ui_bounds,omitempty"`
}

type Summary struct {
	Dir           string       `json:"dir"`
	ID            string       `json:"id"`
	Source        SourceSpec   `json:"source"`
	Product       *ProductMeta `json:"product,omitempty"`
	EventCount    int          `json:"event_count"`
	MarkerCount   int          `json:"marker_count"`
	UIBoundsCount int          `json:"ui_bounds_count"`
	Markers       []Marker     `json:"markers,omitempty"`
	ContactSheet  string       `json:"contact_sheet,omitempty"`
}

func (b *Bundle) MediaPath() string {
	if filepath.IsAbs(b.Manifest.Source.Path) {
		return b.Manifest.Source.Path
	}
	return filepath.Join(b.Dir, b.Manifest.Source.Path)
}

func (b *Bundle) ContactSheetPath() string {
	if b.Manifest.Proxy.ContactSheet == "" {
		return ""
	}
	if filepath.IsAbs(b.Manifest.Proxy.ContactSheet) {
		return b.Manifest.Proxy.ContactSheet
	}
	return filepath.Join(b.Dir, b.Manifest.Proxy.ContactSheet)
}

func (b *Bundle) FindMarker(id string) (Marker, bool) {
	for _, m := range b.Markers {
		if m.ID == id {
			return m, true
		}
	}
	return Marker{}, false
}

func (b *Bundle) FindUIBound(id string) (UIElement, bool) {
	for _, el := range b.UIBounds {
		if el.ID == id {
			return el, true
		}
	}
	for _, el := range b.UIBounds {
		if strings.EqualFold(el.ID, id) || strings.EqualFold(el.Text, id) {
			return el, true
		}
	}
	return UIElement{}, false
}

func (b *Bundle) Summary() Summary {
	return Summary{
		Dir:           b.Dir,
		ID:            b.Manifest.ID,
		Source:        b.Manifest.Source,
		Product:       b.Manifest.Product,
		EventCount:    len(b.Events),
		MarkerCount:   len(b.Markers),
		UIBoundsCount: len(b.UIBounds),
		Markers:       b.Markers,
		ContactSheet:  b.ContactSheetPath(),
	}
}

func (m *Manifest) Validate() error {
	if m.SchemaVersion != SchemaVersion {
		return fmt.Errorf("take: unsupported schema_version %d (want %d)", m.SchemaVersion, SchemaVersion)
	}
	if strings.TrimSpace(m.ID) == "" {
		return errors.New("take: manifest.id is required")
	}
	if m.Source.Kind != SourceImage && m.Source.Kind != SourceVideo {
		return fmt.Errorf("take: invalid source.kind %q", m.Source.Kind)
	}
	if strings.TrimSpace(m.Source.Path) == "" {
		return errors.New("take: source.path is required")
	}
	if m.Source.Width <= 0 || m.Source.Height <= 0 {
		return fmt.Errorf("take: invalid source dimensions %dx%d", m.Source.Width, m.Source.Height)
	}
	if m.Source.DurationMs < 0 {
		return fmt.Errorf("take: negative source.duration_ms %d", m.Source.DurationMs)
	}
	if m.Source.FPSNum < 0 || m.Source.FPSDen < 0 {
		return errors.New("take: negative fps rational")
	}
	return nil
}

func ValidateEvents(events []Event) error {
	var prev int64 = -1
	for i, ev := range events {
		if ev.TMs < 0 {
			return fmt.Errorf("take: event[%d] negative t_ms %d", i, ev.TMs)
		}
		if prev >= 0 && ev.TMs < prev {
			return fmt.Errorf("take: event[%d] non-monotonic t_ms %d < %d", i, ev.TMs, prev)
		}
		prev = ev.TMs
		if ev.X < 0 || ev.X > 1 || ev.Y < 0 || ev.Y > 1 {
			return fmt.Errorf("take: event[%d] coords (%v,%v) out of [0,1]", i, ev.X, ev.Y)
		}
		if ev.UIBounds != nil && !ev.UIBounds.Valid() {
			return fmt.Errorf("take: event[%d] invalid ui_bounds %+v", i, *ev.UIBounds)
		}
	}
	return nil
}

func ValidateMarkers(markers []Marker) error {
	seen := make(map[string]struct{}, len(markers))
	for i, m := range markers {
		if strings.TrimSpace(m.ID) == "" {
			return fmt.Errorf("take: marker[%d] empty id", i)
		}
		if _, dup := seen[m.ID]; dup {
			return fmt.Errorf("take: duplicate marker id %q", m.ID)
		}
		seen[m.ID] = struct{}{}
		if m.TMs < 0 {
			return fmt.Errorf("take: marker %q negative t_ms %d", m.ID, m.TMs)
		}
		if m.UIBounds != nil && !m.UIBounds.Valid() {
			return fmt.Errorf("take: marker %q invalid ui_bounds %+v", m.ID, *m.UIBounds)
		}
	}
	return nil
}

func Load(dir string) (*Bundle, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("take: resolve dir: %w", err)
	}

	rawManifest, err := os.ReadFile(filepath.Join(absDir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("take: read manifest.json: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(rawManifest, &m); err != nil {
		return nil, fmt.Errorf("take: decode manifest.json: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}

	b := &Bundle{Dir: absDir, Manifest: m}
	if _, err := os.Stat(b.MediaPath()); err != nil {
		return nil, fmt.Errorf("take: media file missing %s: %w", b.MediaPath(), err)
	}

	eventsPath := filepath.Join(absDir, "telemetry", "events.jsonl")
	if rawEvents, err := os.ReadFile(eventsPath); err == nil {
		events, err := parseEventsJSONL(rawEvents)
		if err != nil {
			return nil, err
		}
		if err := ValidateEvents(events); err != nil {
			return nil, err
		}
		b.Events = events
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("take: read events.jsonl: %w", err)
	}

	markersPath := filepath.Join(absDir, "telemetry", "markers.json")
	if rawMarkers, err := os.ReadFile(markersPath); err == nil {
		var markers []Marker
		if err := json.Unmarshal(rawMarkers, &markers); err != nil {
			return nil, fmt.Errorf("take: decode markers.json: %w", err)
		}
		if err := ValidateMarkers(markers); err != nil {
			return nil, err
		}
		b.Markers = markers
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("take: read markers.json: %w", err)
	}

	uiBoundsPath := filepath.Join(absDir, "telemetry", "ui_bounds.json")
	if rawUI, err := os.ReadFile(uiBoundsPath); err == nil {
		var elems []UIElement
		if err := json.Unmarshal(rawUI, &elems); err != nil {
			return nil, fmt.Errorf("take: decode ui_bounds.json: %w", err)
		}
		b.UIBounds = elems
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("take: read ui_bounds.json: %w", err)
	}

	return b, nil
}

func Write(dir string, b *Bundle) error {
	if b == nil {
		return errors.New("take: nil bundle")
	}
	if b.Manifest.SchemaVersion == 0 {
		b.Manifest.SchemaVersion = SchemaVersion
	}
	if b.Manifest.CreatedAt == "" {
		b.Manifest.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if err := b.Manifest.Validate(); err != nil {
		return err
	}
	if err := ValidateEvents(b.Events); err != nil {
		return err
	}
	if err := ValidateMarkers(b.Markers); err != nil {
		return err
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("take: resolve dir: %w", err)
	}
	for _, sub := range []string{"", "media", "telemetry", "proxy"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), 0o755); err != nil {
			return fmt.Errorf("take: mkdir %s: %w", sub, err)
		}
	}

	manifestBytes, err := json.MarshalIndent(b.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("take: encode manifest: %w", err)
	}
	manifestBytes = append(manifestBytes, '\n')
	if err := os.WriteFile(filepath.Join(absDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return fmt.Errorf("take: write manifest.json: %w", err)
	}

	var evBuf strings.Builder
	for _, ev := range b.Events {
		line, err := json.Marshal(ev)
		if err != nil {
			return fmt.Errorf("take: encode event: %w", err)
		}
		evBuf.Write(line)
		evBuf.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(absDir, "telemetry", "events.jsonl"), []byte(evBuf.String()), 0o644); err != nil {
		return fmt.Errorf("take: write events.jsonl: %w", err)
	}

	markers := b.Markers
	if markers == nil {
		markers = []Marker{}
	}
	markerBytes, err := json.MarshalIndent(markers, "", "  ")
	if err != nil {
		return fmt.Errorf("take: encode markers: %w", err)
	}
	markerBytes = append(markerBytes, '\n')
	if err := os.WriteFile(filepath.Join(absDir, "telemetry", "markers.json"), markerBytes, 0o644); err != nil {
		return fmt.Errorf("take: write markers.json: %w", err)
	}

	if len(b.UIBounds) > 0 {
		uiBytes, err := json.MarshalIndent(b.UIBounds, "", "  ")
		if err != nil {
			return fmt.Errorf("take: encode ui_bounds: %w", err)
		}
		uiBytes = append(uiBytes, '\n')
		if err := os.WriteFile(filepath.Join(absDir, "telemetry", "ui_bounds.json"), uiBytes, 0o644); err != nil {
			return fmt.Errorf("take: write ui_bounds.json: %w", err)
		}
	}

	b.Dir = absDir
	return nil
}

func parseEventsJSONL(data []byte) ([]Event, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var out []Event
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("take: events.jsonl line %d: %w", lineNum, err)
		}
		out = append(out, ev)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("take: scan events.jsonl: %w", err)
	}
	return out, nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

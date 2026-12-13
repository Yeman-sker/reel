package capture

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type ActionKind string

const (
	ActionWait   ActionKind = "wait"
	ActionHover  ActionKind = "hover"
	ActionClick  ActionKind = "click"
	ActionType   ActionKind = "type"
	ActionScroll ActionKind = "scroll"
	ActionMark   ActionKind = "mark"
)

// ActionStep is a single declarative action executed during automated Web/CDP recording.
type ActionStep struct {
	Action     ActionKind `json:"action"`
	Ms         int64      `json:"ms,omitempty"`
	DurationMs int64      `json:"duration_ms,omitempty"`
	Selector   string     `json:"selector,omitempty"`
	X          *float64   `json:"x,omitempty"` // normalized [0,1]
	Y          *float64   `json:"y,omitempty"` // normalized [0,1]
	Text       string     `json:"text,omitempty"`
	DY         float64    `json:"dy,omitempty"`
	Label      string     `json:"label,omitempty"`
	Note       string     `json:"note,omitempty"`
}

// ActionScript is a declarative sequence of actions for headless Web recording.
type ActionScript struct {
	Actions []ActionStep `json:"actions"`
}

// ParseActionScript parses either {"actions":[...]} or a top-level [...] JSON array.
func ParseActionScript(raw []byte) ([]ActionStep, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("capture: empty action script")
	}
	var steps []ActionStep
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &steps); err != nil {
			return nil, fmt.Errorf("capture: parse action script array: %w", err)
		}
	} else {
		var wrapper ActionScript
		if err := json.Unmarshal(raw, &wrapper); err != nil {
			return nil, fmt.Errorf("capture: parse action script object: %w", err)
		}
		steps = wrapper.Actions
	}
	if err := ValidateActionSteps(steps); err != nil {
		return nil, err
	}
	return steps, nil
}

// LoadActionScript reads and validates an action script JSON file.
func LoadActionScript(path string) ([]ActionStep, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("capture: read action script %s: %w", path, err)
	}
	return ParseActionScript(raw)
}

// ValidateActionSteps ensures every action step has a valid kind and required parameters.
func ValidateActionSteps(steps []ActionStep) error {
	for i, st := range steps {
		switch st.Action {
		case ActionWait:
			if st.Ms <= 0 && st.DurationMs <= 0 {
				return fmt.Errorf("capture: action[%d] (wait) requires positive ms or duration_ms", i)
			}
		case ActionHover, ActionClick:
			if strings.TrimSpace(st.Selector) == "" && (st.X == nil || st.Y == nil) {
				return fmt.Errorf("capture: action[%d] (%s) requires selector or (x, y)", i, st.Action)
			}
		case ActionType:
			if st.Text == "" {
				return fmt.Errorf("capture: action[%d] (type) requires non-empty text", i)
			}
		case ActionScroll:
			if st.DY == 0 {
				return fmt.Errorf("capture: action[%d] (scroll) requires non-zero dy", i)
			}
		case ActionMark:
			if strings.TrimSpace(st.Label) == "" {
				return fmt.Errorf("capture: action[%d] (mark) requires non-empty label", i)
			}
		default:
			return fmt.Errorf("capture: action[%d] has unsupported action %q", i, st.Action)
		}
	}
	return nil
}

// ScriptWaiter is optionally implemented by CaptureSession when running an ActionScript.
type ScriptWaiter interface {
	WaitScript(done <-chan struct{}) error
}

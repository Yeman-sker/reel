package capture

import (
	"fmt"
	"strings"
	"unicode"

	"reel/pkg/take"
)

// RawAXNode is a raw macOS Accessibility element extracted prior to normalization.
type RawAXNode struct {
	Role        string
	Title       string
	Description string
	Identifier  string
	X, Y, W, H  float64
}

var semanticAXRoles = map[string]bool{
	"AXButton":      true,
	"AXRadioButton": true,
	"AXCheckBox":    true,
	"AXTab":         true,
	"AXPopUpButton": true,
	"AXSlider":      true,
	"AXTextField":   true,
	"AXToolbar":     true,
}

func isSemanticAXNode(n RawAXNode) bool {
	if semanticAXRoles[n.Role] {
		return true
	}
	if n.Role == "AXGroup" {
		return strings.TrimSpace(n.Identifier) != "" ||
			strings.TrimSpace(n.Title) != "" ||
			strings.TrimSpace(n.Description) != ""
	}
	return false
}

func axSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 48 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// NormalizeAXNodes filters semantic accessibility nodes, normalizes their bounds
// relative to winBounds into [0,1]x[0,1], and assigns stable unique slug IDs.
func NormalizeAXNodes(nodes []RawAXNode, winBounds Region) []take.UIElement {
	if !winBounds.Valid() || len(nodes) == 0 {
		return nil
	}
	seenIDs := make(map[string]int, len(nodes))
	out := make([]take.UIElement, 0, len(nodes))

	for _, n := range nodes {
		if !isSemanticAXNode(n) {
			continue
		}
		if n.W <= 1 || n.H <= 1 {
			continue
		}
		// Compute intersection with recording window before normalizing.
		x0 := max(n.X, winBounds.X)
		y0 := max(n.Y, winBounds.Y)
		x1 := min(n.X+n.W, winBounds.X+winBounds.W)
		y1 := min(n.Y+n.H, winBounds.Y+winBounds.H)
		if x1 <= x0 || y1 <= y0 {
			continue
		}

		rect := take.NormalizedRect{
			X: (x0 - winBounds.X) / winBounds.W,
			Y: (y0 - winBounds.Y) / winBounds.H,
			W: (x1 - x0) / winBounds.W,
			H: (y1 - y0) / winBounds.H,
		}.Clamp()
		if !rect.Valid() || rect.W < 0.003 || rect.H < 0.003 {
			continue
		}

		label := strings.TrimSpace(n.Title)
		if label == "" {
			label = strings.TrimSpace(n.Description)
		}
		base := axSlug(n.Identifier)
		if base == "" {
			base = axSlug(label)
		}
		if base == "" {
			roleShort := strings.TrimPrefix(n.Role, "AX")
			base = axSlug(roleShort)
		}
		if base == "" {
			base = "element"
		}

		seenIDs[base]++
		id := base
		if seenIDs[base] > 1 {
			id = fmt.Sprintf("%s-%d", base, seenIDs[base])
		}

		out = append(out, take.UIElement{
			ID:     id,
			Role:   n.Role,
			Text:   label,
			Bounds: rect,
		})
	}
	return out
}

// MergeUIElements merges multiple UIElement snapshots deduplicating by ID,
// keeping the latest bounds when the same ID appears in later snapshots.
func MergeUIElements(groups ...[]take.UIElement) []take.UIElement {
	indexByID := make(map[string]int)
	var out []take.UIElement
	for _, grp := range groups {
		for _, el := range grp {
			if el.ID == "" || !el.Bounds.Valid() {
				continue
			}
			if idx, exists := indexByID[el.ID]; exists {
				out[idx] = el
			} else {
				indexByID[el.ID] = len(out)
				out = append(out, el)
			}
		}
	}
	return out
}

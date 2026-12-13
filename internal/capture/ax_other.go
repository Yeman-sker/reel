//go:build !darwin

package capture

import "reel/pkg/take"

// CaptureAXUIElements is a no-op stub on non-darwin platforms.
func CaptureAXUIElements(_ int, _ Region) ([]take.UIElement, bool) {
	return nil, false
}

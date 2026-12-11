//go:build !darwin

package capture

import (
	"context"
	"fmt"
)

type unsupportedCapturer struct{}

func NewDefaultCapturer() Capturer {
	return &unsupportedCapturer{}
}

func (u *unsupportedCapturer) ListWindows(_ context.Context) ([]WindowInfo, error) {
	return nil, fmt.Errorf("capture: native window discovery is only supported on macOS")
}

func (u *unsupportedCapturer) Start(_ context.Context, _ RecordConfig) (CaptureSession, error) {
	return nil, fmt.Errorf("capture: native screen recording is only supported on macOS")
}

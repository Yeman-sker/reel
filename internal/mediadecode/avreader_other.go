//go:build !darwin

package mediadecode

func openPlatformVideoSource(path string, opts Options) (FrameSource, error) {
	return openFFmpegVideoSource(path, opts)
}

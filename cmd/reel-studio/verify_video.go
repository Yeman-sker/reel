package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"reel/internal/capture"
	"reel/pkg/authoring"
	"reel/pkg/theme"
)

func (a *studioApp) isVerifyHovered(id string) bool {
	return a.verifyHoverID != "" && a.verifyHoverID == id
}

// runVerifyVideo records a real 60fps background ScreenCaptureKit video of Reel Studio
// executing a scripted sequence of all micro-interactions without stealing user focus.
func runVerifyVideo(app *studioApp, outMP4 string) {
	if err := os.MkdirAll(filepath.Dir(outMP4), 0o755); err != nil {
		log.Fatalf("mkdir verify video dir: %v", err)
	}

	// Allow window & initial Metal frame to settle before starting ScreenCaptureKit.
	time.Sleep(800 * time.Millisecond)

	if app.ctrl == nil {
		log.Fatalf("verify-video requires --project")
	}

	uiDo := func(fn func()) {
		done := make(chan struct{})
		app.win.Update(func() {
			if fn != nil {
				fn()
			}
			app.kickAnimLoop()
			close(done)
		})
		<-done
	}

	// Start in a clean, known state (Share Drawer selected, Kyoto Paper, 16:9).
	uiDo(func() {
		app.forcedTooltips = nil
		app.verifyHoverID = ""
		_ = app.ctrl.SetTheme(theme.KyotoID)
		_ = app.ctrl.SetAspect(authoring.Aspect16x9)
		app.ctrl.ShowFocusOverlay = true
		app.ctrl.SelectNode("cam-share-drawer")
		_ = app.ctrl.UpdateOverride("cam-share-drawer", func(ov *authoring.NodeOverride) {
			z := 1.48
			ov.Zoom = &z
			zero := int64(0)
			ov.StartDeltaMs = &zero
		})
		app.ctrl.SelectNode("cam-share-drawer")
	})
	time.Sleep(450 * time.Millisecond)

	// Start native macOS ScreenCaptureKit background window capture on our own PID at 60fps.
	tmpTakeDir, err := os.MkdirTemp("", "reel-verify-video-*")
	if err != nil {
		log.Fatalf("mktemp verify-video: %v", err)
	}
	defer os.RemoveAll(tmpTakeDir)

	capturer := capture.NewDefaultCapturer()
	session, err := capturer.Start(context.Background(), capture.RecordConfig{
		OutDir: tmpTakeDir,
		TakeID: "verify-motion",
		Target: capture.RecordTarget{
			PID: os.Getpid(),
		},
		FPS: 60,
	})
	if err != nil {
		log.Fatalf("verify-video capture start failed: %v", err)
	}

	// Give ScreenCaptureKit ~650ms warm-up so Phase 1 starts cleanly in recorded frames.
	time.Sleep(650 * time.Millisecond)

	// ── Phase 1: Segmented Control Spring Slide + macOS HD Wallpaper Switch + Async SWR Viewport ──
	uiDo(func() { _ = app.ctrl.SetTheme(theme.StudioID) })
	time.Sleep(440 * time.Millisecond)
	uiDo(func() { _ = app.ctrl.SetTheme(theme.KyotoID) })
	time.Sleep(440 * time.Millisecond)

	// Switch 3 native macOS HD wallpapers (Mac Purple -> Sonoma -> Radial Sky Blue -> Mac Purple)
	if opts := app.wallpapers.Options(); len(opts) >= 3 {
		uiDo(func() {
			app.verifyHoverID = "wp-2"
			_ = app.ctrl.SetWallpaper(opts[2].Path) // Sonoma
		})
		time.Sleep(480 * time.Millisecond)
		uiDo(func() {
			app.verifyHoverID = "wp-1"
			_ = app.ctrl.SetWallpaper(opts[1].Path) // Radial Sky Blue
		})
		time.Sleep(480 * time.Millisecond)
		uiDo(func() {
			app.verifyHoverID = "wp-0"
			_ = app.ctrl.SetWallpaper(opts[0].Path) // Mac Purple
		})
		time.Sleep(460 * time.Millisecond)
		uiDo(func() { app.verifyHoverID = "" })
	}

	uiDo(func() { _ = app.ctrl.SetAspect(authoring.Aspect9x16) })
	time.Sleep(420 * time.Millisecond)
	uiDo(func() { _ = app.ctrl.SetAspect(authoring.Aspect1x1) })
	time.Sleep(420 * time.Millisecond)
	uiDo(func() { _ = app.ctrl.SetAspect(authoring.Aspect16x9) })
	time.Sleep(460 * time.Millisecond)

	// ── Phase 2: Topbar Kubai Icons Hover Motion + Transport Magnetic Hover Pill ──
	for _, id := range []string{"top-still", "top-sheet", "top-export", "btn-reset"} {
		targetID := id
		uiDo(func() { app.verifyHoverID = targetID })
		time.Sleep(360 * time.Millisecond)
	}
	uiDo(func() { app.verifyHoverID = "" })
	time.Sleep(120 * time.Millisecond)

	for _, id := range []string{"tr-prev", "tr-play", "tr-next", "tr-play", "tr-prev"} {
		targetID := id
		uiDo(func() { app.verifyHoverID = targetID })
		time.Sleep(260 * time.Millisecond)
	}
	uiDo(func() { app.verifyHoverID = "" })
	time.Sleep(150 * time.Millisecond)

	// ── Phase 3: Bipolar Timing Slider Drag across 0ms Magnetic Detent ──
	sliderKey := "timing-cam-share-drawer"
	sweepSlider := func(fromFrac, toFrac float64, steps int) {
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			rawFrac := fromFrac + (toFrac-fromFrac)*u
			snappedFrac, snapped := applyMagneticDetent(rawFrac, 0.5, sliderDetentThreshold)
			val := cueTimingMinMS + snappedFrac*(cueTimingMaxMS-cueTimingMinMS)
			uiDo(func() {
				st := app.sliderState(sliderKey, 0)
				st.verifyDragging = true
				st.dragging = true
				st.hovered = true
				st.snappedDetent = snapped
				st.value = val
			})
			time.Sleep(16 * time.Millisecond)
		}
	}
	sweepSlider(0.50, 0.14, 24) // 0ms -> -360ms (left bipolar fill)
	time.Sleep(100 * time.Millisecond)
	sweepSlider(0.14, 0.86, 44) // -360ms -> across 0ms magnetic detent -> +360ms (right bipolar fill)
	time.Sleep(100 * time.Millisecond)
	sweepSlider(0.86, 0.50, 24) // +360ms -> snap back to 0ms anchor
	uiDo(func() {
		st := app.sliderState(sliderKey, 0)
		st.verifyDragging = false
		st.dragging = false
		st.hovered = false
		st.snappedDetent = true
		st.value = 0
	})
	time.Sleep(220 * time.Millisecond)

	// ── Phase 4: Elastic Playhead Glide + Draggable Cue Pearl Dot ──
	totalFrames := 360
	if app.ctrl.Timeline != nil && app.ctrl.Timeline.TotalFrames > 1 {
		totalFrames = app.ctrl.Timeline.TotalFrames
	}
	uiDo(func() {
		app.timeline.forcedPlayheadLive = true
		app.ctrl.Seek(int(float64(totalFrames-1) * 0.22))
	})
	time.Sleep(380 * time.Millisecond)
	uiDo(func() {
		app.ctrl.Seek(int(float64(totalFrames-1) * 0.78))
	})
	time.Sleep(380 * time.Millisecond)
	uiDo(func() {
		app.ctrl.SelectNode("cam-share-drawer")
	})
	time.Sleep(340 * time.Millisecond)

	// Hover and drag Cue pearl dot smoothly along the bottom track (live-syncs right-hand slider!)
	uiDo(func() {
		app.timeline.forcedPlayheadLive = false
		app.timeline.forcedHoverCueID = "cam-share-drawer"
		app.timeline.draggingCueID = "cam-share-drawer"
		app.timeline.dragCueMoved = true
		app.timeline.dragCueBaseDeltaMs = 0
		app.timeline.dragCueStartAnchor = app.ctrl.CurrentFrame
	})
	sweepCue := func(fromMs, toMs int64, steps int) {
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			ms := int64(float64(fromMs) + float64(toMs-fromMs)*u)
			snapped := (ms / cueTimingStepMS) * cueTimingStepMS
			uiDo(func() {
				app.timeline.dragCuePreviewDeltaMs = snapped
			})
			time.Sleep(16 * time.Millisecond)
		}
	}
	sweepCue(0, 300, 22)
	time.Sleep(90 * time.Millisecond)
	sweepCue(300, -200, 30)
	time.Sleep(90 * time.Millisecond)
	sweepCue(-200, 0, 20)
	uiDo(func() {
		app.timeline.draggingCueID = ""
		app.timeline.dragCueMoved = false
		app.timeline.forcedHoverCueID = ""
	})
	time.Sleep(240 * time.Millisecond)

	// ── Phase 5: Resources Page (工作台 -> 资源 spring slide, Exports card hover, 成片 -> 工程) ──
	uiDo(func() {
		app.activePage = pageResources
		app.activeResourceTab = resTabExports
		app.verifyHoverID = ""
	})
	time.Sleep(550 * time.Millisecond)
	uiDo(func() {
		app.verifyHoverID = "res-export-0"
		app.forcedTooltips = []string{"res-export-0-play"}
	})
	time.Sleep(650 * time.Millisecond)
	uiDo(func() {
		app.activeResourceTab = resTabProjects
		app.verifyHoverID = "res-project-0"
		app.forcedTooltips = []string{"res-open-folder"}
	})
	time.Sleep(650 * time.Millisecond)
	uiDo(func() {
		app.activePage = pageWorkbench
		app.verifyHoverID = ""
		app.forcedTooltips = nil
	})
	time.Sleep(450 * time.Millisecond)

	// Stop capture and transcode cleanly to 60fps H.264 MP4 (faststart, yuv420p).
	if _, err := session.Stop(context.Background()); err != nil {
		log.Fatalf("verify-video capture stop failed: %v", err)
	}
	rawMOV := filepath.Join(tmpTakeDir, "media", "video.mov")
	cmd := exec.Command("ffmpeg",
		"-y",
		"-i", rawMOV,
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:v", "libx264",
		"-preset", "fast",
		"-crf", "18",
		"-pix_fmt", "yuv420p",
		"-r", "60",
		"-movflags", "+faststart",
		outMP4,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Fatalf("verify-video ffmpeg transcode failed: %v\n%s", err, string(out))
	}
	info, err := os.Stat(outMP4)
	if err != nil {
		log.Fatalf("verify-video stat %s: %v", outMP4, err)
	}
	fmt.Printf("captured 60fps verify video %s (%d bytes)\n", outMP4, info.Size())

	// Automatically crop 4 native 1:1 zoomed 60fps component micro-interaction videos
	// so every spring, hover pill, bipolar slider, and Cue drag can be audited without downscaling.
	outDir := filepath.Dir(outMP4)
	zoomCrops := []struct {
		name string
		crop string
	}{
		{name: "verify-zoom-inspector.mp4", crop: "crop=540:900:2020:100"},
		{name: "verify-zoom-topbar.mp4", crop: "crop=480:200:2080:0"},
		{name: "verify-zoom-transport.mp4", crop: "crop=620:220:720:1150"},
		{name: "verify-zoom-timeline.mp4", crop: "crop=960:300:1000:1300"},
		{name: "verify-zoom-resources.mp4", crop: "crop=1100:760:0:0"},
	}
	for _, zc := range zoomCrops {
		zOut := filepath.Join(outDir, zc.name)
		zCmd := exec.Command("ffmpeg",
			"-y",
			"-i", outMP4,
			"-vf", zc.crop,
			"-c:v", "libx264",
			"-preset", "fast",
			"-crf", "18",
			"-pix_fmt", "yuv420p",
			"-r", "60",
			"-movflags", "+faststart",
			zOut,
		)
		if zErrOut, zErr := zCmd.CombinedOutput(); zErr != nil {
			log.Fatalf("verify-video zoom crop %s failed: %v\n%s", zc.name, zErr, string(zErrOut))
		}
		if zInfo, zStatErr := os.Stat(zOut); zStatErr == nil {
			fmt.Printf("captured 60fps zoomed clip %s (%d bytes)\n", zOut, zInfo.Size())
		}
	}

	mygo.App.Quit()
}

// runCinemaTake records a calm, unhurried 16-second 60fps 2x Retina take of Reel Studio
// executing 4 curated actions with generous breathing room for 5-act continuous cinematography.
func runCinemaTake(app *studioApp, outMP4 string) {
	if err := os.MkdirAll(filepath.Dir(outMP4), 0o755); err != nil {
		log.Fatalf("mkdir cinema take dir: %v", err)
	}
	time.Sleep(800 * time.Millisecond)

	if app.ctrl == nil {
		log.Fatalf("record-cinema requires --project")
	}

	uiDo := func(fn func()) {
		done := make(chan struct{})
		app.win.Update(func() {
			if fn != nil {
				fn()
			}
			app.kickAnimLoop()
			close(done)
		})
		<-done
	}

	// Clean initial state: Kyoto Paper, 16:9, Mac Purple wallpaper, Share Drawer selected
	uiDo(func() {
		app.forcedTooltips = nil
		app.verifyHoverID = ""
		_ = app.ctrl.SetTheme(theme.KyotoID)
		_ = app.ctrl.SetAspect(authoring.Aspect16x9)
		if opts := app.wallpapers.Options(); len(opts) >= 1 {
			_ = app.ctrl.SetWallpaper(opts[0].Path) // Mac Purple
		}
		app.ctrl.ShowFocusOverlay = true
		app.ctrl.SelectNode("cam-share-drawer")
		_ = app.ctrl.UpdateOverride("cam-share-drawer", func(ov *authoring.NodeOverride) {
			z := 1.48
			ov.Zoom = &z
			zero := int64(0)
			ov.StartDeltaMs = &zero
		})
		app.ctrl.SelectNode("cam-share-drawer")
	})
	time.Sleep(500 * time.Millisecond)

	tmpTakeDir, err := os.MkdirTemp("", "reel-cinema-take-*")
	if err != nil {
		log.Fatalf("mktemp cinema take: %v", err)
	}
	defer os.RemoveAll(tmpTakeDir)

	capturer := capture.NewDefaultCapturer()
	session, err := capturer.Start(context.Background(), capture.RecordConfig{
		OutDir: tmpTakeDir,
		TakeID: "cinema-take",
		Target: capture.RecordTarget{PID: os.Getpid()},
		FPS:    60,
	})
	if err != nil {
		log.Fatalf("record-cinema capture start failed: %v", err)
	}

	// ── Act 1 (0.0s – 2.5s): Pure quiet establishing panorama (zero clicks) ──
	time.Sleep(3450 * time.Millisecond)

	// ── Act 2 (2.5s – 6.2s): 1 single high-contrast 5K wallpaper switch (Mac Purple -> Radial Sky Blue) ──
	if opts := app.wallpapers.Options(); len(opts) >= 2 {
		uiDo(func() { app.verifyHoverID = "wp-1" })
		time.Sleep(350 * time.Millisecond) // 0.35s Magnet Glow hover
		uiDo(func() { _ = app.ctrl.SetWallpaper(opts[1].Path) }) // Radial Sky Blue
		time.Sleep(320 * time.Millisecond)
		uiDo(func() { app.verifyHoverID = "" })
	}
	// Let the viewer savor the transformation for ~2.7s
	time.Sleep(2780 * time.Millisecond)

	// ── Act 3 (6.2s – 10.0s): Calm Bipolar Timing Slider sweep + Transport Play [Space] ──
	sliderKey := "timing-cam-share-drawer"
	sweepSlider := func(fromFrac, toFrac float64, steps int) {
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			rawFrac := fromFrac + (toFrac-fromFrac)*u
			snappedFrac, snapped := applyMagneticDetent(rawFrac, 0.5, sliderDetentThreshold)
			val := cueTimingMinMS + snappedFrac*(cueTimingMaxMS-cueTimingMinMS)
			uiDo(func() {
				st := app.sliderState(sliderKey, 0)
				st.verifyDragging = true
				st.dragging = true
				st.hovered = true
				st.snappedDetent = snapped
				st.value = val
			})
			time.Sleep(16 * time.Millisecond)
		}
	}
	sweepSlider(0.50, 0.20, 32) // 0ms -> -300ms
	time.Sleep(180 * time.Millisecond)
	sweepSlider(0.20, 0.78, 44) // -300ms -> magnetic detent -> +280ms
	time.Sleep(160 * time.Millisecond)
	sweepSlider(0.78, 0.50, 24) // +280ms -> 0ms
	uiDo(func() {
		st := app.sliderState(sliderKey, 0)
		st.verifyDragging = false
		st.dragging = false
		st.hovered = false
		st.snappedDetent = true
		st.value = 0
	})
	time.Sleep(320 * time.Millisecond)

	// Transport Play hover & click ([Space] 3D keycap)
	uiDo(func() { app.verifyHoverID = "tr-play" })
	time.Sleep(420 * time.Millisecond)
	uiDo(func() { app.verifyHoverID = "" })
	time.Sleep(680 * time.Millisecond)

	// ── Act 4 (10.0s – 13.5s): Timeline macro — elastic playhead + Share Drawer Cue pearl drag ──
	totalFrames := 360
	if app.ctrl.Timeline != nil && app.ctrl.Timeline.TotalFrames > 1 {
		totalFrames = app.ctrl.Timeline.TotalFrames
	}
	uiDo(func() {
		app.timeline.forcedPlayheadLive = true
		app.ctrl.Seek(int(float64(totalFrames-1) * 0.28))
	})
	time.Sleep(480 * time.Millisecond)
	uiDo(func() {
		app.ctrl.SelectNode("cam-share-drawer")
	})
	time.Sleep(380 * time.Millisecond)

	uiDo(func() {
		app.timeline.forcedPlayheadLive = false
		app.timeline.forcedHoverCueID = "cam-share-drawer"
		app.timeline.draggingCueID = "cam-share-drawer"
		app.timeline.dragCueMoved = true
		app.timeline.dragCueBaseDeltaMs = 0
		app.timeline.dragCueStartAnchor = app.ctrl.CurrentFrame
	})
	sweepCue := func(fromMs, toMs int64, steps int) {
		for i := 0; i <= steps; i++ {
			u := float64(i) / float64(steps)
			ms := int64(float64(fromMs) + float64(toMs-fromMs)*u)
			snapped := (ms / cueTimingStepMS) * cueTimingStepMS
			uiDo(func() {
				app.timeline.dragCuePreviewDeltaMs = snapped
			})
			time.Sleep(16 * time.Millisecond)
		}
	}
	sweepCue(0, 260, 28)
	time.Sleep(180 * time.Millisecond)
	sweepCue(260, -160, 34)
	time.Sleep(180 * time.Millisecond)
	sweepCue(-160, 0, 24)
	uiDo(func() {
		app.timeline.draggingCueID = ""
		app.timeline.dragCueMoved = false
		app.timeline.forcedHoverCueID = ""
	})

	// ── Act 5 (13.5s – 16.0s): Slow panoramic pull-back & breathing settle ──
	time.Sleep(2500 * time.Millisecond)

	if _, err := session.Stop(context.Background()); err != nil {
		log.Fatalf("record-cinema capture stop failed: %v", err)
	}
	rawMOV := filepath.Join(tmpTakeDir, "media", "video.mov")
	cmd := exec.Command("ffmpeg",
		"-y",
		"-i", rawMOV,
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:v", "libx264",
		"-preset", "fast",
		"-crf", "18",
		"-pix_fmt", "yuv420p",
		"-r", "60",
		"-movflags", "+faststart",
		outMP4,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Fatalf("record-cinema ffmpeg transcode failed: %v\n%s", err, string(out))
	}
	info, err := os.Stat(outMP4)
	if err != nil {
		log.Fatalf("record-cinema stat %s: %v", outMP4, err)
	}
	fmt.Printf("captured 60fps cinema take %s (%d bytes)\n", outMP4, info.Size())
	mygo.App.Quit()
}

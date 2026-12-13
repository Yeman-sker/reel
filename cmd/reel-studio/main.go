package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"reel/internal/library"
	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/theme"
)

type studioApp struct {
	ctrl *studio.Controller
	win  *mygo.Window

	mu             sync.Mutex
	cachedRev      uint64
	cachedFrm      int
	cachedBM       *ui.Bitmap
	cachedW        int
	cachedH        int
	thumbRev       uint64
	clipThumbs     map[string]*ui.Bitmap
	clipThumbRevs  map[string]uint64
	sliders        map[string]*sliderDragState
	segments       map[string]*segmentedControlState
	transport      *transportState
	timeline       *timelineState
	wallpapers     *wallpaperGallery
	lastDstRect    renderir.Rect
	lastGuideRect  renderir.Rect
	lastTimelineW  float32
	hoverHandle    studio.FocusHandle
	hoverCueID     string
	hoverClipID    string
	wasPressed     bool
	scrubbingTrack bool
	showFrameNumber bool
	syncRender      bool
	openErr         string

	animKick          chan struct{}
	frameTooltips     []tooltipItem
	forcedTooltips    []string
	verifyHoverID     string
	iconAnims         *kubaiAnimManager
	activePage        string
	activeResourceTab string
	resources         *resourcesStore
}

func newStudioApp(projectPath string) (*studioApp, error) {
	app := &studioApp{
		cachedFrm:         -1,
		clipThumbs:        make(map[string]*ui.Bitmap),
		clipThumbRevs:     make(map[string]uint64),
		sliders:           make(map[string]*sliderDragState),
		segments:          make(map[string]*segmentedControlState),
		transport:         newTransportState(),
		timeline:          newTimelineState(),
		wallpapers:        newWallpaperGallery(),
		animKick:          make(chan struct{}, 1),
		iconAnims:         newKubaiAnimManager(),
		activePage:        pageWorkbench,
		activeResourceTab: resTabExports,
		resources:         newResourcesStore(),
	}
	app.iconAnims.onStart = app.kickAnimLoop
	if projectPath != "" {
		if err := app.loadProject(projectPath); err != nil {
			return nil, err
		}
	}
	return app, nil
}

func (a *studioApp) kickAnimLoop() {
	if a.animKick == nil {
		return
	}
	select {
	case a.animKick <- struct{}{}:
	default:
	}
}

func (a *studioApp) loadProject(projectPath string) error {
	ctrl, err := studio.NewController(projectPath)
	if err != nil {
		return err
	}
	ctrl.SetOnFrameReady(func() {
		if a.win != nil {
			a.win.Update(func() {})
		}
	})
	a.mu.Lock()
	old := a.ctrl
	a.ctrl = ctrl
	a.cachedBM = nil
	a.cachedFrm = -1
	a.cachedW = 0
	a.cachedH = 0
	clear(a.clipThumbs)
	clear(a.clipThumbRevs)
	a.thumbRev = 0
	a.openErr = ""
	a.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	_ = library.RecordRecentProject(projectPath)
	if a.resources != nil {
		a.triggerResourcesRefresh()
	}
	return nil
}

func (a *studioApp) promptOpenProject() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "打开 Reel 工程 (project.reel.json)",
			Filters: []mygo.FileFilter{
				{Name: "Reel 工程文件 (JSON)", Extensions: []string{"json"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		loadErr := a.loadProject(paths[0])
		if a.win != nil {
			a.win.Update(func() {
				if loadErr != nil {
					a.openErr = loadErr.Error()
				}
			})
		}
	}()
}

func (a *studioApp) currentBitmap() *ui.Bitmap {
	if a.ctrl == nil {
		return nil
	}
	frame := a.ctrl.CurrentFrame
	rev := a.ctrl.Revision

	a.mu.Lock()
	if a.cachedBM != nil && a.cachedRev == rev && a.cachedFrm == frame {
		bm := a.cachedBM
		a.mu.Unlock()
		return bm
	}
	prevBM := a.cachedBM
	syncMode := a.syncRender
	a.mu.Unlock()

	if syncMode {
		img, actualRev, err := a.ctrl.FrameImage(context.Background(), frame)
		if err != nil || img == nil {
			return prevBM
		}
		bm := ui.NewBitmap(img)
		a.mu.Lock()
		a.cachedRev = actualRev
		a.cachedFrm = frame
		a.cachedBM = bm
		a.cachedW = img.Bounds().Dx()
		a.cachedH = img.Bounds().Dy()
		a.mu.Unlock()
		return bm
	}

	// Interactive Stale-While-Revalidate path: NEVER blocks UI main thread.
	img, actualRev, fresh := a.ctrl.CurrentFrameImageNonBlocking()
	if fresh && img != nil {
		bm := ui.NewBitmap(img)
		a.mu.Lock()
		a.cachedRev = actualRev
		a.cachedFrm = frame
		a.cachedBM = bm
		a.cachedW = img.Bounds().Dx()
		a.cachedH = img.Bounds().Dy()
		a.mu.Unlock()
		return bm
	}
	if prevBM != nil {
		return prevBM
	}
	if img != nil {
		bm := ui.NewBitmap(img)
		a.mu.Lock()
		a.cachedRev = actualRev
		a.cachedFrm = frame
		a.cachedBM = bm
		a.cachedW = img.Bounds().Dx()
		a.cachedH = img.Bounds().Dy()
		a.mu.Unlock()
		return bm
	}
	return nil
}

func (a *studioApp) clipThumbBitmap(clipID string, sampleFrame int) *ui.Bitmap {
	if a.ctrl == nil {
		return nil
	}
	rev := a.ctrl.Revision
	a.mu.Lock()
	syncMode := a.syncRender
	if syncMode {
		if a.thumbRev != rev {
			clear(a.clipThumbs)
			a.thumbRev = rev
		}
		if bm, ok := a.clipThumbs[clipID]; ok {
			a.mu.Unlock()
			return bm
		}
		a.mu.Unlock()

		img, _, err := a.ctrl.FrameImage(context.Background(), sampleFrame)
		if err != nil || img == nil {
			return nil
		}
		bm := ui.NewBitmap(img)
		a.mu.Lock()
		if a.thumbRev == rev {
			a.clipThumbs[clipID] = bm
		}
		a.mu.Unlock()
		return bm
	}

	prevBM := a.clipThumbs[clipID]
	if prevBM != nil && a.clipThumbRevs[clipID] == rev {
		a.mu.Unlock()
		return prevBM
	}
	a.mu.Unlock()

	// Interactive non-blocking thumbnail refresh: keep stale thumb until background render lands.
	img, actualRev, fresh := a.ctrl.ThumbImageNonBlocking(sampleFrame)
	if fresh && img != nil {
		bm := ui.NewBitmap(img)
		a.mu.Lock()
		a.clipThumbs[clipID] = bm
		a.clipThumbRevs[clipID] = actualRev
		a.mu.Unlock()
		return bm
	}
	return prevBM
}

func (a *studioApp) startPlaybackLoop(ctx context.Context) {
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.animKick:
			if a.win != nil {
				a.win.Update(func() {})
			}
		case <-ticker.C:
			if a.win == nil {
				continue
			}
			playing := a.ctrl != nil && a.ctrl.AdvancePlaybackFrame()
			animating := (a.iconAnims != nil && a.iconAnims.HasActive()) ||
				a.hasActiveSegments() ||
				a.hasActiveSliders() ||
				a.transport.hasActiveAnim() ||
				a.timeline.hasActiveAnim()
			if playing || animating {
				a.win.Update(func() {})
			}
		}
	}
}

func main() {
	projectFlag := flag.String("project", "", "Path to project.reel.json (optional; launches welcome view if omitted)")
	verifyShots := flag.String("verify-shots", "", "Capture 5 Retina 2x Luminous Pearl verification screenshots and exit")
	verifyVideo := flag.String("verify-video", "", "Record a 60fps interactive verification MP4 via background ScreenCaptureKit and exit")
	recordCinema := flag.String("record-cinema", "", "Record a calm 16s 5-act cinematic 60fps MP4 via background ScreenCaptureKit and exit")
	flag.Parse()

	projectPath := *projectFlag
	if projectPath == "" && flag.NArg() > 0 {
		projectPath = flag.Arg(0)
	}

	app, err := newStudioApp(projectPath)
	if err != nil {
		log.Fatalf("reel-studio: %v", err)
	}
	defer func() {
		if app.ctrl != nil {
			_ = app.ctrl.Close()
		}
	}()

	mygo.Theme.SetSource(mygo.ThemeLight)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mygo.App.WhenReady(func() {
		stateKey := "reel-studio-pearl"
		if *verifyShots != "" || *verifyVideo != "" || *recordCinema != "" {
			stateKey = ""
		}
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Reel Studio",
			Width:           1280,
			Height:          800,
			MinWidth:        1120,
			MinHeight:       720,
			StateKey:        stateKey,
			BackgroundColor: "#F5F5F7",
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			TitleBarHeight:  52,
			Content:         ui.View(app.view),
		})
		app.win.OnClosed(func() {
			cancel()
		})

		if *verifyShots != "" {
			app.syncRender = true
			app.wallpapers.preloadSync()
			app.resources.refreshSync()
			go runVerifyShots(app, *verifyShots)
		} else if *verifyVideo != "" {
			app.wallpapers.preloadSync()
			app.resources.refreshSync()
			go app.startPlaybackLoop(ctx)
			go runVerifyVideo(app, *verifyVideo)
		} else if *recordCinema != "" {
			app.wallpapers.preloadSync()
			go app.startPlaybackLoop(ctx)
			go runCinemaTake(app, *recordCinema)
		} else {
			app.wallpapers.preloadAsync(func() {
				if app.win != nil {
					app.win.Update(func() {})
				}
			})
			app.triggerResourcesRefresh()
			go app.startPlaybackLoop(ctx)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func runVerifyShots(app *studioApp, outDir string) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatalf("mkdir verify shots: %v", err)
	}
	time.Sleep(1000 * time.Millisecond)

	captureState := func(name string, mutate func()) {
		done := make(chan struct{})
		app.win.Update(func() {
			app.mu.Lock()
			clear(app.segments)
			if app.timeline != nil {
				app.timeline.playheadInit = false
				app.timeline.forcedHoverCueID = ""
				app.timeline.forcedPlayheadLive = false
				app.timeline.playheadCapSpring.Snap(1.0)
				app.timeline.playheadBadgeAlpha.Snap(0.0)
				clear(app.timeline.cueSprings)
			}
			app.mu.Unlock()
			if mutate != nil {
				mutate()
			}
			close(done)
		})
		<-done
		time.Sleep(700 * time.Millisecond)

		pngBytes, err := app.win.CapturePage()
		if err != nil {
			log.Fatalf("capture %s: %v", name, err)
		}
		dst := filepath.Join(outDir, name+".png")
		if err := os.WriteFile(dst, pngBytes, 0o644); err != nil {
			log.Fatalf("write %s: %v", name, err)
		}
		fmt.Printf("captured %s (%d bytes)\n", dst, len(pngBytes))
	}

	if app.ctrl != nil {
		// 1. Default loaded Halcyon project (compact precision layout)
		captureState("01-iris-default", func() {
			app.forcedTooltips = nil
			app.iconAnims.clearForcedProgress()
			_ = app.ctrl.SetTheme(theme.KyotoID)
			app.ctrl.ShowFocusOverlay = true
			app.ctrl.SelectNode("seg-today")
		})

		// 2. Selected cam-share-drawer with Kubai rotate-ccw mid-motion hover, Cue hover halo & live playhead badge
		captureState("02-iris-focus", func() {
			app.forcedTooltips = nil
			app.iconAnims.clearForcedProgress()
			app.iconAnims.setForcedProgress("btn-reset", 0.22)
			app.ctrl.ShowFocusOverlay = true
			app.ctrl.SelectNode("cam-share-drawer")
			_ = app.ctrl.UpdateOverride("cam-share-drawer", func(ov *authoring.NodeOverride) {
				z := 1.48
				ov.Zoom = &z
			})
			app.ctrl.SelectNode("cam-share-drawer")
			if app.timeline != nil {
				app.timeline.forcedHoverCueID = "cam-share-drawer"
				app.timeline.forcedPlayheadLive = true
			}
		})

		// 3. One-click Studio Dark video theme framed inside the compact Luminous Pearl × Iris shell
		captureState("03-iris-dark-video", func() {
			app.forcedTooltips = nil
			app.iconAnims.clearForcedProgress()
			_ = app.ctrl.SetTheme(theme.StudioID)
			app.ctrl.SelectNode("cam-share-drawer")
		})

		// 5. Real hover Tooltip showcase (Export icon below + Play Space keycap above + Cue pearl dot above)
		captureState("05-iris-tooltip", func() {
			app.activePage = pageWorkbench
			app.verifyHoverID = ""
			app.iconAnims.clearForcedProgress()
			_ = app.ctrl.SetTheme(theme.KyotoID)
			app.ctrl.ShowFocusOverlay = true
			app.ctrl.SelectNode("cam-share-drawer")
			app.forcedTooltips = []string{"top-export", "tr-play", "cue-cam-share-drawer"}
		})

		// 6. Resources Page — Exports 3-column grid with card hover overlay actions & Tooltip
		captureState("06-resources-exports", func() {
			app.activePage = pageResources
			app.activeResourceTab = resTabExports
			app.verifyHoverID = "res-export-0"
			app.forcedTooltips = []string{"res-export-0-play"}
			app.iconAnims.clearForcedProgress()
		})

		// 7. Resources Page — Projects list with hover reveal button
		captureState("07-resources-projects", func() {
			app.activePage = pageResources
			app.activeResourceTab = resTabProjects
			app.verifyHoverID = "res-project-0"
			app.forcedTooltips = []string{"res-open-folder"}
			app.iconAnims.clearForcedProgress()
		})
	}

	// 4. Compact Luminous Pearl × Iris welcome gallery screen (no project loaded)
	captureState("04-iris-welcome", func() {
		app.activePage = pageWorkbench
		app.verifyHoverID = ""
		app.forcedTooltips = nil
		app.iconAnims.clearForcedProgress()
		app.mu.Lock()
		old := app.ctrl
		app.ctrl = nil
		app.cachedBM = nil
		app.openErr = ""
		app.mu.Unlock()
		if old != nil {
			_ = old.Close()
		}
	})

	mygo.App.Quit()
}

// shortProjectTitle strips long subtitles after "—", " - ", or "|" for the ultra-clean topbar badge.
func shortProjectTitle(title string) string {
	t := strings.TrimSpace(title)
	if t == "" {
		return "Untitled"
	}
	for _, sep := range []string{"—", "–", " - ", " | "} {
		if idx := strings.Index(t, sep); idx > 0 {
			return strings.TrimSpace(t[:idx])
		}
	}
	return t
}

// friendlyNodeName turns raw node IDs like "cam-share-drawer" or "seg-today"
// into calm, human-readable titles matching the Liquid Glass aesthetic.
func friendlyNodeName(id string) string {
	s := id
	for _, p := range []string{"cam-", "seg-", "co-", "tr-", "ref-"} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimPrefix(s, p)
			break
		}
	}
	if s == "intro-card" || s == "showreel-intro" {
		return "Intro"
	}
	if s == "flow-video" {
		return "Trends"
	}
	parts := strings.Split(strings.ReplaceAll(s, "_", "-"), "-")
	for i, pt := range parts {
		if len(pt) > 0 {
			parts[i] = strings.ToUpper(pt[:1]) + pt[1:]
		}
	}
	return strings.Join(parts, " ")
}

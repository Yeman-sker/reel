package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/theme"
)

type studioApp struct {
	ctrl *studio.Controller
	win  *mygo.Window

	mu            sync.Mutex
	cachedRev     uint64
	cachedFrm     int
	cachedBM      *ui.Bitmap
	scrubValue    float64
	lastDstRect   renderir.Rect
	lastGuideRect renderir.Rect
	hoverHandle   studio.FocusHandle
	wasPressed    bool
	openErr       string
}

func newStudioApp(projectPath string) (*studioApp, error) {
	app := &studioApp{cachedFrm: -1}
	if projectPath != "" {
		if err := app.loadProject(projectPath); err != nil {
			return nil, err
		}
	}
	return app, nil
}

func (a *studioApp) loadProject(projectPath string) error {
	ctrl, err := studio.NewController(projectPath)
	if err != nil {
		return err
	}
	a.mu.Lock()
	old := a.ctrl
	a.ctrl = ctrl
	a.cachedBM = nil
	a.cachedFrm = -1
	a.scrubValue = float64(ctrl.CurrentFrame)
	a.openErr = ""
	a.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func (a *studioApp) promptOpenProject() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: "Open Reel Project (project.reel.json)",
			Filters: []mygo.FileFilter{
				{Name: "Reel Project JSON", Extensions: []string{"json"}},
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
	a.mu.Unlock()

	img, actualRev, err := a.ctrl.FrameImage(context.Background(), frame)
	if err != nil || img == nil {
		return nil
	}
	bm := ui.NewBitmap(img)

	a.mu.Lock()
	a.cachedRev = actualRev
	a.cachedFrm = frame
	a.cachedBM = bm
	a.mu.Unlock()
	return bm
}

func (a *studioApp) startPlaybackLoop(ctx context.Context) {
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if a.ctrl != nil && a.ctrl.AdvancePlaybackFrame() && a.win != nil {
				a.win.Update(func() {
					a.scrubValue = float64(a.ctrl.CurrentFrame)
				})
			}
		}
	}
}

func main() {
	projectFlag := flag.String("project", "", "Path to project.reel.json (optional; launches welcome view if omitted)")
	verifyShots := flag.String("verify-shots", "", "Capture Retina 2x verification screenshots to this directory and exit")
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

	mygo.Theme.SetSource(mygo.ThemeDark)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mygo.App.WhenReady(func() {
		stateKey := "reel-studio-main"
		if *verifyShots != "" {
			stateKey = ""
		}
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:           "Reel Studio",
			Width:           1280,
			Height:          800,
			MinWidth:        1120,
			MinHeight:       720,
			StateKey:        stateKey,
			BackgroundColor: "#14161A",
			TitleBarStyle:   mygo.TitleBarHiddenInset,
			TitleBarHeight:  48,
			Content:         ui.View(app.view),
		})
		app.win.OnClosed(func() {
			cancel()
		})

		if *verifyShots != "" {
			go runVerifyShots(app, *verifyShots)
		} else {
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
	time.Sleep(900 * time.Millisecond)

	captureState := func(name string, mutate func()) {
		done := make(chan struct{})
		app.win.Update(func() {
			if mutate != nil {
				mutate()
			}
			if app.ctrl != nil {
				app.scrubValue = float64(app.ctrl.CurrentFrame)
			}
			close(done)
		})
		<-done
		time.Sleep(650 * time.Millisecond)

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
		// 1. Focus-box drag & resize refinement state (with highlighted corner handles & persisted Override)
		captureState("01-studio-drag-focus", func() {
			_ = app.ctrl.SetTheme(theme.KyotoID)
			app.ctrl.ShowFocusOverlay = true
			app.ctrl.SelectNode("cam-share-drawer")
			_ = app.ctrl.UpdateOverride("cam-share-drawer", func(ov *authoring.NodeOverride) {
				z := 1.48
				ov.Zoom = &z
			})
			// Perform an actual BeginFocusDrag -> UpdateFocusDrag -> EndFocusDrag corner resize
			app.ctrl.BeginFocusDrag(studio.HandleTL, 0.72, 0.02)
			app.ctrl.UpdateFocusDrag(0.69, 0.05)
			_ = app.ctrl.EndFocusDrag()
			app.hoverHandle = studio.HandleTL
			app.ctrl.SelectNode("cam-share-drawer")
		})
	}

	// 2. Welcome empty state (double-click ReelStudio.app without --project)
	captureState("02-studio-welcome", func() {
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

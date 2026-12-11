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
	"reel/pkg/theme"
)

type studioApp struct {
	ctrl *studio.Controller
	win  *mygo.Window

	mu         sync.Mutex
	cachedRev  uint64
	cachedFrm  int
	cachedBM   *ui.Bitmap
	scrubValue float64
}

func newStudioApp(projectPath string) (*studioApp, error) {
	ctrl, err := studio.NewController(projectPath)
	if err != nil {
		return nil, err
	}
	return &studioApp{
		ctrl:       ctrl,
		cachedFrm:  -1,
		scrubValue: float64(ctrl.CurrentFrame),
	}, nil
}

func (a *studioApp) currentBitmap() *ui.Bitmap {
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
			if a.ctrl.AdvancePlaybackFrame() && a.win != nil {
				a.win.Update(func() {
					a.scrubValue = float64(a.ctrl.CurrentFrame)
				})
			}
		}
	}
}

func main() {
	projectFlag := flag.String("project", "", "Path to project.reel.json")
	verifyShots := flag.String("verify-shots", "", "Capture 3 Retina 2x verification screenshots to this directory and exit")
	flag.Parse()

	projectPath := *projectFlag
	if projectPath == "" && flag.NArg() > 0 {
		projectPath = flag.Arg(0)
	}
	if projectPath == "" {
		fmt.Fprintln(os.Stderr, "usage: reel-studio --project <project.reel.json> [--verify-shots <dir>]")
		os.Exit(1)
	}

	app, err := newStudioApp(projectPath)
	if err != nil {
		log.Fatalf("reel-studio: %v", err)
	}
	defer app.ctrl.Close()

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
	// Let Metal pipeline and initial frame settle cleanly.
	time.Sleep(900 * time.Millisecond)

	captureState := func(name string, mutate func()) {
		done := make(chan struct{})
		app.win.Update(func() {
			if mutate != nil {
				mutate()
			}
			app.scrubValue = float64(app.ctrl.CurrentFrame)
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

	// 1. Default loaded Halcyon project (kyoto-paper + semantic track + inspector)
	captureState("01-studio-default", func() {
		_ = app.ctrl.SetTheme(theme.KyotoID)
		app.ctrl.SelectNode("seg-today")
	})

	// 2. Select cam-share-drawer, apply live Override zoom tweak, show focus guide overlay
	captureState("02-studio-override", func() {
		app.ctrl.ShowFocusOverlay = true
		app.ctrl.SelectNode("cam-share-drawer")
		_ = app.ctrl.UpdateOverride("cam-share-drawer", func(ov *authoring.NodeOverride) {
			z := 1.54
			ov.Zoom = &z
		})
		app.ctrl.SelectNode("cam-share-drawer")
	})

	// 3. One-click switch to studio-dark theme with instant recompile
	captureState("03-studio-dark-theme", func() {
		_ = app.ctrl.SetTheme(theme.StudioID)
		app.ctrl.SelectNode("cam-share-drawer")
	})

	mygo.App.Quit()
}

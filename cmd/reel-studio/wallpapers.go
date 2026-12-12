package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"reel/internal/eval"
)

type wallpaperOption struct {
	Name string
	Path string
}

var curatedMacWallpapers = []string{
	"Mac Purple.heic",
	"Radial Sky Blue.heic",
	"Sonoma.heic",
	"Mac Blue.heic",
	"Mac Pink.heic",
	"iMac Silver.heic",
	"iMac Purple.heic",
	"iMac Blue.heic",
}

const macDesktopPicturesDir = "/System/Library/Desktop Pictures"

func discoverMacWallpapers() []wallpaperOption {
	var out []wallpaperOption
	for _, filename := range curatedMacWallpapers {
		full := filepath.Join(macDesktopPicturesDir, filename)
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			name := strings.TrimSuffix(filename, filepath.Ext(filename))
			out = append(out, wallpaperOption{Name: name, Path: full})
			if len(out) >= 8 {
				break
			}
		}
	}
	return out
}

type wallpaperGallery struct {
	mu      sync.Mutex
	options []wallpaperOption
	thumbs  map[string]*ui.Bitmap
	started bool
}

func newWallpaperGallery() *wallpaperGallery {
	return &wallpaperGallery{
		options: discoverMacWallpapers(),
		thumbs:  make(map[string]*ui.Bitmap, 8),
	}
}

func (g *wallpaperGallery) Options() []wallpaperOption {
	return g.options
}

// preloadAsync decodes 192x120 (2x Retina for 96x60) thumbnails off the UI thread.
func (g *wallpaperGallery) preloadAsync(onReady func()) {
	g.mu.Lock()
	if g.started || len(g.options) == 0 {
		g.mu.Unlock()
		return
	}
	g.started = true
	opts := append([]wallpaperOption(nil), g.options...)
	g.mu.Unlock()

	go func() {
		for _, opt := range opts {
			img, err := eval.DecodeWallpaperCover(opt.Path, 192, 120)
			if err != nil || img == nil {
				continue
			}
			bm := ui.NewBitmap(img)
			g.mu.Lock()
			g.thumbs[opt.Path] = bm
			g.mu.Unlock()
			if onReady != nil {
				onReady()
			}
		}
	}()
}

// preloadSync decodes all thumbnails synchronously (used in --verify-shots for deterministic capture).
func (g *wallpaperGallery) preloadSync() {
	g.mu.Lock()
	opts := append([]wallpaperOption(nil), g.options...)
	g.mu.Unlock()

	for _, opt := range opts {
		g.mu.Lock()
		_, exists := g.thumbs[opt.Path]
		g.mu.Unlock()
		if exists {
			continue
		}
		if img, err := eval.DecodeWallpaperCover(opt.Path, 192, 120); err == nil && img != nil {
			bm := ui.NewBitmap(img)
			g.mu.Lock()
			g.thumbs[opt.Path] = bm
			g.mu.Unlock()
		}
	}
}

func (g *wallpaperGallery) thumb(path string) *ui.Bitmap {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.thumbs[path]
}

// viewWallpaperPicker renders a compact 2x4 grid of native macOS HD wallpaper thumbnails
// directly inside the Inspector (below the 16:9 / 9:16 / 1:1 segmented control).
func (a *studioApp) viewWallpaperPicker(c *ui.Context) {
	if a.wallpapers == nil || len(a.wallpapers.Options()) == 0 {
		return
	}
	opts := a.wallpapers.Options()
	curWP := ""
	if a.ctrl != nil && a.ctrl.Project != nil {
		curWP = a.ctrl.Project.Wallpaper
	}

	const cols = 4
	rows := (len(opts) + cols - 1) / cols
	ui.Column(c.Key("wp-grid")).FillWidth().Gap(6).Children(func() {
		for row := 0; row < rows; row++ {
			ui.Row(c.Key(fmt.Sprintf("wp-row-%d", row))).FillWidth().Gap(6).Children(func() {
				for col := 0; col < cols; col++ {
					idx := row*cols + col
					if idx >= len(opts) {
						ui.Box(c).Grow(1).Height(31)
						continue
					}
					opt := opts[idx]
					tipID := fmt.Sprintf("wp-%d", idx)
					selected := curWP != "" && curWP == opt.Path
					bm := a.wallpapers.thumb(opt.Path)

					tile := ui.Box(c.Key(tipID)).Grow(1).Height(31).Cursor(ui.CursorPointer)
					hovered := tile.Hovered() || a.isVerifyHovered(tipID)
					pressed := tile.Pressed()
					tile.Draw(func(p *ui.Painter, r ui.Rect) {
						box := r
						if pressed {
							box.Y += 0.5
						}
						const rad = float32(6)
						if selected {
							glow := ui.Rect{X: box.X - 2, Y: box.Y - 2, W: box.W + 4, H: box.H + 4}
							p.Fill(glow, colIrisSoftGlow, rad+2)
						}
						p.Clip(box, rad, func() {
							p.Fill(box, colGlassRecessed, rad)
							if bm != nil {
								p.Image(bm, box, ui.Cover)
							}
						})
						switch {
						case selected:
							p.Stroke(box, colIrisCTA, rad, 1.5)
						case hovered:
							p.Stroke(box, colIrisMid, rad, 1.2)
						default:
							p.Stroke(box, colHairlineLight, rad, 0.75)
						}
						if hovered || a.isForcedTooltip(tipID) {
							a.registerTooltip(tipID, opt.Name, "", r, tipBelow)
						}
					})
					if tile.Clicked() {
						_ = a.ctrl.SetWallpaper(opt.Path)
					}
				}
			})
		}
	})
}

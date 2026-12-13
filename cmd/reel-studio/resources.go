package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"reel/internal/library"
)

const (
	pageWorkbench = "workbench"
	pageResources = "resources"

	resTabExports  = "exports"
	resTabProjects = "projects"
)

type exportMediaMeta struct {
	DurationSec float64
	Width       int
	Height      int
	FPS         float64
	Probed      bool
}

type exportCacheKey struct {
	modTime int64
	size    int64
}

type resourcesStore struct {
	mu          sync.Mutex
	exports     []library.ExportItem
	projects    []library.ProjectItem
	thumbs      map[string]*ui.Bitmap
	meta        map[string]exportMediaMeta
	cacheKeys   map[string]exportCacheKey
	initialized bool
	loading     bool
}

func newResourcesStore() *resourcesStore {
	return &resourcesStore{
		thumbs:    make(map[string]*ui.Bitmap),
		meta:      make(map[string]exportMediaMeta),
		cacheKeys: make(map[string]exportCacheKey),
	}
}

func (s *resourcesStore) snapshot() ([]library.ExportItem, []library.ProjectItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ex := append([]library.ExportItem(nil), s.exports...)
	pr := append([]library.ProjectItem(nil), s.projects...)
	return ex, pr
}

func (s *resourcesStore) thumbAndMeta(path string) (*ui.Bitmap, exportMediaMeta) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.thumbs[path], s.meta[path]
}

// ensureLoaded triggers an initial background scan only once; subsequent page
// switches between Workbench and Resources perform 0 disk I/O and 0 subprocesses.
func (s *resourcesStore) ensureLoaded(onReady func()) bool {
	s.mu.Lock()
	if s.initialized || s.loading {
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()
	s.refreshAsync(onReady)
	return true
}

// refreshAsync scans Exports and Projects plus decodes 2x Retina thumbnails off the UI thread.
func (s *resourcesStore) refreshAsync(onReady func()) {
	s.mu.Lock()
	if s.loading {
		s.mu.Unlock()
		return
	}
	s.loading = true
	s.mu.Unlock()

	go func() {
		defer func() {
			s.mu.Lock()
			s.loading = false
			s.mu.Unlock()
			if onReady != nil {
				onReady()
			}
		}()
		s.refreshWorker(onReady)
	}()
}

// refreshSync synchronously scans Exports/Projects and extracts thumbnails (for deterministic verify capture).
func (s *resourcesStore) refreshSync() {
	s.refreshWorker(nil)
}

func (s *resourcesStore) refreshWorker(onReady func()) {
	_ = library.EnsureDirs()
	exports, _ := library.ListExports()
	projects, _ := library.ListProjects()

	s.mu.Lock()
	s.exports = exports
	s.projects = projects
	s.initialized = true
	s.mu.Unlock()
	if onReady != nil {
		onReady()
	}

	for _, item := range exports {
		wantKey := exportCacheKey{modTime: item.ModTime.UnixNano(), size: item.SizeBytes}
		s.mu.Lock()
		gotKey, hasKey := s.cacheKeys[item.Path]
		_, hasThumb := s.thumbs[item.Path]
		meta, hasMeta := s.meta[item.Path]
		s.mu.Unlock()

		if hasKey && gotKey == wantKey && hasThumb && hasMeta && meta.Probed {
			continue
		}

		probed := probeExportMedia(item.Path)
		bm := extractExportThumb(item.Path, probed.DurationSec)

		s.mu.Lock()
		s.meta[item.Path] = probed
		if bm != nil {
			s.thumbs[item.Path] = bm
		}
		s.cacheKeys[item.Path] = wantKey
		s.mu.Unlock()
		if onReady != nil {
			onReady()
		}
	}
}

func probeExportMedia(path string) exportMediaMeta {
	out, err := exec.Command(
		"ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate:format=duration",
		"-of", "json",
		path,
	).Output()
	if err != nil {
		return exportMediaMeta{Probed: true}
	}
	var parsed struct {
		Streams []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			FPS    string `json:"r_frame_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return exportMediaMeta{Probed: true}
	}
	m := exportMediaMeta{Probed: true}
	if d, err := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); err == nil && d > 0 {
		m.DurationSec = d
	}
	if len(parsed.Streams) > 0 {
		st := parsed.Streams[0]
		m.Width = st.Width
		m.Height = st.Height
		m.FPS = parseFFprobeFPS(st.FPS)
	}
	return m
}

func parseFFprobeFPS(raw string) float64 {
	parts := strings.Split(strings.TrimSpace(raw), "/")
	if len(parts) == 2 {
		num, err1 := strconv.ParseFloat(parts[0], 64)
		den, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && den > 0 {
			return num / den
		}
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64); err == nil && v > 0 {
		return v
	}
	return 0
}

func extractExportThumb(path string, durSec float64) *ui.Bitmap {
	seekSec := 0.5
	if durSec > 0 && durSec < 1.2 {
		seekSec = durSec * 0.35
	} else if durSec >= 4.0 {
		// Pick a rich frame past the opening breathe for launch demos
		seekSec = math.Min(durSec*0.25, 3.8)
	}
	out, err := exec.Command(
		"ffmpeg",
		"-v", "error",
		"-ss", fmt.Sprintf("%.2f", seekSec),
		"-i", path,
		"-frames:v", "1",
		"-vf", "scale=640:360:force_original_aspect_ratio=increase,crop=640:360",
		"-f", "image2pipe",
		"-vcodec", "png",
		"-",
	).Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil || img == nil {
		return nil
	}
	return ui.NewBitmap(img)
}

func formatDurationBadge(sec float64) string {
	if sec <= 0 {
		return "00:00"
	}
	total := int(math.Round(sec))
	mins := total / 60
	rem := total % 60
	return fmt.Sprintf("%02d:%02d", mins, rem)
}

func formatExportMetaLine(meta exportMediaMeta, sizeBytes int64) string {
	var parts []string
	if meta.Height > 0 {
		parts = append(parts, fmt.Sprintf("%dp", meta.Height))
	}
	if meta.FPS > 0.5 {
		parts = append(parts, fmt.Sprintf("%.0ffps", math.Round(meta.FPS)))
	}
	parts = append(parts, library.FormatBytes(sizeBytes))
	return strings.Join(parts, " · ")
}

func openInDefaultApp(path string) {
	go func() { _ = exec.Command("open", path).Run() }()
}

func revealInFinder(path string) {
	go func() { _ = exec.Command("open", "-R", path).Run() }()
}

func openFolderInFinder(dir string) {
	_ = library.EnsureDirs()
	go func() { _ = exec.Command("open", dir).Run() }()
}

func (a *studioApp) triggerResourcesRefresh() {
	if a.resources == nil {
		return
	}
	a.resources.refreshAsync(func() {
		if a.win != nil {
			a.win.Update(func() {})
		}
	})
}

func (a *studioApp) viewResourcesPage(c *ui.Context) {
	exports, projects := a.resources.snapshot()

	ui.Column(c.Key("resources-page")).
		Grow(1).
		FillWidth().
		Padding(2, 8, 6, 8).
		Gap(12).
		Children(func() {
			// Minimal sub-header: Left [成片 | 工程] spring segmented switcher, Right [Refresh] [Open Exports Folder]
			ui.Row(c.Key("resources-subbar")).
				Height(30).
				FillWidth().
				AlignItems(ui.Center).
				Gap(8).
				Children(func() {
					tabIdx := 0
					if a.activeResourceTab == resTabProjects {
						tabIdx = 1
					}
					ui.Box(c.Key("res-tab-wrap")).Width(136).Children(func() {
						a.springSegmentedControl(c, "res-subtab", "", []string{"成片", "工程"}, tabIdx, fontUI, func(idx int) {
							if idx == 0 {
								a.activeResourceTab = resTabExports
							} else {
								a.activeResourceTab = resTabProjects
							}
						})
					})

					countTxt := fmt.Sprintf("%d 项成片", len(exports))
					if a.activeResourceTab == resTabProjects {
						countTxt = fmt.Sprintf("%d 个工程", len(projects))
					}
					ui.Text(c, countTxt).Font(fontMono).FontSize(10).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()

					ui.Spacer(c)

					refreshBtn := a.ghostToggleIconBtn(c.Key("res-refresh"), 26, radiusIconBtn, 15, "rotate-ccw", "res-refresh", "刷新列表", "", tipBelow, false)
					if refreshBtn.Clicked() {
						a.triggerResourcesRefresh()
					}

					folderBtn := a.ghostToggleIconBtn(c.Key("res-open-folder"), 26, radiusIconBtn, 15, "folder-open", "res-open-folder", "在 Finder 中打开导出目录", "", tipBelow, false)
					if folderBtn.Clicked() {
						openFolderInFinder(library.ExportsDir())
					}
				})

			// Content area inside subtle frosted surface
			if a.activeResourceTab == resTabProjects {
				a.viewResourcesProjects(c, projects)
			} else {
				a.viewResourcesExports(c, exports)
			}
		})
}

func (a *studioApp) viewResourcesExports(c *ui.Context, exports []library.ExportItem) {
	if len(exports) == 0 {
		ui.Column(c.Key("res-exports-empty")).
			Grow(1).
			FillWidth().
			AlignItems(ui.Center).
			Justify(ui.Center).
			Children(func() {
				ui.Column(c).
					Width(340).
					Padding(28, 24).
					AlignItems(ui.Center).
					Gap(8).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawGlassIsland(p, r, radiusIsland)
					}).
					Children(func() {
						ui.Text(c, "暂无导出成片").Font(fontUI).FontSize(13).FontWeight(500).TextColor(colInkPrimary).SingleLine()
						ui.Text(c, "在工作台导出 MP4 后将自动收录至 ~/Movies/Reel/Exports").Font(fontUI).FontSize(10.5).FontWeight(400).TextColor(colInkSecondary).SingleLine()
					})
			})
		return
	}

	// Responsive 3-column grid (wraps cleanly into rows of 3)
	ui.Column(c.Key("res-exports-grid")).
		Grow(1).
		FillWidth().
		Gap(14).
		Children(func() {
			const cols = 3
			for rowStart := 0; rowStart < len(exports); rowStart += cols {
				ui.Row(c.Key(fmt.Sprintf("res-exp-row-%d", rowStart))).
					FillWidth().
					Gap(14).
					Children(func() {
						for col := 0; col < cols; col++ {
							idx := rowStart + col
							if idx >= len(exports) {
								ui.Box(c.Key(fmt.Sprintf("res-exp-pad-%d", idx))).Grow(1)
								continue
							}
							a.viewExportCard(c, idx, exports[idx])
						}
					})
			}
		})
}

func (a *studioApp) viewExportCard(c *ui.Context, idx int, item library.ExportItem) {
	bm, meta := a.resources.thumbAndMeta(item.Path)
	cardKey := fmt.Sprintf("res-export-%d", idx)
	metaLine := formatExportMetaLine(meta, item.SizeBytes)
	durText := formatDurationBadge(meta.DurationSec)

	card := ui.Column(c.Key(cardKey)).
		Grow(1).
		Padding(8, 8, 10, 8).
		Gap(8).
		Cursor(ui.CursorPointer)
	cardHovered := card.Hovered() || a.isVerifyHovered(cardKey)

	actionClicked := false
	card.Draw(func(p *ui.Painter, r ui.Rect) {
		cardR := float32(14)
		if cardHovered {
			p.Shadow(r, cardR, 0, 12, 28, 0, colShadowAmbient)
			p.Shadow(r, cardR, 0, 3, 8, 0, colShadowContact)
			p.Fill(r, colGlassHover, cardR)
			p.Stroke(r, colIrisSoft, cardR, 1.2)
		} else {
			p.Shadow(r, cardR, 0, 8, 20, 0, colShadowAmbient)
			p.Shadow(r, cardR, 0, 2, 6, 0, colShadowContact)
			p.Fill(r, colGlassCard, cardR)
			p.Stroke(r, colHairlineLight, cardR, 1)
		}
		inner := ui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 0), H: max(r.H-1.5, 0)}
		p.Stroke(inner, colGlassRim, max(cardR-0.75, 0), 1)
	}).Children(func() {
		// Top 16:9 concentric 10px thumbnail
		thumbBox := ui.Box(c.Key(cardKey + "-thumb")).
			FillWidth().
			Height(198).
			Draw(func(p *ui.Painter, r ui.Rect) {
				thumbR := float32(10)
				p.Clip(r, thumbR, func() {
					p.Fill(r, colGlassRecessed, 0)
					if bm != nil {
						p.Image(bm, r, ui.Cover)
					}
				})
				p.Stroke(r, colHairlineLight, thumbR, 0.8)

				// Bottom-right frosted duration pill (1:1 optically centered)
				durSpan := ui.Span{
					Text:     durText,
					Font:     fontMono,
					Size:     10,
					Weight:   500,
					Features: "tnum",
					Color:    colGlassSolid,
				}
				tw, th := p.MeasureText(80, durSpan)
				pillW := tw + 12
				pillH := float32(18)
				pillRect := ui.Rect{
					X: r.X + r.W - pillW - 8,
					Y: r.Y + r.H - pillH - 8,
					W: pillW,
					H: pillH,
				}
				p.Fill(pillRect, ui.RGBA(24, 22, 36, 0.68), 6)
				p.Stroke(pillRect, ui.RGBA(255, 255, 255, 0.16), 6, 0.75)
				tx := pillRect.X + (pillRect.W-tw)/2
				ty := pillRect.Y + (pillRect.H-th)/2 - 0.5
				p.RichText(tx, ty, tw+4, durSpan)
			})

		// Implicit hover action cluster at thumbnail top-right (zero noise at rest)
		thumbBox.Children(func() {
			if cardHovered {
				ui.Row(c.Key(cardKey + "-actions")).
					Absolute().Top(8).Right(8).
					Gap(5).
					Children(func() {
						playKey := cardKey + "-play"
						if a.exportOverlayIconBtn(c, playKey, "play", "播放预览", false) {
							actionClicked = true
							openInDefaultApp(item.Path)
						}
						finderKey := cardKey + "-finder"
						if a.exportOverlayIconBtn(c, finderKey, "folder-open", "在 Finder 中显示", false) {
							actionClicked = true
							revealInFinder(item.Path)
						}
						delKey := cardKey + "-delete"
						if a.exportOverlayIconBtn(c, delKey, "trash-2", "删除成片", true) {
							actionClicked = true
							if err := library.DeleteExport(item.Path); err == nil {
								a.triggerResourcesRefresh()
							}
						}
					})
			}
		})

		// Bottom compact 2-line metadata footer
		ui.Column(c.Key(cardKey + "-info")).
			FillWidth().
			Padding(0, 4).
			Gap(3).
			Children(func() {
				ui.Text(c, item.Title).Font(fontUI).FontSize(11.5).FontWeight(500).TextColor(colInkPrimary).SingleLine()
				ui.Text(c, metaLine).Font(fontMono).FontSize(10).FontWeight(400).FontFeatures("tnum").TextColor(colInkSecondary).SingleLine()
			})
	})

	if card.Clicked() && !actionClicked {
		openInDefaultApp(item.Path)
	}
}

func (a *studioApp) exportOverlayIconBtn(c *ui.Context, key, iconName, tip string, danger bool) bool {
	btn := ui.Box(c.Key(key)).Size(24, 24).Cursor(ui.CursorPointer)
	hovered := btn.Hovered() || a.isVerifyHovered(key)
	pressed := btn.Pressed()
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		bg := ui.RGBA(255, 255, 255, 0.88)
		border := colGlassRim
		ink := colInkPrimary
		if hovered {
			bg = colGlassSolid
			border = colIrisSoft
			if danger {
				ink = ui.Hex("#C93B52")
			} else {
				ink = colIrisDeep
			}
		}
		if pressed {
			bg = colIrisMist
		}
		p.Shadow(r, radiusControl, 0, 2, 6, 0, colShadowAmbient)
		p.Fill(r, bg, radiusControl)
		p.Stroke(r, border, radiusControl, 0.9)
		progress := a.iconAnims.Progress(key, iconName, hovered)
		drawKubaiIcon(p, iconName, centerSquareRect(r, 14), ink, progress, hovered)
		if hovered || a.isForcedTooltip(key) {
			a.registerTooltip(key, tip, "", r, tipBelow)
		}
	})
	return btn.Clicked()
}

func (a *studioApp) viewResourcesProjects(c *ui.Context, projects []library.ProjectItem) {
	if len(projects) == 0 {
		ui.Column(c.Key("res-projects-empty")).
			Grow(1).
			FillWidth().
			AlignItems(ui.Center).
			Justify(ui.Center).
			Children(func() {
				ui.Column(c).
					Width(340).
					Padding(28, 24).
					AlignItems(ui.Center).
					Gap(8).
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawGlassIsland(p, r, radiusIsland)
					}).
					Children(func() {
						ui.Text(c, "暂无最近工程").Font(fontUI).FontSize(13).FontWeight(500).TextColor(colInkPrimary).SingleLine()
						ui.Text(c, "打开或通过 reel draft 生成工程后将自动记录在此").Font(fontUI).FontSize(10.5).FontWeight(400).TextColor(colInkSecondary).SingleLine()
					})
			})
		return
	}

	ui.Column(c.Key("res-projects-list")).
		Grow(1).
		FillWidth().
		Gap(10).
		Children(func() {
			for i, proj := range projects {
				if i >= 12 {
					break
				}
				a.viewProjectRowCard(c, i, proj)
			}
		})
}

func (a *studioApp) viewProjectRowCard(c *ui.Context, idx int, proj library.ProjectItem) {
	rowKey := fmt.Sprintf("res-project-%d", idx)
	isCurrent := a.ctrl != nil && filepath.Clean(a.ctrl.ProjectPath) == filepath.Clean(proj.Path)
	themeLabel := "Kyoto Paper"
	if strings.EqualFold(proj.Theme, "studio-dark") {
		themeLabel = "Studio Dark"
	}
	aspectLabel := proj.Aspect
	if aspectLabel == "poster" {
		aspectLabel = "海报"
	}
	modLabel := proj.ModTime.Format("2006-01-02 15:04")

	card := ui.Row(c.Key(rowKey)).
		FillWidth().
		Height(56).
		Padding(0, 14).
		AlignItems(ui.Center).
		Gap(12).
		Cursor(ui.CursorPointer)
	hovered := card.Hovered() || a.isVerifyHovered(rowKey)
	finderClicked := false

	card.Draw(func(p *ui.Painter, r ui.Rect) {
		rad := float32(12)
		if hovered || isCurrent {
			p.Shadow(r, rad, 0, 8, 20, 0, colShadowAmbient)
			p.Fill(r, colGlassHover, rad)
			p.Stroke(r, colIrisSoft, rad, 1.1)
		} else {
			p.Shadow(r, rad, 0, 4, 12, 0, colShadowContact)
			p.Fill(r, colGlassCard, rad)
			p.Stroke(r, colHairlineLight, rad, 1)
		}
		inner := ui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 0), H: max(r.H-1.5, 0)}
		p.Stroke(inner, colGlassRim, max(rad-0.75, 0), 1)
	}).Children(func() {
		// Left subtle active indicator dot
		ui.Box(c).Size(7, 7).Draw(func(p *ui.Painter, r ui.Rect) {
			col := colIrisSoft
			if isCurrent {
				col = colStatusGreen
			} else if hovered {
				col = colIrisCTA
			}
			p.Fill(r, col, 3.5)
		})

		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, proj.Title).Font(fontUI).FontSize(12).FontWeight(500).TextColor(colInkPrimary).SingleLine()
			ui.Text(c, proj.Path).Font(fontMono).FontSize(9.5).FontWeight(400).TextColor(colInkMuted).SingleLine()
		})

		// Compact Aspect & Theme badges
		ui.Box(c).Padding(3, 8).Radius(radiusSegItem).Background(colIrisMist).Border(1, colIrisSoft).Children(func() {
			ui.Text(c, aspectLabel).Font(fontMono).FontSize(10).FontWeight(500).TextColor(colIrisDeep).SingleLine()
		})
		ui.Box(c).Padding(3, 8).Radius(radiusSegItem).Background(colGlassRecessed).Children(func() {
			ui.Text(c, themeLabel).Font(fontUI).FontSize(10).FontWeight(400).TextColor(colInkSecondary).SingleLine()
		})

		ui.Text(c, modLabel).Font(fontMono).FontSize(10).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()

		// Hover-only Reveal in Finder button
		if hovered {
			fKey := rowKey + "-finder"
			if a.exportOverlayIconBtn(c, fKey, "folder-open", "在 Finder 中显示", false) {
				finderClicked = true
				revealInFinder(proj.Path)
			}
		} else {
			ui.Box(c).Size(24, 24)
		}
	})

	if card.Clicked() && !finderClicked {
		if err := a.loadProject(proj.Path); err == nil {
			a.activePage = pageWorkbench
			if a.win != nil {
				a.win.Update(func() {})
			}
		}
	}
}

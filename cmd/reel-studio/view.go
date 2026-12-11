package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/theme"
)

func (a *studioApp) view(c *ui.Context) {
	c.SetTheme(pearlTheme())
	c.Root().Background(colPearlBg)

	if a.ctrl != nil {
		if c.Root().Shortcut(0, ui.KeySpace) {
			a.ctrl.TogglePlay()
		}
		if c.Root().Shortcut(0, ui.KeyM) {
			a.ctrl.ToggleMute()
		}
		if c.Root().Shortcut(0, ui.KeyLeft) {
			a.ctrl.Step(-1)
		}
		if c.Root().Shortcut(0, ui.KeyRight) {
			a.ctrl.Step(1)
		}
		if c.Root().Shortcut(ui.Shift, ui.KeyLeft) {
			a.ctrl.Step(-10)
		}
		if c.Root().Shortcut(ui.Shift, ui.KeyRight) {
			a.ctrl.Step(10)
		}
	}

	ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
		drawPearlBackdrop(p, r)
	}).Children(func() {
		if a.ctrl == nil {
			a.viewWelcome(c)
			return
		}
		ui.Column(c).Fill().Padding(10, 22, 18, 22).Gap(14).Children(func() {
			a.viewTopBar(c)
			ui.Row(c).Grow(1).FillWidth().Gap(22).Children(func() {
				a.viewViewportColumn(c)
				a.viewInspectorIsland(c)
			})
			a.viewFilmstripTimeline(c)
		})
	})
}

func (a *studioApp) viewTopBar(c *ui.Context) {
	diagCount := len(a.ctrl.Diagnostics)
	statusDot := colStatusGreen
	if diagCount > 0 {
		statusDot = colStatusAmber
	}

	ui.Row(c).
		Height(42).
		FillWidth().
		Padding(0, 0, 0, 68). // clear macOS traffic lights
		AlignItems(ui.Center).
		Gap(10).
		Children(func() {
			// Frosted pearl brand bar (R_Card = 12px) with subtle status dot
			brandPill := ui.Row(c.Key("brand-pill")).
				Height(34).
				Padding(0, 14).
				AlignItems(ui.Center).
				Gap(8).
				Cursor(ui.CursorPointer).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawGlassIsland(p, r, radiusCard)
				}).
				Children(func() {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(statusDot)
					ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(13.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
					if a.ctrl.Project != nil && a.ctrl.Project.Title != "" {
						ui.Text(c, "·").Font(fontUI).FontSize(12).TextColor(colInkMuted).SingleLine()
						ui.Text(c, a.ctrl.Project.Title).Font(fontUI).FontSize(12.5).FontWeight(400).TextColor(colInkSecondary).SingleLine()
					}
				})
			if brandPill.Clicked() {
				a.ctrl.ShowDiagnostics = !a.ctrl.ShowDiagnostics
			}

			ui.Spacer(c)

			if a.ctrl.ExportStatus != "" {
				ui.Box(c).Padding(5, 12).Radius(radiusControl).Background(colGlassSurface).Border(1, colGlassRim).Children(func() {
					ui.Text(c, a.ctrl.ExportStatus).Font(fontUI).FontSize(11.5).FontWeight(500).TextColor(colInkSecondary).SingleLine()
				})
			}

			// Ghost frosted icon buttons: Export Still & Preview Sheet
			outBase := filepath.Dir(a.ctrl.ProjectPath)
			stillBtn := a.glassIconBtn(c.Key("top-still"), 36, 34, func(p *ui.Painter, r ui.Rect, hovered bool) {
				col := colInkPrimary
				if hovered {
					col = colIrisDeep
				}
				drawIconStill(p, r, col)
			})
			if stillBtn.Clicked() {
				dst := filepath.Join(outBase, fmt.Sprintf("still-f%d.png", a.ctrl.CurrentFrame))
				_ = a.ctrl.ExportStill(context.Background(), dst)
			}

			sheetBtn := a.glassIconBtn(c.Key("top-sheet"), 36, 34, func(p *ui.Painter, r ui.Rect, hovered bool) {
				col := colInkPrimary
				if hovered {
					col = colIrisDeep
				}
				drawIconGrid(p, r, col)
			})
			if sheetBtn.Clicked() {
				dst := filepath.Join(outBase, "preview-sheet.png")
				_ = a.ctrl.ExportPreviewSheet(context.Background(), dst)
			}

			// Primary Tier-5 Smoked Rosewood-Black (#262133) Export pill
			exportLabel := "导出"
			if a.ctrl.Exporting {
				if a.ctrl.ExportProgress > 0 {
					exportLabel = fmt.Sprintf("导出中… %.0f%%", a.ctrl.ExportProgress*100)
				} else {
					exportLabel = "导出中…"
				}
			}
			expBtn := ui.Row(c.Key("top-export")).
				Height(34).
				Padding(0, 16, 0, 13).
				AlignItems(ui.Center).
				Gap(7).
				Cursor(ui.CursorPointer).
				Draw(func(p *ui.Painter, r ui.Rect) {
					rad := radiusCard
					p.Shadow(r, rad, 0, 8, 22, 0, ui.RGBA(38, 33, 51, 0.24))
					p.Fill(r, colRosewood, rad)
					p.Stroke(r, ui.RGBA(24, 20, 36, 0.30), rad, 1)
					inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
					p.Stroke(inner, colRosewoodTop, max(rad-1, 0), 1)
				}).
				Children(func() {
					ui.Box(c).Size(15, 15).Draw(func(p *ui.Painter, r ui.Rect) {
						drawIconExport(p, r, colGlassSolid)
					})
					ui.Text(c, exportLabel).Font(fontUI).FontSize(13).FontWeight(500).TextColor(colGlassSolid).SingleLine()
				})
			if expBtn.Clicked() && !a.ctrl.Exporting {
				dst := filepath.Join(outBase, a.ctrl.Project.ID+".mp4")
				a.ctrl.ExportMP4Async(dst, func() {
					if a.win != nil {
						a.win.Update(func() {})
					}
				})
			}
		})
}

func (a *studioApp) viewViewportColumn(c *ui.Context) {
	tl := a.ctrl.Timeline
	bm := a.currentBitmap()
	guideRect, hasGuide := a.ctrl.ActiveFocusGuideStageRect()
	_, activeCam, hasCam := a.ctrl.SelectedCameraKeyframe()

	ui.Column(c).Grow(1).FillHeight().AlignItems(ui.Center).Gap(14).Children(func() {
		// Floating optical viewport (no heavy dark chrome box)
		vp := ui.Box(c.Key("viewport-canvas")).Grow(1).FillWidth()
		if hasGuide && hasCam {
			if px, py, ok := vp.PointerPosition(); ok {
				pressed := vp.Pressed()
				vt, vtOK := a.ctrl.ActiveViewportTransform(a.lastDstRect)
				if a.ctrl.DragActive {
					if vtOK {
						if nx, ny, nOK := studio.ViewportToSourceNormalized(float64(px), float64(py), vt); nOK {
							a.ctrl.UpdateFocusDrag(nx, ny)
						}
					}
					if !pressed {
						_ = a.ctrl.EndFocusDrag()
					}
				} else {
					hit := studio.HitTestFocusHandle(float64(px), float64(py), a.lastGuideRect, 14)
					a.hoverHandle = hit
					if pressed && !a.wasPressed && hit != studio.HandleNone && vtOK {
						if nx, ny, nOK := studio.ViewportToSourceNormalized(float64(px), float64(py), vt); nOK {
							a.ctrl.BeginFocusDrag(hit, nx, ny)
						}
					}
				}
				a.wasPressed = pressed
				if a.ctrl.DragActive || a.hoverHandle != studio.HandleNone {
					vp.Cursor(ui.CursorPointer)
				}
			} else if a.ctrl.DragActive && !vp.Pressed() {
				_ = a.ctrl.EndFocusDrag()
				a.wasPressed = false
			}
		}

		vp.Draw(func(p *ui.Painter, r ui.Rect) {
			if bm == nil || tl == nil || tl.Width <= 0 || tl.Height <= 0 {
				return
			}
			stageAspect := float32(tl.Width) / float32(tl.Height)
			wellAspect := r.W / max(r.H, 1)
			var dst ui.Rect
			if stageAspect > wellAspect {
				dst.W = r.W
				dst.H = dst.W / stageAspect
			} else {
				dst.H = r.H
				dst.W = dst.H * stageAspect
			}
			dst.X = r.X + (r.W-dst.W)/2
			dst.Y = r.Y + (r.H-dst.H)/2
			a.lastDstRect = renderir.Rect{X: float64(dst.X), Y: float64(dst.Y), W: float64(dst.W), H: float64(dst.H)}

			const vpRadius = radiusViewport
			p.Shadow(dst, vpRadius, 0, 20, 46, 0, colShadowViewport)
			p.Shadow(dst, vpRadius, 0, 4, 12, 0, colShadowContact)
			p.Clip(dst, vpRadius, func() {
				p.Image(bm, dst, ui.FillBox)

				// Refined optical viewfinder L-brackets (zero permanent debug text banner!)
				if hasGuide && hasCam {
					sx := dst.W / float32(tl.Width)
					sy := dst.H / float32(tl.Height)
					gr := ui.Rect{
						X: dst.X + float32(guideRect.X)*sx,
						Y: dst.Y + float32(guideRect.Y)*sy,
						W: float32(guideRect.W) * sx,
						H: float32(guideRect.H) * sy,
					}
					a.lastGuideRect = renderir.Rect{X: float64(gr.X), Y: float64(gr.Y), W: float64(gr.W), H: float64(gr.H)}

					// Delicate Tier-2 soft lavender hairline + Tier-4 deep iris optical L-brackets (4px soft bend)
					p.Stroke(gr, colIrisSoft, radiusSmall, 1.0)
					bracketCol := colIrisDeep
					if !a.ctrl.DragActive && a.hoverHandle == studio.HandleNone {
						// Subtle layered depth: soft lavender halo + deep iris precision corners
						drawCornerBracketsRounded(p, gr, 22, 4.0, radiusMicro, colIrisSoftGlow)
					}
					drawCornerBracketsRounded(p, gr, 22, 2.2, radiusMicro, bracketCol)

					// Subtle pearl corner grips only when hovered or dragging
					if a.ctrl.DragActive || a.hoverHandle != studio.HandleNone {
						drawPearlCornerGrips(p, gr, a.hoverHandle, a.ctrl.DragHandle)
					}

					// Tiny frosted micro-pill ONLY while actively dragging
					if a.ctrl.DragActive {
						fcx, fcy := a.ctrl.DragPreviewRect.Center()
						tag := fmt.Sprintf("%.2f× · %.2f, %.2f", activeCam.Zoom, fcx, fcy)
						sp := ui.Span{Text: tag, Size: 11, Weight: 600, Color: colInkPrimary, Font: fontMono, Features: "tnum"}
						tw, th := p.MeasureText(220, sp)
						tx := gr.X + (gr.W-tw-16)/2
						ty := gr.Y + 12
						pill := ui.Rect{X: tx, Y: ty, W: tw + 16, H: th + 8}
						p.Fill(pill, colGlassCard, radiusControl)
						p.Stroke(pill, colIrisMid, radiusControl, 1)
						p.RichText(tx+8, ty+4, tw+4, sp)
					}
				} else {
					a.lastGuideRect = renderir.Rect{}
				}
			})
			p.Stroke(dst, ui.RGBA(255, 255, 255, 0.72), vpRadius, 1)
		})

		// Centered floating frosted pearl transport pill
		a.viewTransportPill(c)
	})
}

func (a *studioApp) viewTransportPill(c *ui.Context) {
	tc := a.ctrl.FormatTimecode(a.ctrl.CurrentFrame) // "00:03.67"
	tcMain, tcFrac := tc, ""
	if dot := strings.IndexByte(tc, '.'); dot >= 0 {
		tcMain = tc[:dot]
		tcFrac = tc[dot:]
	}

	ui.Row(c.Key("transport-pill")).
		Height(46).
		Padding(0, 16).
		AlignItems(ui.Center).
		Gap(10).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlassIsland(p, r, radiusTransport)
		}).
		Children(func() {
			if a.transportIconBtn(c.Key("tr-prev"), false, func(p *ui.Painter, r ui.Rect) {
				drawIconStepPrev(p, r, colInkPrimary)
			}).Clicked() {
				a.ctrl.Step(-1)
			}

			playBtn := ui.Box(c.Key("tr-play")).Size(34, 34).Cursor(ui.CursorPointer).Draw(func(p *ui.Painter, r ui.Rect) {
				p.Fill(r, colGlassRecessed, radiusControl)
				if a.ctrl.Playing {
					drawIconPause(p, r, colInkPrimary)
				} else {
					drawIconPlay(p, r, colInkPrimary)
				}
			})
			if playBtn.Clicked() {
				a.ctrl.TogglePlay()
			}

			if a.transportIconBtn(c.Key("tr-next"), false, func(p *ui.Painter, r ui.Rect) {
				drawIconStepNext(p, r, colInkPrimary)
			}).Clicked() {
				a.ctrl.Step(1)
			}

			// Crisp split-tone SF Mono timecode (00:03 in primary ink, .67 in muted pearl gray)
			ui.Row(c).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tcMain).Font(fontMono).FontSize(16.5).FontWeight(500).FontFeatures("tnum").TextColor(colInkPrimary).SingleLine()
				ui.Text(c, tcFrac).Font(fontMono).FontSize(16.5).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()
			})

			ui.Box(c).Size(1, 18).Background(colHairlineLight)

			if a.transportIconBtn(c.Key("tr-mute"), a.ctrl.Muted, func(p *ui.Painter, r ui.Rect) {
				col := colInkPrimary
				if a.ctrl.Muted {
					col = colInkMuted
				}
				drawIconVolume(p, r, a.ctrl.Muted, col)
			}).Clicked() {
				a.ctrl.ToggleMute()
			}

			if a.transportIconBtn(c.Key("tr-guide"), a.ctrl.ShowFocusOverlay, func(p *ui.Painter, r ui.Rect) {
				col := colIrisDeep
				if !a.ctrl.ShowFocusOverlay {
					col = colInkMuted
				}
				drawIconViewfinder(p, r, a.ctrl.ShowFocusOverlay, col)
			}).Clicked() {
				a.ctrl.ShowFocusOverlay = !a.ctrl.ShowFocusOverlay
			}
		})
}

func (a *studioApp) viewInspectorIsland(c *ui.Context) {
	node, hasNode := a.ctrl.SelectedNode()
	headerTitle := "检视器"
	if hasNode {
		headerTitle = friendlyNodeName(node.ID)
	}
	hasOv := hasNode && a.ctrl.HasOverride(node.ID)

	ui.Column(c.Key("inspector-island")).
		Width(316).
		FillHeight().
		Padding(22, 22).
		Gap(18).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlassIsland(p, r, radiusIsland)
		}).
		Children(func() {
			// Header: Node title + subtle Reset or sliders emblem
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, headerTitle).Font(fontDisplay).FontSize(18).FontWeight(600).TextColor(colInkPrimary).SingleLine()
				ui.Spacer(c)
				if hasOv {
					resetBtn := ui.Row(c.Key("btn-reset")).
						Padding(4, 10).
						Radius(radiusControl).
						Background(colIrisMist).
						Border(1, colIrisSoft).
						AlignItems(ui.Center).
						Gap(5).
						Cursor(ui.CursorPointer).
						Children(func() {
							ui.Box(c).Size(12, 12).Draw(func(p *ui.Painter, r ui.Rect) {
								drawIconReset(p, r, colIrisDeep)
							})
							ui.Text(c, "重置").Font(fontUI).FontSize(11.5).FontWeight(500).TextColor(colIrisDeep).SingleLine()
						})
					if resetBtn.Clicked() {
						_ = a.ctrl.ResetOverride(node.ID)
					}
				} else {
					ui.Box(c).Size(20, 20).Draw(func(p *ui.Painter, r ui.Rect) {
						drawIconSliders(p, r, colInkSecondary)
					})
				}
			})

			// 舞台主题 (Theme Pack)
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, "舞台主题").Font(fontUI).FontSize(12).FontWeight(500).LetterSpacing(0.4).TextColor(colInkSecondary).SingleLine()
				ui.Row(c).FillWidth().Padding(3).Radius(radiusCard).Background(colGlassRecessed).Gap(3).Children(func() {
					curTheme := a.ctrl.Project.Theme
					if curTheme == "" {
						curTheme = theme.DefaultID
					}
					if a.pearlSegItem(c.Key("th-kyoto"), "Kyoto Paper", curTheme == theme.KyotoID, fontDisplay).Clicked() {
						_ = a.ctrl.SetTheme(theme.KyotoID)
					}
					if a.pearlSegItem(c.Key("th-dark"), "Studio Dark", curTheme == theme.StudioID, fontDisplay).Clicked() {
						_ = a.ctrl.SetTheme(theme.StudioID)
					}
				})
			})

			// 画幅比例 (Aspect Ratio)
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, "画幅比例").Font(fontUI).FontSize(12).FontWeight(500).LetterSpacing(0.4).TextColor(colInkSecondary).SingleLine()
				ui.Row(c).FillWidth().Padding(3).Radius(radiusCard).Background(colGlassRecessed).Gap(3).Children(func() {
					curAspect := a.ctrl.Project.Output.Aspect
					if curAspect == "" {
						curAspect = authoring.Aspect16x9
					}
					for _, asp := range []authoring.AspectRatio{authoring.Aspect16x9, authoring.Aspect9x16, authoring.Aspect1x1} {
						if a.pearlSegItem(c.Key("asp-"+string(asp)), string(asp), curAspect == asp, fontMono).Clicked() {
							_ = a.ctrl.SetAspect(asp)
						}
					}
				})
			})

			ui.Box(c).Height(1).FillWidth().Background(colHairlineSoft)

			// Precision Sliders (镜头变焦 / 聚光压暗 / 时间微调, or 画面缩放 / 时间微调)
			if hasNode {
				ov := a.ctrl.OverrideFor(node.ID)
				if _, cam, isCam := a.ctrl.SelectedCameraKeyframe(); isCam {
					a.precisionSlider(c, "zoom-"+node.ID, "镜头变焦", fmt.Sprintf("%.2f×", cam.Zoom),
						cam.Zoom, 1.0, 2.2, false,
						func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								z := round2(v)
								o.Zoom = &z
							})
						},
					)
					a.precisionSlider(c, "spot-"+node.ID, "聚光压暗", fmt.Sprintf("%.0f%%", cam.Spotlight*100),
						cam.Spotlight, 0.0, 1.0, true,
						func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								s := round2(v)
								o.Spotlight = &s
							})
						},
					)
				} else if node.Kind == string(renderir.ClipSegment) {
					curScale := 1.0
					if ov.Scale != nil && *ov.Scale > 0 {
						curScale = *ov.Scale
					}
					a.precisionSlider(c, "scale-"+node.ID, "画面缩放", fmt.Sprintf("%.2f×", curScale),
						curScale, 0.7, 1.2, true,
						func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								s := round2(v)
								o.Scale = &s
							})
						},
					)
				}

				var startDelta int64
				if ov.StartDeltaMs != nil {
					startDelta = *ov.StartDeltaMs
				}
				a.precisionSlider(c, "timing-"+node.ID, "时间微调", fmt.Sprintf("%+dms", startDelta),
					float64(startDelta), -1000, 1000, false,
					func(v float64) {
						snapped := int64(math.Round(v/50.0)) * 50
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							o.StartDeltaMs = &snapped
						})
					},
				)
			}

			// Optional subtle diagnostics sheet if toggled from brand pill
			if a.ctrl.ShowDiagnostics {
				ui.Column(c).FillWidth().Padding(10, 12).Radius(radiusSmall).Background(colGlassRecessed).Gap(4).Children(func() {
					if len(a.ctrl.Diagnostics) == 0 {
						ui.Text(c, "全部检查正常").Font(fontUI).FontSize(11.5).FontWeight(500).TextColor(colStatusGreen)
					} else {
						for i, d := range a.ctrl.Diagnostics {
							ui.Text(c.Key(fmt.Sprintf("diag-%d", i)), fmt.Sprintf("%s: %s", d.Code, d.Message)).Font(fontUI).FontSize(11.5).TextColor(colStatusAmber)
						}
					}
				})
			}
		})
}

func (a *studioApp) viewFilmstripTimeline(c *ui.Context) {
	tl := a.ctrl.Timeline
	if tl == nil || tl.TotalFrames <= 0 {
		return
	}
	nodes := a.ctrl.Nodes()
	var clips, cues []studio.NodeSummary
	for _, n := range nodes {
		if n.Kind == string(renderir.ClipTitleCard) || n.Kind == string(renderir.ClipSegment) {
			clips = append(clips, n)
		} else {
			cues = append(cues, n)
		}
	}

	// Pre-warm thumbnail bitmaps for every clip card
	thumbs := make(map[string]*ui.Bitmap, len(clips))
	for _, cl := range clips {
		thumbs[cl.ID] = a.clipThumbBitmap(cl.ID, cl.Anchor)
	}

	playFrac := float32(a.ctrl.CurrentFrame) / float32(max(tl.TotalFrames-1, 1))
	totalSec := float64(tl.DurationMs) / 1000.0

	dock := ui.Box(c.Key("filmstrip-dock")).Height(144).FillWidth()

	// Direct click / drag scrubbing across the ruler & cue strip
	if px, py, ok := dock.PointerPosition(); ok {
		pressed := dock.Pressed()
		padX := float32(20)
		innerW := max(a.lastTimelineW-padX*2, 1)

		if pressed {
			// Check if click landed on a Cue pearl dot (bottom band y >= 106)
			if !a.scrubbingTrack && py >= 104 {
				for _, cue := range cues {
					cx := padX + (float32(cue.Anchor)/float32(max(tl.TotalFrames-1, 1)))*innerW
					if math.Abs(float64(px-cx)) <= 16 {
						a.ctrl.SelectNode(cue.ID)
						break
					}
				}
			} else if !a.scrubbingTrack && py >= 40 && py < 104 {
				// Click on a filmstrip clip card selects it & jumps to its anchor
				targetF := int(math.Round(clampRange(float64(px-padX)/float64(innerW), 0, 1) * float64(tl.TotalFrames-1)))
				for _, cl := range clips {
					if targetF >= cl.StartFrame && targetF <= cl.EndFrame {
						a.ctrl.SelectNode(cl.ID)
						break
					}
				}
				a.scrubbingTrack = true
			} else {
				a.scrubbingTrack = true
			}
			if a.scrubbingTrack {
				frac := clampRange(float64(px-padX)/float64(innerW), 0, 1)
				a.ctrl.Seek(int(math.Round(frac * float64(tl.TotalFrames-1))))
			}
		} else {
			a.scrubbingTrack = false
		}
		dock.Cursor(ui.CursorPointer)
	} else if !dock.Pressed() {
		a.scrubbingTrack = false
	}

	dock.Draw(func(p *ui.Painter, r ui.Rect) {
		a.lastTimelineW = r.W
		drawGlassIsland(p, r, radiusIsland)

		padX := float32(20)
		innerW := max(r.W-padX*2, 1)
		x0 := r.X + padX

		// 1. Top precision time ruler (y = r.Y + 10 .. r.Y + 34)
		rulerY := r.Y + 12
		stepSec := 2.0
		if totalSec <= 4.0 {
			stepSec = 1.0
		}
		minorCount := int(math.Ceil(totalSec * 2))
		for i := 0; i <= minorCount; i++ {
			sec := float64(i) * 0.5
			if sec > totalSec+0.01 {
				break
			}
			tx := x0 + float32(sec/max(totalSec, 0.1))*innerW
			isMajor := math.Abs(math.Mod(sec, stepSec)) < 0.01
			tickH := float32(7)
			tickCol := ui.RGBA(28, 34, 48, 0.12)
			if isMajor {
				tickH = 14
				tickCol = ui.RGBA(28, 34, 48, 0.22)
				lbl := fmt.Sprintf("%d:%02d", int(sec)/60, int(sec)%60)
				p.RichText(tx+5, rulerY+2, 48, ui.Span{Text: lbl, Size: 11, Weight: 500, Color: colInkSecondary, Font: fontMono, Features: "tnum"})
			}
			p.Line(tx, rulerY, tx, rulerY+tickH, 1, tickCol)
		}

		// 2. Horizontal rounded filmstrip clip cards (non-overlapping visual cuts with crisp 8px gap)
		stripY := r.Y + 42
		stripH := float32(56)
		gap := float32(8)
		for i, cl := range clips {
			visStart := cl.StartFrame
			visEnd := cl.EndFrame
			if i > 0 && clips[i-1].EndFrame > cl.StartFrame {
				visStart = (clips[i-1].EndFrame + cl.StartFrame) / 2
			}
			if i+1 < len(clips) && cl.EndFrame > clips[i+1].StartFrame {
				visEnd = (cl.EndFrame + clips[i+1].StartFrame) / 2
			}
			sf := float32(visStart) / float32(max(tl.TotalFrames, 1))
			ef := float32(visEnd) / float32(max(tl.TotalFrames, 1))
			cx := x0 + sf*innerW
			cw := max((ef-sf)*innerW-gap, 44)
			if i == len(clips)-1 {
				cw = max(x0+innerW-cx, 44)
			}
			card := ui.Rect{X: cx, Y: stripY, W: cw, H: stripH}

			selected := cl.ID == a.ctrl.SelectedNodeID
			if !selected && a.ctrl.SelectedNodeID != "" {
				// Also highlight parent clip when its Camera Cue / Callout is selected
				if sel, ok := a.ctrl.SelectedNode(); ok && sel.ParentID == cl.ID {
					selected = true
				}
			}

			// Card surface with subtle thumbnail preview + Tier-2 outer glow + Tier-3 active edge (concentric R_Card = 12px)
			if selected {
				glow := ui.Rect{X: card.X - 2.5, Y: card.Y - 2.5, W: card.W + 5, H: card.H + 5}
				p.Fill(glow, colIrisSoftGlow, radiusCard+2.5)
			}
			p.Clip(card, radiusCard, func() {
				p.Fill(card, colGlassCard, radiusCard)
				if tb := thumbs[cl.ID]; tb != nil {
					p.Image(tb, card, ui.Cover)
					// Luminous pearl veil so thumbnail stays airy & legible
					p.Fill(card, ui.RGBA(248, 247, 252, 0.64), radiusCard)
				}
				p.RichText(card.X+12, card.Y+stripH-23, max(card.W-20, 20), ui.Span{
					Text:   friendlyNodeName(cl.ID),
					Size:   13,
					Weight: 600,
					Color:  colInkPrimary,
					Font:   fontDisplay,
				})
			})
			if selected {
				p.Stroke(card, colIrisMid, radiusCard, 1.8)
			} else {
				p.Stroke(card, colHairlineLight, radiusCard, 1)
			}
		}

		// 3. Bottom cue track with Tier-2 lavender halos & Tier-4 deep iris active pearl cores (R_Small = 8px)
		cueTrack := ui.Rect{X: x0, Y: r.Y + 108, W: innerW, H: 18}
		p.Fill(cueTrack, colGlassRecessed, radiusSmall)
		cueCenterY := cueTrack.Y + cueTrack.H/2
		for _, cue := range cues {
			cf := float32(cue.Anchor) / float32(max(tl.TotalFrames-1, 1))
			dx := x0 + cf*innerW
			isSel := cue.ID == a.ctrl.SelectedNodeID
			if isSel {
				p.Fill(ui.Rect{X: dx - 9, Y: cueCenterY - 9, W: 18, H: 18}, colIrisSoftGlow, 9)
				p.Fill(ui.Rect{X: dx - 4.5, Y: cueCenterY - 4.5, W: 9, H: 9}, colIrisDeep, 4.5)
				p.Stroke(ui.Rect{X: dx - 4.5, Y: cueCenterY - 4.5, W: 9, H: 9}, colGlassSolid, 4.5, 1.2)
			} else {
				p.Fill(ui.Rect{X: dx - 6, Y: cueCenterY - 6, W: 12, H: 12}, colIrisSoftGlow, 6)
				p.Fill(ui.Rect{X: dx - 4, Y: cueCenterY - 4, W: 8, H: 8}, colGlassSolid, 4)
				p.Stroke(ui.Rect{X: dx - 4, Y: cueCenterY - 4, W: 8, H: 8}, colIrisSoft, 4, 1.6)
			}
		}

		// 4. Continuous slender Tier-3 Morandi Iris Playhead Needle + Tier-4 Deep Iris cap (R_Micro = 4px)
		phX := x0 + playFrac*innerW
		capRect := ui.Rect{X: phX - 5.5, Y: r.Y + 2, W: 11, H: 15}
		p.Shadow(capRect, radiusMicro, 0, 2, 7, 0, colIrisDeepGlow)
		p.Fill(capRect, colIrisDeep, radiusMicro)
		p.Stroke(capRect, colIrisSoft, radiusMicro, 0.9)
		p.Line(phX, capRect.Y+capRect.H, phX, r.Y+r.H-4, 2.0, colIrisMid)
	})
}

func (a *studioApp) viewWelcome(c *ui.Context) {
	ui.Column(c).Fill().Padding(10, 22, 18, 22).Children(func() {
		// Minimal frameless top bar
		ui.Row(c).Height(42).FillWidth().Padding(0, 0, 0, 68).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(34).Padding(0, 14).AlignItems(ui.Center).Gap(8).Draw(func(p *ui.Painter, r ui.Rect) {
				drawGlassIsland(p, r, radiusCard)
			}).Children(func() {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(colIrisMid)
				ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(13.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
			})
		})

		// Centered Luminous Pearl floating gallery card (R_Island = 20px)
		ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Column(c).
				Width(460).
				Padding(40, 40).
				AlignItems(ui.Center).
				Gap(18).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawGlassIsland(p, r, radiusIsland)
				}).
				Children(func() {
					// Pearl & Deep Iris viewfinder emblem (R_Card = 12px)
					ui.Box(c).Size(68, 52).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, colGlassSolid, radiusCard)
						p.Stroke(r, colIrisSoft, radiusCard, 1)
						inner := ui.Rect{X: r.X + 14, Y: r.Y + 11, W: r.W - 28, H: r.H - 22}
						drawCornerBracketsRounded(p, inner, 10, 2.2, 3, colIrisDeep)
						p.Fill(ui.Rect{X: r.X + r.W/2 - 6.5, Y: r.Y + r.H/2 - 6.5, W: 13, H: 13}, colIrisSoftGlow, 6.5)
						p.Fill(ui.Rect{X: r.X + r.W/2 - 3.5, Y: r.Y + r.H/2 - 3.5, W: 7, H: 7}, colRosewood, 3.5)
					})

					ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(28).FontWeight(600).TextColor(colInkPrimary).SingleLine()
					ui.Text(c, "面向产品发布 Demo 与 Showreel 的精密精修台").Font(fontUI).FontSize(13).FontWeight(400).TextColor(colInkSecondary).SingleLine()

					if a.openErr != "" {
						ui.Box(c).FillWidth().Padding(8, 12).Radius(radiusSmall).Background(colIrisMist).Border(1, colIrisSoft).Children(func() {
							ui.Text(c, a.openErr).Font(fontUI).FontSize(12).TextColor(colIrisDeep)
						})
					}

					// Tier-5 Smoked Rosewood-Black (#262133) Open button (R_Card = 12px)
					openBtn := ui.Box(c.Key("welcome-open")).
						Padding(11, 26).
						Cursor(ui.CursorPointer).
						Draw(func(p *ui.Painter, r ui.Rect) {
							rad := radiusCard
							p.Shadow(r, rad, 0, 10, 24, 0, ui.RGBA(38, 33, 51, 0.24))
							p.Fill(r, colRosewood, rad)
							inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
							p.Stroke(inner, colRosewoodTop, max(rad-1, 0), 1)
						}).
						Children(func() {
							ui.Text(c, "打开 project.reel.json…").Font(fontUI).FontSize(13).FontWeight(500).TextColor(colGlassSolid).SingleLine()
						})
					if openBtn.Clicked() {
						a.promptOpenProject()
					}

					ui.Box(c).Height(1).FillWidth().Background(colHairlineSoft)

					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "Space").Font(fontMono).FontSize(11).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "播放").Font(fontUI).FontSize(11.5).TextColor(colInkMuted).SingleLine()
						})
						ui.Text(c, "·").Font(fontUI).FontSize(11.5).TextColor(colInkMuted).SingleLine()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "←/→").Font(fontMono).FontSize(11).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "逐帧").Font(fontUI).FontSize(11.5).TextColor(colInkMuted).SingleLine()
						})
						ui.Text(c, "·").Font(fontUI).FontSize(11.5).TextColor(colInkMuted).SingleLine()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "M").Font(fontMono).FontSize(11).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "静音").Font(fontUI).FontSize(11.5).TextColor(colInkMuted).SingleLine()
						})
					})
				})
		})
	})
}

func (a *studioApp) pearlSegItem(c *ui.Context, label string, active bool, font string) ui.Element {
	return ui.Row(c).
		Grow(1).
		Height(30).
		Justify(ui.Center).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if active {
				p.Shadow(r, radiusControl, 0, 2, 8, 0, colShadowAmbient)
				p.Fill(r, colGlassSolid, radiusControl)
				p.Stroke(r, colGlassRim, radiusControl, 1)
			}
		}).
		Children(func() {
			col := colInkSecondary
			w := 500
			if active {
				col = colInkPrimary
				w = 600
			}
			t := ui.Text(c, label).Font(font).FontSize(12).FontWeight(w).TextColor(col).SingleLine()
			if font == fontMono {
				t.FontFeatures("tnum")
			}
		})
}

func (a *studioApp) glassIconBtn(c *ui.Context, w, h float32, drawFn func(p *ui.Painter, r ui.Rect, hovered bool)) ui.Element {
	el := ui.Box(c).Size(w, h).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		rad := radiusIconBtn
		if hovered {
			p.Shadow(r, rad, 0, 4, 12, 0, colShadowContact)
			p.Fill(r, colIrisMist, rad)
			p.Stroke(r, colIrisSoft, rad, 1)
		} else {
			p.Fill(r, ui.RGBA(255, 255, 255, 0.58), rad)
			p.Stroke(r, colGlassRim, rad, 1)
		}
		drawFn(p, r, hovered)
	})
}

func (a *studioApp) transportIconBtn(c *ui.Context, active bool, drawFn func(p *ui.Painter, r ui.Rect)) ui.Element {
	el := ui.Box(c).Size(30, 30).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		if hovered || active {
			p.Fill(r, colIrisMist, radiusIconBtn)
			if active {
				p.Stroke(r, colIrisSoft, radiusIconBtn, 0.8)
			}
		}
		drawFn(p, r)
	})
}

func drawPearlCornerGrips(p *ui.Painter, r ui.Rect, hovered, active studio.FocusHandle) {
	pts := []struct {
		h    studio.FocusHandle
		x, y float32
	}{
		{studio.HandleTL, r.X, r.Y},
		{studio.HandleTR, r.X + r.W, r.Y},
		{studio.HandleBL, r.X, r.Y + r.H},
		{studio.HandleBR, r.X + r.W, r.Y + r.H},
	}
	for _, pt := range pts {
		hl := pt.h == hovered || pt.h == active
		rad := float32(4.5)
		if hl {
			rad = 6.0
		}
		box := ui.Rect{X: pt.x - rad, Y: pt.y - rad, W: rad * 2, H: rad * 2}
		p.Shadow(box, rad, 0, 2, 6, 0, colShadowAmbient)
		p.Fill(box, colGlassSolid, rad)
		p.Stroke(box, colIrisDeep, rad, 1.8)
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

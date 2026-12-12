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
	c.SetTheme(pondTheme())
	c.Root().Background(colPaperBg)
	a.resetFrameTooltips()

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
		drawPondBackdrop(p, r)
	}).Children(func() {
		if a.ctrl == nil {
			a.viewWelcome(c)
		} else {
			ui.Column(c).Fill().Padding(10, 12, 12, 12).Gap(10).Children(func() {
				a.viewTopBar(c)
				ui.Row(c).Grow(1).FillWidth().Gap(10).Children(func() {
					a.viewViewportColumn(c)
					a.viewInspectorIsland(c)
				})
				a.viewFilmstripTimeline(c)
			})
		}

		// Top-most global Tooltip overlay (PassThrough so it never intercepts pointer events)
		ui.Box(c.Key("tooltip-overlay")).
			Absolute().Left(0).Top(0).Fill().
			PassThrough().
			Draw(func(p *ui.Painter, r ui.Rect) {
				a.drawActiveTooltips(p, r)
			})
	})
}

func (a *studioApp) viewTopBar(c *ui.Context) {
	diagCount := len(a.ctrl.Diagnostics)
	statusDot := colStatusLotus
	diagTip := "全部检查正常 · 0 诊断"
	if diagCount > 0 {
		statusDot = colStatusAmber
		diagTip = fmt.Sprintf("发现 %d 项编译诊断 · 点击查看", diagCount)
	}

	ui.Row(c).
		Height(34).
		FillWidth().
		Padding(0, 0, 0, 72). // clear macOS traffic lights
		AlignItems(ui.Center).
		Gap(6).
		Children(func() {
			// Compact brand bar (26px height, 9px radius, 11.5pt)
			brandPill := ui.Row(c.Key("brand-pill")).
				Height(26).
				Padding(0, 10).
				AlignItems(ui.Center).
				Gap(6).
				Cursor(ui.CursorPointer)
			brandHovered := brandPill.Hovered()
			brandPill.
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawGlassIsland(p, r, radiusBrand)
					if brandHovered || a.isForcedTooltip("brand-pill") {
						a.registerTooltip("brand-pill", diagTip, "", r, tipBelow)
					}
				}).
				Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(statusDot)
					ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(11.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
					if a.ctrl.Project != nil && a.ctrl.Project.Title != "" {
						ui.Text(c, "·").Font(fontUI).FontSize(11).TextColor(colInkMuted).SingleLine()
						ui.Text(c, a.ctrl.Project.Title).Font(fontUI).FontSize(11.5).FontWeight(400).TextColor(colInkSecondary).SingleLine()
					}
				})
			if brandPill.Clicked() {
				a.ctrl.ShowDiagnostics = !a.ctrl.ShowDiagnostics
			}

			ui.Spacer(c)

			if a.ctrl.Exporting {
				progTxt := "导出中…"
				if a.ctrl.ExportProgress > 0 {
					progTxt = fmt.Sprintf("导出中 %.0f%%", a.ctrl.ExportProgress*100)
				}
				ui.Box(c).Padding(4, 9).Radius(radiusControl).Background(colPondMist).Border(1, colPondSoft).Children(func() {
					ui.Text(c, progTxt).Font(fontMono).FontSize(10.5).FontWeight(500).FontFeatures("tnum").TextColor(colPondDeep).SingleLine()
				})
			} else if a.ctrl.ExportStatus != "" {
				ui.Box(c).Padding(4, 9).Radius(radiusControl).Background(colGlassSurface).Border(1, colGlassRim).Children(func() {
					ui.Text(c, a.ctrl.ExportStatus).Font(fontUI).FontSize(10.5).FontWeight(500).TextColor(colInkSecondary).SingleLine()
				})
			}

			// 3 pure-icon 26x26px action buttons (8px radius, 13.5px icon, 6px gap)
			outBase := filepath.Dir(a.ctrl.ProjectPath)
			stillBtn := a.glassIconBtn(c.Key("top-still"), "top-still", "导出封面 · Still", "", 26, 26, func(p *ui.Painter, r ui.Rect, hovered bool) {
				col := colInkPrimary
				if hovered {
					col = colPondDeep
				}
				drawIconStill(p, insetRectToSize(r, 13.5), col)
			})
			if stillBtn.Clicked() {
				dst := filepath.Join(outBase, fmt.Sprintf("still-f%d.png", a.ctrl.CurrentFrame))
				_ = a.ctrl.ExportStill(context.Background(), dst)
			}

			sheetBtn := a.glassIconBtn(c.Key("top-sheet"), "top-sheet", "审片网格 · Preview Sheet", "", 26, 26, func(p *ui.Painter, r ui.Rect, hovered bool) {
				col := colInkPrimary
				if hovered {
					col = colPondDeep
				}
				drawIconGrid(p, insetRectToSize(r, 13.5), col)
			})
			if sheetBtn.Clicked() {
				dst := filepath.Join(outBase, "preview-sheet.png")
				_ = a.ctrl.ExportPreviewSheet(context.Background(), dst)
			}

			// Pure-icon 26x26px Deep Lake Teal (#2F728E) Export button
			expBtn := ui.Box(c.Key("top-export")).
				Size(26, 26).
				Cursor(ui.CursorPointer)
			expHovered := expBtn.Hovered()
			expPressed := expBtn.Pressed()
			expBtn.Draw(func(p *ui.Painter, r ui.Rect) {
				drawPrimaryPondButton(p, r, radiusIconBtn, expHovered, expPressed)
				drawIconExport(p, insetRectToSize(r, 13.5), colGlassSolid)
				if expHovered || a.isForcedTooltip("top-export") {
					a.registerTooltip("top-export", "导出视频 · MP4 1080p60", "", r, tipBelow)
				}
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

	ui.Column(c).Grow(1).FillHeight().AlignItems(ui.Center).Gap(10).Children(func() {
		// Floating optical viewport (maximized area)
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
			p.Shadow(dst, vpRadius, 0, 18, 42, 0, colShadowViewport)
			p.Shadow(dst, vpRadius, 0, 3, 10, 0, colShadowContact)
			p.Clip(dst, vpRadius, func() {
				p.Image(bm, dst, ui.FillBox)

				// Refined optical viewfinder L-brackets (4px soft corner bend)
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

					p.Stroke(gr, colPondSoft, radiusSegItem, 1.0)
					if !a.ctrl.DragActive && a.hoverHandle == studio.HandleNone {
						drawCornerBracketsRounded(p, gr, 20, 3.8, radiusMicro, colPondSoftGlow)
					}
					drawCornerBracketsRounded(p, gr, 20, 2.0, radiusMicro, colPondDeep)

					if a.ctrl.DragActive || a.hoverHandle != studio.HandleNone {
						drawPondCornerGrips(p, gr, a.hoverHandle, a.ctrl.DragHandle)
					}

					if a.ctrl.DragActive {
						fcx, fcy := a.ctrl.DragPreviewRect.Center()
						tag := fmt.Sprintf("%.2f× · %.2f, %.2f", activeCam.Zoom, fcx, fcy)
						sp := ui.Span{Text: tag, Size: 10.5, Weight: 600, Color: colInkPrimary, Font: fontMono, Features: "tnum"}
						tw, th := p.MeasureText(220, sp)
						tx := gr.X + (gr.W-tw-14)/2
						ty := gr.Y + 10
						pill := ui.Rect{X: tx, Y: ty, W: tw + 14, H: th + 6}
						p.Fill(pill, colGlassCard, radiusControl)
						p.Stroke(pill, colPondMid, radiusControl, 1)
						p.RichText(tx+7, ty+3, tw+4, sp)
					}
				} else {
					a.lastGuideRect = renderir.Rect{}
				}
			})
			p.Stroke(dst, ui.RGBA(255, 255, 255, 0.72), vpRadius, 1)
		})

		// Compact floating frosted pearl transport bar (30px height, 12px radius)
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
		Height(30).
		Padding(0, 10).
		AlignItems(ui.Center).
		Gap(4).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlassIsland(p, r, radiusTransport)
		}).
		Children(func() {
			if a.transportIconBtn(c.Key("tr-prev"), "tr-prev", "上一帧", "←", false, func(p *ui.Painter, r ui.Rect) {
				drawIconStepPrev(p, insetRectToSize(r, 12.5), colInkPrimary)
			}).Clicked() {
				a.ctrl.Step(-1)
			}

			playBtn := ui.Box(c.Key("tr-play")).Size(24, 24).Cursor(ui.CursorPointer)
			playHovered := playBtn.Hovered()
			playBtn.Draw(func(p *ui.Painter, r ui.Rect) {
				if playHovered {
					p.Fill(r, colPondMist, radiusControl)
				} else {
					p.Fill(r, colGlassRecessed, radiusControl)
				}
				ir := insetRectToSize(r, 12.5)
				if a.ctrl.Playing {
					drawIconPause(p, ir, colInkPrimary)
				} else {
					drawIconPlay(p, ir, colInkPrimary)
				}
				if playHovered || a.isForcedTooltip("tr-play") {
					a.registerTooltip("tr-play", "播放 / 暂停", "Space", r, tipAbove)
				}
			})
			if playBtn.Clicked() {
				a.ctrl.TogglePlay()
			}

			if a.transportIconBtn(c.Key("tr-next"), "tr-next", "下一帧", "→", false, func(p *ui.Painter, r ui.Rect) {
				drawIconStepNext(p, insetRectToSize(r, 12.5), colInkPrimary)
			}).Clicked() {
				a.ctrl.Step(1)
			}

			// Compact 11.5pt SF Mono split-tone timecode
			ui.Row(c).Padding(0, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tcMain).Font(fontMono).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(colInkPrimary).SingleLine()
				ui.Text(c, tcFrac).Font(fontMono).FontSize(11.5).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()
			})

			ui.Box(c).Size(1, 14).Background(colHairlineLight)

			muteTip := "静音"
			if a.ctrl.Muted {
				muteTip = "开启声音"
			}
			if a.transportIconBtn(c.Key("tr-mute"), "tr-mute", muteTip, "M", a.ctrl.Muted, func(p *ui.Painter, r ui.Rect) {
				col := colInkPrimary
				if a.ctrl.Muted {
					col = colInkMuted
				}
				drawIconVolume(p, insetRectToSize(r, 12.5), a.ctrl.Muted, col)
			}).Clicked() {
				a.ctrl.ToggleMute()
			}

			if a.transportIconBtn(c.Key("tr-guide"), "tr-guide", "聚焦参考框", "", a.ctrl.ShowFocusOverlay, func(p *ui.Painter, r ui.Rect) {
				col := colPondDeep
				if !a.ctrl.ShowFocusOverlay {
					col = colInkMuted
				}
				drawIconViewfinder(p, insetRectToSize(r, 12.5), a.ctrl.ShowFocusOverlay, col)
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
		Width(244).
		FillHeight().
		Padding(14, 14).
		Gap(13).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlassIsland(p, r, radiusIsland)
		}).
		Children(func() {
			// Header: 14pt node title + 24x24px pure-icon Reset button
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, headerTitle).Font(fontDisplay).FontSize(14).FontWeight(600).TextColor(colInkPrimary).SingleLine()
				ui.Spacer(c)
				if hasOv {
					resetBtn := ui.Box(c.Key("btn-reset")).
						Size(24, 24).
						Cursor(ui.CursorPointer)
					resetHovered := resetBtn.Hovered()
					resetBtn.Draw(func(p *ui.Painter, r ui.Rect) {
						bg := colPondMist
						if resetHovered {
							bg = colPondMistHover
						}
						p.Fill(r, bg, radiusControl)
						p.Stroke(r, colPondSoft, radiusControl, 0.9)
						drawIconReset(p, insetRectToSize(r, 12.5), colPondDeep)
						if resetHovered || a.isForcedTooltip("btn-reset") {
							a.registerTooltip("btn-reset", "重置当前节点微调", "", r, tipBelow)
						}
					})
					if resetBtn.Clicked() {
						_ = a.ctrl.ResetOverride(node.ID)
					}
				} else {
					ui.Box(c).Size(18, 18).Draw(func(p *ui.Painter, r ui.Rect) {
						drawIconSliders(p, r, colInkSecondary)
					})
				}
			})

			// 舞台主题 (Theme Pack): Pond Paper | Kyoto Paper | Studio Dark (compact fit inside 244px)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, "舞台主题").Font(fontUI).FontSize(11).FontWeight(500).LetterSpacing(0.3).TextColor(colInkSecondary).SingleLine()
				ui.Row(c).FillWidth().Height(26).Padding(3).Radius(radiusIconBtn).Background(colGlassRecessed).Gap(2).AlignItems(ui.Center).Children(func() {
					curTheme := a.ctrl.Project.Theme
					if curTheme == "" {
						curTheme = theme.DefaultID
					}
					if a.pondSegItem(c.Key("th-pond"), "Pond Paper", curTheme == theme.PondID, fontDisplay, 10.0).Clicked() {
						_ = a.ctrl.SetTheme(theme.PondID)
					}
					if a.pondSegItem(c.Key("th-kyoto"), "Kyoto Paper", curTheme == theme.KyotoID, fontDisplay, 10.0).Clicked() {
						_ = a.ctrl.SetTheme(theme.KyotoID)
					}
					if a.pondSegItem(c.Key("th-dark"), "Studio Dark", curTheme == theme.StudioID, fontDisplay, 10.0).Clicked() {
						_ = a.ctrl.SetTheme(theme.StudioID)
					}
				})
			})

			// 画幅比例 (Aspect Ratio): 16:9 | 9:16 | 1:1 | 海报 (poster 1080x1530)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, "画幅比例").Font(fontUI).FontSize(11).FontWeight(500).LetterSpacing(0.3).TextColor(colInkSecondary).SingleLine()
				ui.Row(c).FillWidth().Height(26).Padding(3).Radius(radiusIconBtn).Background(colGlassRecessed).Gap(2).AlignItems(ui.Center).Children(func() {
					curAspect := a.ctrl.Project.Output.Aspect
					if curAspect == "" {
						curAspect = authoring.Aspect16x9
					}
					if curAspect == authoring.AspectRatio("1:1.414") {
						curAspect = authoring.AspectPoster
					}
					aspectOpts := []struct {
						val   authoring.AspectRatio
						label string
						font  string
					}{
						{authoring.Aspect16x9, "16:9", fontMono},
						{authoring.Aspect9x16, "9:16", fontMono},
						{authoring.Aspect1x1, "1:1", fontMono},
						{authoring.AspectPoster, "海报", fontUI},
					}
					for _, opt := range aspectOpts {
						if a.pondSegItem(c.Key("asp-"+string(opt.val)), opt.label, curAspect == opt.val, opt.font, 11.0).Clicked() {
							_ = a.ctrl.SetAspect(opt.val)
						}
					}
				})
			})

			ui.Box(c).Height(1).FillWidth().Background(colHairlineSoft)

			// Precision Sliders (3px track, 12px/14px thumb, 11.5pt SF Mono value)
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

			// Optional subtle diagnostics sheet if toggled from brand bar
			if a.ctrl.ShowDiagnostics {
				ui.Column(c).FillWidth().Padding(8, 10).Radius(radiusSegItem).Background(colGlassRecessed).Gap(3).Children(func() {
					if len(a.ctrl.Diagnostics) == 0 {
						ui.Text(c, "全部检查正常").Font(fontUI).FontSize(11).FontWeight(500).TextColor(colStatusLotus)
					} else {
						for i, d := range a.ctrl.Diagnostics {
							ui.Text(c.Key(fmt.Sprintf("diag-%d", i)), fmt.Sprintf("%s: %s", d.Code, d.Message)).Font(fontUI).FontSize(10.5).TextColor(colStatusAmber)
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

	thumbs := make(map[string]*ui.Bitmap, len(clips))
	for _, cl := range clips {
		thumbs[cl.ID] = a.clipThumbBitmap(cl.ID, cl.Anchor)
	}

	playFrac := float32(a.ctrl.CurrentFrame) / float32(max(tl.TotalFrames-1, 1))
	totalSec := float64(tl.DurationMs) / 1000.0

	// Compact 98px unified filmstrip dock (16px radius, 10px 12px padding)
	dock := ui.Box(c.Key("filmstrip-dock")).Height(98).FillWidth()

	a.hoverCueID = ""
	if px, py, ok := dock.PointerPosition(); ok {
		pressed := dock.Pressed()
		padX := float32(12)
		innerW := max(a.lastTimelineW-padX*2, 1)

		// Detect hover over Cue pearl dots (bottom band y >= 72)
		if py >= 70 {
			for _, cue := range cues {
				cx := padX + (float32(cue.Anchor)/float32(max(tl.TotalFrames-1, 1)))*innerW
				if math.Abs(float64(px-cx)) <= 12 {
					a.hoverCueID = cue.ID
					break
				}
			}
		}

		if pressed {
			if !a.scrubbingTrack && py >= 70 && a.hoverCueID != "" {
				a.ctrl.SelectNode(a.hoverCueID)
			} else if !a.scrubbingTrack && py >= 26 && py < 72 {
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

		padX := float32(12)
		innerW := max(r.W-padX*2, 1)
		x0 := r.X + padX

		// 1. Compact 14px time ruler (y = r.Y + 8 .. r.Y + 22, 10pt SF Mono)
		rulerY := r.Y + 8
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
			tickH := float32(5)
			tickCol := ui.RGBA(28, 34, 48, 0.12)
			if isMajor {
				tickH = 11
				tickCol = ui.RGBA(28, 34, 48, 0.22)
				lbl := fmt.Sprintf("%d:%02d", int(sec)/60, int(sec)%60)
				p.RichText(tx+4, rulerY, 44, ui.Span{Text: lbl, Size: 10, Weight: 500, Color: colInkSecondary, Font: fontMono, Features: "tnum"})
			}
			p.Line(tx, rulerY, tx, rulerY+tickH, 1, tickCol)
		}

		// 2. Compact 44px filmstrip clip cards (9px radius, 11pt title, strict 9px thumbnail clip)
		stripY := r.Y + 26
		stripH := float32(44)
		gap := float32(6)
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
			cw := max((ef-sf)*innerW-gap, 40)
			if i == len(clips)-1 {
				cw = max(x0+innerW-cx, 40)
			}
			card := ui.Rect{X: cx, Y: stripY, W: cw, H: stripH}

			selected := cl.ID == a.ctrl.SelectedNodeID
			if !selected && a.ctrl.SelectedNodeID != "" {
				if sel, ok := a.ctrl.SelectedNode(); ok && sel.ParentID == cl.ID {
					selected = true
				}
			}

			if selected {
				glow := ui.Rect{X: card.X - 2, Y: card.Y - 2, W: card.W + 4, H: card.H + 4}
				p.Fill(glow, colPondSoftGlow, radiusBrand+2)
			}
			p.Clip(card, radiusBrand, func() {
				p.Fill(card, colGlassCard, radiusBrand)
				if tb := thumbs[cl.ID]; tb != nil {
					p.Image(tb, card, ui.Cover)
					p.Fill(card, ui.RGBA(250, 249, 244, 0.64), radiusBrand)
				}
				p.RichText(card.X+9, card.Y+stripH-19, max(card.W-16, 20), ui.Span{
					Text:   friendlyNodeName(cl.ID),
					Size:   11,
					Weight: 600,
					Color:  colInkPrimary,
					Font:   fontDisplay,
				})
			})
			if selected {
				p.Stroke(card, colPondMid, radiusBrand, 1.6)
			} else {
				p.Stroke(card, colHairlineLight, radiusBrand, 1)
			}
		}

		// 3. Compact 16px Cue pearl track (Tier-2 outer ring + 1% Maple-Red active core) + Tooltip
		cueTrack := ui.Rect{X: x0, Y: r.Y + 74, W: innerW, H: 16}
		p.Fill(cueTrack, colGlassRecessed, radiusSegItem)
		cueCenterY := cueTrack.Y + cueTrack.H/2
		for _, cue := range cues {
			cf := float32(cue.Anchor) / float32(max(tl.TotalFrames-1, 1))
			dx := x0 + cf*innerW
			isSel := cue.ID == a.ctrl.SelectedNodeID
			tipID := "cue-" + cue.ID
			dotDia := float32(7.0)
			if isSel {
				dotDia = 9.0
				p.Fill(ui.Rect{X: dx - 7.5, Y: cueCenterY - 7.5, W: 15, H: 15}, colMapleGlow, 7.5)
				p.Fill(ui.Rect{X: dx - dotDia/2, Y: cueCenterY - dotDia/2, W: dotDia, H: dotDia}, colMapleSpark, dotDia/2)
				p.Stroke(ui.Rect{X: dx - dotDia/2, Y: cueCenterY - dotDia/2, W: dotDia, H: dotDia}, colGlassSolid, dotDia/2, 1.1)
			} else {
				p.Fill(ui.Rect{X: dx - 5.5, Y: cueCenterY - 5.5, W: 11, H: 11}, colPondSoftGlow, 5.5)
				p.Fill(ui.Rect{X: dx - dotDia/2, Y: cueCenterY - dotDia/2, W: dotDia, H: dotDia}, colGlassSolid, dotDia/2)
				p.Stroke(ui.Rect{X: dx - dotDia/2, Y: cueCenterY - dotDia/2, W: dotDia, H: dotDia}, colPondSoft, dotDia/2, 1.4)
			}

			if a.hoverCueID == cue.ID || a.isForcedTooltip(tipID) {
				tipText := a.cueTooltipText(cue)
				anchor := ui.Rect{X: dx - 6, Y: cueCenterY - 6, W: 12, H: 12}
				a.registerTooltip(tipID, tipText, "", anchor, tipAbove)
			}
		}

		// 4. Continuous slender Tier-3 Watercolor Teal Playhead Needle + 1% Maple-Red cap
		phX := x0 + playFrac*innerW
		capRect := ui.Rect{X: phX - 4.5, Y: r.Y + 2, W: 9, H: 12}
		p.Shadow(capRect, radiusMicro, 0, 1.5, 5, 0, colMapleGlow)
		p.Fill(capRect, colMapleSpark, radiusMicro)
		p.Stroke(capRect, colGlassSolid, radiusMicro, 0.7)
		p.Line(phX, capRect.Y+capRect.H, phX, r.Y+r.H-3, 1.8, colPondMid)
	})
}

func (a *studioApp) cueTooltipText(cue studio.NodeSummary) string {
	name := friendlyNodeName(cue.ID)
	tc := a.ctrl.FormatTimecode(cue.Anchor)
	if a.ctrl.Timeline != nil {
		for i := range a.ctrl.Timeline.Clips {
			seg := a.ctrl.Timeline.Clips[i].Segment
			if seg == nil {
				continue
			}
			for _, cam := range seg.CameraTrack {
				if cam.ID == cue.ID {
					return fmt.Sprintf("%s · %.2f× · %s", name, cam.Zoom, tc)
				}
			}
		}
	}
	return fmt.Sprintf("%s · %s", name, tc)
}

func (a *studioApp) viewWelcome(c *ui.Context) {
	ui.Column(c).Fill().Padding(10, 12, 12, 12).Children(func() {
		// Minimal compact top bar (34px)
		ui.Row(c).Height(34).FillWidth().Padding(0, 0, 0, 72).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Height(26).Padding(0, 10).AlignItems(ui.Center).Gap(6).Draw(func(p *ui.Painter, r ui.Rect) {
				drawGlassIsland(p, r, radiusBrand)
			}).Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(colStatusLotus)
				ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(11.5).FontWeight(600).TextColor(colInkPrimary).SingleLine()
			})
		})

		// Compact centered Atelier Pond cotton-paper gallery card (16px radius)
		ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Column(c).
				Width(388).
				Padding(28, 30).
				AlignItems(ui.Center).
				Gap(14).
				Draw(func(p *ui.Painter, r ui.Rect) {
					drawGlassIsland(p, r, radiusIsland)
				}).
				Children(func() {
					// Compact Deep Lake Teal viewfinder emblem + 1% Maple-Red aperture dot
					ui.Box(c).Size(54, 42).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, colGlassSolid, radiusBrand)
						p.Stroke(r, colPondSoft, radiusBrand, 1)
						inner := ui.Rect{X: r.X + 11, Y: r.Y + 9, W: r.W - 22, H: r.H - 18}
						drawCornerBracketsRounded(p, inner, 8, 2.0, 2.5, colPondDeep)
						p.Fill(ui.Rect{X: r.X + r.W/2 - 5.5, Y: r.Y + r.H/2 - 5.5, W: 11, H: 11}, colMapleGlow, 5.5)
						p.Fill(ui.Rect{X: r.X + r.W/2 - 3, Y: r.Y + r.H/2 - 3, W: 6, H: 6}, colMapleSpark, 3)
					})

					ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(22).FontWeight(600).TextColor(colInkPrimary).SingleLine()
					ui.Text(c, "面向产品发布 Demo 与 Showreel 的精密精修台").Font(fontUI).FontSize(12).FontWeight(400).TextColor(colInkSecondary).SingleLine()

					if a.openErr != "" {
						ui.Box(c).FillWidth().Padding(7, 10).Radius(radiusSegItem).Background(colPondMist).Border(1, colPondSoft).Children(func() {
							ui.Text(c, a.openErr).Font(fontUI).FontSize(11.5).TextColor(colPondDeep)
						})
					}

					// Compact 32px Deep Lake Teal (#2F728E) Open button (9px radius, 12pt)
					openBtn := ui.Row(c.Key("welcome-open")).
						Height(32).
						Padding(0, 20).
						AlignItems(ui.Center).
						Justify(ui.Center).
						Cursor(ui.CursorPointer)
					openHovered := openBtn.Hovered()
					openPressed := openBtn.Pressed()
					openBtn.
						Draw(func(p *ui.Painter, r ui.Rect) {
							drawPrimaryPondButton(p, r, radiusBrand, openHovered, openPressed)
						}).
						Children(func() {
							ui.Text(c, "打开 project.reel.json…").Font(fontUI).FontSize(12).FontWeight(500).TextColor(colGlassSolid).SingleLine()
						})
					if openBtn.Clicked() {
						a.promptOpenProject()
					}

					ui.Box(c).Height(1).FillWidth().Background(colHairlineSoft)

					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "Space").Font(fontMono).FontSize(10.5).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "播放").Font(fontUI).FontSize(10.5).TextColor(colInkMuted).SingleLine()
						})
						ui.Text(c, "·").Font(fontUI).FontSize(10.5).TextColor(colInkMuted).SingleLine()
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "←/→").Font(fontMono).FontSize(10.5).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "逐帧").Font(fontUI).FontSize(10.5).TextColor(colInkMuted).SingleLine()
						})
						ui.Text(c, "·").Font(fontUI).FontSize(10.5).TextColor(colInkMuted).SingleLine()
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "M").Font(fontMono).FontSize(10.5).FontWeight(500).TextColor(colInkSecondary).SingleLine()
							ui.Text(c, "静音").Font(fontUI).FontSize(10.5).TextColor(colInkMuted).SingleLine()
						})
					})
				})
		})
	})
}

func (a *studioApp) pondSegItem(c *ui.Context, label string, active bool, font string, size float32) ui.Element {
	return ui.Row(c).
		Grow(1).
		Height(20).
		Justify(ui.Center).
		AlignItems(ui.Center).
		Cursor(ui.CursorPointer).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if active {
				p.Shadow(r, radiusSegItem, 0, 1.5, 5, 0, colShadowAmbient)
				p.Fill(r, colGlassSolid, radiusSegItem)
				p.Stroke(r, colGlassRim, radiusSegItem, 0.8)
			}
		}).
		Children(func() {
			col := colInkSecondary
			w := 500
			if active {
				col = colInkPrimary
				w = 600
			}
			t := ui.Text(c, label).Font(font).FontSize(size).FontWeight(w).TextColor(col).SingleLine()
			if font == fontMono {
				t.FontFeatures("tnum")
			}
		})
}

func (a *studioApp) glassIconBtn(c *ui.Context, tipID, tipText, tipKey string, w, h float32, drawFn func(p *ui.Painter, r ui.Rect, hovered bool)) ui.Element {
	el := ui.Box(c).Size(w, h).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		rad := radiusIconBtn
		if hovered {
			p.Shadow(r, rad, 0, 3, 9, 0, colShadowContact)
			p.Fill(r, colPondMist, rad)
			p.Stroke(r, colPondSoft, rad, 0.9)
		} else {
			p.Fill(r, ui.RGBA(255, 255, 252, 0.68), rad)
			p.Stroke(r, colHairlineLight, rad, 0.9)
		}
		drawFn(p, r, hovered)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, tipKey, r, tipBelow)
		}
	})
}

func (a *studioApp) transportIconBtn(c *ui.Context, tipID, tipText, tipKey string, active bool, drawFn func(p *ui.Painter, r ui.Rect)) ui.Element {
	el := ui.Box(c).Size(24, 24).Cursor(ui.CursorPointer)
	hovered := el.Hovered()
	return el.Draw(func(p *ui.Painter, r ui.Rect) {
		if hovered || active {
			p.Fill(r, colPondMist, radiusControl)
			if active {
				p.Stroke(r, colPondSoft, radiusControl, 0.8)
			}
		}
		drawFn(p, r)
		if hovered || a.isForcedTooltip(tipID) {
			a.registerTooltip(tipID, tipText, tipKey, r, tipAbove)
		}
	})
}

// insetRectToSize centers a square box of size px inside r so vector icons render at exact target size.
func insetRectToSize(r ui.Rect, iconPx float32) ui.Rect {
	// Existing drawIcon* helpers scale by ~0.68 * min(W,H), so box = iconPx / 0.68 gives crisp visual size.
	box := iconPx / 0.68
	return ui.Rect{
		X: r.X + (r.W-box)*0.5,
		Y: r.Y + (r.H-box)*0.5,
		W: box,
		H: box,
	}
}

func drawPondCornerGrips(p *ui.Painter, r ui.Rect, hovered, active studio.FocusHandle) {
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
		rad := float32(4.0)
		if hl {
			rad = 5.5
		}
		box := ui.Rect{X: pt.x - rad, Y: pt.y - rad, W: rad * 2, H: rad * 2}
		p.Shadow(box, rad, 0, 2, 6, 0, colShadowAmbient)
		p.Fill(box, colGlassSolid, rad)
		p.Stroke(box, colPondDeep, rad, 1.6)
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

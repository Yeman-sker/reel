package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"reel/internal/library"
	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/theme"
)

func (a *studioApp) view(c *ui.Context) {
	c.SetTheme(pearlTheme())
	c.Root().Background(colPearlBg)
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
		drawPearlBackdrop(p, r)
	}).Children(func() {
		ui.Column(c).Fill().Padding(10, 12, 12, 12).Gap(10).Children(func() {
			a.viewTopBar(c)
			if a.activePage == pageResources {
				a.viewResourcesPage(c)
			} else if a.ctrl == nil {
				a.viewWelcome(c)
			} else {
				ui.Row(c).Grow(1).FillWidth().Gap(10).Children(func() {
					a.viewViewportColumn(c)
					a.viewInspectorIsland(c)
				})
				a.viewFilmstripTimeline(c)
			}
		})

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
	diagCount := 0
	fullTitle := "Reel Studio"
	shortTitle := "打开工程"
	if a.ctrl != nil {
		diagCount = len(a.ctrl.Diagnostics)
		shortTitle = "Reel Studio"
		if a.ctrl.Project != nil && a.ctrl.Project.Title != "" {
			fullTitle = a.ctrl.Project.Title
			shortTitle = shortProjectTitle(a.ctrl.Project.Title)
		}
	}
	diagTip := fullTitle + " · 点击切换工程"
	if a.ctrl == nil {
		diagTip = "选择 project.reel.json 工程文件"
	} else if diagCount > 0 {
		diagTip = fmt.Sprintf("%s · %d 项诊断 · 点击切换工程", fullTitle, diagCount)
	}

	ui.Row(c).
		Height(34).
		FillWidth().
		Padding(0, 0, 0, 72). // clear macOS traffic lights
		AlignItems(ui.Center).
		Gap(10).
		Children(func() {
			// Interactive Project Pill: ● Halcyon (click directly opens native project picker)
			if a.projectPillBtn(c.Key("brand-pill"), shortTitle, diagTip, diagCount > 0).Clicked() {
				a.promptOpenProject()
			}

			// Compact Spring Segmented Switcher: 工作台 | 资源 (0ms click-to-slide, zero horizontal jump)
			pageIdx := 0
			if a.activePage == pageResources {
				pageIdx = 1
			}
			ui.Box(c.Key("top-nav-wrap")).Width(132).Children(func() {
				a.springSegmentedControl(c, "top-nav", "", []string{"工作台", "资源"}, pageIdx, fontUI, func(idx int) {
					if idx == 0 {
						a.activePage = pageWorkbench
					} else {
						a.activePage = pageResources
						if a.resources != nil {
							a.resources.ensureLoaded(func() {
								if a.win != nil {
									a.win.Update(func() {})
								}
							})
						}
					}
				})
			})

			ui.Spacer(c)

			if a.ctrl == nil {
				return
			}

			if a.ctrl.Exporting {
				progTxt := "导出中…"
				if a.ctrl.ExportProgress > 0 {
					progTxt = fmt.Sprintf("导出中 %.0f%%", a.ctrl.ExportProgress*100)
				}
				ui.Box(c).Padding(4, 9).Radius(radiusControl).Background(colIrisMist).Border(1, colIrisSoft).Children(func() {
					ui.Text(c, progTxt).Font(fontMono).FontSize(10.5).FontWeight(400).FontFeatures("tnum").TextColor(colIrisDeep).SingleLine()
				})
			} else if a.ctrl.ExportStatus != "" {
				ui.Box(c).Padding(4, 9).Radius(radiusControl).Background(colGlassSurface).Border(1, colGlassRim).Children(func() {
					ui.Text(c, a.ctrl.ExportStatus).Font(fontUI).FontSize(10.5).FontWeight(400).TextColor(colInkSecondary).SingleLine()
				})
			}

			// Ghost Icon Buttons (26x26px) + Primary CTA Export Icon (26x26px) — Kubai Icons
			projID := "reel-export"
			if a.ctrl.Project != nil && a.ctrl.Project.ID != "" {
				projID = a.ctrl.Project.ID
			}
			outBase := filepath.Dir(a.ctrl.ProjectPath)

			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				stillBtn := a.ghostToggleIconBtn(c.Key("top-still"), 26, radiusIconBtn, 16, "image", "top-still", "导出封面 · Still (~/Movies/Reel/Exports)", "", tipBelow, false)
				if stillBtn.Clicked() {
					_ = library.EnsureDirs()
					dst := library.DefaultExportPath(projID+"-cover", ".png")
					if err := a.ctrl.ExportStill(context.Background(), dst); err == nil {
						a.triggerResourcesRefresh()
					}
				}

				sheetBtn := a.ghostToggleIconBtn(c.Key("top-sheet"), 26, radiusIconBtn, 16, "layout-grid", "top-sheet", "审片网格 · Preview Sheet", "", tipBelow, false)
				if sheetBtn.Clicked() {
					dst := filepath.Join(outBase, "preview-sheet.png")
					_ = a.ctrl.ExportPreviewSheet(context.Background(), dst)
				}

				expBtn := ui.Box(c.Key("top-export")).Size(26, 26).Cursor(ui.CursorPointer)
				expHovered := expBtn.Hovered() || a.isVerifyHovered("top-export")
				expPressed := expBtn.Pressed()
				expBtn.Draw(func(p *ui.Painter, r ui.Rect) {
					drawPrimaryCTAButton(p, r, radiusIconBtn, expHovered, expPressed)
					expBox := r
					if expPressed {
						expBox.Y += 0.5
					}
					progress := a.iconAnims.Progress("top-export", "upload", expHovered)
					drawKubaiIcon(p, "upload", centerSquareRect(expBox, 16), colGlassSolid, progress, false)
					if expHovered || a.isForcedTooltip("top-export") {
						a.registerTooltip("top-export", "导出视频 · ~/Movies/Reel/Exports", "", r, tipBelow)
					}
				})
				if expBtn.Clicked() && !a.ctrl.Exporting {
					_ = library.EnsureDirs()
					dst := library.DefaultExportPath(projID, ".mp4")
					a.ctrl.ExportMP4Async(dst, func() {
						a.triggerResourcesRefresh()
						if a.win != nil {
							a.win.Update(func() {})
						}
					})
				}
			})
		})
}

func (a *studioApp) viewViewportColumn(c *ui.Context) {
	tl := a.ctrl.Timeline
	bm := a.currentBitmap()
	guideRect, hasGuide := a.ctrl.ActiveFocusGuideStageRect()
	_, activeCam, hasCam := a.ctrl.SelectedCameraKeyframe()

	// Optical Stage Island: unifies the floating video canvas and bottom Transport Dock
	// inside a single 16px-radius drafting-board mat aligned with Inspector & Timeline.
	ui.Column(c.Key("optical-stage-island")).
		Grow(1).
		FillHeight().
		Padding(18, 18, 12, 18).
		AlignItems(ui.Center).
		Gap(12).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.RGBA(38, 33, 51, 0.034), radiusIsland)
			inner := ui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(r.W-1.5, 0), H: max(r.H-1.5, 0)}
			p.Stroke(inner, ui.RGBA(255, 255, 255, 0.72), max(radiusIsland-0.75, 0), 1.0)
			p.Stroke(r, ui.RGBA(38, 33, 51, 0.06), radiusIsland, 1.0)
		}).
		Children(func() {
			// Floating optical viewport (centered with breathing room inside the Stage Island)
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
			stageW, stageH := tl.Width, tl.Height
			a.mu.Lock()
			bmW, bmH := a.cachedW, a.cachedH
			a.mu.Unlock()
			if bmW > 0 && bmH > 0 {
				stageW, stageH = bmW, bmH
			}
			stageAspect := float32(stageW) / float32(max(stageH, 1))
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

			const vpRadius = float32(12)
			p.Shadow(dst, vpRadius, 0, 16, 38, 0, colShadowViewport)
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

					p.Stroke(gr, colIrisSoft, radiusSegItem, 1.0)
					if !a.ctrl.DragActive && a.hoverHandle == studio.HandleNone {
						drawCornerBracketsRounded(p, gr, 20, 3.8, radiusMicro, colIrisSoftGlow)
					}
					drawCornerBracketsRounded(p, gr, 20, 2.0, radiusMicro, colIrisDeep)

					if a.ctrl.DragActive || a.hoverHandle != studio.HandleNone {
						drawPearlCornerGrips(p, gr, a.hoverHandle, a.ctrl.DragHandle)
					}

					if a.ctrl.DragActive {
						fcx, fcy := a.ctrl.DragPreviewRect.Center()
						tag := fmt.Sprintf("%.2f× · %.2f, %.2f", activeCam.Zoom, fcx, fcy)
						sp := ui.Span{Text: tag, Size: 10.5, Weight: 500, Color: colInkPrimary, Font: fontMono, Features: "tnum"}
						tw, th := p.MeasureText(220, sp)
						tx := gr.X + (gr.W-tw-14)/2
						ty := gr.Y + 10
						pill := ui.Rect{X: tx, Y: ty, W: tw + 14, H: th + 6}
						p.Fill(pill, colGlassCard, radiusControl)
						p.Stroke(pill, colIrisMid, radiusControl, 1)
						p.RichText(tx+7, ty+3, tw+4, sp)
					}
				} else {
					a.lastGuideRect = renderir.Rect{}
				}
			})
			p.Stroke(dst, ui.RGBA(255, 255, 255, 0.55), vpRadius, 0.5)
		})

		// Compact 30px floating Transport Dock centered inside the Optical Stage Island footer
		a.viewTransportPill(c)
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
			// Header: T1 14pt / 600 (-0.2 tracking) node title + conditional 24x24px Reset icon (clean whitespace when default)
			ui.Row(c).FillWidth().Height(24).AlignItems(ui.Center).Children(func() {
				ui.Text(c, headerTitle).Font(fontDisplay).FontSize(14).FontWeight(600).LetterSpacing(-0.2).TextColor(colInkPrimary).SingleLine()
				ui.Spacer(c)
				if hasOv {
					if a.softUtilityIconBtn(c.Key("btn-reset"), 24, radiusControl, 15, "rotate-ccw", "btn-reset", "重置当前节点微调").Clicked() {
						_ = a.ctrl.ResetOverride(node.ID)
					}
				}
			})

			// Spring-Physics Sliding Segmented Controls (labels live implicitly in hover Tooltip)
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				curTheme := a.ctrl.Project.Theme
				if curTheme == "" {
					curTheme = theme.DefaultID
				}
				themeIDs := []string{theme.KyotoID, theme.StudioID}
				themeIdx := 0
				if curTheme == theme.StudioID {
					themeIdx = 1
				}
				a.springSegmentedControl(c, "seg-theme", "舞台主题", []string{"Kyoto Paper", "Studio Dark"}, themeIdx, fontDisplay, func(idx int) {
					if idx >= 0 && idx < len(themeIDs) {
						_ = a.ctrl.SetTheme(themeIDs[idx])
					}
				})

				curAspect := authoring.NormalizeAspect(string(a.ctrl.Project.Output.Aspect))
				aspects := []authoring.AspectRatio{
					authoring.Aspect16x9,
					authoring.Aspect9x16,
					authoring.Aspect1x1,
					authoring.AspectPoster,
				}
				aspectLabels := []string{
					string(authoring.Aspect16x9),
					string(authoring.Aspect9x16),
					string(authoring.Aspect1x1),
					"海报",
				}
				aspectIdx := 0
				for i, asp := range aspects {
					if curAspect == asp {
						aspectIdx = i
						break
					}
				}
				a.springSegmentedControl(c, "seg-aspect", "画幅比例", aspectLabels, aspectIdx, fontDisplay, func(idx int) {
					if idx >= 0 && idx < len(aspects) {
						_ = a.ctrl.SetAspect(aspects[idx])
					}
				})

				// Compact 2x4 native macOS HD wallpaper thumbnail grid
				a.viewWallpaperPicker(c)
			})

			ui.Box(c).Height(1).FillWidth().Background(colHairlineSoft)

			// Precision Sliders (Bipolar center-fill, magnetic detent, spring track/thumb, double-click reset)
			if hasNode {
				ov := a.ctrl.OverrideFor(node.ID)
				if _, cam, isCam := a.ctrl.SelectedCameraKeyframe(); isCam {
					a.precisionSlider(c, sliderSpec{
						Key:         "zoom-" + node.ID,
						Label:       "镜头变焦",
						Value:       cam.Zoom,
						Min:         1.0,
						Max:         2.2,
						DefaultVal:  1.0,
						HasDefault:  true,
						FormatValue: func(v float64) string { return fmt.Sprintf("%.2f×", v) },
						OnCommit: func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								z := round2(v)
								o.Zoom = &z
							})
						},
					})
					a.precisionSlider(c, sliderSpec{
						Key:         "spot-" + node.ID,
						Label:       "聚光压暗",
						Value:       cam.Spotlight,
						Min:         0.0,
						Max:         1.0,
						DefaultVal:  0.0,
						HasDefault:  true,
						Accent:      true,
						FormatValue: func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) },
						OnCommit: func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								s := round2(v)
								o.Spotlight = &s
							})
						},
					})
				} else if node.Kind == string(renderir.ClipSegment) {
					curScale := 1.0
					if ov.Scale != nil && *ov.Scale > 0 {
						curScale = *ov.Scale
					}
					a.precisionSlider(c, sliderSpec{
						Key:         "scale-" + node.ID,
						Label:       "画面缩放",
						Value:       curScale,
						Min:         0.5,
						Max:         1.5,
						DefaultVal:  1.0,
						HasDefault:  true,
						Bipolar:     true,
						Accent:      true,
						FormatValue: func(v float64) string { return fmt.Sprintf("%.2f×", v) },
						OnCommit: func(v float64) {
							_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
								s := round2(v)
								o.Scale = &s
							})
						},
					})
				}

				var startDelta int64
				if ov.StartDeltaMs != nil {
					startDelta = *ov.StartDeltaMs
				}
				if a.timeline != nil && a.timeline.draggingCueID == node.ID && a.timeline.dragCueMoved {
					startDelta = a.timeline.dragCuePreviewDeltaMs
				}
				a.precisionSlider(c, sliderSpec{
					Key:        "timing-" + node.ID,
					Label:      "时间微调",
					Value:      clampRange(float64(startDelta), cueTimingMinMS, cueTimingMaxMS),
					Min:        cueTimingMinMS,
					Max:        cueTimingMaxMS,
					DefaultVal: 0,
					HasDefault: true,
					Bipolar:    true,
					FormatValue: func(v float64) string {
						snapped := int64(math.Round(v/float64(cueTimingStepMS))) * cueTimingStepMS
						return fmt.Sprintf("%+dms", snapped)
					},
					OnCommit: func(v float64) {
						snapped := int64(math.Round(v/float64(cueTimingStepMS))) * cueTimingStepMS
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							o.StartDeltaMs = &snapped
						})
					},
				})
			}

			// Optional subtle diagnostics sheet if toggled from brand bar
			if a.ctrl.ShowDiagnostics {
				ui.Column(c).FillWidth().Padding(8, 10).Radius(radiusSegItem).Background(colGlassRecessed).Gap(3).Children(func() {
					if len(a.ctrl.Diagnostics) == 0 {
						ui.Text(c, "全部检查正常").Font(fontUI).FontSize(11).FontWeight(500).TextColor(colStatusGreen)
					} else {
						for i, d := range a.ctrl.Diagnostics {
							ui.Text(c.Key(fmt.Sprintf("diag-%d", i)), fmt.Sprintf("%s: %s", d.Code, d.Message)).Font(fontUI).FontSize(10.5).TextColor(colStatusAmber)
						}
					}
				})
			}
		})
}

func (a *studioApp) viewWelcome(c *ui.Context) {
	// Ultra-clean gallery welcome: zero duplicate topbar badge, zero manual shortcut footer, zero verbose subtitle
	ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Column(c).
			Width(320).
			Padding(34, 30).
			AlignItems(ui.Center).
			Gap(16).
			Draw(func(p *ui.Painter, r ui.Rect) {
				drawGlassIsland(p, r, radiusIsland)
			}).
			Children(func() {
				// Compact Pearl & Deep Iris Kubai "focus" emblem (9px radius) with hover spring motion
				badge := ui.Box(c.Key("welcome-badge")).Size(52, 42)
				badgeHovered := badge.Hovered()
				badge.Draw(func(p *ui.Painter, r ui.Rect) {
					p.Fill(r, colGlassSolid, radiusBrand)
					p.Stroke(r, colIrisSoft, radiusBrand, 1)
					progress := a.iconAnims.Progress("welcome-badge", "focus", badgeHovered)
					drawKubaiIcon(p, "focus", centerSquareRect(r, 26), colIrisCTA, progress, true)
				})

				ui.Text(c, "Reel Studio").Font(fontDisplay).FontSize(20).FontWeight(600).LetterSpacing(-0.3).TextColor(colInkPrimary).SingleLine()

				if a.openErr != "" {
					ui.Box(c).FillWidth().Padding(7, 10).Radius(radiusSegItem).Background(colIrisMist).Border(1, colIrisSoft).Children(func() {
						ui.Text(c, a.openErr).Font(fontUI).FontSize(11).TextColor(colIrisDeep)
					})
				}

				// Clean 32px Linear Precision Violet (#5B55B4) CTA: "打开项目" (file spec lives implicitly in Tooltip)
				openBtn := ui.Row(c.Key("welcome-open")).
					Height(32).
					Padding(0, 24).
					AlignItems(ui.Center).
					Justify(ui.Center).
					Cursor(ui.CursorPointer)
				openHovered := openBtn.Hovered()
				openPressed := openBtn.Pressed()
				openBtn.
					Draw(func(p *ui.Painter, r ui.Rect) {
						drawPrimaryCTAButton(p, r, radiusBrand, openHovered, openPressed)
						if openHovered || a.isForcedTooltip("welcome-open") {
							a.registerTooltip("welcome-open", "选择 project.reel.json 工程文件", "", r, tipBelow)
						}
					}).
					Children(func() {
						ui.Text(c, "打开项目").Font(fontUI).FontSize(11.5).FontWeight(500).TextColor(colGlassSolid).SingleLine()
					})
				if openBtn.Clicked() {
					a.promptOpenProject()
				}
			})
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
		rad := float32(4.0)
		if hl {
			rad = 5.5
		}
		box := ui.Rect{X: pt.x - rad, Y: pt.y - rad, W: rad * 2, H: rad * 2}
		p.Shadow(box, rad, 0, 2, 6, 0, colShadowAmbient)
		p.Fill(box, colGlassSolid, rad)
		p.Stroke(box, colIrisDeep, rad, 1.6)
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

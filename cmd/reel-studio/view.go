package main

import (
	"context"
	"fmt"
	"math"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"reel/internal/studio"
	"reel/pkg/authoring"
	"reel/pkg/renderir"
	"reel/pkg/take"
	"reel/pkg/theme"
)

var (
	colBgApp       = ui.RGB(20, 22, 26)
	colBgWell      = ui.RGB(14, 16, 20)
	colBgPanel     = ui.RGB(27, 30, 36)
	colBgStrip     = ui.RGB(23, 26, 32)
	colBgCard      = ui.RGB(34, 38, 46)
	colBgCardHover = ui.RGB(42, 47, 57)
	colHairline    = ui.RGBA(255, 255, 255, 0.08)
	colHairlineHi  = ui.RGBA(255, 255, 255, 0.14)
	colTextPrimary = ui.RGB(236, 239, 244)
	colTextSec     = ui.RGB(154, 164, 178)
	colTextMuted   = ui.RGB(107, 116, 130)
	colIce         = ui.RGB(88, 180, 232)
	colIceSoft     = ui.RGBA(88, 180, 232, 0.16)
	colIceBorder   = ui.RGBA(88, 180, 232, 0.45)
	colGreen       = ui.RGB(74, 210, 149)
	colAmber       = ui.RGB(240, 180, 76)
	colAmberSoft   = ui.RGBA(240, 180, 76, 0.16)
)

func (a *studioApp) view(c *ui.Context) {
	c.Root().Background(colBgApp)
	if a.ctrl == nil {
		a.viewWelcome(c)
		return
	}

	// Keyboard transport shortcuts: Space (play/pause), M (mute), Left/Right (±1 frame, Shift ±10)
	if c.Root().Shortcut(0, ui.KeySpace) {
		a.ctrl.TogglePlay()
	}
	if c.Root().Shortcut(0, ui.KeyM) {
		a.ctrl.ToggleMute()
	}
	if c.Root().Shortcut(0, ui.KeyLeft) {
		a.ctrl.Step(-1)
		a.scrubValue = float64(a.ctrl.CurrentFrame)
	}
	if c.Root().Shortcut(0, ui.KeyRight) {
		a.ctrl.Step(1)
		a.scrubValue = float64(a.ctrl.CurrentFrame)
	}
	if c.Root().Shortcut(ui.Shift, ui.KeyLeft) {
		a.ctrl.Step(-10)
		a.scrubValue = float64(a.ctrl.CurrentFrame)
	}
	if c.Root().Shortcut(ui.Shift, ui.KeyRight) {
		a.ctrl.Step(10)
		a.scrubValue = float64(a.ctrl.CurrentFrame)
	}

	ui.Column(c).Fill().Children(func() {
		a.viewTopBar(c)
		ui.Box(c).Height(1).FillWidth().Background(colHairline)

		ui.Row(c).Grow(1).FillWidth().Children(func() {
			a.viewViewportColumn(c)
			ui.Box(c).Width(1).FillHeight().Background(colHairline)
			a.viewInspector(c)
		})

		ui.Box(c).Height(1).FillWidth().Background(colHairline)
		a.viewSemanticTrack(c)
	})
}

func (a *studioApp) viewTopBar(c *ui.Context) {
	tl := a.ctrl.Timeline
	ui.Row(c).
		Height(48).
		FillWidth().
		Background(colBgPanel).
		Padding(0, 16, 0, 84). // inset for macOS traffic lights
		AlignItems(ui.Center).
		Gap(12).
		Children(func() {
			// Brand + Project title
			ui.Box(c).Size(8, 8).Radius(4).Background(colIce)
			ui.Text(c, "REEL STUDIO").FontSize(12).FontWeight(700).TextColor(colTextSec)
			ui.Text(c, "/").FontSize(12).TextColor(colTextMuted)
			title := a.ctrl.Project.Title
			if title == "" {
				title = a.ctrl.Project.ID
			}
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(colTextPrimary)

			if tl != nil {
				meta := fmt.Sprintf("%dx%d · %.0ffps", tl.Width, tl.Height, tl.FPS.FPS())
				ui.Box(c).Padding(3, 8).Radius(6).Background(colBgCard).Border(1, colHairline).Children(func() {
					ui.Text(c, meta).FontSize(11).TextColor(colTextSec)
				})
			}

			// Live diagnostics badge
			diagCount := len(a.ctrl.Diagnostics)
			diagDot := colGreen
			diagBg := colBgCard
			diagLabel := "0 diagnostics"
			if diagCount > 0 {
				diagDot = colAmber
				diagBg = colAmberSoft
				diagLabel = fmt.Sprintf("%d diagnostics", diagCount)
			}
			diagBtn := ui.Row(c.Key("diag-toggle")).
				Padding(4, 9).
				Radius(6).
				Background(diagBg).
				Border(1, colHairline).
				AlignItems(ui.Center).
				Gap(6).
				Cursor(ui.CursorPointer).
				Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(diagDot)
					ui.Text(c, diagLabel).FontSize(11).FontWeight(500).TextColor(colTextPrimary)
				})
			if diagBtn.Clicked() {
				a.ctrl.ShowDiagnostics = !a.ctrl.ShowDiagnostics
			}

			ui.Spacer(c)

			// Export status indicator (non-blocking)
			if a.ctrl.ExportStatus != "" {
				ui.Text(c, a.ctrl.ExportStatus).FontSize(11).TextColor(colIce)
			}

			// 3 one-click export actions
			outBase := filepath.Dir(a.ctrl.ProjectPath)
			if a.pillButton(c.Key("btn-still"), "Export Still", false).Clicked() {
				dst := filepath.Join(outBase, fmt.Sprintf("still-f%d.png", a.ctrl.CurrentFrame))
				_ = a.ctrl.ExportStill(context.Background(), dst)
			}
			if a.pillButton(c.Key("btn-sheet"), "Preview Sheet", false).Clicked() {
				dst := filepath.Join(outBase, "preview-sheet.png")
				_ = a.ctrl.ExportPreviewSheet(context.Background(), dst)
			}
			mp4Label := "Export MP4"
			if a.ctrl.Exporting {
				mp4Label = fmt.Sprintf("Rendering %.0f%%", a.ctrl.ExportProgress*100)
			}
			if a.pillButton(c.Key("btn-mp4"), mp4Label, true).Clicked() && !a.ctrl.Exporting {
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

	ui.Column(c).Grow(1).FillHeight().Background(colBgWell).Children(func() {
		// Main preview viewport (supports direct mouse drag & 4-corner resize on Focus Guide)
		ui.Box(c).Grow(1).FillWidth().Padding(18, 22, 12, 22).Children(func() {
			vp := ui.Box(c.Key("viewport-canvas")).Fill()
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
				// Fit stage rect cleanly inside viewport well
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

				p.Shadow(dst, 10, 0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.55))
				p.Clip(dst, 10, func() {
					p.Image(bm, dst, ui.FillBox)

					// Interactive focus guide overlay when a Camera Cue is selected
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

						if a.ctrl.DragActive || a.hoverHandle == studio.HandleMove {
							p.Fill(gr, ui.RGBA(88, 180, 232, 0.08), 6)
						}
						p.Stroke(gr, ui.RGBA(88, 180, 232, 0.90), 6, 1.5)
						drawCornerBrackets(p, gr, 14, colIce)
						drawCornerHandles(p, gr, a.hoverHandle, a.ctrl.DragHandle)

						curFocus := activeCam.FocusRect
						if a.ctrl.DragActive {
							curFocus = a.ctrl.DragPreviewRect
						}
						fcx, fcy := curFocus.Center()
						tag := fmt.Sprintf("FOCUS  %s  ·  %.2fx  ·  (%.2f, %.2f)", activeCam.ID, activeCam.Zoom, fcx, fcy)
						tw, th := p.MeasureText(340, ui.Span{Text: tag, Size: 11, Weight: 600, Color: colTextPrimary})
						tx := gr.X + 10
						ty := gr.Y + 10
						if tx+tw+16 > dst.X+dst.W {
							tx = dst.X + dst.W - tw - 20
						}
						p.Fill(ui.Rect{X: tx, Y: ty, W: tw + 14, H: th + 8}, ui.RGBA(14, 18, 26, 0.86), 5)
						p.Stroke(ui.Rect{X: tx, Y: ty, W: tw + 14, H: th + 8}, colIceBorder, 5, 1)
						p.RichText(tx+7, ty+4, tw+4, ui.Span{Text: tag, Size: 11, Weight: 600, Color: colIce})
					} else {
						a.lastGuideRect = renderir.Rect{}
					}
				})
				p.Stroke(dst, colHairlineHi, 10, 1)
			})
		})

		// Compact bottom transport bar
		ui.Box(c).Height(1).FillWidth().Background(colHairline)
		ui.Row(c).
			Height(48).
			FillWidth().
			Background(colBgPanel).
			Padding(0, 18).
			AlignItems(ui.Center).
			Gap(10).
			Children(func() {
				playLabel := "Play"
				if a.ctrl.Playing {
					playLabel = "Pause"
				}
				if a.pillButton(c.Key("tr-play"), playLabel, a.ctrl.Playing).Clicked() {
					a.ctrl.TogglePlay()
				}
				if a.pillButton(c.Key("tr-prev"), "◀", false).Clicked() {
					a.ctrl.Step(-1)
					a.scrubValue = float64(a.ctrl.CurrentFrame)
				}
				if a.pillButton(c.Key("tr-next"), "▶", false).Clicked() {
					a.ctrl.Step(1)
					a.scrubValue = float64(a.ctrl.CurrentFrame)
				}

				totalFrames := 1
				if tl != nil && tl.TotalFrames > 0 {
					totalFrames = tl.TotalFrames
				}
				tc := fmt.Sprintf("%s / %s  ·  f%d",
					a.ctrl.FormatTimecode(a.ctrl.CurrentFrame),
					a.ctrl.FormatTimecode(totalFrames-1),
					a.ctrl.CurrentFrame,
				)
				ui.Text(c, tc).FontSize(12).FontWeight(500).TextColor(colTextSec)

				// Interactive scrub slider
				a.scrubValue = float64(a.ctrl.CurrentFrame)
				slider := ui.Slider(c.Key("scrub"), &a.scrubValue, 0, float64(max(totalFrames-1, 1))).Grow(1)
				if slider.Changed() {
					a.ctrl.Seek(int(math.Round(a.scrubValue)))
				}

				// Mute toggle (shortcut M)
				muteLabel := "Audio On"
				if a.ctrl.Muted {
					muteLabel = "Muted"
				}
				if a.pillButton(c.Key("tr-mute"), muteLabel, !a.ctrl.Muted).Clicked() {
					a.ctrl.ToggleMute()
				}

				// Focus guide toggle
				if a.pillButton(c.Key("tr-guide"), "Focus Guide", a.ctrl.ShowFocusOverlay).Clicked() {
					a.ctrl.ShowFocusOverlay = !a.ctrl.ShowFocusOverlay
				}
			})
	})
}

func (a *studioApp) viewInspector(c *ui.Context) {
	ui.Column(c).
		Width(320).
		FillHeight().
		Background(colBgPanel).
		Padding(10, 14).
		Gap(8).
		Children(func() {
			// 1. Project-level quick switches
			ui.Text(c, "PROJECT").FontSize(11).FontWeight(700).TextColor(colTextMuted)

			ui.Column(c).Gap(6).FillWidth().Children(func() {
				ui.Text(c, "Theme Pack").FontSize(12).FontWeight(500).TextColor(colTextSec)
				ui.Row(c).Gap(6).FillWidth().Children(func() {
					curTheme := a.ctrl.Project.Theme
					if curTheme == "" {
						curTheme = theme.DefaultID
					}
					if a.segButton(c.Key("th-kyoto"), "Kyoto Paper", curTheme == theme.KyotoID).Grow(1).Clicked() {
						_ = a.ctrl.SetTheme(theme.KyotoID)
					}
					if a.segButton(c.Key("th-dark"), "Studio Dark", curTheme == theme.StudioID).Grow(1).Clicked() {
						_ = a.ctrl.SetTheme(theme.StudioID)
					}
				})

				ui.Text(c, "Aspect Ratio").FontSize(12).FontWeight(500).TextColor(colTextSec)
				ui.Row(c).Gap(6).FillWidth().Children(func() {
					curAspect := a.ctrl.Project.Output.Aspect
					if curAspect == "" {
						curAspect = authoring.Aspect16x9
					}
					for _, asp := range []authoring.AspectRatio{authoring.Aspect16x9, authoring.Aspect9x16, authoring.Aspect1x1} {
						if a.segButton(c.Key("asp-"+string(asp)), string(asp), curAspect == asp).Grow(1).Clicked() {
							_ = a.ctrl.SetAspect(asp)
						}
					}
				})
			})

			// Optional diagnostics drawer
			if a.ctrl.ShowDiagnostics {
				ui.Column(c).Padding(10).Radius(8).Background(colBgCard).Border(1, colHairline).Gap(6).FillWidth().Children(func() {
					ui.Text(c, "DIAGNOSTICS").FontSize(10).FontWeight(700).TextColor(colTextMuted)
					if len(a.ctrl.Diagnostics) == 0 {
						ui.Text(c, "No compiler warnings or errors.").FontSize(12).TextColor(colGreen)
					} else {
						for i, d := range a.ctrl.Diagnostics {
							msg := fmt.Sprintf("[%s] %s: %s", d.Code, d.NodeID, d.Message)
							ui.Text(c.Key(fmt.Sprintf("diag-%d", i)), msg).FontSize(11).TextColor(colAmber)
						}
					}
				})
			}

			ui.Box(c).Height(1).FillWidth().Background(colHairline)

			// 2. Selected Node Declarative Override Inspector
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "NODE OVERRIDE").FontSize(11).FontWeight(700).TextColor(colTextMuted)
				ui.Spacer(c)
				if a.ctrl.HasOverride(a.ctrl.SelectedNodeID) {
					ui.Box(c).Padding(2, 6).Radius(4).Background(colIceSoft).Border(1, colIceBorder).Children(func() {
						ui.Text(c, "OVERRIDDEN").FontSize(10).FontWeight(700).TextColor(colIce)
					})
				}
			})

			node, ok := a.ctrl.SelectedNode()
			if !ok {
				ui.Text(c, "Select a clip or cue in the semantic track below.").FontSize(12).TextColor(colTextMuted)
				return
			}

			ui.Column(c).Padding(10, 12).Radius(8).Background(colBgCard).Border(1, colHairline).Gap(4).FillWidth().Children(func() {
				ui.Text(c, node.ID).FontSize(13).FontWeight(600).TextColor(colTextPrimary)
				ui.Text(c, fmt.Sprintf("%s  ·  f%d–f%d", node.Kind, node.StartFrame, node.EndFrame)).FontSize(11).TextColor(colTextSec)
			})

			ov := a.ctrl.OverrideFor(node.ID)

			// Camera Cue controls (Zoom, Spotlight, FocusRect)
			if _, cam, isCam := a.ctrl.SelectedCameraKeyframe(); isCam {
				a.stepperRow(c, "zoom", "Camera Zoom", fmt.Sprintf("%.2fx", cam.Zoom),
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							z := round2(max(cam.Zoom-0.05, 1.0))
							o.Zoom = &z
						})
					},
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							z := round2(min(cam.Zoom+0.05, 2.5))
							o.Zoom = &z
						})
					},
				)

				a.stepperRow(c, "spot", "Spotlight Dim", fmt.Sprintf("%.2f", cam.Spotlight),
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							s := round2(max(cam.Spotlight-0.10, 0.0))
							o.Spotlight = &s
						})
					},
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							s := round2(min(cam.Spotlight+0.10, 1.0))
							o.Spotlight = &s
						})
					},
				)

				fr := cam.FocusRect
				cx, cy := fr.Center()
				a.stepperRow(c, "fx", "Focus Center X", fmt.Sprintf("%.2f", cx),
					func() { a.nudgeFocus(node.ID, fr, -0.02, 0, 0, 0) },
					func() { a.nudgeFocus(node.ID, fr, +0.02, 0, 0, 0) },
				)
				a.stepperRow(c, "fy", "Focus Center Y", fmt.Sprintf("%.2f", cy),
					func() { a.nudgeFocus(node.ID, fr, 0, -0.02, 0, 0) },
					func() { a.nudgeFocus(node.ID, fr, 0, +0.02, 0, 0) },
				)
				a.stepperRow(c, "fw", "Focus Width", fmt.Sprintf("%.2f", fr.W),
					func() { a.nudgeFocus(node.ID, fr, 0, 0, -0.02, 0) },
					func() { a.nudgeFocus(node.ID, fr, 0, 0, +0.02, 0) },
				)
				a.stepperRow(c, "fh", "Focus Height", fmt.Sprintf("%.2f", fr.H),
					func() { a.nudgeFocus(node.ID, fr, 0, 0, 0, -0.02) },
					func() { a.nudgeFocus(node.ID, fr, 0, 0, 0, +0.02) },
				)
			}

			// Segment Scale control
			if node.Kind == string(renderir.ClipSegment) {
				curScale := 1.0
				if ov.Scale != nil && *ov.Scale > 0 {
					curScale = *ov.Scale
				}
				a.stepperRow(c, "scale", "Frame Scale", fmt.Sprintf("%.2fx", curScale),
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							s := round2(max(curScale-0.05, 0.6))
							o.Scale = &s
						})
					},
					func() {
						_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
							s := round2(min(curScale+0.05, 1.25))
							o.Scale = &s
						})
					},
				)
			}

			// Timing delta controls (StartDeltaMs / EndDeltaMs)
			var startDelta, endDelta int64
			if ov.StartDeltaMs != nil {
				startDelta = *ov.StartDeltaMs
			}
			if ov.EndDeltaMs != nil {
				endDelta = *ov.EndDeltaMs
			}
			a.stepperRow(c, "start-delta", "Start Offset", fmt.Sprintf("%+dms", startDelta),
				func() {
					_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
						v := startDelta - 100
						o.StartDeltaMs = &v
					})
				},
				func() {
					_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
						v := startDelta + 100
						o.StartDeltaMs = &v
					})
				},
			)
			a.stepperRow(c, "end-delta", "End Offset", fmt.Sprintf("%+dms", endDelta),
				func() {
					_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
						v := endDelta - 100
						o.EndDeltaMs = &v
					})
				},
				func() {
					_ = a.ctrl.UpdateOverride(node.ID, func(o *authoring.NodeOverride) {
						v := endDelta + 100
						o.EndDeltaMs = &v
					})
				},
			)

			// Reset Override button
			if a.segButton(c.Key("btn-reset-ov"), "Reset Override", a.ctrl.HasOverride(node.ID)).FillWidth().Clicked() {
				_ = a.ctrl.ResetOverride(node.ID)
			}

			ui.Text(c, "All edits write declaratively to project.reel.json overrides and recompile.").FontSize(11).TextColor(colTextMuted)
		})
}

func (a *studioApp) viewSemanticTrack(c *ui.Context) {
	tl := a.ctrl.Timeline
	if tl == nil {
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

	ui.Column(c).
		Height(164).
		FillWidth().
		Background(colBgStrip).
		Padding(10, 16).
		Gap(10).
		Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "SEMANTIC TRACK").FontSize(11).FontWeight(700).TextColor(colTextMuted)
				ui.Text(c, fmt.Sprintf("%d clips · %d cues · %d transitions", len(clips), len(cues), len(tl.Transitions))).FontSize(11).TextColor(colTextSec)
				ui.Spacer(c)
				ui.Text(c, "Space Play · ←/→ Step · Click node to jump").FontSize(11).TextColor(colTextMuted)
			})

			// Track Row 1: Proportional Clip Blocks
			ui.Row(c).Height(52).FillWidth().Gap(6).Children(func() {
				for _, cl := range clips {
					dur := max(cl.EndFrame-cl.StartFrame, 1)
					selected := cl.ID == a.ctrl.SelectedNodeID
					bg := colBgCard
					border := colHairline
					titleCol := colTextPrimary
					if selected {
						bg = colIceSoft
						border = colIceBorder
						titleCol = colIce
					}
					el := ui.Column(c.Key("clip-"+cl.ID)).
						Grow(float32(dur)).
						FillHeight().
						Padding(7, 10).
						Radius(7).
						Background(bg).
						Border(1, border).
						Gap(2).
						Cursor(ui.CursorPointer).
						Children(func() {
							ui.Text(c, cl.ID).FontSize(12).FontWeight(600).TextColor(titleCol)
							ui.Text(c, fmt.Sprintf("%s · %s", cl.Kind, a.ctrl.FormatTimecode(cl.StartFrame))).FontSize(10).TextColor(colTextSec)
						})
					if el.Clicked() {
						a.ctrl.SelectNode(cl.ID)
						a.scrubValue = float64(a.ctrl.CurrentFrame)
					}
				}
			})

			// Track Row 2: Semantic Camera Cue & Callout Anchors
			ui.Row(c).Height(42).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "CUES").FontSize(10).FontWeight(700).TextColor(colTextMuted)
				for _, cue := range cues {
					selected := cue.ID == a.ctrl.SelectedNodeID
					bg := colBgCard
					border := colHairline
					dotCol := colTextSec
					if cue.Kind == "camera_cue" {
						dotCol = colIce
					} else {
						dotCol = colGreen
					}
					if selected {
						bg = colIceSoft
						border = colIceBorder
					}
					el := ui.Row(c.Key("cue-"+cue.ID)).
						Padding(6, 10).
						Radius(7).
						Background(bg).
						Border(1, border).
						AlignItems(ui.Center).
						Gap(6).
						Cursor(ui.CursorPointer).
						Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(dotCol)
							ui.Text(c, cue.ID).FontSize(11).FontWeight(600).TextColor(colTextPrimary)
							ui.Text(c, a.ctrl.FormatTimecode(cue.Anchor)).FontSize(10).TextColor(colTextMuted)
						})
					if el.Clicked() {
						a.ctrl.SelectNode(cue.ID)
						a.scrubValue = float64(a.ctrl.CurrentFrame)
					}
				}
			})
		})
}

func (a *studioApp) stepperRow(c *ui.Context, key, label, valText string, onDec, onInc func()) {
	ui.Row(c.Key("row-"+key)).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(colTextSec).Grow(1)
		if a.miniBtn(c.Key("dec-"+key), "−").Clicked() {
			onDec()
		}
		ui.Box(c).Width(62).Padding(4, 6).Radius(5).Background(colBgWell).Border(1, colHairline).Children(func() {
			ui.Text(c, valText).FontSize(11).FontWeight(600).TextColor(colTextPrimary)
		})
		if a.miniBtn(c.Key("inc-"+key), "+").Clicked() {
			onInc()
		}
	})
}

func (a *studioApp) nudgeFocus(nodeID string, cur take.NormalizedRect, dx, dy, dw, dh float64) {
	nw := clampRange(cur.W+dw, 0.12, 1.0)
	nh := clampRange(cur.H+dh, 0.12, 1.0)
	cx, cy := cur.Center()
	cx = clampRange(cx+dx, nw/2, 1.0-nw/2)
	cy = clampRange(cy+dy, nh/2, 1.0-nh/2)
	next := take.NormalizedRect{
		X: round2(cx - nw/2),
		Y: round2(cy - nh/2),
		W: round2(nw),
		H: round2(nh),
	}.Clamp()
	_ = a.ctrl.UpdateOverride(nodeID, func(o *authoring.NodeOverride) {
		o.FocusRect = &next
	})
}

func (a *studioApp) pillButton(c *ui.Context, label string, active bool) ui.Element {
	bg := colBgCard
	border := colHairline
	fg := colTextPrimary
	if active {
		bg = colIceSoft
		border = colIceBorder
		fg = colIce
	}
	return ui.Box(c).
		Padding(5, 11).
		Radius(6).
		Background(bg).
		Border(1, border).
		Cursor(ui.CursorPointer).
		Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg)
		})
}

func (a *studioApp) segButton(c *ui.Context, label string, active bool) ui.Element {
	bg := colBgCard
	border := colHairline
	fg := colTextSec
	if active {
		bg = colIceSoft
		border = colIceBorder
		fg = colIce
	}
	return ui.Box(c).
		Padding(6, 10).
		Radius(6).
		Background(bg).
		Border(1, border).
		Cursor(ui.CursorPointer).
		Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(fg)
		})
}

func (a *studioApp) miniBtn(c *ui.Context, label string) ui.Element {
	return ui.Box(c).
		Size(24, 24).
		Radius(5).
		Background(colBgCardHover).
		Border(1, colHairline).
		Cursor(ui.CursorPointer).
		Padding(3, 8).
		Children(func() {
			ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(colTextPrimary)
		})
}

func drawCornerBrackets(p *ui.Painter, r ui.Rect, arm float32, col ui.Color) {
	if arm > r.W/3 {
		arm = r.W / 3
	}
	if arm > r.H/3 {
		arm = r.H / 3
	}
	w := float32(2.5)
	// Top-left
	p.Line(r.X, r.Y, r.X+arm, r.Y, w, col)
	p.Line(r.X, r.Y, r.X, r.Y+arm, w, col)
	// Top-right
	p.Line(r.X+r.W-arm, r.Y, r.X+r.W, r.Y, w, col)
	p.Line(r.X+r.W, r.Y, r.X+r.W, r.Y+arm, w, col)
	// Bottom-left
	p.Line(r.X, r.Y+r.H, r.X+arm, r.Y+r.H, w, col)
	p.Line(r.X, r.Y+r.H-arm, r.X, r.Y+r.H, w, col)
	// Bottom-right
	p.Line(r.X+r.W-arm, r.Y+r.H, r.X+r.W, r.Y+r.H, w, col)
	p.Line(r.X+r.W, r.Y+r.H-arm, r.X+r.W, r.Y+r.H, w, col)
}

func drawCornerHandles(p *ui.Painter, r ui.Rect, hovered, active studio.FocusHandle) {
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
		sz := float32(9)
		fill := colBgPanel
		stroke := colIce
		if hl {
			sz = 12
			fill = colIce
			stroke = ui.RGB(255, 255, 255)
		}
		box := ui.Rect{X: pt.x - sz/2, Y: pt.y - sz/2, W: sz, H: sz}
		p.Fill(box, fill, 3)
		p.Stroke(box, stroke, 3, 1.8)
	}
}

func (a *studioApp) viewWelcome(c *ui.Context) {
	ui.Column(c).Fill().Background(colBgApp).Children(func() {
		// Minimal top titlebar inset
		ui.Row(c).Height(48).FillWidth().Background(colBgPanel).Padding(0, 20, 0, 84).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(colIce)
			ui.Text(c, "REEL STUDIO").FontSize(12).FontWeight(700).TextColor(colTextSec)
		})
		ui.Box(c).Height(1).FillWidth().Background(colHairline)

		// Centered restrained studio welcome card
		ui.Column(c).Grow(1).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(32).Children(func() {
			ui.Column(c).
				Width(480).
				Padding(34, 36).
				Radius(14).
				Background(colBgPanel).
				Border(1, colHairlineHi).
				AlignItems(ui.Center).
				Gap(16).
				Children(func() {
					// Minimalist viewfinder emblem
					ui.Box(c).Size(64, 48).Draw(func(p *ui.Painter, r ui.Rect) {
						p.Fill(r, colBgWell, 10)
						p.Stroke(r, colHairlineHi, 10, 1)
						inner := ui.Rect{X: r.X + 12, Y: r.Y + 10, W: r.W - 24, H: r.H - 20}
						drawCornerBrackets(p, inner, 9, colIce)
						p.Fill(ui.Rect{X: r.X + r.W/2 - 3, Y: r.Y + r.H/2 - 3, W: 6, H: 6}, colIce, 3)
					})

					ui.Text(c, "Reel Studio").FontSize(26).FontWeight(700).TextColor(colTextPrimary)
					ui.Text(c, "Deterministic refinement workbench for product demos & showreels.").FontSize(13).TextColor(colTextSec)

					if a.openErr != "" {
						ui.Box(c).FillWidth().Padding(8, 12).Radius(8).Background(colAmberSoft).Border(1, colHairline).Children(func() {
							ui.Text(c, a.openErr).FontSize(12).TextColor(colAmber)
						})
					}

					openBtn := ui.Box(c.Key("welcome-open")).
						Padding(10, 22).
						Radius(8).
						Background(colIceSoft).
						Border(1, colIceBorder).
						Cursor(ui.CursorPointer).
						Children(func() {
							ui.Text(c, "Open project.reel.json...").FontSize(13).FontWeight(600).TextColor(colIce)
						})
					if openBtn.Clicked() {
						a.promptOpenProject()
					}

					ui.Box(c).Height(1).FillWidth().Background(colHairline)

					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, "QUICK START").FontSize(10).FontWeight(700).TextColor(colTextMuted)
						ui.Text(c, "• CLI launch:  reel-studio --project path/to/project.reel.json").FontSize(12).TextColor(colTextSec)
						ui.Text(c, "• Drag focus box or corners in viewport to write declarative overrides").FontSize(12).TextColor(colTextSec)
						ui.Text(c, "• Space to Play/Pause · ← / → to step frames · Export Still / Sheet / MP4").FontSize(12).TextColor(colTextSec)
					})
				})
		})
	})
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

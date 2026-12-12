package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	transportHoverStiffness = 460.0
	transportHoverDamping   = 34.0
	timecodeScrubPxPerFrame = 6.0 // 6px horizontal drag = 1 frame step
)

type transportState struct {
	hoverIdxSpring   springState // 0 (prev) .. 1 (play) .. 2 (next)
	hoverAlphaSpring springState // 0 (hidden) .. 1 (visible)
	hasHoveredOnce   bool

	scrubbing       bool
	scrubMoved      bool
	scrubWasPressed bool
	scrubStartX     float32
	scrubStartFrame int
}

func newTransportState() *transportState {
	st := &transportState{}
	st.hoverIdxSpring.Snap(1.0)
	st.hoverAlphaSpring.Snap(0.0)
	return st
}

func (st *transportState) hasActiveAnim() bool {
	if st == nil {
		return false
	}
	return st.hoverIdxSpring.active || st.hoverAlphaSpring.active || st.scrubbing
}

// timecodeScrubFrame computes the target frame for horizontal micro-scrubbing (6px per frame).
func timecodeScrubFrame(startFrame int, deltaPx, pxPerFrame float64, totalFrames int) int {
	if totalFrames <= 1 {
		return 0
	}
	if pxPerFrame <= 0 {
		pxPerFrame = timecodeScrubPxPerFrame
	}
	steps := int(math.Round(deltaPx / pxPerFrame))
	target := startFrame + steps
	if target < 0 {
		return 0
	}
	if target >= totalFrames {
		return totalFrames - 1
	}
	return target
}

func (a *studioApp) viewTransportPill(c *ui.Context) {
	totalFrames := 0
	if a.ctrl.Timeline != nil {
		totalFrames = a.ctrl.Timeline.TotalFrames
	}
	tcPrimary, tcSecondary := formatTransportReadout(
		a.ctrl.FormatTimecode(a.ctrl.CurrentFrame),
		a.ctrl.CurrentFrame,
		totalFrames,
		a.showFrameNumber,
	)

	st := a.transport
	if st == nil {
		st = newTransportState()
		a.transport = st
	}
	now := time.Now()

	ui.Row(c.Key("transport-pill")).
		Height(30).
		Padding(0, 10).
		AlignItems(ui.Center).
		Gap(4).
		Draw(func(p *ui.Painter, r ui.Rect) {
			drawGlassIsland(p, r, radiusTransport)
		}).
		Children(func() {
			// Magnetic Hover Pill group for [Prev, Play/Pause, Next] (exact 80px width = 3*24 + 2*4)
			const btnSize = float32(24)
			const btnGap = float32(4)
			const stride = btnSize + btnGap
			const groupW = btnSize*3 + btnGap*2

			navGroup := ui.Row(c.Key("transport-nav-group")).
				Width(groupW).
				Height(btnSize).
				AlignItems(ui.Center).
				Gap(btnGap)

			hoverIdx := -1
			switch {
			case a.isVerifyHovered("tr-prev"):
				hoverIdx = 0
			case a.isVerifyHovered("tr-play"):
				hoverIdx = 1
			case a.isVerifyHovered("tr-next"):
				hoverIdx = 2
			default:
				if px, py, ok := navGroup.PointerPosition(); ok && px >= 0 && px <= groupW && py >= 0 && py <= btnSize {
					idx := int(px / stride)
					if idx < 0 {
						idx = 0
					} else if idx > 2 {
						idx = 2
					}
					hoverIdx = idx
				}
			}

			if hoverIdx >= 0 {
				if !st.hasHoveredOnce || st.hoverAlphaSpring.pos < 0.05 {
					st.hoverIdxSpring.Snap(float64(hoverIdx))
					st.hasHoveredOnce = true
				} else if math.Abs(st.hoverIdxSpring.target-float64(hoverIdx)) > 1e-4 {
					st.hoverIdxSpring.SetTarget(float64(hoverIdx), now)
					a.kickAnimLoop()
				}
				if math.Abs(st.hoverAlphaSpring.target-1.0) > 1e-4 {
					st.hoverAlphaSpring.SetTarget(1.0, now)
					a.kickAnimLoop()
				}
			} else if math.Abs(st.hoverAlphaSpring.target) > 1e-4 {
				st.hoverAlphaSpring.SetTarget(0.0, now)
				a.kickAnimLoop()
			}

			st.hoverIdxSpring.AdvanceWith(now, transportHoverStiffness, transportHoverDamping)
			st.hoverAlphaSpring.AdvanceWith(now, transportHoverStiffness, transportHoverDamping)

			pillIdx := float32(clampRange(st.hoverIdxSpring.pos, -0.08, 2.08))
			pillAlpha := float32(clampRange(st.hoverAlphaSpring.pos, 0, 1))

			navGroup.
				Draw(func(p *ui.Painter, r ui.Rect) {
					if pillAlpha > 0.02 {
						pillRect := ui.Rect{
							X: r.X + pillIdx*stride,
							Y: r.Y,
							W: btnSize,
							H: btnSize,
						}
						bg := colBtnGhostHoverBg.Alpha(pillAlpha)
						bd := colBtnGhostHoverBd.Alpha(0.22 * pillAlpha)
						p.Fill(pillRect, bg, radiusControl)
						p.Stroke(pillRect, bd, radiusControl, 1.0)
					}
				}).
				Children(func() {
					// Prev button (true child of transport-nav-group)
					prevEl := ui.Box(c.Key("tr-prev")).Size(btnSize, btnSize).Cursor(ui.CursorPointer)
					prevH, prevP := prevEl.Hovered() || a.isVerifyHovered("tr-prev"), prevEl.Pressed()
					prevEl.Draw(func(p *ui.Painter, r ui.Rect) {
						box := r
						if prevP {
							box.Y += 0.7
						}
						col := colBtnIconIdle
						if prevH {
							col = colIrisCTA
						}
						prog := a.iconAnims.Progress("tr-prev", "skip-back", prevH)
						drawKubaiIcon(p, "skip-back", centerSquareRect(box, 15), col, prog, prevH)
						if prevH || a.isForcedTooltip("tr-prev") {
							a.registerTooltip("tr-prev", "上一帧", "←", r, tipAbove)
						}
					})
					if prevEl.Clicked() {
						a.ctrl.Step(-1)
					}

					// Play / Pause button (true child of transport-nav-group)
					playEl := ui.Box(c.Key("tr-play")).Size(btnSize, btnSize).Cursor(ui.CursorPointer)
					playH, playP := playEl.Hovered() || a.isVerifyHovered("tr-play"), playEl.Pressed()
					playIcon := "play"
					if a.ctrl.Playing {
						playIcon = "pause"
					}
					playEl.Draw(func(p *ui.Painter, r ui.Rect) {
						box := r
						if playP {
							box.Y += 0.7
						}
						col := colBtnIconIdle
						if a.ctrl.Playing {
							bg := colBtnActiveBg
							if playH {
								bg = colBtnUtilHoverBg
							}
							p.Fill(box, bg, radiusControl)
							p.Clip(box, radiusControl, func() {
								p.Line(box.X+1, box.Y+1.0, box.X+box.W-1, box.Y+1.0, 1.0, colBtnActiveTopRim)
							})
							p.Stroke(box, colBtnActiveBd, radiusControl, 1.0)
							col = colIrisCTA
						} else if playH {
							col = colIrisCTA
						}
						prog := a.iconAnims.Progress("tr-play", playIcon, playH)
						drawKubaiIcon(p, playIcon, centerSquareRect(box, 15), col, prog, playH || a.ctrl.Playing)
						if playH || a.isForcedTooltip("tr-play") {
							a.registerTooltip("tr-play", "播放 / 暂停", "Space", r, tipAbove)
						}
					})
					if playEl.Clicked() {
						a.ctrl.TogglePlay()
					}

					// Next button (true child of transport-nav-group)
					nextEl := ui.Box(c.Key("tr-next")).Size(btnSize, btnSize).Cursor(ui.CursorPointer)
					nextH, nextP := nextEl.Hovered() || a.isVerifyHovered("tr-next"), nextEl.Pressed()
					nextEl.Draw(func(p *ui.Painter, r ui.Rect) {
						box := r
						if nextP {
							box.Y += 0.7
						}
						col := colBtnIconIdle
						if nextH {
							col = colIrisCTA
						}
						prog := a.iconAnims.Progress("tr-next", "skip-forward", nextH)
						drawKubaiIcon(p, "skip-forward", centerSquareRect(box, 15), col, prog, nextH)
						if nextH || a.isForcedTooltip("tr-next") {
							a.registerTooltip("tr-next", "下一帧", "→", r, tipAbove)
						}
					})
					if nextEl.Clicked() {
						a.ctrl.Step(1)
					}
				})

			// Interactive Timecode Pill: click toggles 00:03.67 <-> f220/360; drag horizontally scrubs 1 frame / 6px
			a.viewTimecodeScrubPill(c, st, tcPrimary, tcSecondary, totalFrames)

			ui.Box(c).Size(1, 14).Background(colHairlineLight)

			muteTip := "静音"
			volIcon := "volume-2"
			if a.ctrl.Muted {
				muteTip = "开启声音"
				volIcon = "volume-x"
			}
			if a.ghostToggleIconBtn(c.Key("tr-mute"), 24, radiusControl, 15, volIcon, "tr-mute", muteTip, "M", tipAbove, a.ctrl.Muted).Clicked() {
				a.ctrl.ToggleMute()
			}

			if a.ghostToggleIconBtn(c.Key("tr-guide"), 24, radiusControl, 15, "focus", "tr-guide", "聚焦参考框", "", tipAbove, a.ctrl.ShowFocusOverlay).Clicked() {
				a.ctrl.ShowFocusOverlay = !a.ctrl.ShowFocusOverlay
			}
		})
}

func (a *studioApp) viewTimecodeScrubPill(
	c *ui.Context,
	st *transportState,
	primary, secondary string,
	totalFrames int,
) {
	el := ui.Row(c.Key("tr-timecode")).
		Height(22).
		Padding(0, 7).
		AlignItems(ui.Center).
		Cursor(ui.CursorResizeEW)
	hovered := el.Hovered()
	pressed := el.Pressed()

	if px, _, ok := el.PointerPosition(); ok {
		if pressed && !st.scrubWasPressed {
			st.scrubbing = true
			st.scrubMoved = false
			st.scrubStartX = px
			st.scrubStartFrame = a.ctrl.CurrentFrame
		} else if pressed && st.scrubbing {
			dx := float64(px - st.scrubStartX)
			if math.Abs(dx) > 3.0 {
				st.scrubMoved = true
			}
			if st.scrubMoved && totalFrames > 0 {
				target := timecodeScrubFrame(st.scrubStartFrame, dx, timecodeScrubPxPerFrame, totalFrames)
				if target != a.ctrl.CurrentFrame {
					a.ctrl.Seek(target)
					if a.timeline != nil && totalFrames > 1 {
						a.timeline.playheadSpring.Snap(float64(target) / float64(totalFrames-1))
					}
				}
			}
		} else if !pressed && st.scrubbing {
			wasMoved := st.scrubMoved
			st.scrubbing = false
			st.scrubMoved = false
			if !wasMoved {
				a.showFrameNumber = !a.showFrameNumber
			}
		}
	} else if !pressed && st.scrubbing {
		wasMoved := st.scrubMoved
		st.scrubbing = false
		st.scrubMoved = false
		if !wasMoved {
			a.showFrameNumber = !a.showFrameNumber
		}
	}
	st.scrubWasPressed = pressed

	el.Draw(func(p *ui.Painter, r ui.Rect) {
		box := r
		if pressed && !st.scrubMoved {
			box.Y += 0.5
		}
		if st.scrubbing && st.scrubMoved {
			p.Fill(box, colBtnActiveBg, radiusSegItem)
			p.Stroke(box, colBtnActiveBd, radiusSegItem, 1.0)
		} else if hovered {
			p.Fill(box, colBtnGhostHoverBg, radiusSegItem)
			p.Stroke(box, colBtnGhostHoverBd, radiusSegItem, 1.0)
		}
		if hovered || a.isForcedTooltip("tr-timecode") {
			a.registerTooltip("tr-timecode", "点击切换时间码 / 帧号 · 左右拖动微调", "", r, tipAbove)
		}
	}).Children(func() {
		ui.Text(c, primary).Font(fontMono).FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(colInkPrimary).SingleLine()
		if secondary != "" {
			ui.Text(c, secondary).Font(fontMono).FontSize(11).FontWeight(400).FontFeatures("tnum").TextColor(colInkMuted).SingleLine()
		}
	})
}

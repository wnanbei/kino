package player

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/player"
	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/internal/ui/icons"
	"github.com/wnanbei/kino/internal/ui/sheet"
	"github.com/wnanbei/kino/internal/ui/theme"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

const (
	hudAutoHideDelay = 3 * time.Second
	toastDuration    = 1600 * time.Millisecond
)

type pendingTouch struct {
	phase player.TouchPhase
	x, y  float32
}

// View renders the distraction-free full-screen video canvas, gesture overlay, and HUD.
type View struct {
	ctrl     *player.Controller
	gestures *player.GestureRecognizer

	VideoView       ui.NativeWebView
	OnBackToLibrary func()

	hudVisible       bool
	hudHideAt        time.Time
	locked           bool
	unlockBtnVisible bool
	unlockHideAt     time.Time
	speedOpen        bool
	modeOpen         bool
	deleteOpen       bool
	deleting         bool
	toastText        string
	toastHideAt      time.Time

	scrubbing bool
	scrubVal  float64

	pointerDown   bool
	pointerStartX float32
	pointerStartY float32
	pointerUpReal bool
	pendingTouch  []pendingTouch
	invalidate    func()

	pendingMu sync.Mutex
	pending   []func()
}

// NewView constructs a PlayerView bound to ctrl.
func NewView(ctrl *player.Controller) *View {
	snap := ctrl.Snapshot()
	return &View{
		ctrl:     ctrl,
		gestures: player.NewGestureRecognizer(snap.Preferences.SeekStepSec, snap.Preferences.CenterDoubleTapToggle),
	}
}

// SyncPreferences updates gesture thresholds when settings change.
func (v *View) SyncPreferences(seekStepSec int, centerDoubleTap bool) {
	v.gestures.SetConfig(seekStepSec, centerDoubleTap)
}

// ResetForOpen resets HUD/lock/gesture state when opening or re-entering playback.
func (v *View) ResetForOpen(now time.Time) {
	v.gestures.Reset()
	v.locked = false
	v.unlockBtnVisible = false
	v.speedOpen = false
	v.modeOpen = false
	v.deleteOpen = false
	v.deleting = false
	v.toastText = ""
	v.toastHideAt = time.Time{}
	v.scrubbing = false
	v.pointerDown = false
	v.pointerUpReal = false
	v.pendingTouch = nil
	v.hudVisible = true
	v.hudHideAt = now.Add(hudAutoHideDelay)
}

// HandleBack closes sheets, exits lock mode, or returns to the library.
func (v *View) HandleBack() bool {
	return v.HandleBackAt(time.Now())
}

// HandleBackAt handles back navigation at the provided timestamp.
func (v *View) HandleBackAt(now time.Time) bool {
	if v.deleteOpen {
		v.deleteOpen = false
		return true
	}
	if v.modeOpen {
		v.modeOpen = false
		return true
	}
	if v.speedOpen {
		v.speedOpen = false
		return true
	}
	if v.locked {
		v.unlockBtnVisible = true
		v.unlockHideAt = now.Add(hudAutoHideDelay)
		return true
	}
	if v.OnBackToLibrary != nil {
		v.OnBackToLibrary()
		if v.invalidate != nil {
			v.invalidate()
		}
		return true
	}
	return false
}

// View builds the PlayerView UI tree.
func (v *View) View(c *ui.Context) {
	v.drainPending()
	p := theme.DarkPalette()
	c.SetTheme(theme.KinoDark())
	now := c.Now()
	v.invalidate = c.Invalidate

	if c.Shortcut(0, ui.KeyBack) || c.Shortcut(0, ui.KeyEscape) {
		v.HandleBackAt(now)
	}

	snap := v.ctrl.Snapshot()
	v.gestures.SetConfig(snap.Preferences.SeekStepSec, snap.Preferences.CenterDoubleTapToggle)

	top, right, bottom, left := c.SafeArea()
	winW, winH := c.Size()

	// Root spans edge-to-edge so video renders full-bleed while HUD bars apply safe-area insets.
	root := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(theme.BgCanvas)
	root.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			v.pointerUpReal = false
		case ui.InputPointerUp:
			v.pointerUpReal = !ev.Canceled
		}
	})
	root.Children(func() {
		if v.VideoView != nil {
			ui.WebView(c, v.VideoView).Fill()
		}

		v.renderGestureOverlay(c, now, winW, winH, p)

		if v.locked {
			v.renderLockedOverlay(c, now, top, right, left, p)
		} else if v.hudVisible {
			v.renderHUD(c, now, snap, top, right, bottom, left, p)
		}
		if v.toastText != "" && !v.locked {
			v.renderToast(c, top, right, left, p)
		}
	})

	v.renderSpeedSheet(c, now, snap, p)
	v.renderModeSheet(c, now, snap, p)
	v.renderDeleteSheet(c, now, snap, p)
	v.scheduleTimers(c, now)
}

func (v *View) renderGestureOverlay(c *ui.Context, now time.Time, winW, winH float32, pal theme.Palette) {
	gestureBox := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0)
	// PointerPosition sets flagTrackPointer so touch drags beyond slop stay with this overlay
	// instead of triggering premature press cancellation, keeping touches covered over VideoView.
	gestureBox.PointerPosition()
	gestureBox.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			v.pointerDown = true
			v.pointerStartX = ev.X
			v.pointerStartY = ev.Y
			v.pointerUpReal = false
			v.pendingTouch = append(v.pendingTouch, pendingTouch{phase: player.TouchBegan, x: ev.X, y: ev.Y})
			if v.invalidate != nil {
				v.invalidate()
			}
			return true
		case ui.InputPointerMove:
			if !v.pointerDown {
				return false
			}
			v.pendingTouch = append(v.pendingTouch, pendingTouch{phase: player.TouchMoved, x: ev.X, y: ev.Y})
			if v.invalidate != nil {
				v.invalidate()
			}
			return true
		case ui.InputPointerUp:
			if !v.pointerDown {
				return false
			}
			v.pointerDown = false
			phase := player.TouchCanceled
			if v.pointerUpReal && !ev.Canceled {
				phase = player.TouchEnded
			}
			v.pendingTouch = append(v.pendingTouch, pendingTouch{phase: phase, x: ev.X, y: ev.Y})
			if v.invalidate != nil {
				v.invalidate()
			}
			return true
		}
		return false
	})

	bounds := gestureBox.Bounds()
	w, h := bounds.W, bounds.H
	if w <= 0 {
		w, h = winW, winH
	}

	pending := v.pendingTouch
	v.pendingTouch = nil

	if v.locked {
		for _, pt := range pending {
			if pt.phase == player.TouchEnded && float32(math.Hypot(float64(pt.x-v.pointerStartX), float64(pt.y-v.pointerStartY))) <= 16 {
				v.unlockBtnVisible = !v.unlockBtnVisible
				if v.unlockBtnVisible {
					v.unlockHideAt = now.Add(hudAutoHideDelay)
				}
			}
		}
		return
	}

	if !v.speedOpen && !v.modeOpen && !v.deleteOpen {
		for _, pt := range pending {
			evs := v.gestures.OnTouch(now, w, h, 1, pt.phase, pt.x, pt.y)
			v.applyGestures(now, evs)
		}
		v.applyGestures(now, v.gestures.Tick(now))
	}

	rip := v.gestures.Ripple(now)
	gestureBox.Draw(func(p *ui.Painter, r ui.Rect) {
		if !rip.Active {
			return
		}
		alpha := 0.24 * (1 - rip.Progress)
		if alpha < 0.04 {
			alpha = 0.04
		}
		col := ui.RGBA(255, 255, 255, alpha)
		arc := r.H * 0.32
		switch rip.Zone {
		case player.ZoneLeft:
			box := ui.Rect{X: r.X, Y: r.Y, W: r.W * 0.42, H: r.H}
			p.FillRadii(box, [4]float32{0, arc, arc, 0}, col)
		case player.ZoneRight:
			box := ui.Rect{X: r.X + r.W*0.58, Y: r.Y, W: r.W * 0.42, H: r.H}
			p.FillRadii(box, [4]float32{arc, 0, 0, arc}, col)
		}
	})

	if rip.Active && (rip.Zone == player.ZoneLeft || rip.Zone == player.ZoneRight) {
		gestureBox.Children(func() {
			badge := ui.Column(c).Absolute().Top(0).Bottom(0).Center()
			if rip.Zone == player.ZoneLeft {
				badge.Left(0).Width(w * 0.40)
			} else {
				badge.Right(0).Width(w * 0.40)
			}
			badge.Children(func() {
				ui.Row(c).Padding(8, 14).Radius(20).
					Background(ui.RGBA(0, 0, 0, 0.55)).
					TextColor(pal.TextPrimary).
					AlignItems(ui.Center).
					Gap(6).Children(func() {
					if rip.Zone == player.ZoneLeft {
						ui.Icon(c, icons.Rewind).Size(18, 18)
						ui.Text(c, fmt.Sprintf("-%ds", -rip.TotalDeltaSec)).FontSize(16).Bold().TextColor(pal.TextPrimary)
					} else {
						ui.Text(c, fmt.Sprintf("+%ds", rip.TotalDeltaSec)).FontSize(16).Bold().TextColor(pal.TextPrimary)
						ui.Icon(c, icons.FastForward).Size(18, 18)
					}
				})
			})
		})
	}
}

func (v *View) renderLockedOverlay(c *ui.Context, now time.Time, top, right, left float32, pal theme.Palette) {
	if !v.unlockBtnVisible {
		return
	}
	ui.Row(c).Absolute().Left(left + 16).Top(top + 16).Right(right + 16).Justify(ui.Start).Children(func() {
		if playerIconButton(c, icons.Unlock, 42, 20, ui.RGBA(24, 24, 27, 0.85), pal.TextPrimary, "解锁屏幕").Clicked() {
			v.locked = false
			v.unlockBtnVisible = false
			v.hudVisible = true
			v.resetHUDTimer(now)
		}
	})
}

func (v *View) renderHUD(c *ui.Context, now time.Time, snap player.Snapshot, top, right, bottom, left float32, pal theme.Palette) {
	// Top bar
	ui.Row(c).Absolute().Left(0).Top(0).Right(0).
		Background(ui.RGBA(0, 0, 0, 0.65)).
		Padding(top+10, right+16, 12, left+16).
		AlignItems(ui.Center).Gap(6).Children(func() {
		if playerIconButton(c, icons.Back, 34, 18, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, "返回").Clicked() {
			if v.OnBackToLibrary != nil {
				v.OnBackToLibrary()
			}
			if v.invalidate != nil {
				v.invalidate()
			}
		}

		ui.Box(c).Grow(1).Basis(0).MinWidth(0).Clip().Children(func() {
			ui.Text(c, snap.Item.Title).FillWidth().FontSize(15).FontWeight(600).TextColor(pal.TextPrimary).
				MaxLines(1).Ellipsis("...")
		})

		bgIcon := icons.HeadphonesOff
		bgBtnColor := ui.RGBA(255, 255, 255, 0.14)
		bgFgColor := pal.TextMuted
		bgLabel := "后台播放：关"
		if snap.Preferences.BackgroundPlay {
			bgIcon = icons.Headphones
			bgBtnColor = pal.Accent
			bgFgColor = pal.AccentText
			bgLabel = "后台播放：开"
		}
		if playerIconButton(c, bgIcon, 32, 17, bgBtnColor, bgFgColor, bgLabel).Clicked() {
			nextBg := !snap.Preferences.BackgroundPlay
			v.resetHUDTimer(now)
			if nextBg {
				v.toastText = "后台播放已开启"
			} else {
				v.toastText = "后台播放已关闭"
			}
			v.toastHideAt = now.Add(toastDuration)
			v.setBackgroundPlayAsync(nextBg)
		}

		scaleIcon := icons.ScaleContain
		scaleLabel := "适应"
		if snap.ScaleMode == player.ScaleCover {
			scaleIcon = icons.ScaleCover
			scaleLabel = "铺满"
		}
		if playerIconButton(c, scaleIcon, 32, 17, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, scaleLabel).Clicked() {
			v.resetHUDTimer(now)
			v.toggleScaleModeAsync()
		}

		rate := snap.State.Rate
		if rate <= 0 {
			rate = snap.Preferences.DefaultRate
		}
		if rate <= 0 {
			rate = 1.0
		}
		rateLabel := formatRate(rate)
		if ui.Button(c, rateLabel).Height(32).MinWidth(44).PaddingX(8).Radius(16).Shrink(0).
			Background(ui.RGBA(255, 255, 255, 0.14)).TextColor(pal.TextPrimary).
			FontSize(12).FontWeight(600).Label("播放倍速").Clicked() {
			v.resetHUDTimer(now)
			v.speedOpen = true
		}

		if playerIconButton(c, icons.Trash, 32, 17, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, "删除视频").Clicked() {
			v.resetHUDTimer(now)
			v.deleteOpen = true
		}

		if playerIconButton(c, icons.Lock, 32, 17, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, "锁定").Clicked() {
			v.gestures.Reset()
			v.locked = true
			v.hudVisible = false
			v.unlockBtnVisible = true
			v.unlockHideAt = now.Add(hudAutoHideDelay)
		}
	})

	// Bottom bar
	durMS := snap.State.DurationMS
	if durMS <= 0 {
		durMS = snap.Item.DurationMS
	}
	posMS := snap.State.PositionMS
	if !v.scrubbing {
		v.scrubVal = float64(posMS)
	}
	displayPosMS := int64(v.scrubVal)

	ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).
		Background(ui.RGBA(0, 0, 0, 0.72)).
		Padding(12, right+16, bottom+14, left+16).
		Gap(10).Children(func() {
		if snap.State.Error != "" {
			ui.Text(c, "播放出错: "+snap.State.Error).FontSize(12).TextColor(pal.Danger)
		}

		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
			posStr := formatClock(displayPosMS)
			durStr := formatClock(durMS)
			ui.Text(c, posStr).FontSize(12).TextColor(pal.TextPrimary)

			maxDur := float64(durMS)
			if maxDur <= 0 {
				maxDur = 1
			}
			slider := ui.SliderBase(c, &v.scrubVal, 0, maxDur).Grow(1).Height(32).PaddingX(10).Label("进度条")
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				trackW := r.W - 20
				if trackW < 0 {
					trackW = 0
				}
				frac := float32(0)
				if durMS > 0 {
					frac = float32(v.scrubVal / maxDur)
					if frac < 0 {
						frac = 0
					} else if frac > 1 {
						frac = 1
					}
				}
				cy := r.Y + r.H/2
				p.Fill(ui.Rect{X: r.X + 10, Y: cy - 1.5, W: trackW, H: 3}, ui.RGBA(255, 255, 255, 0.25), 1.5)
				p.Fill(ui.Rect{X: r.X + 10, Y: cy - 1.5, W: trackW * frac, H: 3}, pal.Accent, 1.5)
				thumbR := float32(7)
				if v.scrubbing {
					thumbR = 9
				}
				p.Fill(ui.Rect{X: r.X + 10 + trackW*frac - thumbR, Y: cy - thumbR, W: thumbR * 2, H: thumbR * 2}, pal.Accent, thumbR)
			})
			if slider.Pressed() {
				v.scrubbing = true
				v.resetHUDTimer(now)
			} else if v.scrubbing {
				v.scrubbing = false
				v.resetHUDTimer(now)
				v.seekAsync(int64(v.scrubVal))
			} else if slider.Changed() {
				v.resetHUDTimer(now)
				v.seekAsync(int64(v.scrubVal))
			}

			ui.Text(c, durStr).FontSize(12).TextColor(pal.TextMuted)
		})

		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			modeIcon, modeLabel := playbackModeVisual(snap.Preferences.EndBehavior)
			if playerIconButton(c, modeIcon, 38, 19, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, modeLabel).Clicked() {
				v.resetHUDTimer(now)
				v.modeOpen = true
			}

			prevColor := pal.TextPrimary
			if !snap.HasPrev {
				prevColor = pal.TextMuted.Alpha(0.38)
			}
			if playerIconButton(c, icons.SkipBack, 40, 20, ui.RGBA(255, 255, 255, 0.10), prevColor, "上一集").
				Disabled(!snap.HasPrev).Clicked() && snap.HasPrev {
				v.resetHUDTimer(now)
				v.prevAsync()
			}

			playIcon := icons.Play
			playLabel := "播放"
			if snap.State.Playing {
				playIcon = icons.Pause
				playLabel = "暂停"
			}
			if playerIconButton(c, playIcon, 48, 22, pal.Accent, pal.AccentText, playLabel).Clicked() {
				v.resetHUDTimer(now)
				v.togglePlayAsync()
			}

			nextColor := pal.TextPrimary
			if !snap.HasNext {
				nextColor = pal.TextMuted.Alpha(0.38)
			}
			if playerIconButton(c, icons.SkipForward, 40, 20, ui.RGBA(255, 255, 255, 0.10), nextColor, "下一集").
				Disabled(!snap.HasNext).Clicked() && snap.HasNext {
				v.resetHUDTimer(now)
				v.nextAsync()
			}

			orientIcon := icons.Fullscreen
			orientLabel := "横屏"
			if snap.Orientation == player.OrientationLandscape {
				orientIcon = icons.FullscreenExit
				orientLabel = "竖屏"
			}
			if playerIconButton(c, orientIcon, 38, 19, ui.RGBA(255, 255, 255, 0.14), pal.TextPrimary, orientLabel).Clicked() {
				v.resetHUDTimer(now)
				v.toggleOrientationAsync()
			}
		})
	})
}

func (v *View) renderSpeedSheet(c *ui.Context, now time.Time, snap player.Snapshot, pal theme.Palette) {
	sheet.Show(c, &v.speedOpen, sheet.Options{
		HeightFraction: 0.38,
		Background:     pal.BgSurface,
		Border:         pal.Border,
		Grabber:        pal.TextMuted.Alpha(0.35),
		Label:          "播放倍速",
	}, func() {
		ui.Column(c).Fill().Padding(8, 16, 20, 16).Gap(12).Children(func() {
			ui.Text(c, "播放倍速").FontSize(17).Bold().TextColor(pal.TextPrimary)
			rows := [][]float64{
				{0.5, 0.75, 1.0},
				{1.25, 1.5, 2.0},
			}
			cur := snap.State.Rate
			if cur <= 0 {
				cur = 1.0
			}
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				for _, rowRates := range rows {
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						for _, r := range rowRates {
							active := math.Abs(cur-r) < 0.01
							bg := pal.BgElevated
							fg := pal.TextPrimary
							if active {
								bg = pal.Accent
								fg = pal.AccentText
							}
							label := formatRate(r)
							if ui.Button(c.Key(r), label).Grow(1).Height(44).PaddingX(8).Radius(10).
								Background(bg).TextColor(fg).FontSize(14).FontWeight(600).Label(label).Clicked() {
								v.speedOpen = false
								v.resetHUDTimer(now)
								v.setRateAsync(r)
							}
						}
					})
				}
			})
		})
	})
}

func (v *View) renderModeSheet(c *ui.Context, now time.Time, snap player.Snapshot, pal theme.Palette) {
	sheet.Show(c, &v.modeOpen, sheet.Options{
		HeightFraction: 0.46,
		Background:     pal.BgSurface,
		Border:         pal.Border,
		Grabber:        pal.TextMuted.Alpha(0.35),
		Label:          "播放模式",
	}, func() {
		ui.Column(c).Fill().Padding(8, 16, 20, 16).Gap(8).Children(func() {
			ui.Text(c, "播放模式").FontSize(17).Bold().TextColor(pal.TextPrimary)
			modes := []struct {
				mode     store.EndBehavior
				title    string
				subtitle string
			}{
				{store.EndBehaviorNext, "顺序播放", "按列表顺序自动播放下一个"},
				{store.EndBehaviorLoop, "单曲循环", "当前视频结束后自动重播"},
				{store.EndBehaviorShuffle, "随机播放", "随机切换当前列表中的其他视频"},
				{store.EndBehaviorStop, "播完停止", "播放完当前视频后停止"},
			}
			cur := snap.Preferences.EndBehavior
			if cur == "" {
				cur = store.EndBehaviorNext
			}
			for _, item := range modes {
				selected := cur == item.mode
				m := item.mode
				modeIcon, _ := playbackModeVisual(m)
				iconColor := pal.TextMuted
				if selected {
					iconColor = pal.Accent
				}
				row := mobile.ListRow(c.Key(item.mode), mobile.RowOptions{
					Title:    item.title,
					Subtitle: item.subtitle,
					Leading: func() {
						ui.Icon(c, modeIcon).Size(20, 20).TextColor(iconColor)
					},
					Trailing: func() {
						if selected {
							ui.Icon(c, icons.Check).Size(18, 18).TextColor(pal.Accent)
						}
					},
				})
				if row.Clicked() {
					v.modeOpen = false
					v.resetHUDTimer(now)
					v.setPlaybackModeAsync(m)
				}
			}
		})
	})
}

func (v *View) renderDeleteSheet(c *ui.Context, now time.Time, snap player.Snapshot, pal theme.Palette) {
	sheet.Show(c, &v.deleteOpen, sheet.Options{
		HeightFraction: 0.34,
		Background:     pal.BgSurface,
		Border:         pal.Border,
		Grabber:        pal.TextMuted.Alpha(0.35),
		Label:          "删除视频",
	}, func() {
		ui.Column(c).Fill().Padding(8, 16, 20, 16).Gap(10).Children(func() {
			ui.Text(c, "删除视频文件").FontSize(17).Bold().TextColor(pal.TextPrimary)
			ui.Text(c, snap.Item.Title).FontSize(14).FontWeight(600).TextColor(pal.TextPrimary).MaxLines(2).Ellipsis("...")
			ui.Text(c, "将从设备存储中永久删除该文件，此操作无法撤销。").FontSize(12).TextColor(pal.TextMuted)
			ui.Spacer(c)
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				if ui.Button(c, "取消").Grow(1).Height(42).Radius(10).
					Background(pal.BgElevated).TextColor(pal.TextPrimary).FontSize(14).FontWeight(600).Clicked() {
					v.deleteOpen = false
					v.resetHUDTimer(now)
				}
				if ui.Button(c, "永久删除").Grow(1).Height(42).Radius(10).
					Background(pal.Danger).TextColor(ui.Hex("#FFFFFF")).FontSize(14).FontWeight(600).
					Disabled(v.deleting).Clicked() && !v.deleting {
					v.deleteOpen = false
					v.deleting = true
					v.resetHUDTimer(now)
					v.deleteCurrentAsync(now)
				}
			})
		})
	})
}

func (v *View) renderToast(c *ui.Context, top, right, left float32, pal theme.Palette) {
	ui.Row(c).Absolute().Left(left + 16).Right(right + 16).Top(top + 60).Justify(ui.Center).Children(func() {
		ui.Row(c).Padding(6, 14).Radius(16).
			Background(ui.RGBA(24, 24, 27, 0.88)).
			Border(1, ui.RGBA(255, 255, 255, 0.12)).
			AlignItems(ui.Center).
			Children(func() {
				ui.Text(c, v.toastText).FontSize(12).FontWeight(600).TextColor(pal.TextPrimary)
			})
	})
}

func playbackModeVisual(mode store.EndBehavior) (*ui.SVG, string) {
	switch mode {
	case store.EndBehaviorLoop:
		return icons.ModeLoop, "单曲"
	case store.EndBehaviorShuffle:
		return icons.ModeShuffle, "随机"
	case store.EndBehaviorStop:
		return icons.ModeStop, "播停"
	default:
		return icons.ModeOrder, "顺序"
	}
}

func playerIconButton(c *ui.Context, icon *ui.SVG, size, iconSize float32, bg, fg ui.Color, label string) ui.Element {
	el := ui.ButtonBase(c).
		Size(size, size).
		Radius(size / 2).
		Shrink(0).
		Background(bg).
		TextColor(fg).
		Label(label)
	el.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize)
	})
	return el
}

func (v *View) applyGestures(now time.Time, evs []player.GestureEvent) {
	for _, ev := range evs {
		switch ev.Kind {
		case player.GestureToggleHUD:
			v.hudVisible = !v.hudVisible
			if v.hudVisible {
				v.resetHUDTimer(now)
			}
		case player.GestureSeekDelta:
			v.seekRelativeAsync(ev.DeltaSec)
			if v.hudVisible {
				v.resetHUDTimer(now)
			}
		case player.GestureTogglePlayPause:
			v.togglePlayAsync()
			if v.hudVisible {
				v.resetHUDTimer(now)
			}
		}
	}
}

func (v *View) scheduleTimers(c *ui.Context, now time.Time) {
	if v.gestures.Ripple(now).Active {
		c.AnimationFrame()
	} else if dl, ok := v.gestures.NextDeadline(now); ok {
		if !now.Before(dl) {
			c.Invalidate()
		} else {
			c.After(dl.Sub(now))
		}
	}

	if v.hudVisible && !v.scrubbing && !v.speedOpen && !v.modeOpen && !v.deleteOpen {
		if !now.Before(v.hudHideAt) {
			v.hudVisible = false
			c.Invalidate()
		} else {
			c.After(v.hudHideAt.Sub(now))
		}
	}

	if v.locked && v.unlockBtnVisible {
		if !now.Before(v.unlockHideAt) {
			v.unlockBtnVisible = false
			c.Invalidate()
		} else {
			c.After(v.unlockHideAt.Sub(now))
		}
	}

	if v.toastText != "" {
		if !now.Before(v.toastHideAt) {
			v.toastText = ""
			c.Invalidate()
		} else {
			c.After(v.toastHideAt.Sub(now))
		}
	}
}

func (v *View) resetHUDTimer(now time.Time) {
	v.hudHideAt = now.Add(hudAutoHideDelay)
}

func (v *View) triggerAsync(fn func()) {
	inv := v.invalidate
	go func() {
		fn()
		if inv != nil {
			inv()
		}
	}()
}

func (v *View) seekAsync(posMS int64) {
	v.triggerAsync(func() { _ = v.ctrl.SeekTo(context.Background(), posMS) })
}

func (v *View) seekRelativeAsync(deltaSec int) {
	v.triggerAsync(func() { _ = v.ctrl.SeekRelative(context.Background(), deltaSec) })
}

func (v *View) togglePlayAsync() {
	v.triggerAsync(func() { _ = v.ctrl.TogglePlayPause(context.Background()) })
}

func (v *View) prevAsync() {
	v.triggerAsync(func() { _ = v.ctrl.Prev(context.Background()) })
}

func (v *View) nextAsync() {
	v.triggerAsync(func() { _ = v.ctrl.Next(context.Background()) })
}

func (v *View) setRateAsync(rate float64) {
	v.triggerAsync(func() { _ = v.ctrl.SetRate(context.Background(), rate) })
}

func (v *View) setPlaybackModeAsync(mode store.EndBehavior) {
	v.triggerAsync(func() { _ = v.ctrl.SetPlaybackMode(context.Background(), mode) })
}

func (v *View) setBackgroundPlayAsync(enabled bool) {
	v.triggerAsync(func() { _ = v.ctrl.SetBackgroundPlay(context.Background(), enabled) })
}

func (v *View) deleteCurrentAsync(now time.Time) {
	inv := v.invalidate
	go func() {
		outcome, err := v.ctrl.DeleteCurrent(context.Background())
		v.enqueue(func() {
			v.deleting = false
			switch {
			case errors.Is(err, androidmedia.ErrWritePermissionRequired):
				v.toastText = "请重新授权该文件夹写入权限后再删除"
				v.toastHideAt = now.Add(3 * time.Second)
			case err != nil:
				v.toastText = "删除视频失败"
				v.toastHideAt = now.Add(2 * time.Second)
			case outcome.Deleted && outcome.QueueEmpty:
				if v.OnBackToLibrary != nil {
					v.OnBackToLibrary()
				}
			case outcome.Deleted:
				v.toastText = "已永久删除视频"
				v.toastHideAt = now.Add(toastDuration)
			}
		})
		if inv != nil {
			inv()
		}
	}()
}

func (v *View) enqueue(fn func()) {
	v.pendingMu.Lock()
	v.pending = append(v.pending, fn)
	v.pendingMu.Unlock()
}

func (v *View) drainPending() {
	v.pendingMu.Lock()
	fns := v.pending
	v.pending = nil
	v.pendingMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (v *View) toggleScaleModeAsync() {
	v.triggerAsync(func() { _ = v.ctrl.ToggleScaleMode(context.Background()) })
}

func (v *View) toggleOrientationAsync() {
	v.triggerAsync(func() { _ = v.ctrl.ToggleOrientation(context.Background()) })
}

func formatRate(rate float64) string {
	return strconv.FormatFloat(rate, 'f', -1, 64) + "x"
}

func formatClock(ms int64) string {
	if ms <= 0 {
		return "00:00"
	}
	if s := library.FormatDuration(ms); s != "" {
		return s
	}
	return "00:00"
}

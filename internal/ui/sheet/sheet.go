package sheet

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Options configures a paint-only BottomSheet panel.
type Options struct {
	HeightFraction float32
	Background     ui.Color
	Border         ui.Color
	Grabber        ui.Color
	Label          string
	NoGrabber      bool
	NoDismiss      bool
}

type sheetState struct {
	offset         ui.Point
	shown, opened  bool
	height         float32
}

type sheetKey struct{ open *bool }

var sheetAnim = ui.Animation{Spring: ui.SpringOptions{Duration: 280 * time.Millisecond}}

// Show renders a hardware-composited modal bottom sheet while *open is true
// (and while its close animation is settling). It avoids DragOffset() so
// slide/fade animations run in MyGo's paint-only repose fast path without
// rebuilding the Go UI tree per frame.
func Show(c *ui.Context, open *bool, opts Options, content func()) {
	s := ui.Local(c.Root(), sheetKey{open}, func() sheetState { return sheetState{} })
	if !*open && !s.shown {
		return
	}

	frac := opts.HeightFraction
	if frac <= 0 || frac > 1 {
		frac = 0.5
	}
	_, winH := c.Size()
	height := winH * frac
	closedY := height

	born := !s.shown
	if born {
		s.shown, s.opened = true, false
		s.offset = ui.Point{Y: closedY}
	}
	if s.opened && s.height != height && s.height > 0 {
		s.offset = ui.Point{}
	}
	s.height = height

	_, _, bottom, _ := c.SafeArea()
	t := c.Theme()

	ui.Overlay(c, func() {
		container := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Modal()
		if !opts.NoDismiss && (container.OverlayShortcut(0, ui.KeyEscape) || container.OverlayShortcut(0, ui.KeyBack)) {
			*open = false
		}

		container.Children(func() {
			scrim := ui.Box(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).
				Background(ui.RGBA(0, 0, 0, 0.42))
			if !opts.NoDismiss && scrim.Clicked() {
				*open = false
			}

			scrimFade := float32(0)
			switch {
			case born:
				s.offset = ui.Point{Y: closedY}
				scrimFade = 1
				c.Invalidate()
			case !*open:
				s.opened = false
				s.offset = ui.Point{Y: closedY}
				scrimFade = 1
			case !s.opened:
				s.opened = true
				s.offset = ui.Point{}
				scrimFade = 0
			}
			scrim.AnimatePose(ui.Pose{Fade: scrimFade}, sheetAnim)

			bg := opts.Background
			if bg.A == 0 {
				bg = t.Background
			}
			panel := ui.Column(c).Absolute().Left(0).Right(0).Bottom(0).Height(height).
				Background(bg).Radius(24, 24, 0, 0).Role(ui.RoleDialog).Label(opts.Label)
			if opts.Border.A > 0 {
				panel.Border(1, opts.Border)
			}
			panel.Clicked()

			points := []ui.Point{{}}
			if !opts.NoDismiss {
				points = append(points, ui.Point{Y: closedY})
			}
			panel.Draggable(&s.offset, ui.DraggableOptions{
				Axis:      ui.Vertical,
				Bounds:    &ui.Rect{H: closedY},
				Snap:      ui.Nearest(points...),
				Animation: sheetAnim,
			})

			panel.Children(func() {
				if !opts.NoGrabber {
					grabber := opts.Grabber
					if grabber.A == 0 {
						grabber = t.TextMuted.Alpha(0.35)
					}
					ui.Box(c).Width(36).Height(5).Radius(2.5).Background(grabber).
						AlignSelf(ui.Center).Margin(8, 0, 4, 0)
				}
				ui.Column(c).Grow(1).Basis(0).Padding(0, 0, bottom, 0).Children(content)
			})

			if !opts.NoDismiss && *open && s.opened && s.offset.Y >= closedY-0.5 && !panel.Dragging() {
				*open = false
				s.opened = false
				scrim.AnimatePose(ui.Pose{Fade: 1}, sheetAnim)
			}
			if !*open && !born && !panel.Transitioning() {
				s.shown = false
				c.Invalidate()
			}
		})
	})
}

package player

import (
	"math"
	"time"
)

const (
	DefaultDoubleTapTimeout = 260 * time.Millisecond
	DefaultComboWindow      = 750 * time.Millisecond
	DefaultTouchSlop        = float32(16)
	DefaultEdgeMargin       = float32(24)
)

// TouchPhase represents a discrete touch lifecycle event in DIP coordinates.
type TouchPhase uint8

const (
	TouchBegan TouchPhase = iota
	TouchMoved
	TouchStationary
	TouchEnded
	TouchCanceled
)

// Zone identifies the horizontal third of the player canvas tapped by the user.
type Zone uint8

const (
	ZoneNone Zone = iota
	ZoneLeft
	ZoneCenter
	ZoneRight
)

// GestureKind identifies a resolved player gesture action.
type GestureKind uint8

const (
	GestureNone GestureKind = iota
	GestureToggleHUD
	GestureSeekDelta
	GestureTogglePlayPause
)

// GestureEvent is emitted by GestureRecognizer when a tap or seek combo resolves.
type GestureEvent struct {
	Kind          GestureKind
	Zone          Zone
	DeltaSec      int
	TotalDeltaSec int
}

// RippleState describes the current half-screen seek visual feedback animation.
type RippleState struct {
	Active        bool
	Zone          Zone
	TotalDeltaSec int
	Progress      float32
}

type recognizerState uint8

const (
	stateIdle recognizerState = iota
	statePendingSingle
	stateSeekingCombo
)

type activeTouch struct {
	startX   float32
	startY   float32
	zone     Zone
	rejected bool
}

// GestureRecognizer implements deterministic single-tap HUD toggling, left/right
// double-tap seek, continuous side combo accumulation, and edge-gesture protection.
type GestureRecognizer struct {
	seekStepSec  int
	centerToggle bool

	doubleTapTimeout time.Duration
	comboWindow      time.Duration
	touchSlop        float32
	edgeMargin       float32

	activeTouches map[uint64]activeTouch

	state          recognizerState
	pendingZone    Zone
	singleDeadline time.Time

	comboZone     Zone
	comboTotal    int
	comboDeadline time.Time

	rippleZone  Zone
	rippleTotal int
	rippleStart time.Time
}

// NewGestureRecognizer constructs a GestureRecognizer with Kino's default thresholds.
func NewGestureRecognizer(seekStepSec int, centerToggle bool) *GestureRecognizer {
	if seekStepSec <= 0 {
		seekStepSec = 10
	}
	return &GestureRecognizer{
		seekStepSec:      seekStepSec,
		centerToggle:     centerToggle,
		doubleTapTimeout: DefaultDoubleTapTimeout,
		comboWindow:      DefaultComboWindow,
		touchSlop:        DefaultTouchSlop,
		edgeMargin:       DefaultEdgeMargin,
		activeTouches:    make(map[uint64]activeTouch, 4),
	}
}

// SetConfig updates the seek step and center double-tap toggle live.
func (g *GestureRecognizer) SetConfig(seekStepSec int, centerToggle bool) {
	if seekStepSec > 0 {
		g.seekStepSec = seekStepSec
	}
	g.centerToggle = centerToggle
}

// Reset clears active touches, pending taps, and ripple state.
func (g *GestureRecognizer) Reset() {
	clear(g.activeTouches)
	g.state = stateIdle
	g.pendingZone = ZoneNone
	g.comboZone = ZoneNone
	g.comboTotal = 0
	g.rippleZone = ZoneNone
	g.rippleTotal = 0
}

// OnTouch processes one touch sample and returns any immediately resolved gestures.
func (g *GestureRecognizer) OnTouch(now time.Time, canvasW, canvasH float32, id uint64, phase TouchPhase, x, y float32) []GestureEvent {
	if canvasW <= 0 || canvasH <= 0 {
		return nil
	}

	switch phase {
	case TouchBegan:
		zone := g.classifyZone(canvasW, x)
		rejected := zone == ZoneNone
		if len(g.activeTouches) > 0 {
			rejected = true
			for tid, t := range g.activeTouches {
				t.rejected = true
				g.activeTouches[tid] = t
			}
		}
		g.activeTouches[id] = activeTouch{
			startX:   x,
			startY:   y,
			zone:     zone,
			rejected: rejected,
		}
		return nil

	case TouchMoved:
		t, ok := g.activeTouches[id]
		if !ok || t.rejected {
			return nil
		}
		if hypot(x-t.startX, y-t.startY) > g.touchSlop {
			t.rejected = true
			g.activeTouches[id] = t
		}
		return nil

	case TouchStationary:
		return nil

	case TouchCanceled:
		delete(g.activeTouches, id)
		return nil

	case TouchEnded:
		t, ok := g.activeTouches[id]
		delete(g.activeTouches, id)
		if !ok {
			// Single-frame tap synthesized without prior TouchBegan.
			zone := g.classifyZone(canvasW, x)
			if zone == ZoneNone {
				return nil
			}
			return g.handleTap(now, zone)
		}
		if t.rejected || hypot(x-t.startX, y-t.startY) > g.touchSlop {
			return nil
		}
		zone := g.classifyZone(canvasW, x)
		if zone == ZoneNone {
			zone = t.zone
		}
		if zone == ZoneNone {
			return nil
		}
		return g.handleTap(now, zone)
	}
	return nil
}

// Tick advances pending single-tap and combo timers and emits expired HUD toggles.
func (g *GestureRecognizer) Tick(now time.Time) []GestureEvent {
	switch g.state {
	case statePendingSingle:
		if !now.Before(g.singleDeadline) {
			g.state = stateIdle
			g.pendingZone = ZoneNone
			return []GestureEvent{{Kind: GestureToggleHUD}}
		}
	case stateSeekingCombo:
		if !now.Before(g.comboDeadline) {
			g.state = stateIdle
			g.comboZone = ZoneNone
			g.comboTotal = 0
		}
	}
	return nil
}

// NeedsTick reports whether an animation frame / timer tick is still needed.
func (g *GestureRecognizer) NeedsTick(now time.Time) bool {
	if g.state != stateIdle {
		return true
	}
	return g.Ripple(now).Active
}

// NextDeadline returns the next state-transition deadline if a timer wait is active.
func (g *GestureRecognizer) NextDeadline(now time.Time) (time.Time, bool) {
	switch g.state {
	case statePendingSingle:
		return g.singleDeadline, true
	case stateSeekingCombo:
		return g.comboDeadline, true
	default:
		return time.Time{}, false
	}
}

// Ripple returns the active seek feedback ripple state at timestamp now.
func (g *GestureRecognizer) Ripple(now time.Time) RippleState {
	if g.rippleZone == ZoneNone {
		return RippleState{}
	}
	elapsed := now.Sub(g.rippleStart)
	if elapsed < 0 || elapsed >= g.comboWindow {
		return RippleState{}
	}
	return RippleState{
		Active:        true,
		Zone:          g.rippleZone,
		TotalDeltaSec: g.rippleTotal,
		Progress:      float32(elapsed) / float32(g.comboWindow),
	}
}

func (g *GestureRecognizer) handleTap(now time.Time, zone Zone) []GestureEvent {
	if g.state == stateSeekingCombo && !now.Before(g.comboDeadline) {
		g.state = stateIdle
		g.comboZone = ZoneNone
		g.comboTotal = 0
	}
	if g.state == statePendingSingle && !now.Before(g.singleDeadline) {
		g.state = stateIdle
		g.pendingZone = ZoneNone
	}

	if g.state == stateSeekingCombo {
		if zone == g.comboZone && (zone == ZoneLeft || zone == ZoneRight) {
			delta := g.stepForZone(zone)
			g.comboTotal += delta
			g.comboDeadline = now.Add(g.comboWindow)
			g.rippleZone = zone
			g.rippleTotal = g.comboTotal
			g.rippleStart = now
			return []GestureEvent{{
				Kind:          GestureSeekDelta,
				Zone:          zone,
				DeltaSec:      delta,
				TotalDeltaSec: g.comboTotal,
			}}
		}
		// Tapped another region mid-combo: end combo and begin a new pending tap.
		g.state = statePendingSingle
		g.comboZone = ZoneNone
		g.comboTotal = 0
		g.pendingZone = zone
		g.singleDeadline = now.Add(g.doubleTapTimeout)
		return nil
	}

	if g.state == statePendingSingle && zone == g.pendingZone {
		g.state = stateIdle
		g.pendingZone = ZoneNone
		if zone == ZoneCenter {
			if g.centerToggle {
				return []GestureEvent{{Kind: GestureTogglePlayPause, Zone: ZoneCenter}}
			}
			return []GestureEvent{{Kind: GestureToggleHUD, Zone: ZoneCenter}}
		}
		delta := g.stepForZone(zone)
		g.state = stateSeekingCombo
		g.comboZone = zone
		g.comboTotal = delta
		g.comboDeadline = now.Add(g.comboWindow)
		g.rippleZone = zone
		g.rippleTotal = delta
		g.rippleStart = now
		return []GestureEvent{{
			Kind:          GestureSeekDelta,
			Zone:          zone,
			DeltaSec:      delta,
			TotalDeltaSec: delta,
		}}
	}

	g.state = statePendingSingle
	g.pendingZone = zone
	g.singleDeadline = now.Add(g.doubleTapTimeout)
	return nil
}

func (g *GestureRecognizer) stepForZone(zone Zone) int {
	if zone == ZoneLeft {
		return -g.seekStepSec
	}
	if zone == ZoneRight {
		return g.seekStepSec
	}
	return 0
}

func (g *GestureRecognizer) classifyZone(canvasW, x float32) Zone {
	margin := g.edgeMargin
	if canvasW <= margin*2 {
		margin = 0
	}
	if x < margin || x > canvasW-margin {
		return ZoneNone
	}
	if x <= canvasW*0.35 {
		return ZoneLeft
	}
	if x >= canvasW*0.65 {
		return ZoneRight
	}
	return ZoneCenter
}

func hypot(dx, dy float32) float32 {
	return float32(math.Hypot(float64(dx), float64(dy)))
}

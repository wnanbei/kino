package player

import (
	"testing"
	"time"
)

func tapAt(g *GestureRecognizer, now time.Time, w, h, x, y float32) []GestureEvent {
	_ = g.OnTouch(now, w, h, 1, TouchBegan, x, y)
	return g.OnTouch(now.Add(20*time.Millisecond), w, h, 1, TouchEnded, x, y)
}

func TestGestureSingleTapTogglesHUD(t *testing.T) {
	g := NewGestureRecognizer(10, true)
	t0 := time.Unix(1000, 0)

	if _, ok := g.NextDeadline(t0); ok {
		t.Fatalf("expected no deadline while idle")
	}
	evs := tapAt(g, t0, 400, 800, 80, 400)
	if len(evs) != 0 {
		t.Fatalf("single tap should wait for double-tap timeout, got %+v", evs)
	}
	dl, ok := g.NextDeadline(t0.Add(20 * time.Millisecond))
	wantSingleDL := t0.Add(20*time.Millisecond + DefaultDoubleTapTimeout)
	if !ok || dl != wantSingleDL {
		t.Fatalf("expected pending-single deadline %v, got (%v, %v)", wantSingleDL, dl, ok)
	}
	if evs = g.Tick(t0.Add(200 * time.Millisecond)); len(evs) != 0 {
		t.Fatalf("expected no event before timeout, got %+v", evs)
	}
	evs = g.Tick(t0.Add(300 * time.Millisecond))
	if len(evs) != 1 || evs[0].Kind != GestureToggleHUD {
		t.Fatalf("expected GestureToggleHUD on timeout, got %+v", evs)
	}
	if _, ok := g.NextDeadline(t0.Add(300 * time.Millisecond)); ok {
		t.Fatalf("expected no deadline after returning to idle")
	}

	// Verify combo window deadline during right-zone double-tap.
	t1 := t0.Add(2 * time.Second)
	_ = tapAt(g, t1, 400, 800, 350, 400)
	_ = tapAt(g, t1.Add(80*time.Millisecond), 400, 800, 350, 400)
	comboDL, ok := g.NextDeadline(t1.Add(100 * time.Millisecond))
	wantComboDL := t1.Add(100*time.Millisecond + DefaultComboWindow)
	if !ok || comboDL != wantComboDL {
		t.Fatalf("expected combo deadline %v, got (%v, %v)", wantComboDL, comboDL, ok)
	}
}

func TestGestureDoubleTapAndComboSeek(t *testing.T) {
	g := NewGestureRecognizer(10, true)
	t0 := time.Unix(1000, 0)

	// Tap 1 + Tap 2 on right -> +10s immediately, no HUD toggle.
	if evs := tapAt(g, t0, 400, 800, 340, 400); len(evs) != 0 {
		t.Fatalf("unexpected tap1 events: %+v", evs)
	}
	evs := tapAt(g, t0.Add(120*time.Millisecond), 400, 800, 330, 405)
	if len(evs) != 1 || evs[0].Kind != GestureSeekDelta || evs[0].DeltaSec != 10 || evs[0].TotalDeltaSec != 10 {
		t.Fatalf("expected +10s seek on double tap, got %+v", evs)
	}

	// Combo taps within 750ms immediately accumulate +10s each.
	evs = tapAt(g, t0.Add(400*time.Millisecond), 400, 800, 335, 395)
	if len(evs) != 1 || evs[0].DeltaSec != 10 || evs[0].TotalDeltaSec != 20 {
		t.Fatalf("expected +20s total on 3rd tap, got %+v", evs)
	}
	evs = tapAt(g, t0.Add(700*time.Millisecond), 400, 800, 335, 395)
	if len(evs) != 1 || evs[0].DeltaSec != 10 || evs[0].TotalDeltaSec != 30 {
		t.Fatalf("expected +30s total on 4th tap, got %+v", evs)
	}

	ripple := g.Ripple(t0.Add(800 * time.Millisecond))
	if !ripple.Active || ripple.Zone != ZoneRight || ripple.TotalDeltaSec != 30 {
		t.Fatalf("unexpected ripple state: %+v", ripple)
	}

	// Switching to left side cancels right combo and begins pending left tap.
	evs = tapAt(g, t0.Add(900*time.Millisecond), 400, 800, 70, 400)
	if len(evs) != 0 {
		t.Fatalf("expected pending left tap when switching sides, got %+v", evs)
	}
	evs = tapAt(g, t0.Add(1050*time.Millisecond), 400, 800, 70, 400)
	if len(evs) != 1 || evs[0].Zone != ZoneLeft || evs[0].DeltaSec != -10 || evs[0].TotalDeltaSec != -10 {
		t.Fatalf("expected fresh -10s seek on left double tap, got %+v", evs)
	}

	// Expiry clears combo cleanly without emitting GestureToggleHUD.
	if evs = g.Tick(t0.Add(2500 * time.Millisecond)); len(evs) != 0 {
		t.Fatalf("expected no HUD toggle when combo expires, got %+v", evs)
	}
}

func TestGestureCenterDoubleTap(t *testing.T) {
	g := NewGestureRecognizer(10, true)
	t0 := time.Unix(1000, 0)

	_ = tapAt(g, t0, 400, 800, 200, 400)
	evs := tapAt(g, t0.Add(100*time.Millisecond), 400, 800, 200, 400)
	if len(evs) != 1 || evs[0].Kind != GestureTogglePlayPause {
		t.Fatalf("expected center double tap toggle play/pause, got %+v", evs)
	}

	// When disabled, center double tap falls back to toggling HUD.
	g.SetConfig(15, false)
	_ = tapAt(g, t0.Add(1*time.Second), 400, 800, 200, 400)
	evs = tapAt(g, t0.Add(1100*time.Millisecond), 400, 800, 200, 400)
	if len(evs) != 1 || evs[0].Kind != GestureToggleHUD {
		t.Fatalf("expected center fallback to GestureToggleHUD, got %+v", evs)
	}
}

func TestGestureRejectsEdgeDragAndMultiTouch(t *testing.T) {
	g := NewGestureRecognizer(10, true)
	t0 := time.Unix(1000, 0)

	// Edge margin (x <= 24 or x >= 376 on width 400) rejected.
	if evs := tapAt(g, t0, 400, 800, 10, 400); len(evs) != 0 {
		t.Fatalf("expected edge touch ignored, got %+v", evs)
	}
	if evs := g.Tick(t0.Add(500 * time.Millisecond)); len(evs) != 0 {
		t.Fatalf("expected no HUD toggle for edge touch, got %+v", evs)
	}

	// Movement > 16dp rejected.
	_ = g.OnTouch(t0, 400, 800, 1, TouchBegan, 80, 400)
	_ = g.OnTouch(t0.Add(20*time.Millisecond), 400, 800, 1, TouchMoved, 120, 400)
	_ = g.OnTouch(t0.Add(40*time.Millisecond), 400, 800, 1, TouchEnded, 120, 400)
	if evs := g.Tick(t0.Add(500 * time.Millisecond)); len(evs) != 0 {
		t.Fatalf("expected dragged touch rejected, got %+v", evs)
	}

	// Multi-touch rejected.
	_ = g.OnTouch(t0, 400, 800, 1, TouchBegan, 80, 400)
	_ = g.OnTouch(t0.Add(10*time.Millisecond), 400, 800, 2, TouchBegan, 300, 400)
	_ = g.OnTouch(t0.Add(30*time.Millisecond), 400, 800, 1, TouchEnded, 80, 400)
	_ = g.OnTouch(t0.Add(35*time.Millisecond), 400, 800, 2, TouchEnded, 300, 400)
	if evs := g.Tick(t0.Add(500 * time.Millisecond)); len(evs) != 0 {
		t.Fatalf("expected multi-touch rejected, got %+v", evs)
	}
}

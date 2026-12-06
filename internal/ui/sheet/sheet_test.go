package sheet

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSheetAnimatesInPaintOnlyFrames(t *testing.T) {
	open := false
	builds := 0
	paints := 0
	clicked := 0

	tt := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Column(c).Fill().Children(func() {
			if ui.Button(c, "Open").Clicked() {
				open = true
			}
		})
		Show(c, &open, Options{
			HeightFraction: 0.6,
			Background:     ui.Hex("#18181B"),
			Border:         ui.Hex("#2E2E34"),
			Label:          "TestSheet",
		}, func() {
			ui.Box(c).Size(1, 1).Draw(func(_ *ui.Painter, _ ui.Rect) {
				paints++
			})
			if ui.Button(c, "SheetContent").Clicked() {
				clicked++
			}
		})
	}, 400, 800)

	tt.Frame()
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("Click Open: %v", err)
	}
	// Frame 1 (born off-screen) + Frame 2 (target becomes Y=0, animation begins).
	tt.Frame()
	tt.Frame()

	buildsAfterStart := builds
	paintsBefore := paints

	// Advance 15 frames (240ms) mid-flight while the spring slides up.
	for range 15 {
		tt.Advance(16 * time.Millisecond)
	}

	if paints <= paintsBefore {
		t.Fatalf("expected paint frames during sheet animation: before=%d after=%d", paintsBefore, paints)
	}
	if builds != buildsAfterStart {
		t.Fatalf("expected zero Go view rebuilds during paint-only slide animation: before=%d after=%d", buildsAfterStart, builds)
	}

	// Settle remaining frames, then click inside sheet.
	for range 45 {
		tt.Advance(16 * time.Millisecond)
	}
	tt.Frame()
	if err := tt.Click("SheetContent"); err != nil {
		t.Fatalf("Click SheetContent: %v", err)
	}
	if clicked != 1 {
		t.Fatalf("expected SheetContent clicked=1, got %d", clicked)
	}

	// Dismiss via state toggle and settle until cleanly unmounted.
	open = false
	tt.Frame()
	for range 60 {
		tt.Advance(16 * time.Millisecond)
	}
	tt.Frame()
	if slices.Contains(tt.Texts(), "SheetContent") {
		t.Fatalf("expected SheetContent unmounted after close settle, got %v", tt.Texts())
	}
}

package icons

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAllIconsValidAndRenderable(t *testing.T) {
	all := []struct {
		name string
		svg  *ui.SVG
	}{
		{"Back", Back},
		{"Play", Play},
		{"Pause", Pause},
		{"SkipBack", SkipBack},
		{"SkipForward", SkipForward},
		{"Lock", Lock},
		{"Unlock", Unlock},
		{"ScaleContain", ScaleContain},
		{"ScaleCover", ScaleCover},
		{"Fullscreen", Fullscreen},
		{"FullscreenExit", FullscreenExit},
		{"ModeOrder", ModeOrder},
		{"ModeLoop", ModeLoop},
		{"ModeShuffle", ModeShuffle},
		{"ModeStop", ModeStop},
		{"Rewind", Rewind},
		{"FastForward", FastForward},
		{"Close", Close},
		{"Check", Check},
		{"Plus", Plus},
		{"Refresh", Refresh},
		{"Settings", Settings},
		{"SortAsc", SortAsc},
		{"SortDesc", SortDesc},
		{"ArrowUp", ArrowUp},
		{"ArrowDown", ArrowDown},
		{"Trash", Trash},
		{"Folder", Folder},
		{"Film", Film},
		{"Clock", Clock},
		{"TextLines", TextLines},
		{"HardDrive", HardDrive},
		{"Headphones", Headphones},
		{"HeadphonesOff", HeadphonesOff},
		{"Camera", Camera},
		{"Similar", Similar},
	}

	for _, tc := range all {
		t.Run(tc.name, func(t *testing.T) {
			if tc.svg == nil {
				t.Fatalf("svg %s is nil", tc.name)
			}
			if unsupported := tc.svg.Unsupported(); len(unsupported) != 0 {
				t.Fatalf("svg %s has unsupported elements: %v", tc.name, unsupported)
			}
			img := tc.svg.Image(24, 24, color.White)
			if img == nil {
				t.Fatalf("svg %s rendered nil image", tc.name)
			}
			nonZero := false
			for i := 3; i < len(img.Pix); i += 4 {
				if img.Pix[i] > 0 {
					nonZero = true
					break
				}
			}
			if !nonZero {
				t.Fatalf("svg %s rendered an empty image", tc.name)
			}
		})
	}
}

package theme

import (
	"github.com/egoist/mygo/ui"

	"github.com/wnanbei/kino/internal/store"
)

var (
	BgCanvas  = ui.Hex("#000000")
	ScrimDark = ui.RGBA(0, 0, 0, 0.72)
)

// Palette defines all surface, text, accent, and overlay tokens for one appearance.
type Palette struct {
	Dark           bool
	BgApp          ui.Color
	BgSurface      ui.Color
	BgElevated     ui.Color
	SurfacePressed ui.Color
	Border         ui.Color
	TextPrimary    ui.Color
	TextMuted      ui.Color
	Accent         ui.Color
	AccentHover    ui.Color
	AccentPressed  ui.Color
	AccentText     ui.Color
	Warning        ui.Color
	Danger         ui.Color
	Scrim          ui.Color
	OnScrim        ui.Color
	ProgressTrack  ui.Color
	ProgressFill   ui.Color
}

// DarkPalette returns Kino's distraction-free dark palette.
func DarkPalette() Palette {
	return Palette{
		Dark:           true,
		BgApp:          ui.Hex("#0E0E10"),
		BgSurface:      ui.Hex("#18181B"),
		BgElevated:     ui.Hex("#27272A"),
		SurfacePressed: ui.Hex("#323238"),
		Border:         ui.Hex("#2E2E34"),
		TextPrimary:    ui.Hex("#F4F4F5"),
		TextMuted:      ui.Hex("#A1A1AA"),
		Accent:         ui.Hex("#FFFFFF"),
		AccentHover:    ui.Hex("#E4E4E7"),
		AccentPressed:  ui.Hex("#D4D4D8"),
		AccentText:     ui.Hex("#0E0E10"),
		Warning:        ui.Hex("#F59E0B"),
		Danger:         ui.Hex("#EF4444"),
		Scrim:          ui.RGBA(0, 0, 0, 0.72),
		OnScrim:        ui.Hex("#F4F4F5"),
		ProgressTrack:  ui.RGBA(255, 255, 255, 0.25),
		ProgressFill:   ui.Hex("#FFFFFF"),
	}
}

// LightPalette returns Kino's clean minimalist light palette.
func LightPalette() Palette {
	return Palette{
		Dark:           false,
		BgApp:          ui.Hex("#F7F7F8"),
		BgSurface:      ui.Hex("#FFFFFF"),
		BgElevated:     ui.Hex("#ECECEF"),
		SurfacePressed: ui.Hex("#E0E0E5"),
		Border:         ui.Hex("#E2E2E7"),
		TextPrimary:    ui.Hex("#111114"),
		TextMuted:      ui.Hex("#63636B"),
		Accent:         ui.Hex("#111114"),
		AccentHover:    ui.Hex("#27272A"),
		AccentPressed:  ui.Hex("#3F3F46"),
		AccentText:     ui.Hex("#FFFFFF"),
		Warning:        ui.Hex("#D97706"),
		Danger:         ui.Hex("#DC2626"),
		Scrim:          ui.RGBA(0, 0, 0, 0.68),
		OnScrim:        ui.Hex("#FFFFFF"),
		ProgressTrack:  ui.RGBA(255, 255, 255, 0.35),
		ProgressFill:   ui.Hex("#FFFFFF"),
	}
}

// ResolveDark resolves whether dark mode should be active for mode and systemDark.
func ResolveDark(mode store.ThemeMode, systemDark bool) bool {
	switch mode {
	case store.ThemeDark:
		return true
	case store.ThemeLight:
		return false
	default:
		return systemDark
	}
}

// PaletteFor returns the DarkPalette or LightPalette matching dark.
func PaletteFor(dark bool) Palette {
	if dark {
		return DarkPalette()
	}
	return LightPalette()
}

var (
	cachedDarkTheme  = buildTheme(true)
	cachedLightTheme = buildTheme(false)
)

// KinoDark returns Kino's distraction-free dark ui.Theme.
func KinoDark() *ui.Theme {
	return cachedDarkTheme
}

// KinoLight returns Kino's minimalist light ui.Theme.
func KinoLight() *ui.Theme {
	return cachedLightTheme
}

// KinoTheme returns a cached ui.Theme configured with Kino's dark or light palette.
func KinoTheme(dark bool) *ui.Theme {
	if dark {
		return cachedDarkTheme
	}
	return cachedLightTheme
}

func buildTheme(dark bool) *ui.Theme {
	p := PaletteFor(dark)
	var t *ui.Theme
	if dark {
		t = ui.DarkTheme()
	} else {
		t = ui.LightTheme()
	}
	t.Dark = p.Dark
	t.Background = p.BgApp
	t.Surface = p.BgSurface
	t.SurfaceHover = p.BgElevated
	t.SurfacePressed = p.SurfacePressed
	t.Border = p.Border
	t.Text = p.TextPrimary
	t.TextMuted = p.TextMuted
	t.Accent = p.Accent
	t.AccentHover = p.AccentHover
	t.AccentPressed = p.AccentPressed
	t.AccentText = p.AccentText
	t.Danger = p.Danger
	t.Warning = p.Warning
	t.Radius = 10
	return t
}

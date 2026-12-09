// Package icons defines crisp 24x24 vector SVG icons for Kino's player and library UI.
package icons

import "github.com/egoist/mygo/ui"

// Player and playback control icons (24x24 viewBox, tinted via currentColor).
var (
	Back = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M19 12H5" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M12 19L5 12L12 5" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	Play = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M7.5 5.4C7.5 4.58 8.4 4.08 9.1 4.51L19.1 10.61C19.77 11.02 19.77 11.98 19.1 12.39L9.1 18.49C8.4 18.92 7.5 18.42 7.5 17.6V5.4Z" fill="currentColor"/>
</svg>`)

	Pause = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="6" y="5" width="4.2" height="14" rx="1.4" fill="currentColor"/>
  <rect x="13.8" y="5" width="4.2" height="14" rx="1.4" fill="currentColor"/>
</svg>`)

	SkipBack = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="5" y="5.5" width="2.2" height="13" rx="1.1" fill="currentColor"/>
  <path d="M18.2 6.3C18.9 5.88 19.8 6.38 19.8 7.2V16.8C19.8 17.62 18.9 18.12 18.2 17.7L10.1 12.9C9.42 12.5 9.42 11.5 10.1 11.1L18.2 6.3Z" fill="currentColor"/>
</svg>`)

	SkipForward = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M5.8 6.3C5.1 5.88 4.2 6.38 4.2 7.2V16.8C4.2 17.62 5.1 18.12 5.8 17.7L13.9 12.9C14.58 12.5 14.58 11.5 13.9 11.1L5.8 6.3Z" fill="currentColor"/>
  <rect x="16.8" y="5.5" width="2.2" height="13" rx="1.1" fill="currentColor"/>
</svg>`)

	Lock = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="5" y="11" width="14" height="9" rx="2.2" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/>
  <path d="M8 11V7.8C8 5.7 9.79 4 12 4C14.21 4 16 5.7 16 7.8V11" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <circle cx="12" cy="15.5" r="1.3" fill="currentColor"/>
</svg>`)

	Unlock = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="5" y="11" width="14" height="9" rx="2.2" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/>
  <path d="M8 11V7.8C8 5.7 9.79 4 12 4C13.85 4 15.41 5.2 15.86 6.85" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <circle cx="12" cy="15.5" r="1.3" fill="currentColor"/>
</svg>`)

	ScaleContain = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="3.5" y="5" width="17" height="14" rx="2" stroke="currentColor" stroke-width="1.9"/>
  <rect x="7" y="8.2" width="10" height="7.6" rx="1" fill="currentColor" fill-opacity="0.35" stroke="currentColor" stroke-width="1.6"/>
</svg>`)

	ScaleCover = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="3.5" y="5" width="17" height="14" rx="2" stroke="currentColor" stroke-width="1.9"/>
  <path d="M9 10L6.5 7.5M6.5 7.5H9.2M6.5 7.5V10.2" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M15 14L17.5 16.5M17.5 16.5H14.8M17.5 16.5V13.8" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	Fullscreen = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 9V5.5C4 4.67 4.67 4 5.5 4H9" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M15 4H18.5C19.33 4 20 4.67 20 5.5V9" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M20 15V18.5C20 19.33 19.33 20 18.5 20H15" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M9 20H5.5C4.67 20 4 19.33 4 18.5V15" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	FullscreenExit = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M9 4V7.5C9 8.33 8.33 9 7.5 9H4" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M20 9H16.5C15.67 9 15 8.33 15 7.5V4" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M15 20V16.5C15 15.67 15.67 15 16.5 15H20" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M4 15H7.5C8.33 15 9 15.67 9 16.5V20" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	ModeOrder = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 7H16" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 12H16" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 17H12" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M17.5 14V20M17.5 20L15 17.5M17.5 20L20 17.5" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	ModeLoop = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M17 4L20 7L17 10" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M4 11V9C4 7.34 5.34 6 7 6H19.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M7 20L4 17L7 14" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M20 13V15C20 16.66 18.66 18 17 18H4.5" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M10.8 10.6L12.3 9.5V14.8" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	ModeShuffle = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M16 4H20V8" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M4 18L19.5 4.5" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M16 20H20V16" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M4 6L10 11.2" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M14.2 14.8L19.5 19.5" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
</svg>`)

	ModeStop = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <circle cx="12" cy="12" r="8.5" stroke="currentColor" stroke-width="1.9"/>
  <rect x="8.8" y="8.8" width="6.4" height="6.4" rx="1.2" fill="currentColor"/>
</svg>`)

	Rewind = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M11.3 6.8C11.97 6.38 12.8 6.87 12.8 7.66V16.34C12.8 17.13 11.97 17.62 11.3 17.2L4.4 12.86C3.78 12.47 3.78 11.53 4.4 11.14L11.3 6.8Z" fill="currentColor"/>
  <path d="M19.3 6.8C19.97 6.38 20.8 6.87 20.8 7.66V16.34C20.8 17.13 19.97 17.62 19.3 17.2L12.4 12.86C11.78 12.47 11.78 11.53 12.4 11.14L19.3 6.8Z" fill="currentColor"/>
</svg>`)

	FastForward = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4.7 6.8C4.03 6.38 3.2 6.87 3.2 7.66V16.34C3.2 17.13 4.03 17.62 4.7 17.2L11.6 12.86C12.22 12.47 12.22 11.53 11.6 11.14L4.7 6.8Z" fill="currentColor"/>
  <path d="M12.7 6.8C12.03 6.38 11.2 6.87 11.2 7.66V16.34C11.2 17.13 12.03 17.62 12.7 17.2L19.6 12.86C20.22 12.47 20.22 11.53 19.6 11.14L12.7 6.8Z" fill="currentColor"/>
</svg>`)

	Close = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M18 6L6 18" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"/>
  <path d="M6 6L18 18" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"/>
</svg>`)

	Check = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M5 12.5L9.8 17.2L19 7.5" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	Plus = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M12 5V19" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"/>
  <path d="M5 12H19" stroke="currentColor" stroke-width="2.1" stroke-linecap="round"/>
</svg>`)

	Refresh = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M20 5V10H15" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M20 10C18.65 6.8 15.52 4.75 11.95 4.85C7.6 4.97 4.1 8.58 4.15 12.95C4.2 17.35 7.82 20.85 12.22 20.8C15.85 20.76 18.95 18.3 19.85 14.95" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
</svg>`)

	Settings = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <circle cx="12" cy="12" r="3" stroke="currentColor" stroke-width="2"/>
  <path d="M19.4 15A1.65 1.65 0 0 0 19.73 16.82L19.79 16.88A2 2 0 1 1 16.96 19.71L16.9 19.65A1.65 1.65 0 0 0 15.08 19.32A1.65 1.65 0 0 0 14.08 20.83V21A2 2 0 1 1 10.08 21V20.91A1.65 1.65 0 0 0 9 19.4A1.65 1.65 0 0 0 7.18 19.73L7.12 19.79A2 2 0 1 1 4.29 16.96L4.35 16.9A1.65 1.65 0 0 0 4.68 15.08A1.65 1.65 0 0 0 3.17 14.08H3A2 2 0 1 1 3 10.08H3.09A1.65 1.65 0 0 0 4.6 9A1.65 1.65 0 0 0 4.27 7.18L4.21 7.12A2 2 0 1 1 7.04 4.29L7.1 4.35A1.65 1.65 0 0 0 8.92 4.68H9A1.65 1.65 0 0 0 10 3.17V3A2 2 0 1 1 14 3V3.09A1.65 1.65 0 0 0 15 4.6A1.65 1.65 0 0 0 16.82 4.27L16.88 4.21A2 2 0 1 1 19.71 7.04L19.65 7.1A1.65 1.65 0 0 0 19.32 8.92V9A1.65 1.65 0 0 0 20.83 10H21A2 2 0 1 1 21 14H20.91A1.65 1.65 0 0 0 19.4 15Z" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	SortAsc = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 7H13" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 12H10" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 17H8" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M17.5 19V5M17.5 5L14.5 8M17.5 5L20.5 8" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	SortDesc = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 7H13" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 12H10" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M4 17H8" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M17.5 5V19M17.5 19L14.5 16M17.5 19L20.5 16" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	ArrowUp = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M12 19V5M12 5L6.5 10.5M12 5L17.5 10.5" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	ArrowDown = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M12 5V19M12 19L6.5 13.5M12 19L17.5 13.5" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	Trash = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 7H20" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M9.5 4H14.5" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M6.5 7L7.3 18.4C7.37 19.3 8.12 20 9.02 20H14.98C15.88 20 16.63 19.3 16.7 18.4L17.5 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
  <path d="M10 11V16M14 11V16" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/>
</svg>`)

	Folder = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M3.5 7C3.5 5.9 4.4 5 5.5 5H9.6L11.6 7.4H18.5C19.6 7.4 20.5 8.3 20.5 9.4V17C20.5 18.1 19.6 19 18.5 19H5.5C4.4 19 3.5 18.1 3.5 17V7Z" stroke="currentColor" stroke-width="2" stroke-linejoin="round"/>
</svg>`)

	Film = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="3.5" y="4.5" width="17" height="15" rx="2.4" stroke="currentColor" stroke-width="1.9"/>
  <path d="M10 9.2L15.4 12L10 14.8V9.2Z" fill="currentColor"/>
</svg>`)

	Clock = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <circle cx="12" cy="12" r="8.5" stroke="currentColor" stroke-width="1.9"/>
  <path d="M12 7.5V12.2L15.2 14" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
</svg>`)

	TextLines = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M5 7H19" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M5 12H16" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M5 17H12" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
</svg>`)

	HardDrive = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="3.5" y="13" width="17" height="6.5" rx="2" stroke="currentColor" stroke-width="1.9"/>
  <path d="M5.2 13L7.2 6.2C7.48 5.2 8.4 4.5 9.44 4.5H14.56C15.6 4.5 16.52 5.2 16.8 6.2L18.8 13" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"/>
  <circle cx="16.8" cy="16.25" r="1.1" fill="currentColor"/>
</svg>`)

	Headphones = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 14V12C4 7.58 7.58 4 12 4C16.42 4 20 7.58 20 12V14" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <rect x="3.5" y="13.5" width="4" height="6" rx="1.6" stroke="currentColor" stroke-width="1.9"/>
  <rect x="16.5" y="13.5" width="4" height="6" rx="1.6" stroke="currentColor" stroke-width="1.9"/>
</svg>`)

	HeadphonesOff = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 14V12C4 9.7 4.97 7.62 6.53 6.16" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <path d="M10.2 4.2C10.78 4.07 11.38 4 12 4C16.42 4 20 7.58 20 12V14" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
  <rect x="3.5" y="13.5" width="4" height="6" rx="1.6" stroke="currentColor" stroke-width="1.9"/>
  <rect x="16.5" y="13.5" width="4" height="6" rx="1.6" stroke="currentColor" stroke-width="1.9"/>
  <path d="M4.2 4.2L19.8 19.8" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
</svg>`)

	Camera = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <path d="M4 8.5C4 7.4 4.9 6.5 6 6.5H8.2L9.6 4.7C9.9 4.3 10.4 4 10.9 4H13.1C13.6 4 14.1 4.3 14.4 4.7L15.8 6.5H18C19.1 6.5 20 7.4 20 8.5V17.5C20 18.6 19.1 19.5 18 19.5H6C4.9 19.5 4 18.6 4 17.5V8.5Z" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"/>
  <circle cx="12" cy="13" r="3.4" stroke="currentColor" stroke-width="1.9"/>
</svg>`)

	Similar = mustSVG(`<svg viewBox="0 0 24 24" fill="none" xmlns="http://www.w3.org/2000/svg">
  <rect x="4" y="7" width="12.5" height="12.5" rx="2.2" stroke="currentColor" stroke-width="1.9"/>
  <path d="M8.5 4.5H17.8C19.02 4.5 20 5.48 20 6.7V16" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/>
</svg>`)
)

func mustSVG(raw string) *ui.SVG {
	return ui.MustParseSVG([]byte(raw))
}

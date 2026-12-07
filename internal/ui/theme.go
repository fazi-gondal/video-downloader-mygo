package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// Nocturnal Studio palette (dark).
)

var (
	ColorWindowBg     = s.Hex("#111318")
	ColorSurfaceBase  = s.Hex("#16181d")
	ColorSurfaceElev  = s.Hex("#1e2127")
	ColorSurfaceHigh  = s.Hex("#2a2d35")
	ColorBorderSubtle = s.RGBA(255, 255, 255, 0.08) // ~8%
	ColorBorderStrong = s.RGBA(255, 255, 255, 0.15) // ~15%
	ColorText         = s.Hex("#e2e2e9")
	ColorTextMuted    = s.Hex("#9ba1a6")
	ColorAccent       = s.Hex("#ff5c49") // coral
	ColorAccentHover  = s.Hex("#ff7261")
	ColorTeal         = s.Hex("#32a097")
	ColorSuccess      = s.Hex("#4caf50")
	ColorError        = s.Hex("#ef5350")
	ColorWarning      = s.Hex("#ff9800")
)

// NativeTheme returns the mygo theme used by the Go port. It keeps the
// reference app's Nocturnal Studio palette while retaining mygo's native
// controls, focus behavior, and system light/dark selection.
func NativeTheme(dark bool) *ui.Theme {
	if dark {
		t := ui.DarkTheme()
		t.Background = ColorWindowBg
		t.Surface = ColorSurfaceElev
		t.SurfaceHover = ColorSurfaceHigh
		t.SurfacePressed = s.Hex("#353944")
		t.Border = ColorBorderStrong
		t.Text = ColorText
		t.TextMuted = ColorTextMuted
		t.Accent = ColorAccent
		t.AccentHover = ColorAccentHover
		t.AccentPressed = s.Hex("#e84a38")
		t.AccentText = s.Hex("#ffffff")
		t.Danger = ColorError
		t.Warning = ColorWarning
		t.Success = ColorSuccess
		t.Selection = s.RGBA(255, 92, 73, 0.28)
		t.Focus = s.RGBA(255, 114, 97, 0.62)
		t.Scrollbar = s.RGBA(255, 255, 255, 0.28)
		t.Radius = 10
		t.Spacing = 4
		t.FontSize = 14
		return t
	}

	t := ui.LightTheme()
	t.Background = s.Hex("#f8f9ff")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#f0f1f6")
	t.SurfacePressed = s.Hex("#e5e6ec")
	t.Border = s.Hex("#d9dbe3")
	t.Text = s.Hex("#1a1c1e")
	t.TextMuted = s.Hex("#5f636b")
	t.Accent = ColorAccent
	t.AccentHover = s.Hex("#e84a38")
	t.AccentPressed = s.Hex("#cf3e2f")
	t.AccentText = s.Hex("#ffffff")
	t.Danger = s.Hex("#c62828")
	t.Warning = s.Hex("#b26a00")
	t.Success = s.Hex("#2e7d32")
	t.Selection = s.RGBA(255, 92, 73, 0.22)
	t.Focus = s.RGBA(232, 74, 56, 0.42)
	t.Scrollbar = s.RGBA(0, 0, 0, 0.25)
	t.Radius = 10
	t.Spacing = 4
	t.FontSize = 14
	return t
}

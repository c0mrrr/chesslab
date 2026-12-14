package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

type chessTheme struct{ fyne.Theme }

func newChessTheme() fyne.Theme { return &chessTheme{theme.DarkTheme()} }

func (t *chessTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameBackground:
		return color.NRGBA{R: 38, G: 36, B: 33, A: 255}
	case theme.ColorNameButton:
		return color.NRGBA{R: 58, G: 56, B: 52, A: 255}
	case theme.ColorNameInputBackground:
		return color.NRGBA{R: 30, G: 29, B: 27, A: 255}
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return color.NRGBA{R: 46, G: 44, B: 41, A: 255}
	case theme.ColorNamePrimary, theme.ColorNameFocus, theme.ColorNameSelection:
		return color.NRGBA{R: 129, G: 182, B: 76, A: 255}
	case theme.ColorNameForegroundOnPrimary:
		return color.NRGBA{R: 20, G: 30, B: 10, A: 255}
	case theme.ColorNameSeparator:
		return color.NRGBA{R: 64, G: 62, B: 58, A: 255}
	}
	return t.Theme.Color(n, v)
}

func (t *chessTheme) Size(n fyne.ThemeSizeName) float32 {
	switch n {
	case theme.SizeNameText:
		return 14
	case theme.SizeNamePadding:
		return 5
	}
	return t.Theme.Size(n)
}

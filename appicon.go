package main

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

//go:embed icons/app.png
var appIconPNG []byte

var appIconResource = fyne.NewStaticResource("chesslab.png", appIconPNG)

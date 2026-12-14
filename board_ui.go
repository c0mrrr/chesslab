package main

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"github.com/notnil/chess"
)

// sqFromCell maps a screen cell (col 0..7 left-to-right, row 0..7 top-to-bottom) to a square.
func (ca *ChessApp) sqFromCell(col, row int) chess.Square {
	if ca.boardFlipped {
		col, row = 7-col, 7-row
	}
	return chess.Square((7-row)*8 + col)
}

// sqCell is the inverse of sqFromCell.
func (ca *ChessApp) sqCell(sq chess.Square) (col, row int) {
	col, row = int(sq)%8, 7-int(sq)/8
	if ca.boardFlipped {
		col, row = 7-col, 7-row
	}
	return
}

// sqPos is the top-left corner of a square in board-container coordinates.
func (ca *ChessApp) sqPos(sq chess.Square) fyne.Position {
	c, r := ca.sqCell(sq)
	return fyne.NewPos(ca.boardOffsetX+float32(c)*ca.currentSqSize, ca.boardOffsetY+float32(r)*ca.currentSqSize)
}

// sqAt returns the square under a point given in board-container coordinates.
func (ca *ChessApp) sqAt(x, y float32) chess.Square {
	s := ca.currentSqSize
	if s <= 0 {
		return chess.NoSquare
	}
	bx, by := x-ca.boardOffsetX, y-ca.boardOffsetY
	if bx < 0 || by < 0 || bx >= s*8 || by >= s*8 {
		return chess.NoSquare
	}
	return ca.sqFromCell(int(bx/s), int(by/s))
}

func (ca *ChessApp) squareBase(sq chess.Square) color.NRGBA {
	row := 7 - int(sq)/8
	col := int(sq) % 8
	if isLightSquare(row, col) {
		return color.NRGBA{R: lightSquareColor[0], G: lightSquareColor[1], B: lightSquareColor[2], A: 255}
	}
	return color.NRGBA{R: darkSquareColor[0], G: darkSquareColor[1], B: darkSquareColor[2], A: 255}
}

func blend(a, b color.NRGBA, t float32) color.NRGBA {
	mix := func(x, y uint8) uint8 { return uint8(float32(x)*(1-t) + float32(y)*t) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 255}
}

// recolorSquares paints base colours plus last-move and selection highlights.
func (ca *ChessApp) recolorSquares() {
	for i := 0; i < 64; i++ {
		sq := chess.Square(i)
		c := ca.squareBase(sq)
		if ca.hasLastMove && (sq == ca.lastFrom || sq == ca.lastTo) {
			c = blend(c, color.NRGBA{R: 255, G: 226, B: 60, A: 255}, 0.55)
		}
		if ca.hasCheck && sq == ca.checkSq {
			c = blend(c, color.NRGBA{R: 220, G: 40, B: 40, A: 255}, 0.6)
		}
		if sq == ca.selectedSq {
			c = blend(c, color.NRGBA{R: 255, G: 214, B: 0, A: 255}, 0.8)
		}
		if cur, ok := ca.bgSquares[i].bg.FillColor.(color.NRGBA); !ok || cur != c {
			ca.bgSquares[i].bg.FillColor = c
			ca.bgSquares[i].Refresh()
		}
	}
}

func (ca *ChessApp) newCoordTexts() []fyne.CanvasObject {
	objs := make([]fyne.CanvasObject, 0, 16)
	for i := range ca.coordTexts {
		t := canvas.NewText("", color.Black)
		t.TextStyle = fyne.TextStyle{Bold: true}
		ca.coordTexts[i] = t
		objs = append(objs, t)
	}
	return objs
}

// layoutCoords places file letters (bottom row) and rank numbers (left column).
func (ca *ChessApp) layoutCoords() {
	s := ca.currentSqSize
	if s <= 0 || ca.coordTexts[0] == nil {
		return
	}
	size := s * 0.19
	if size < 9 {
		size = 9
	}
	style := func(sq chess.Square) color.NRGBA {
		if ca.squareBase(sq) == ca.squareBase(chess.A2) {
			return color.NRGBA{R: darkSquareColor[0], G: darkSquareColor[1], B: darkSquareColor[2], A: 255}
		}
		return color.NRGBA{R: lightSquareColor[0], G: lightSquareColor[1], B: lightSquareColor[2], A: 255}
	}
	for c := 0; c < 8; c++ {
		sq := ca.sqFromCell(c, 7)
		t := ca.coordTexts[c]
		t.Text = string(rune('a' + int(sq)%8))
		t.TextSize = size
		t.Color = style(sq)
		ms := t.MinSize()
		t.Resize(ms)
		p := ca.sqPos(sq)
		t.Move(fyne.NewPos(p.X+s-ms.Width-s*0.05, p.Y+s-ms.Height-s*0.01))
		t.Refresh()
	}
	for r := 0; r < 8; r++ {
		sq := ca.sqFromCell(0, r)
		t := ca.coordTexts[8+r]
		t.Text = fmt.Sprintf("%d", int(sq)/8+1)
		t.TextSize = size
		t.Color = style(sq)
		ms := t.MinSize()
		t.Resize(ms)
		p := ca.sqPos(sq)
		t.Move(fyne.NewPos(p.X+s*0.05, p.Y+s*0.01))
		t.Refresh()
	}
}

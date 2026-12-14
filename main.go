package main

import (
	"fmt"
	"image/color"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"github.com/notnil/chess"
)

var (
	totalCores       = runtime.NumCPU()
	threadsPerEngine = max((totalCores-2)/2, 1)
)

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minFloat(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

type GameSnapshot struct {
	fen      string
	lastMove *chess.Move
	san      string
}

type ChessApp struct {
	fyneApp fyne.App
	window  fyne.Window
	game    *chess.Game

	rootStack        *fyne.Container
	normalContent    *fyne.Container
	boardPlaceholder *fyne.Container
	fsBoardStack     *fyne.Container
	boardContainer   *fyne.Container
	boardLayoutObj   *boardLayout

	helpFromSq, helpToSq chess.Square
	helpActive           bool
	helpRect1            *canvas.Rectangle
	helpRect2            *canvas.Rectangle
	helpLine             *canvas.Line
	helpArrow1           *canvas.Line
	helpArrow2           *canvas.Line

	assistantThreats   map[chess.Square]bool
	assistantKingCheck bool

	hintRects       [64]*canvas.Rectangle
	safeHints       map[chess.Square]bool
	riskyHints      map[chess.Square]bool
	assistantKingSq chess.Square
	assistantRects  [64]*canvas.Rectangle
	currentSqSize   float32
	boardOffsetX    float32
	boardOffsetY    float32
	boardAbsPos     fyne.Position
	boardFlipped    bool
	coordTexts      [16]*canvas.Text
	hasLastMove     bool
	lastFrom        chess.Square
	lastTo          chess.Square

	bgSquares         [64]*boardSquare
	pieceImgs         [64]*canvas.Image
	flyImg            *canvas.Image
	dragImg           *canvas.Image
	draggedSq         chess.Square
	lastDragAbsPos    fyne.Position
	dragStartOutline  *canvas.Rectangle
	dragTargetOutline *canvas.Rectangle
	lastMoveWasDrag   bool
	deadWhiteImgs     [16]*canvas.Image
	deadBlackImgs     [16]*canvas.Image

	topmostOverlay          *fyne.Container
	loadingOverlayContainer *fyne.Container
	copyLogBtn              *widget.Button
	reverseBtn              *widget.Button
	helpBtn                 *widget.Button
	newGameBtn              *widget.Button
	stopBtn                 *widget.Button
	flipBtn                 *widget.Button
	sandboxBtn              *widget.Button
	autoHintCheck           *widget.Check
	whiteCard, blackCard    *playerCard
	moveList                *widget.Label
	moveScroll              *container.Scroll
	prefs                   fyne.Preferences
	placePiece              chess.Piece
	autoHelpRunning         atomic.Bool
	hasCheck                bool
	gameStarted             bool
	checkSq                 chess.Square
	assistantCheck          *widget.Check

	selectedSq  chess.Square
	humanMoveCh chan *chess.Move

	statusLabel   *widget.Label
	moveLabel     *widget.Label
	warnLabel     *canvas.Text
	warnContainer *fyne.Container

	whiteEngine     *StockfishEngine
	blackEngine     *StockfishEngine
	assistantEngine *StockfishEngine
	whiteLog        *terminalWidget
	blackLog        *terminalWidget

	lastWIsHuman     bool
	lastBIsHuman     bool
	lastWSkill       int
	lastBSkill       int
	speedrun         atomic.Bool
	animate          atomic.Bool
	autoLoop         atomic.Bool
	autoHelpActive   atomic.Bool
	autoHelpBtnFlash atomic.Bool
	lastHelpClick    time.Time
	assistantActive  atomic.Bool
	running          atomic.Bool
	stopCh           chan struct{}
	mu               sync.Mutex
	history          []GameSnapshot
}

// board custom widgets & layout lol

type boardSquare struct {
	widget.BaseWidget
	ca *ChessApp
	sq chess.Square
	bg *canvas.Rectangle
}

func newBoardSquare(ca *ChessApp, sq chess.Square, sqColor color.Color) *boardSquare {
	rect := canvas.NewRectangle(sqColor)
	rect.StrokeColor = color.NRGBA{0, 0, 0, 5}
	rect.StrokeWidth = 0.2
	s := &boardSquare{ca: ca, sq: sq, bg: rect}
	s.ExtendBaseWidget(s)
	return s
}

func (s *boardSquare) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(s.bg)
}

func (s *boardSquare) Tapped(e *fyne.PointEvent) {
	s.ca.handleSquareTapped(s.sq)
}

func (s *boardSquare) Dragged(e *fyne.DragEvent) {
	s.ca.handleSquareDragged(s.sq, e)
}

func (s *boardSquare) DragEnd() {
	s.ca.handleSquareDragEnd(s.sq)
}

type boardWrapper struct {
	widget.BaseWidget
	ca      *ChessApp
	content *fyne.Container
}

func newBoardWrapper(ca *ChessApp, content *fyne.Container) *boardWrapper {
	w := &boardWrapper{ca: ca, content: content}
	w.ExtendBaseWidget(w)
	return w
}

func (w *boardWrapper) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(w.content)
}

func (w *boardWrapper) MouseMoved(e *desktop.MouseEvent) {
	w.ca.boardAbsPos = fyne.NewPos(e.AbsolutePosition.X-e.Position.X, e.AbsolutePosition.Y-e.Position.Y)
}
func (w *boardWrapper) MouseIn(e *desktop.MouseEvent) {}
func (w *boardWrapper) MouseOut()                     {}

type boardLayout struct {
	ca *ChessApp
}

func (l *boardLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	sideLength := minFloat(size.Width, size.Height)
	sqSize := float32(int(sideLength / 8))

	offsetX := float32(int((size.Width - sqSize*8) / 2))
	offsetY := float32(int((size.Height - sqSize*8) / 2))

	l.ca.currentSqSize = sqSize
	l.ca.boardOffsetX = offsetX
	l.ca.boardOffsetY = offsetY

	for i := 0; i < 64; i++ {
		pos := l.ca.sqPos(chess.Square(i))
		sz := fyne.NewSize(sqSize, sqSize)

		if i < len(objects) {
			objects[i].Resize(sz)
			objects[i].Move(pos)
		}

		pIdx := i + 64
		if pIdx < len(objects) {
			objects[pIdx].Resize(sz)
			objects[pIdx].Move(pos)
		}
	}

	l.ca.layoutCoords()

	if len(objects) > 128 {
		objects[128].Resize(fyne.NewSize(sqSize, sqSize))
	}

	if l.ca.helpActive && l.ca.helpRect1 != nil {
		sz := fyne.NewSize(sqSize, sqSize)
		fromPos := l.ca.sqPos(l.ca.helpFromSq)
		toPos := l.ca.sqPos(l.ca.helpToSq)

		l.ca.helpRect1.Resize(sz)
		l.ca.helpRect1.Move(fromPos)
		l.ca.helpRect1.Show()

		l.ca.helpRect2.Resize(sz)
		l.ca.helpRect2.Move(toPos)
		l.ca.helpRect2.Show()

		l.ca.helpLine.Position1 = fyne.NewPos(fromPos.X+sqSize/2, fromPos.Y+sqSize/2)
		l.ca.helpLine.Position2 = fyne.NewPos(toPos.X+sqSize/2, toPos.Y+sqSize/2)
		l.ca.helpLine.Show()

		dx := float64(l.ca.helpLine.Position2.X - l.ca.helpLine.Position1.X)
		dy := float64(l.ca.helpLine.Position2.Y - l.ca.helpLine.Position1.Y)
		angle := math.Atan2(dy, dx)
		arrowLen := float64(15.0)

		p1X := float64(l.ca.helpLine.Position2.X) - arrowLen*math.Cos(angle-math.Pi/6)
		p1Y := float64(l.ca.helpLine.Position2.Y) - arrowLen*math.Sin(angle-math.Pi/6)
		l.ca.helpArrow1.Position1 = l.ca.helpLine.Position2
		l.ca.helpArrow1.Position2 = fyne.NewPos(float32(p1X), float32(p1Y))
		l.ca.helpArrow1.Show()

		p2X := float64(l.ca.helpLine.Position2.X) - arrowLen*math.Cos(angle+math.Pi/6)
		p2Y := float64(l.ca.helpLine.Position2.Y) - arrowLen*math.Sin(angle+math.Pi/6)
		l.ca.helpArrow2.Position1 = l.ca.helpLine.Position2
		l.ca.helpArrow2.Position2 = fyne.NewPos(float32(p2X), float32(p2Y))
		l.ca.helpArrow2.Show()
	} else if l.ca.helpRect1 != nil {
		l.ca.helpRect1.Hide()
		l.ca.helpRect2.Hide()
		l.ca.helpLine.Hide()
		l.ca.helpArrow1.Hide()
		l.ca.helpArrow2.Hide()
	}

	for i := 0; i < 64; i++ {
		rect := l.ca.assistantRects[i]
		if rect == nil {
			continue
		}

		isActiveThreat := l.ca.assistantThreats != nil && l.ca.assistantThreats[chess.Square(i)]
		isKingCheck := l.ca.assistantKingCheck && chess.Square(i) == l.ca.assistantKingSq

		if l.ca.assistantActive.Load() && (isActiveThreat || isKingCheck) {
			pos := l.ca.sqPos(chess.Square(i))
			sz := fyne.NewSize(sqSize, sqSize)

			rect.Resize(sz)
			rect.Move(pos)

			if isKingCheck {
				rect.StrokeColor = color.NRGBA{R: 200, G: 0, B: 0, A: 255}
				rect.FillColor = color.NRGBA{R: 200, G: 0, B: 0, A: 60}
			} else {
				rect.StrokeColor = color.NRGBA{R: 255, G: 140, B: 0, A: 255}
				rect.FillColor = color.NRGBA{R: 255, G: 140, B: 0, A: 60}
			}
			rect.Show()
		} else {
			rect.Hide()
		}
	}
	for i := 0; i < 64; i++ {
		rect := l.ca.hintRects[i]
		if rect == nil {
			continue
		}

		isSafe := l.ca.safeHints != nil && l.ca.safeHints[chess.Square(i)]
		isRisky := l.ca.riskyHints != nil && l.ca.riskyHints[chess.Square(i)]

		if l.ca.assistantActive.Load() && (isSafe || isRisky) {
			pos := l.ca.sqPos(chess.Square(i))
			sz := fyne.NewSize(sqSize, sqSize)

			rect.Resize(sz)
			rect.Move(pos)

			if isRisky {
				rect.StrokeColor = color.NRGBA{R: 255, G: 0, B: 0, A: 255}
				rect.FillColor = color.NRGBA{R: 255, G: 0, B: 0, A: 60}
			} else {
				rect.StrokeColor = color.NRGBA{R: 0, G: 255, B: 0, A: 255}
				rect.FillColor = color.NRGBA{R: 0, G: 255, B: 0, A: 60}
			}
			rect.Show()
		} else {
			rect.Hide()
		}
	}
}

func (l *boardLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(320, 320)
}

// meatbag click to move

func (ca *ChessApp) handleSquareTapped(sq chess.Square) {
	if !ca.running.Load() {
		return
	}

	if ca.placePiece != chess.NoPiece {
		if ca.applyCheatPiece(sq, ca.placePiece) {
			ca.placePiece = chess.NoPiece
			ca.setStatus("Piece placed")
		} else {
			ca.setStatus("That square is taken - pick an empty one (Esc to cancel)")
		}
		return
	}

	ca.mu.Lock()
	pos := ca.game.Position()
	isWhiteTurn := pos.Turn() == chess.White
	ca.mu.Unlock()

	if (isWhiteTurn && !ca.lastWIsHuman) || (!isWhiteTurn && !ca.lastBIsHuman) {
		return
	}

	if ca.selectedSq == chess.NoSquare {
		ca.mu.Lock()
		p := ca.game.Position().Board().Piece(sq)
		turn := ca.game.Position().Turn()
		ca.mu.Unlock()

		if p != chess.NoPiece && p.Color() == turn {
			ca.selectedSq = sq
			ca.highlightSquare(sq)
			if ca.assistantActive.Load() {
				ca.showMoveHints(sq)
			}
		}
	} else {
		if ca.selectedSq == sq {
			ca.clearHighlight()
			ca.selectedSq = chess.NoSquare
			return
		}

		ca.mu.Lock()
		validMoves := ca.game.ValidMoves()
		ca.mu.Unlock()

		var promoMoves []*chess.Move
		var chosenMove *chess.Move
		for _, m := range validMoves {
			if m.S1() == ca.selectedSq && m.S2() == sq {
				if m.Promo() != chess.NoPieceType {
					promoMoves = append(promoMoves, m)
				} else {
					chosenMove = m
					break
				}
			}
		}

		if len(promoMoves) > 0 {
			ca.showPromotionPopup(promoMoves)
			ca.clearHighlight()
			ca.selectedSq = chess.NoSquare
			return
		}

		if chosenMove != nil {
			ca.clearHighlight()
			ca.selectedSq = chess.NoSquare
			ca.lastMoveWasDrag = false
			select {
			case ca.humanMoveCh <- chosenMove:
			default:
			}
		} else {
			ca.mu.Lock()
			p := ca.game.Position().Board().Piece(sq)
			turn := ca.game.Position().Turn()
			ca.mu.Unlock()

			if p != chess.NoPiece && p.Color() == turn {
				ca.clearHighlight()
				ca.selectedSq = sq
				ca.highlightSquare(sq)
				if ca.assistantActive.Load() {
					ca.showMoveHints(sq)
				}
			} else {
				ca.clearHighlight()
				ca.selectedSq = chess.NoSquare
			}
		}
	}
}

func (ca *ChessApp) handleSquareDragged(sq chess.Square, e *fyne.DragEvent) {
	if !ca.running.Load() {
		return
	}

	// If dragging just started
	if ca.draggedSq == chess.NoSquare {
		ca.mu.Lock()
		pos := ca.game.Position()
		isWhiteTurn := pos.Turn() == chess.White
		ca.mu.Unlock()

		if (isWhiteTurn && !ca.lastWIsHuman) || (!isWhiteTurn && !ca.lastBIsHuman) {
			return
		}

		ca.mu.Lock()
		p := ca.game.Position().Board().Piece(sq)
		turn := ca.game.Position().Turn()
		ca.mu.Unlock()

		if p != chess.NoPiece && p.Color() == turn {
			ca.draggedSq = sq
			ca.selectedSq = sq
			ca.highlightSquare(sq)
			if ca.assistantActive.Load() {
				ca.showMoveHints(sq)
			}

			img := ca.pieceImgs[sq]
			if img != nil && img.Resource != nil {
				ca.dragImg.Resource = img.Resource
				ca.dragImg.Resize(fyne.NewSize(ca.currentSqSize, ca.currentSqSize))
				ca.dragImg.Move(fyne.NewPos(e.AbsolutePosition.X-ca.boardAbsPos.X-ca.currentSqSize/2, e.AbsolutePosition.Y-ca.boardAbsPos.Y-ca.currentSqSize/2))
				ca.dragImg.Show()
				img.Hide()
				ca.dragImg.Refresh()
				img.Refresh()

				ca.dragStartOutline.Move(ca.sqPos(sq))
				ca.dragStartOutline.Resize(fyne.NewSize(ca.currentSqSize, ca.currentSqSize))
				ca.dragStartOutline.Show()
				ca.dragStartOutline.Refresh()
			}
		}
	}

	if ca.draggedSq != chess.NoSquare {
		ca.lastDragAbsPos = e.AbsolutePosition
		ca.dragImg.Move(fyne.NewPos(ca.lastDragAbsPos.X-ca.boardAbsPos.X-ca.currentSqSize/2, ca.lastDragAbsPos.Y-ca.boardAbsPos.Y-ca.currentSqSize/2))
		ca.dragImg.Refresh()

		targetSq := ca.sqAt(ca.lastDragAbsPos.X-ca.boardAbsPos.X, ca.lastDragAbsPos.Y-ca.boardAbsPos.Y)

		if targetSq != chess.NoSquare {
			ca.dragTargetOutline.Move(ca.sqPos(targetSq))
			ca.dragTargetOutline.Resize(fyne.NewSize(ca.currentSqSize, ca.currentSqSize))
			ca.dragTargetOutline.Show()
			ca.dragTargetOutline.Refresh()
		} else {
			ca.dragTargetOutline.Hide()
			ca.dragTargetOutline.Refresh()
		}
	}
}

func (ca *ChessApp) handleSquareDragEnd(sq chess.Square) {
	if ca.draggedSq == chess.NoSquare {
		return
	}

	ca.dragImg.Hide()
	ca.dragImg.Refresh()
	ca.dragStartOutline.Hide()
	ca.dragStartOutline.Refresh()
	ca.dragTargetOutline.Hide()
	ca.dragTargetOutline.Refresh()

	if img := ca.pieceImgs[ca.draggedSq]; img != nil {
		img.Show()
		img.Refresh()
	}

	targetSq := ca.sqAt(ca.lastDragAbsPos.X-ca.boardAbsPos.X, ca.lastDragAbsPos.Y-ca.boardAbsPos.Y)

	fromSq := ca.draggedSq
	ca.draggedSq = chess.NoSquare

	if targetSq == chess.NoSquare || targetSq == fromSq {
		ca.clearHighlight()
		ca.selectedSq = chess.NoSquare
		return
	}

	ca.mu.Lock()
	validMoves := ca.game.ValidMoves()
	ca.mu.Unlock()

	var promoMoves []*chess.Move
	var chosenMove *chess.Move
	for _, m := range validMoves {
		if m.S1() == fromSq && m.S2() == targetSq {
			if m.Promo() != chess.NoPieceType {
				promoMoves = append(promoMoves, m)
			} else {
				chosenMove = m
				break
			}
		}
	}

	if len(promoMoves) > 0 {
		ca.showPromotionPopup(promoMoves)
		ca.clearHighlight()
		ca.selectedSq = chess.NoSquare
		return
	}

	if chosenMove != nil {
		ca.clearHighlight()
		ca.selectedSq = chess.NoSquare
		ca.lastMoveWasDrag = true
		select {
		case ca.humanMoveCh <- chosenMove:
		default:
		}
	} else {
		ca.clearHighlight()
		ca.selectedSq = chess.NoSquare
	}
}

func (ca *ChessApp) highlightSquare(sq chess.Square) {
	ca.selectedSq = sq
	ca.recolorSquares()
}

func (ca *ChessApp) clearHighlight() {
	ca.selectedSq = chess.NoSquare
	ca.recolorSquares()
	ca.safeHints = nil
	ca.riskyHints = nil
	if ca.boardContainer != nil {
		ca.boardContainer.Refresh()
	}
}

// Cheats in case you suck at chess

func (ca *ChessApp) applyCheatPiece(sq chess.Square, p chess.Piece) bool {
	ca.mu.Lock()

	pos := ca.game.Position()
	sqMap := pos.Board().SquareMap()
	if sqMap[sq] != chess.NoPiece {
		ca.mu.Unlock()
		return false
	}

	sqMap[sq] = p
	newBoard := chess.NewBoard(sqMap)

	oldFen := pos.String()
	parts := strings.Fields(oldFen)
	if len(parts) >= 1 {
		parts[0] = newBoard.String()
	}
	// clear castling + en passant so the engine is not confused by the edited board
	if len(parts) >= 3 {
		parts[2] = "-"
	}
	if len(parts) >= 4 {
		parts[3] = "-"
	}
	newFen := strings.Join(parts, " ")

	fenFunc, err := chess.FEN(newFen)
	if err != nil {
		ca.mu.Unlock()
		return false
	}
	ca.history = append(ca.history, GameSnapshot{fen: oldFen})
	ca.game = chess.NewGame(fenFunc)
	ca.hasLastMove = false
	ca.mu.Unlock()
	ca.refreshBoard()
	return true
}

// terminal widget: compact auto-scrolling engine log
type terminalWidget struct {
	label    *widget.Label
	scroll   *container.Scroll
	panel    fyne.CanvasObject
	lines    []string
	maxLines int
	mu       sync.Mutex
	dirty    atomic.Bool
}

func newTerminalWidget() *terminalWidget {
	label := widget.NewLabel("")
	label.TextStyle = fyne.TextStyle{Monospace: true}
	label.Wrapping = fyne.TextWrapOff
	scroll := container.NewScroll(label)
	bg := canvas.NewRectangle(color.NRGBA{R: 12, G: 12, B: 12, A: 255})

	tw := &terminalWidget{
		label:    label,
		scroll:   scroll,
		panel:    container.NewStack(bg, scroll),
		maxLines: 200,
	}

	go func() {
		for {
			time.Sleep(100 * time.Millisecond)
			if tw.dirty.Swap(false) {
				tw.mu.Lock()
				text := strings.Join(tw.lines, "\n")
				tw.mu.Unlock()
				fyne.Do(func() {
					tw.label.SetText(text)
					tw.scroll.ScrollToBottom()
				})
			}
		}
	}()
	return tw
}

func (tw *terminalWidget) appendLine(line string) {
	const maxLen = 120
	if len(line) > maxLen {
		line = line[:maxLen-3] + "..."
	}
	tw.mu.Lock()
	tw.lines = append(tw.lines, line)
	if len(tw.lines) > tw.maxLines {
		tw.lines = tw.lines[len(tw.lines)-tw.maxLines:]
	}
	tw.mu.Unlock()
	tw.dirty.Store(true)
}

func (tw *terminalWidget) clear() {
	tw.mu.Lock()
	tw.lines = tw.lines[:0]
	tw.mu.Unlock()
	tw.dirty.Store(true)
}

// turn indicator logic

// main fuckery

func (ca *ChessApp) buildBoard() {
	ca.boardLayoutObj = &boardLayout{ca: ca}
	objs := make([]fyne.CanvasObject, 0, 129)

	for i := 0; i < 64; i++ {
		squareColor := ca.squareBase(chess.Square(i))

		sq := newBoardSquare(ca, chess.Square(i), squareColor)
		ca.bgSquares[i] = sq
		objs = append(objs, sq)
	}

	for i := 0; i < 64; i++ {
		img := canvas.NewImageFromResource(nil)
		img.FillMode = canvas.ImageFillContain
		img.Hide()
		ca.pieceImgs[i] = img
		objs = append(objs, img)
	}

	ca.flyImg = canvas.NewImageFromResource(nil)
	ca.flyImg.FillMode = canvas.ImageFillContain
	ca.flyImg.Hide()
	objs = append(objs, ca.flyImg)

	ca.dragImg = canvas.NewImageFromResource(nil)
	ca.dragImg.FillMode = canvas.ImageFillContain
	ca.dragImg.Hide()
	objs = append(objs, ca.dragImg)

	ca.dragStartOutline = canvas.NewRectangle(color.Transparent)
	ca.dragStartOutline.StrokeColor = color.NRGBA{R: 255, G: 255, B: 255, A: 200}
	ca.dragStartOutline.StrokeWidth = 3
	ca.dragStartOutline.Hide()
	objs = append(objs, ca.dragStartOutline)

	ca.dragTargetOutline = canvas.NewRectangle(color.Transparent)
	ca.dragTargetOutline.StrokeColor = color.NRGBA{R: 200, G: 200, B: 200, A: 150}
	ca.dragTargetOutline.StrokeWidth = 3
	ca.dragTargetOutline.Hide()
	objs = append(objs, ca.dragTargetOutline)

	ca.helpRect1 = canvas.NewRectangle(color.NRGBA{0, 0, 0, 0})
	ca.helpRect1.StrokeColor = color.NRGBA{R: 255, G: 0, B: 0, A: 200}
	ca.helpRect1.StrokeWidth = 3
	ca.helpRect1.Hide()
	objs = append(objs, ca.helpRect1)

	ca.helpRect2 = canvas.NewRectangle(color.NRGBA{0, 0, 0, 0})
	ca.helpRect2.StrokeColor = color.NRGBA{R: 255, G: 0, B: 0, A: 200}
	ca.helpRect2.StrokeWidth = 3
	ca.helpRect2.Hide()
	objs = append(objs, ca.helpRect2)

	ca.helpLine = canvas.NewLine(color.NRGBA{R: 255, G: 0, B: 0, A: 150})
	ca.helpLine.StrokeWidth = 3
	ca.helpLine.Hide()
	objs = append(objs, ca.helpLine)

	ca.helpArrow1 = canvas.NewLine(color.NRGBA{R: 255, G: 0, B: 0, A: 150})
	ca.helpArrow1.StrokeWidth = 3
	ca.helpArrow1.Hide()
	objs = append(objs, ca.helpArrow1)

	ca.helpArrow2 = canvas.NewLine(color.NRGBA{R: 255, G: 0, B: 0, A: 150})
	ca.helpArrow2.StrokeWidth = 3
	ca.helpArrow2.Hide()
	objs = append(objs, ca.helpArrow2)

	for i := 0; i < 64; i++ {
		ca.assistantRects[i] = canvas.NewRectangle(color.NRGBA{0, 0, 0, 0})
		ca.assistantRects[i].StrokeWidth = 3
		ca.assistantRects[i].Hide()
		objs = append(objs, ca.assistantRects[i])
	}
	for i := 0; i < 64; i++ {
		ca.hintRects[i] = canvas.NewRectangle(color.NRGBA{0, 0, 0, 0})
		ca.hintRects[i].StrokeWidth = 3
		ca.hintRects[i].Hide()
		objs = append(objs, ca.hintRects[i])
	}

	objs = append(objs, ca.newCoordTexts()...)

	innerContainer := container.New(ca.boardLayoutObj, objs...)
	ca.boardContainer = container.NewStack(newBoardWrapper(ca, innerContainer))
	ca.boardPlaceholder = container.NewMax(ca.boardContainer)
	ca.fsBoardStack = container.NewMax()
}

func main() {
	runtime.GOMAXPROCS(totalCores)

	a := app.NewWithID("io.github.c0mrrr.chesslab")
	a.Settings().SetTheme(newChessTheme())
	a.SetIcon(appIconResource)

	w := a.NewWindow("ChessLab")
	w.SetIcon(appIconResource)
	w.SetMaster()

	ca := &ChessApp{
		fyneApp:     a,
		window:      w,
		prefs:       a.Preferences(),
		game:        chess.NewGame(),
		stopCh:      make(chan struct{}),
		humanMoveCh: make(chan *chess.Move, 1),
		selectedSq:  chess.NoSquare,
		draggedSq:   chess.NoSquare,
		placePiece:  chess.NoPiece,
		lastWSkill:  3,
		lastBSkill:  3,
	}
	ca.animate.Store(a.Preferences().BoolWithFallback("anim", true))
	ca.assistantActive.Store(a.Preferences().Bool("assist"))

	w.SetContent(ca.buildUI())
	ca.refreshBoard()
	ca.refreshPlayerNames()
	ca.installShortcuts()
	w.SetCloseIntercept(func() {
		ca.stopGame()
		w.Close()
	})

	size := fyne.NewSize(1180, 780)
	w.Resize(size)
	w.CenterOnScreen()

	go func() {
		time.Sleep(300 * time.Millisecond)
		ca.showNewGameDialog()
	}()

	w.ShowAndRun()
}

func (ca *ChessApp) refreshBoard() {
	ca.mu.Lock()
	pos := ca.game.Position()
	ca.hasCheck = false
	if moves := ca.game.Moves(); len(moves) > 0 && moves[len(moves)-1].HasTag(chess.Check) {
		for sq, p := range pos.Board().SquareMap() {
			if p.Type() == chess.King && p.Color() == pos.Turn() {
				ca.hasCheck, ca.checkSq = true, sq
				break
			}
		}
	}
	ca.mu.Unlock()
	ca.recolorSquares()

	board := pos.Board()
	for sq := 0; sq < 64; sq++ {
		piece := board.Piece(chess.Square(sq))
		res := getPieceResource(piece)
		img := ca.pieceImgs[sq]

		img.Resource = res
		if res == nil {
			img.Hide()
		} else {
			img.Show()
		}
		img.Refresh()
	}

	ca.updateDeadPieces(board)
}

func (ca *ChessApp) updateDeadPieces(board *chess.Board) {
	whiteCounts := make(map[chess.PieceType]int)
	blackCounts := make(map[chess.PieceType]int)

	for sq := 0; sq < 64; sq++ {
		p := board.Piece(chess.Square(sq))
		if p != chess.NoPiece {
			if p.Color() == chess.White {
				whiteCounts[p.Type()]++
			} else {
				blackCounts[p.Type()]++
			}
		}
	}

	initial := map[chess.PieceType]int{
		chess.Queen: 1, chess.Rook: 2, chess.Bishop: 2, chess.Knight: 2, chess.Pawn: 8,
	}
	order := []chess.PieceType{chess.Queen, chess.Rook, chess.Bishop, chess.Knight, chess.Pawn}

	wIdx := 0
	for _, pType := range order {
		missing := initial[pType] - whiteCounts[pType]
		for i := 0; i < missing; i++ {
			if wIdx < 16 {
				ca.deadWhiteImgs[wIdx].Resource = getPieceResource(chess.NewPiece(pType, chess.White))
				ca.deadWhiteImgs[wIdx].Show()
				ca.deadWhiteImgs[wIdx].Refresh()
				wIdx++
			}
		}
	}
	for i := wIdx; i < 16; i++ {
		ca.deadWhiteImgs[i].Resource = nil
		ca.deadWhiteImgs[i].Hide()
		ca.deadWhiteImgs[i].Refresh()
	}

	bIdx := 0
	for _, pType := range order {
		missing := initial[pType] - blackCounts[pType]
		for i := 0; i < missing; i++ {
			if bIdx < 16 {
				ca.deadBlackImgs[bIdx].Resource = getPieceResource(chess.NewPiece(pType, chess.Black))
				ca.deadBlackImgs[bIdx].Show()
				ca.deadBlackImgs[bIdx].Refresh()
				bIdx++
			}
		}
	}
	for i := bIdx; i < 16; i++ {
		ca.deadBlackImgs[i].Resource = nil
		ca.deadBlackImgs[i].Hide()
		ca.deadBlackImgs[i].Refresh()
	}
}

func (ca *ChessApp) animateMove(fromSq, toSq chess.Square) {
	var movingResource fyne.Resource
	var targetPos fyne.Position

	fyne.DoAndWait(func() {
		img := ca.pieceImgs[fromSq]
		if img == nil || img.Resource == nil {
			return
		}
		movingResource = img.Resource

		// hide any captured piece at the target before animating
		if toSq != fromSq {
			if targetImg := ca.pieceImgs[toSq]; targetImg != nil && targetImg.Resource != nil {
				targetImg.Resource = nil
				targetImg.Hide()
				targetImg.Refresh()
			}
		}

		ca.flyImg.Resource = movingResource
		ca.flyImg.Resize(fyne.NewSize(ca.currentSqSize, ca.currentSqSize))
		ca.flyImg.Move(img.Position())
		ca.flyImg.Show()
		ca.flyImg.Refresh()

		img.Resource = nil
		img.Hide()
		img.Refresh()

		targetPos = ca.sqPos(toSq)
		anim := canvas.NewPositionAnimation(ca.flyImg.Position(), targetPos, 200*time.Millisecond, func(p fyne.Position) {
			ca.flyImg.Move(p)
			ca.flyImg.Refresh()
		})
		anim.Curve = fyne.AnimationLinear
		anim.Start()
	})
	if movingResource == nil {
		return
	}

	time.Sleep(210 * time.Millisecond)

	fyne.DoAndWait(func() {
		// set the destination piece before hiding the flying copy to avoid a flash
		if destImg := ca.pieceImgs[toSq]; destImg != nil {
			destImg.Resource = movingResource
			destImg.Move(targetPos)
			destImg.Show()
			destImg.Refresh()
		}
		ca.flyImg.Hide()
		ca.flyImg.Refresh()
	})
}

func (ca *ChessApp) playReverseAnimation(m *chess.Move, targetFen string) {
	fenFunc, err := chess.FEN(targetFen)
	if err != nil {
		return
	}
	oldBoard := chess.NewGame(fenFunc).Position().Board()
	movingPiece := oldBoard.Piece(m.S1())
	capturedPiece := oldBoard.Piece(m.S2())
	movingResource := getPieceResource(movingPiece)

	var fromPos, toPos fyne.Position
	fyne.DoAndWait(func() {
		fromPos = ca.sqPos(m.S1())
		toPos = ca.sqPos(m.S2())

		if img := ca.pieceImgs[m.S2()]; img != nil {
			img.Hide()
			img.Refresh()
		}
		if capturedPiece != chess.NoPiece && capturedPiece.Color() != movingPiece.Color() {
			ca.pieceImgs[m.S2()].Resource = getPieceResource(capturedPiece)
			ca.pieceImgs[m.S2()].Show()
			ca.pieceImgs[m.S2()].Refresh()
		}

		ca.flyImg.Resource = movingResource
		ca.flyImg.Resize(fyne.NewSize(ca.currentSqSize, ca.currentSqSize))
		ca.flyImg.Move(toPos)
		ca.flyImg.Show()
		ca.flyImg.Refresh()

		anim := canvas.NewPositionAnimation(toPos, fromPos, 200*time.Millisecond, func(p fyne.Position) {
			ca.flyImg.Move(p)
			ca.flyImg.Refresh()
		})
		anim.Curve = fyne.AnimationLinear
		anim.Start()
	})

	time.Sleep(210 * time.Millisecond)

	fyne.DoAndWait(func() {
		if srcImg := ca.pieceImgs[m.S1()]; srcImg != nil {
			srcImg.Resource = movingResource
			srcImg.Move(fromPos)
			srcImg.Show()
			srcImg.Refresh()
		}
		ca.flyImg.Hide()
		ca.flyImg.Refresh()
	})
}

func (ca *ChessApp) showPromotionPopup(promoMoves []*chess.Move) {
	var popup *widget.PopUp

	vbox := container.NewVBox(widget.NewLabelWithStyle("Promote Pawn", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}))

	for _, m := range promoMoves {
		move := m // capture
		var name string
		switch move.Promo() {
		case chess.Queen:
			name = "Queen"
		case chess.Rook:
			name = "Rook"
		case chess.Bishop:
			name = "Bishop"
		case chess.Knight:
			name = "Knight"
		default:
			name = "Piece"
		}

		btn := widget.NewButton(name, func() {
			popup.Hide()
			select {
			case ca.humanMoveCh <- move:
			default:
			}
		})
		vbox.Add(btn)
	}

	popup = widget.NewModalPopUp(container.NewPadded(vbox), ca.window.Canvas())
	popup.Show()
}

func (ca *ChessApp) showMoveHints(sq chess.Square) {
	ca.mu.Lock()

	validMoves := ca.game.ValidMoves()
	safeHints := make(map[chess.Square]bool)
	riskyHints := make(map[chess.Square]bool)

	for _, m := range validMoves {
		if m.S1() == sq {
			clone := ca.game.Clone()
			_ = clone.Move(m)

			oppMoves := clone.ValidMoves()
			isRisky := false
			for _, oppM := range oppMoves {
				if oppM.S2() == m.S2() && oppM.HasTag(chess.Capture) {
					isRisky = true
					break
				}
			}

			if isRisky {
				riskyHints[m.S2()] = true
			} else {
				safeHints[m.S2()] = true
			}
		}
	}

	ca.safeHints = safeHints
	ca.riskyHints = riskyHints
	ca.mu.Unlock()

	if ca.boardContainer != nil {
		ca.boardContainer.Refresh()
	}
}

func (ca *ChessApp) parseUCIMove(uciMove string) (*chess.Move, error) {
	validMoves := ca.game.ValidMoves()
	for _, m := range validMoves {
		if strings.EqualFold(m.String(), uciMove) {
			return m, nil
		}
	}
	return nil, fmt.Errorf("legal move not found '%s'", uciMove)
}

func (ca *ChessApp) showLoadingOverlay(text string) {
	if ca.loadingOverlayContainer != nil {
		ca.loadingOverlayContainer.Show()
		ca.loadingOverlayContainer.Refresh()
	}
}
func (ca *ChessApp) hideLoadingOverlay() {
	if ca.loadingOverlayContainer != nil {
		ca.loadingOverlayContainer.Hide()
		ca.loadingOverlayContainer.Refresh()
	}
}

// why's this code so long

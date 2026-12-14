package main

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/notnil/chess"
)

var levelNames = []string{"1 - Beginner", "2 - Casual", "3 - Club player", "4 - Strong", "5 - Master"}

func levelShort(level int) string {
	if level < 1 || level > len(levelNames) {
		level = 2
	}
	return strings.TrimSpace(strings.SplitN(levelNames[level-1], "-", 2)[1])
}

func levelFromName(name string) int {
	for i, n := range levelNames {
		if n == name {
			return i + 1
		}
	}
	return 2
}

// ---------- player cards ----------

type playerCard struct {
	bg   *canvas.Rectangle
	name *widget.Label
	turn *widget.Label
	obj  fyne.CanvasObject
}

var (
	cardIdle   = color.NRGBA{R: 50, G: 48, B: 44, A: 255}
	cardActive = color.NRGBA{R: 62, G: 84, B: 46, A: 255}
)

func (ca *ChessApp) newPlayerCard(white bool) *playerCard {
	c := &playerCard{bg: canvas.NewRectangle(cardIdle)}
	c.bg.CornerRadius = 8

	icon := canvas.NewImageFromResource(resourceKingBSvg)
	capturedByThis := ca.deadWhiteImgs[:]
	if white {
		icon.Resource = resourceKingWSvg
		capturedByThis = ca.deadBlackImgs[:]
	}
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(34, 34))

	c.name = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	c.turn = widget.NewLabel("")
	c.turn.TextStyle = fyne.TextStyle{Italic: true}

	grid := container.NewGridWrap(fyne.NewSize(22, 22))
	for i := range capturedByThis {
		img := canvas.NewImageFromResource(nil)
		img.FillMode = canvas.ImageFillContain
		img.SetMinSize(fyne.NewSize(22, 22))
		img.Hide()
		capturedByThis[i] = img
		grid.Add(img)
	}

	head := container.NewBorder(nil, nil, icon, c.turn, c.name)
	c.obj = container.NewStack(c.bg, container.NewPadded(container.NewVBox(head, grid)))
	return c
}

func (c *playerCard) setActive(active bool, text string) {
	if active {
		c.bg.FillColor = cardActive
	} else {
		c.bg.FillColor = cardIdle
	}
	c.bg.Refresh()
	c.turn.SetText(text)
}

func (ca *ChessApp) playerName(white bool) string {
	human, level := ca.lastWIsHuman, ca.lastWSkill
	if !white {
		human, level = ca.lastBIsHuman, ca.lastBSkill
	}
	if human {
		return "You"
	}
	return "Stockfish - " + levelShort(level)
}

func (ca *ChessApp) refreshPlayerNames() {
	if !ca.gameStarted {
		ca.whiteCard.name.SetText("White")
		ca.blackCard.name.SetText("Black")
		return
	}
	ca.whiteCard.name.SetText("White: " + ca.playerName(true))
	ca.blackCard.name.SetText("Black: " + ca.playerName(false))
}

func (ca *ChessApp) setTurnUI(isWhite bool) {
	waitText := func(white bool) string {
		human := ca.lastWIsHuman
		if !white {
			human = ca.lastBIsHuman
		}
		if human {
			return "your move"
		}
		return "thinking..."
	}
	ca.whiteCard.setActive(isWhite, map[bool]string{true: waitText(true)}[isWhite])
	ca.blackCard.setActive(!isWhite, map[bool]string{true: waitText(false)}[!isWhite])
}

func (ca *ChessApp) clearTurnUI() {
	ca.whiteCard.setActive(false, "")
	ca.blackCard.setActive(false, "")
}

// ---------- main layout ----------

func (ca *ChessApp) buildUI() fyne.CanvasObject {
	ca.buildBoard()

	ca.statusLabel = widget.NewLabel("Welcome to ChessLab")
	ca.moveLabel = widget.NewLabel("")
	ca.moveLabel.Alignment = fyne.TextAlignTrailing

	ca.warnLabel = canvas.NewText("", color.NRGBA{R: 20, G: 20, B: 0, A: 255})
	ca.warnLabel.TextStyle = fyne.TextStyle{Bold: true}
	ca.warnLabel.Alignment = fyne.TextAlignCenter
	warnBg := canvas.NewRectangle(color.NRGBA{R: 255, G: 214, B: 10, A: 230})
	warnBg.CornerRadius = 6
	ca.warnContainer = container.NewStack(warnBg, container.NewPadded(ca.warnLabel))
	ca.warnContainer.Hide()

	// toolbar
	ca.newGameBtn = widget.NewButtonWithIcon("New game", theme.ContentAddIcon(), func() { ca.newGameFlow() })
	ca.newGameBtn.Importance = widget.HighImportance
	ca.stopBtn = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), func() { go ca.stopGame() })
	ca.reverseBtn = widget.NewButtonWithIcon("Undo", theme.ContentUndoIcon(), func() { go ca.handleReverse() })
	ca.helpBtn = widget.NewButtonWithIcon("Hint", theme.VisibilityIcon(), func() { ca.showHelpVisualization() })
	ca.flipBtn = widget.NewButtonWithIcon("Flip", theme.ViewRefreshIcon(), func() { ca.setFlipped(!ca.boardFlipped) })
	ca.sandboxBtn = widget.NewButtonWithIcon("Sandbox", theme.SettingsIcon(), func() { ca.showSandboxMenu() })
	aboutBtn := widget.NewButtonWithIcon("", theme.InfoIcon(), func() { ca.showAbout() })
	aboutBtn.Importance = widget.LowImportance

	ca.assistantCheck = widget.NewCheck("Show threats", func(checked bool) {
		ca.assistantActive.Store(checked)
		ca.prefs.SetBool("assist", checked)
		if !checked && ca.warnContainer != nil {
			ca.warnLabel.Text = ""
			ca.warnContainer.Hide()
		}
		if ca.boardContainer != nil {
			ca.boardContainer.Refresh()
		}
	})
	ca.assistantCheck.SetChecked(ca.prefs.Bool("assist"))
	ca.autoHintCheck = widget.NewCheck("Auto-hint", func(checked bool) {
		ca.prefs.SetBool("autohint", checked)
		ca.setAutoHelp(checked)
	})
	ca.autoHintCheck.SetChecked(ca.prefs.Bool("autohint"))

	toolbar := container.NewHBox(
		ca.newGameBtn, ca.stopBtn,
		widget.NewSeparator(),
		ca.reverseBtn, ca.helpBtn, ca.flipBtn, ca.sandboxBtn,
		layout.NewSpacer(),
		ca.assistantCheck, ca.autoHintCheck, aboutBtn,
	)
	toolbarBg := canvas.NewRectangle(color.NRGBA{R: 30, G: 29, B: 27, A: 255})
	toolbarPanel := container.NewStack(toolbarBg, container.NewPadded(toolbar))

	// sidebar
	ca.whiteCard = ca.newPlayerCard(true)
	ca.blackCard = ca.newPlayerCard(false)

	ca.moveList = widget.NewLabel("")
	ca.moveList.TextStyle = fyne.TextStyle{Monospace: true}
	ca.moveList.Wrapping = fyne.TextWrapOff
	ca.moveScroll = container.NewVScroll(ca.moveList)

	ca.whiteLog = newTerminalWidget()
	ca.blackLog = newTerminalWidget()
	ca.copyLogBtn = widget.NewButtonWithIcon("Copy engine logs", theme.ContentCopyIcon(), func() { ca.copyLogs() })
	whiteTerminal := container.NewBorder(widget.NewLabelWithStyle("White engine", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}), nil, nil, nil, ca.whiteLog.panel)
	blackTerminal := container.NewBorder(widget.NewLabelWithStyle("Black engine", fyne.TextAlignCenter, fyne.TextStyle{Bold: true}), nil, nil, nil, ca.blackLog.panel)
	logs := container.NewBorder(nil, ca.copyLogBtn, nil, nil, container.NewGridWithRows(2, whiteTerminal, blackTerminal))

	tabs := container.NewAppTabs(
		container.NewTabItemWithIcon("Moves", theme.ListIcon(), ca.moveScroll),
		container.NewTabItemWithIcon("Engine logs", theme.ComputerIcon(), logs),
	)

	sidebar := container.NewBorder(ca.blackCard.obj, ca.whiteCard.obj, nil, nil, tabs)
	sidebarSized := container.New(&fixedWidth{width: 330}, sidebar)

	// status bar
	statusBg := canvas.NewRectangle(color.NRGBA{R: 30, G: 29, B: 27, A: 255})
	statusBar := container.NewStack(statusBg, container.NewBorder(nil, nil, ca.statusLabel, ca.moveLabel, container.NewCenter(ca.warnContainer)))

	// board with a little breathing room
	boardArea := container.NewPadded(ca.boardPlaceholder)

	ca.normalContent = container.NewBorder(toolbarPanel, statusBar, nil, container.NewPadded(sidebarSized), boardArea)

	bg := canvas.NewRectangle(color.NRGBA{R: 0, G: 0, B: 0, A: 160})
	label := widget.NewLabelWithStyle("Starting Stockfish...", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	progress := widget.NewProgressBarInfinite()
	ca.loadingOverlayContainer = container.NewStack(bg, container.NewCenter(container.NewVBox(label, progress)))
	ca.loadingOverlayContainer.Hide()

	ca.topmostOverlay = container.NewWithoutLayout()
	ca.rootStack = container.NewStack(ca.normalContent, ca.loadingOverlayContainer, ca.topmostOverlay)

	ca.updateToolbar()
	return ca.rootStack
}

type fixedWidth struct{ width float32 }

func (f *fixedWidth) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Resize(size)
		o.Move(fyne.NewPos(0, 0))
	}
}

func (f *fixedWidth) MinSize(objs []fyne.CanvasObject) fyne.Size {
	h := float32(0)
	for _, o := range objs {
		if m := o.MinSize(); m.Height > h {
			h = m.Height
		}
	}
	return fyne.NewSize(f.width, h)
}

// updateToolbar enables only the controls that make sense right now.
func (ca *ChessApp) updateToolbar() {
	running := ca.running.Load()
	human := ca.lastWIsHuman || ca.lastBIsHuman
	set := func(b *widget.Button, on bool) {
		if on {
			b.Enable()
		} else {
			b.Disable()
		}
	}
	set(ca.stopBtn, running)
	set(ca.reverseBtn, running && human)
	set(ca.helpBtn, running && human)
	set(ca.sandboxBtn, running && human)
}

func (ca *ChessApp) setFlipped(flipped bool) {
	ca.boardFlipped = flipped
	ca.recolorSquares()
	if ca.boardContainer != nil {
		ca.boardContainer.Refresh()
	}
}

func (ca *ChessApp) copyLogs() {
	var b strings.Builder
	b.WriteString("=== WHITE ENGINE LOG ===\n")
	ca.whiteLog.mu.Lock()
	for _, l := range ca.whiteLog.lines {
		b.WriteString(l + "\n")
	}
	ca.whiteLog.mu.Unlock()
	b.WriteString("\n=== BLACK ENGINE LOG ===\n")
	ca.blackLog.mu.Lock()
	for _, l := range ca.blackLog.lines {
		b.WriteString(l + "\n")
	}
	ca.blackLog.mu.Unlock()
	ca.window.Clipboard().SetContent(b.String())
	ca.setStatus("Engine logs copied to clipboard")
}

func (ca *ChessApp) setStatus(text string) {
	fyne.Do(func() { ca.statusLabel.SetText(text) })
}

func (ca *ChessApp) showError(title string, err error) {
	fyne.Do(func() { dialog.ShowError(fmt.Errorf("%s\n\n%v", title, err), ca.window) })
}

func (ca *ChessApp) showAbout() {
	text := widget.NewRichTextFromMarkdown("**ChessLab**\n\nA chess sandbox: play Stockfish, watch engines battle, or bend the rules.\n\n" +
		"Chess engine: **Stockfish 17.1** (GPLv3), bundled unmodified apart from build settings. " +
		"Source: https://github.com/official-stockfish/Stockfish\n\n" +
		"Piece artwork: Uray M. Janos, CC BY-SA.\n\n" +
		"**Shortcuts**\n\nCtrl+N new game  -  Ctrl+Z undo  -  F flip board  -  H hint  -  Esc cancel")
	text.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustom("About ChessLab", "Close", container.NewGridWrap(fyne.NewSize(420, 260), text), ca.window)
	d.Show()
}

// ---------- sandbox (cheats) ----------

func (ca *ChessApp) showSandboxMenu() {
	menu := fyne.NewMenu("",
		fyne.NewMenuItem("Add a piece...", func() { ca.showCheatMenu() }),
		fyne.NewMenuItem("Pass my turn", func() {
			select {
			case ca.humanMoveCh <- nil:
			default:
			}
		}),
	)
	pop := widget.NewPopUpMenu(menu, ca.window.Canvas())
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(ca.sandboxBtn)
	pop.ShowAtPosition(fyne.NewPos(pos.X, pos.Y+ca.sandboxBtn.Size().Height))
}

func (ca *ChessApp) showCheatMenu() {
	mine, theirs := chess.White, chess.Black
	if !ca.lastWIsHuman {
		mine, theirs = chess.Black, chess.White
	}
	types := []chess.PieceType{chess.Queen, chess.Rook, chess.Bishop, chess.Knight, chess.Pawn}

	var d dialog.Dialog
	row := func(c chess.Color) *fyne.Container {
		r := container.NewHBox()
		for _, t := range types {
			p := chess.NewPiece(t, c)
			img := canvas.NewImageFromResource(getPieceResource(p))
			img.FillMode = canvas.ImageFillContain
			img.SetMinSize(fyne.NewSize(44, 44))
			btn := widget.NewButton("", func() {
				ca.placePiece = p
				d.Hide()
				ca.setStatus("Click an empty square to place the piece (Esc to cancel)")
			})
			r.Add(container.NewStack(btn, container.NewPadded(img)))
		}
		return r
	}
	content := container.NewVBox(
		widget.NewLabel("Pick a piece, then click an empty square."),
		widget.NewLabelWithStyle("Your colour", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), row(mine),
		widget.NewLabelWithStyle("Opponent's colour", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}), row(theirs),
		widget.NewLabel("Tip: too many extra pieces can confuse the engine."),
	)
	d = dialog.NewCustom("Add a piece", "Cancel", content, ca.window)
	d.Show()
}

// ---------- move list ----------

func (ca *ChessApp) updateMoveList() {
	ca.mu.Lock()
	hist := make([]GameSnapshot, len(ca.history))
	copy(hist, ca.history)
	ca.mu.Unlock()

	var b strings.Builder
	open := false
	for _, h := range hist {
		if h.san == "" {
			continue
		}
		f := strings.Fields(h.fen)
		num, side := 1, "w"
		if len(f) >= 6 {
			num, _ = strconv.Atoi(f[5])
			side = f[1]
		}
		if side == "w" {
			if open {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "%3d.  %-9s", num, h.san)
			open = true
		} else {
			if !open {
				fmt.Fprintf(&b, "%3d.  %-9s", num, "...")
			}
			b.WriteString(h.san + "\n")
			open = false
		}
	}
	text := b.String()
	fyne.Do(func() {
		ca.moveList.SetText(text)
		ca.moveScroll.ScrollToBottom()
	})
}

// ---------- new game dialog ----------

func (ca *ChessApp) newGameFlow() {
	go ca.stopGame()
	ca.showNewGameDialog()
}

func (ca *ChessApp) showNewGameDialog() {
	p := ca.prefs

	sideSel := widget.NewRadioGroup([]string{"White", "Black", "Random"}, nil)
	sideSel.Horizontal = true
	sideSel.Required = true
	sideSel.SetSelected(orDefault(p.String("side"), "White"))

	oppLevel := widget.NewSelect(levelNames, nil)
	oppLevel.SetSelected(levelNames[clampLevel(p.IntWithFallback("lvl", 2))-1])

	whiteLevel := widget.NewSelect(levelNames, nil)
	whiteLevel.SetSelected(levelNames[clampLevel(p.IntWithFallback("wlvl", 3))-1])
	blackLevel := widget.NewSelect(levelNames, nil)
	blackLevel.SetSelected(levelNames[clampLevel(p.IntWithFallback("blvl", 3))-1])

	animCheck := widget.NewCheck("Animate moves", nil)
	animCheck.SetChecked(p.BoolWithFallback("anim", true))
	speedCheck := widget.NewCheck("Speed mode (no pauses between engine moves)", nil)
	speedCheck.SetChecked(p.Bool("speed"))
	loopCheck := widget.NewCheck("Start the next game automatically", nil)
	loopCheck.SetChecked(p.Bool("loop"))

	vsForm := widget.NewForm(
		widget.NewFormItem("You play", sideSel),
		widget.NewFormItem("Opponent", oppLevel),
	)
	eveForm := container.NewVBox(
		widget.NewForm(
			widget.NewFormItem("White engine", whiteLevel),
			widget.NewFormItem("Black engine", blackLevel),
		),
		speedCheck, loopCheck,
	)
	modeTabs := container.NewAppTabs(
		container.NewTabItem("Play against Stockfish", container.NewPadded(vsForm)),
		container.NewTabItem("Watch Stockfish vs Stockfish", container.NewPadded(eveForm)),
	)
	modeTabs.SelectIndex(p.Int("mode"))

	info := widget.NewLabel(fmt.Sprintf("Your PC has %d cores; each engine uses %d thread(s).", totalCores, threadsPerEngine))
	info.TextStyle = fyne.TextStyle{Italic: true}

	content := container.NewVBox(modeTabs, animCheck, widget.NewSeparator(), info)
	sized := container.New(&fixedWidth{width: 460}, content)

	d := dialog.NewCustomConfirm("New game", "Start", "Cancel", sized, func(ok bool) {
		if !ok {
			return
		}
		eve := modeTabs.SelectedIndex() == 1
		var wHuman, bHuman bool
		var wLvl, bLvl int
		if eve {
			wLvl, bLvl = levelFromName(whiteLevel.Selected), levelFromName(blackLevel.Selected)
			p.SetInt("mode", 1)
			p.SetInt("wlvl", wLvl)
			p.SetInt("blvl", bLvl)
			p.SetBool("speed", speedCheck.Checked)
			p.SetBool("loop", loopCheck.Checked)
		} else {
			side := sideSel.Selected
			p.SetString("side", side)
			if side == "Random" {
				if time.Now().UnixNano()%2 == 0 {
					side = "White"
				} else {
					side = "Black"
				}
			}
			wHuman, bHuman = side == "White", side == "Black"
			lvl := levelFromName(oppLevel.Selected)
			wLvl, bLvl = lvl, lvl
			p.SetInt("mode", 0)
			p.SetInt("lvl", lvl)
		}
		p.SetBool("anim", animCheck.Checked)

		ca.speedrun.Store(eve && speedCheck.Checked)
		ca.autoLoop.Store(eve && loopCheck.Checked)
		ca.animate.Store(animCheck.Checked)
		ca.lastWSkill, ca.lastBSkill = wLvl, bLvl
		ca.lastWIsHuman, ca.lastBIsHuman = wHuman, bHuman
		go ca.startGame(wLvl, bLvl, wHuman, bHuman)
	}, ca.window)
	d.Show()
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func clampLevel(l int) int {
	if l < 1 {
		return 1
	}
	if l > len(levelNames) {
		return len(levelNames)
	}
	return l
}

// ---------- game over ----------

func (ca *ChessApp) showGameOverDialog(title, detail string) {
	fyne.Do(func() {
		head := widget.NewLabelWithStyle(title, fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
		head.SizeName = ""
		body := container.NewVBox(head, widget.NewLabelWithStyle(detail, fyne.TextAlignCenter, fyne.TextStyle{}))
		d := dialog.NewCustomConfirm("Game over", "New game", "Close", container.NewGridWrap(fyne.NewSize(300, 80), body), func(newGame bool) {
			if newGame {
				ca.showNewGameDialog()
			}
		}, ca.window)
		d.Show()
	})
}

// ---------- keyboard ----------

func (ca *ChessApp) installShortcuts() {
	c := ca.window.Canvas()
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyN, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) { ca.newGameFlow() })
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyZ, Modifier: fyne.KeyModifierControl}, func(fyne.Shortcut) {
		if ca.reverseBtn.Disabled() {
			return
		}
		go ca.handleReverse()
	})
	c.SetOnTypedKey(func(e *fyne.KeyEvent) {
		switch e.Name {
		case fyne.KeyF:
			ca.setFlipped(!ca.boardFlipped)
		case fyne.KeyH:
			if !ca.helpBtn.Disabled() {
				ca.showHelpVisualization()
			}
		case fyne.KeyEscape:
			if ca.placePiece != chess.NoPiece {
				ca.placePiece = chess.NoPiece
				ca.setStatus("Cancelled")
			}
			ca.clearHighlight()
		}
	})
}

package main

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"github.com/notnil/chess"
)

// spawnEngines starts the engine processes needed for the current setup.
func (ca *ChessApp) spawnEngines() (w, b, a *StockfishEngine, err error) {
	defer func() {
		if err != nil {
			for _, e := range []*StockfishEngine{w, b, a} {
				if e != nil {
					e.Close()
				}
			}
			w, b, a = nil, nil, nil
		}
	}()

	if !ca.lastWIsHuman {
		d := ca.getDifficulty(ca.lastWSkill)
		w, err = NewEngine("stockfish", d.Skill, threadsPerEngine, d.Movetime, d.Depth, func(l string) { ca.whiteLog.appendLine(l) })
		if err != nil {
			return
		}
	} else {
		ca.whiteLog.appendLine("HUMAN PLAYER")
	}
	if !ca.lastBIsHuman {
		d := ca.getDifficulty(ca.lastBSkill)
		b, err = NewEngine("stockfish", d.Skill, threadsPerEngine, d.Movetime, d.Depth, func(l string) { ca.blackLog.appendLine(l) })
		if err != nil {
			return
		}
	} else {
		ca.blackLog.appendLine("HUMAN PLAYER")
	}
	if ca.lastWIsHuman || ca.lastBIsHuman {
		// the assistant is optional: a failure here must not stop the game
		if e, aerr := NewEngine("stockfish", 5, 2, 500, 15, func(string) {}); aerr == nil {
			a = e
		}
	}
	return
}

// beginSession spawns engines and starts the game loop. The caller has already
// set running=true and created a fresh stopCh.
func (ca *ChessApp) beginSession() {
	fyne.DoAndWait(func() { ca.loadingOverlayContainer.Show() })
	w, b, a, err := ca.spawnEngines()
	fyne.DoAndWait(func() { ca.loadingOverlayContainer.Hide() })

	if err != nil {
		ca.running.Store(false)
		fyne.Do(func() {
			ca.clearTurnUI()
			ca.statusLabel.SetText("Could not start the chess engine")
			ca.updateToolbar()
		})
		ca.showError("Stockfish could not be started.", err)
		return
	}

	ca.mu.Lock()
	ca.whiteEngine, ca.blackEngine, ca.assistantEngine = w, b, a
	ca.mu.Unlock()

	if a != nil {
		go ca.assistantLoop()
	}
	ca.ensureAutoHelp()
	ca.setStatus("Game in progress")
	fyne.Do(ca.updateToolbar)
	go ca.gameLoop()
}

func (ca *ChessApp) resetOverlays() {
	ca.helpActive = false
	ca.assistantThreats = nil
	ca.assistantKingCheck = false
	ca.safeHints = nil
	ca.riskyHints = nil
	ca.selectedSq = chess.NoSquare
	ca.placePiece = chess.NoPiece
	ca.hasLastMove = false
	if ca.warnContainer != nil {
		ca.warnContainer.Hide()
	}
}

func (ca *ChessApp) getDifficulty(level int) Difficulty {
	switch level {
	case 1:
		return Difficulty{Skill: 0, Movetime: 50, Depth: 1}
	case 2:
		return Difficulty{Skill: 5, Movetime: 100, Depth: 3}
	case 3:
		return Difficulty{Skill: 10, Movetime: 300, Depth: 5}
	case 4:
		return Difficulty{Skill: 15, Movetime: 800, Depth: 10}
	case 5:
		return Difficulty{Skill: 20, Movetime: 2000, Depth: 20}
	default:
		return Difficulty{Skill: 5, Movetime: 100, Depth: 3}
	}
}

type Difficulty struct {
	Skill    int
	Movetime int
	Depth    int
}

func (ca *ChessApp) startGame(whiteLevel, blackLevel int, wIsHuman, bIsHuman bool) {
	// let a previous game finish shutting down first
	for i := 0; i < 100 && ca.running.Load(); i++ {
		time.Sleep(30 * time.Millisecond)
	}

	ca.mu.Lock()
	if ca.running.Load() {
		ca.mu.Unlock()
		return
	}
	ca.game = chess.NewGame()
	ca.history = nil
	ca.stopCh = make(chan struct{})
	ca.lastWSkill, ca.lastBSkill = whiteLevel, blackLevel
	ca.lastWIsHuman, ca.lastBIsHuman = wIsHuman, bIsHuman
	ca.resetOverlays()
	ca.gameStarted = true
	ca.running.Store(true)
	ca.mu.Unlock()

	select {
	case <-ca.humanMoveCh:
	default:
	}
	ca.whiteLog.clear()
	ca.blackLog.clear()

	fyne.DoAndWait(func() {
		ca.setFlipped(bIsHuman && !wIsHuman)
		ca.refreshBoard()
		ca.refreshPlayerNames()
		ca.setTurnUI(true)
		ca.moveList.SetText("")
		ca.moveLabel.SetText("")
		ca.statusLabel.SetText("Starting Stockfish...")
		ca.updateToolbar()
	})

	ca.beginSession()
}

func (ca *ChessApp) stopGame() {
	ca.mu.Lock()
	if ca.running.Load() {
		select {
		case <-ca.stopCh:
		default:
			close(ca.stopCh)
		}
	}
	ca.mu.Unlock()
	for i := 0; i < 150 && ca.running.Load(); i++ {
		time.Sleep(30 * time.Millisecond)
	}
}

func (ca *ChessApp) handleReverse() {
	ca.mu.Lock()
	if !ca.running.Load() || len(ca.history) == 0 {
		ca.mu.Unlock()
		return
	}

	// pop snapshots until it is the human's turn again (undoes the engine reply too)
	var snaps []GameSnapshot
	for len(ca.history) > 0 {
		snap := ca.history[len(ca.history)-1]
		ca.history = ca.history[:len(ca.history)-1]
		snaps = append(snaps, snap)

		fenFunc, _ := chess.FEN(snap.fen)
		isWhiteTurn := chess.NewGame(fenFunc).Position().Turn() == chess.White
		if (isWhiteTurn && ca.lastWIsHuman) || (!isWhiteTurn && ca.lastBIsHuman) {
			break
		}
	}
	ca.mu.Unlock()

	ca.stopGame()

	ca.mu.Lock()
	ca.resetOverlays()
	ca.mu.Unlock()
	fyne.DoAndWait(func() {
		ca.clearHighlight()
		ca.boardContainer.Refresh()
	})

	for _, snap := range snaps {
		if snap.lastMove != nil && ca.animate.Load() {
			ca.playReverseAnimation(snap.lastMove, snap.fen)
		}
		ca.mu.Lock()
		fenFunc, _ := chess.FEN(snap.fen)
		ca.game = chess.NewGame(fenFunc)
		ca.mu.Unlock()
		fyne.DoAndWait(ca.refreshBoard)
	}
	ca.updateMoveList()

	ca.mu.Lock()
	if ca.running.Load() { // a new game started meanwhile
		ca.mu.Unlock()
		return
	}
	ca.stopCh = make(chan struct{})
	ca.running.Store(true)
	ca.mu.Unlock()

	ca.beginSession()
}

func (ca *ChessApp) gameLoop() {
	defer func() {
		ca.mu.Lock()
		for _, e := range []**StockfishEngine{&ca.whiteEngine, &ca.blackEngine, &ca.assistantEngine} {
			if *e != nil {
				(*e).Close()
				*e = nil
			}
		}
		ca.running.Store(false)
		ca.mu.Unlock()
		fyne.Do(func() {
			ca.clearTurnUI()
			ca.updateToolbar()
		})
	}()

	for {
		select {
		case <-ca.stopCh:
			ca.setStatus("Game stopped")
			return
		default:
		}

		ca.mu.Lock()
		game := ca.game
		ca.mu.Unlock()

		if game.Outcome() != chess.NoOutcome {
			ca.handleGameOver()
			return
		}

		pos := game.Position()
		fen := pos.String()
		isWhiteTurn := pos.Turn() == chess.White

		turnStr := "White"
		if !isWhiteTurn {
			turnStr = "Black"
		}
		moveNo := len(game.Moves())/2 + 1
		fyne.Do(func() {
			ca.setTurnUI(isWhiteTurn)
			ca.moveLabel.SetText(fmt.Sprintf("Move %d  -  %s to play", moveNo, turnStr))
		})

		var m *chess.Move

		if (isWhiteTurn && ca.lastWIsHuman) || (!isWhiteTurn && ca.lastBIsHuman) {
			ca.setStatus("Your move")
			select {
			case m = <-ca.humanMoveCh:
			case <-ca.stopCh:
				ca.setStatus("Game stopped")
				return
			}

			// the board may have been edited (sandbox) while we were waiting
			ca.mu.Lock()
			fen = ca.game.Position().String()
			ca.mu.Unlock()

			if m == nil { // pass
				parts := strings.Fields(fen)
				if len(parts) >= 2 {
					if parts[1] == "w" {
						parts[1] = "b"
					} else {
						parts[1] = "w"
					}
				}
				if len(parts) >= 4 {
					parts[3] = "-"
				}
				fenFunc, err := chess.FEN(strings.Join(parts, " "))
				if err == nil {
					ca.mu.Lock()
					ca.history = append(ca.history, GameSnapshot{fen: fen, san: "pass"})
					ca.game = chess.NewGame(fenFunc)
					ca.hasLastMove = false
					ca.mu.Unlock()
					fyne.DoAndWait(ca.refreshBoard)
					ca.updateMoveList()
				}
				continue
			}
		} else {
			ca.setStatus(map[bool]string{true: "White is thinking...", false: "Black is thinking..."}[isWhiteTurn])
			ca.mu.Lock()
			engine := ca.blackEngine
			if isWhiteTurn {
				engine = ca.whiteEngine
			}
			ca.mu.Unlock()

			moveStr, err := engine.GetBestMove(fen, ca.stopCh)
			if err != nil {
				if err.Error() == "cancelled" {
					ca.setStatus("Game stopped")
					return
				}
				ca.setStatus("The engine stopped unexpectedly")
				ca.showError("The chess engine stopped responding.", err)
				fyne.Do(ca.copyLogBtn.Show)
				return
			}

			m, err = ca.parseUCIMove(moveStr)
			if err != nil {
				ca.setStatus(fmt.Sprintf("Engine returned an unusable move (%s)", moveStr))
				return
			}
		}

		if ca.animate.Load() && !ca.lastMoveWasDrag {
			ca.animateMove(m.S1(), m.S2())
		}
		ca.lastMoveWasDrag = false

		ca.mu.Lock()
		ca.helpActive = false
		ca.assistantThreats = nil
		ca.assistantKingCheck = false
		san := chess.AlgebraicNotation{}.Encode(ca.game.Position(), m)
		ca.history = append(ca.history, GameSnapshot{fen: fen, lastMove: m, san: san})
		err := ca.game.Move(m)
		if err == nil {
			ca.hasLastMove, ca.lastFrom, ca.lastTo = true, m.S1(), m.S2()
		}
		ca.mu.Unlock()

		if err != nil {
			ca.setStatus(fmt.Sprintf("Illegal move: %v", err))
			return
		}
		fyne.DoAndWait(func() {
			ca.refreshBoard()
			ca.boardContainer.Refresh()
		})
		ca.updateMoveList()

		botMoved := (isWhiteTurn && !ca.lastWIsHuman) || (!isWhiteTurn && !ca.lastBIsHuman)
		if !ca.speedrun.Load() && botMoved {
			select {
			case <-time.After(time.Duration(150+rand.Intn(350)) * time.Millisecond):
			case <-ca.stopCh:
				ca.setStatus("Game stopped")
				return
			}
		}
	}
}

func (ca *ChessApp) handleGameOver() {
	ca.mu.Lock()
	outcome := ca.game.Outcome()
	method := ca.game.Method()
	totalMoves := len(ca.game.Moves())
	ca.mu.Unlock()

	var winner string
	switch outcome {
	case chess.WhiteWon:
		winner = "White wins"
	case chess.BlackWon:
		winner = "Black wins"
	default:
		winner = "Draw"
	}

	how := map[chess.Method]string{
		chess.Checkmate:            "by checkmate",
		chess.Stalemate:            "by stalemate",
		chess.InsufficientMaterial: "(insufficient material)",
		chess.ThreefoldRepetition:  "(threefold repetition)",
		chess.FiftyMoveRule:        "(fifty-move rule)",
	}[method]

	title := winner
	oneHuman := ca.lastWIsHuman != ca.lastBIsHuman
	if oneHuman && outcome != chess.Draw {
		humanWon := (outcome == chess.WhiteWon) == ca.lastWIsHuman
		if humanWon {
			title = "You win!"
		} else {
			title = "You lost"
		}
	}
	detail := strings.TrimSpace(fmt.Sprintf("%s %s", winner, how))
	ca.setStatus(detail)
	fyne.Do(func() { ca.moveLabel.SetText(fmt.Sprintf("Game ended after %d moves", totalMoves)) })

	if ca.autoLoop.Load() {
		ca.setStatus(detail + " - next game in 3s")
		go func() {
			select {
			case <-time.After(3 * time.Second):
				ca.startGame(ca.lastWSkill, ca.lastBSkill, ca.lastWIsHuman, ca.lastBIsHuman)
			case <-ca.stopCh:
			}
		}()
		return
	}
	dialogDetail := strings.TrimSpace(how)
	if dialogDetail == "" {
		dialogDetail = fmt.Sprintf("Game ended after %d moves", totalMoves)
	}
	ca.showGameOverDialog(title, strings.ToUpper(dialogDetail[:1])+dialogDetail[1:])
}

// ---------- hints ----------

func (ca *ChessApp) showHint(m *chess.Move) {
	ca.mu.Lock()
	ca.helpFromSq = m.S1()
	ca.helpToSq = m.S2()
	ca.helpActive = true
	ca.mu.Unlock()
	fyne.Do(ca.boardContainer.Refresh)
}

func (ca *ChessApp) hideHint() {
	ca.mu.Lock()
	was := ca.helpActive
	ca.helpActive = false
	ca.mu.Unlock()
	if was {
		fyne.Do(ca.boardContainer.Refresh)
	}
}

func (ca *ChessApp) showHelpVisualization() {
	if !ca.running.Load() || ca.helpBtn.Disabled() {
		return
	}
	ca.mu.Lock()
	fen := ca.game.Position().String()
	stopCh := ca.stopCh
	ca.mu.Unlock()
	ca.helpBtn.SetText("Thinking...")
	ca.helpBtn.Disable()

	go func() {
		defer fyne.Do(func() {
			ca.helpBtn.SetText("Hint")
			ca.updateToolbar()
		})

		eng, err := NewEngine("stockfish", 20, 4, 1500, 22, func(string) {})
		if err != nil {
			ca.setStatus("Hint unavailable: " + err.Error())
			return
		}
		defer eng.Close()

		moveStr, err := eng.GetBestMove(fen, stopCh)
		if err != nil || moveStr == "(none)" {
			return
		}
		m, perr := ca.parseUCIMove(moveStr)
		if perr != nil || m == nil {
			return
		}
		ca.showHint(m)
		go func() {
			time.Sleep(4 * time.Second)
			if !ca.autoHelpActive.Load() {
				ca.hideHint()
			}
		}()
	}()
}

func (ca *ChessApp) setAutoHelp(on bool) {
	ca.autoHelpActive.Store(on)
	if on {
		ca.ensureAutoHelp()
	} else {
		ca.hideHint()
	}
}

func (ca *ChessApp) ensureAutoHelp() {
	if !ca.autoHelpActive.Load() || !(ca.lastWIsHuman || ca.lastBIsHuman) || !ca.running.Load() {
		return
	}
	if ca.autoHelpRunning.CompareAndSwap(false, true) {
		go func() {
			defer ca.autoHelpRunning.Store(false)
			ca.autoHelpLoop()
		}()
	}
}

func (ca *ChessApp) autoHelpLoop() {
	helpEng, err := NewEngine("stockfish", 20, 4, 1000, 18, func(string) {})
	if err != nil {
		ca.setStatus("Auto-hint unavailable: " + err.Error())
		fyne.Do(func() { ca.autoHintCheck.SetChecked(false) })
		return
	}
	defer helpEng.Close()

	var lastFen string
	for ca.running.Load() && ca.autoHelpActive.Load() {
		ca.mu.Lock()
		isWhiteTurn := ca.game.Position().Turn() == chess.White
		humanTurn := (isWhiteTurn && ca.lastWIsHuman) || (!isWhiteTurn && ca.lastBIsHuman)
		fen := ca.game.Position().String()
		stopCh := ca.stopCh
		ca.mu.Unlock()

		if humanTurn {
			if fen != lastFen {
				moveStr, err := helpEng.GetBestMove(fen, stopCh)
				if err != nil {
					if err.Error() == "cancelled" {
						return
					}
					time.Sleep(500 * time.Millisecond)
					continue
				}
				if moveStr != "(none)" {
					if m, perr := ca.parseUCIMove(moveStr); perr == nil && m != nil {
						ca.showHint(m)
						lastFen = fen
					}
				}
			}
		} else {
			ca.hideHint()
			lastFen = "" // recompute as soon as it is the human's turn again
		}
		time.Sleep(400 * time.Millisecond)
	}
	ca.hideHint()
}

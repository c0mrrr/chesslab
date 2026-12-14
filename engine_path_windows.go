//go:build windows

package main

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"

	"golang.org/x/sys/cpu"
)

//go:embed engines/stockfish-avx2.exe
var engineAVX2 []byte

//go:embed engines/stockfish-sse41.exe
var engineSSE41 []byte

//go:embed engines/nn-1c0000000000.nnue
var netBig []byte

//go:embed engines/nn-37f18f62d772.nnue
var netSmall []byte

const engineVersion = "17.1"

var (
	enginePathOnce sync.Once
	enginePath     string
	enginePathErr  error
)

// stockfishBinary unpacks the bundled engine on first use and returns its path.
func stockfishBinary() (string, error) {
	enginePathOnce.Do(func() { enginePath, enginePathErr = extractEngine() })
	return enginePath, enginePathErr
}

func extractEngine() (string, error) {
	exe, variant := engineSSE41, "sse41"
	if cpu.X86.HasAVX2 && cpu.X86.HasBMI2 {
		exe, variant = engineAVX2, "avx2"
	}

	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "ChessLab", "engine-"+engineVersion)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("cannot create engine folder: %w", err)
	}

	// Stockfish looks for its network files next to the executable.
	if err := writeIfDifferent(filepath.Join(dir, "nn-1c0000000000.nnue"), netBig); err != nil {
		return "", err
	}
	if err := writeIfDifferent(filepath.Join(dir, "nn-37f18f62d772.nnue"), netSmall); err != nil {
		return "", err
	}
	target := filepath.Join(dir, "stockfish-"+variant+".exe")
	if err := writeIfDifferent(target, exe); err != nil {
		return "", err
	}
	return target, nil
}

// writeIfDifferent writes data unless a file of the same size already exists.
func writeIfDifferent(path string, data []byte) error {
	if st, err := os.Stat(path); err == nil && st.Size() == int64(len(data)) {
		return nil
	}
	tmp := fmt.Sprintf("%s.%d.part", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o755); err != nil {
		return fmt.Errorf("cannot write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		// another running instance may have just written it
		if st, serr := os.Stat(path); serr == nil && st.Size() == int64(len(data)) {
			return nil
		}
		return err
	}
	return nil
}

func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

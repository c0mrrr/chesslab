//go:build !windows

package main

import "os/exec"

func stockfishBinary() (string, error) {
	p, err := exec.LookPath("stockfish")
	if err != nil {
		return "", err
	}
	return p, nil
}

func hideConsole(cmd *exec.Cmd) {}

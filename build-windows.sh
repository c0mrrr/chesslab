#!/usr/bin/env bash
# Cross-compiles a single self-contained ChessLab.exe (Windows x64) from Linux.
# Needs: go, gcc-mingw-w64-x86-64 (apt install gcc-mingw-w64-x86-64).
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p dist
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
  go build -trimpath -ldflags "-H=windowsgui -s -w" -o dist/ChessLab.exe .
ls -lh dist/ChessLab.exe

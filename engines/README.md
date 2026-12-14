# Bundled engine (Windows build)

`ChessLab.exe` embeds these files and unpacks them to `%LOCALAPPDATA%\ChessLab\engine-17.1\` on first launch:

| File | What it is |
| :--- | :--- |
| `stockfish-avx2.exe` | Stockfish 17.1, built for CPUs with AVX2 + BMI2 (used when available) |
| `stockfish-sse41.exe` | Stockfish 17.1, built for older x86-64 CPUs (SSE4.1 + POPCNT fallback) |
| `nn-1c0000000000.nnue`, `nn-37f18f62d772.nnue` | The official Stockfish 17.1 evaluation networks |
| `COPYING-Stockfish.txt` | GNU GPL v3 |

Stockfish is free software under the GPLv3. Source: https://github.com/official-stockfish/Stockfish (tag `sf_17.1`).
The two executables are unmodified upstream source; the only build difference is `-DNNUE_EMBEDDING_OFF`, so the
network files are loaded from next to the executable instead of being compiled in (this lets both CPU variants share one copy).

## Rebuilding

```bash
git clone --branch sf_17.1 --depth 1 https://github.com/official-stockfish/Stockfish
cd Stockfish/src
cp /path/to/nn-1c0000000000.nnue /path/to/nn-37f18f62d772.nnue .   # from github.com/official-stockfish/networks
for arch in x86-64-avx2 x86-64-sse41-popcnt; do
  make clean
  make -j build ARCH=$arch COMP=mingw CXX=x86_64-w64-mingw32-g++-posix EXTRACXXFLAGS=-DNNUE_EMBEDDING_OFF
  x86_64-w64-mingw32-strip stockfish.exe
done   # copy each result to engines/stockfish-avx2.exe / engines/stockfish-sse41.exe
```

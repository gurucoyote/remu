#!/usr/bin/env bash
set -euo pipefail

ROOT="/root/esar"
SRC_DIR="$ROOT/tools/go/ptyshare"
BIN_DIR="$ROOT/tools/go/bin"
OUT="$BIN_DIR/ptyshare"

mkdir -p "$BIN_DIR"

cd "$SRC_DIR"
go build -o "$OUT" ./cmd/ptyshare

echo "built $OUT"

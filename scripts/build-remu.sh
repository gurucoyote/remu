#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC_DIR="$ROOT"
BIN_DIR="$ROOT/bin"
OUT="$BIN_DIR/remu"

mkdir -p "$BIN_DIR"

cd "$SRC_DIR"
go build -o "$OUT" ./cmd/remu

echo "built $OUT"

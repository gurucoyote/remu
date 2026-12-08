#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SRC_DIR="$ROOT"
BIN_DIR="$ROOT/bin"
OUT="$BIN_DIR/remu"
VERSION_VAR="github.com/gurucoyote/remu/internal/app.buildVersion"

mkdir -p "$BIN_DIR"

cd "$SRC_DIR"
# The tag is the version a human reads. Without a tag, git describe falls back
# to the commit, which is still better than "dev": a bug report can be matched
# to a tree.
VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
# The release workflow stamps the tag without its leading v; keep both halves of
# the project saying the same number.
VERSION="${VERSION#v}"
go build -ldflags "-X ${VERSION_VAR}=${VERSION}" -o "$OUT" ./cmd/remu

echo "built $OUT ($VERSION)"

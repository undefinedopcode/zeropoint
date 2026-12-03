#!/usr/bin/env bash
# Builds a program with the CEF engine (web/cef) and puts it in a folder
# with CEF's files beside it, where CEF looks for them.
#
#   scripts/cef.sh CEF_DIR OUT_DIR [PACKAGE]   (PACKAGE: ./cmd/webshot)
#
# CEF_DIR is an unpacked CEF "minimal" binary distribution for this
# platform (https://cef-builds.spotifycdn.com/index.html), with include/,
# Release/ and Resources/. CEF itself is never committed here.
set -euo pipefail
CEF=$(realpath "$1")
OUT=$(realpath -m "$2")
PKG=${3:-./cmd/webshot}
ROOT=$(cd "$(dirname "$0")/.." && pwd)

mkdir -p "$OUT"
for f in "$CEF"/Release/* "$CEF"/Resources/*; do
	ln -sfn "$f" "$OUT/$(basename "$f")"
done
cd "$ROOT"
CGO_CFLAGS="${CGO_CFLAGS:-} -I$CEF" \
	CGO_LDFLAGS="${CGO_LDFLAGS:-} -L$CEF/Release -Wl,-rpath,\$ORIGIN" \
	go build -tags cef -o "$OUT/$(basename "$PKG")" "$PKG"
echo "$OUT/$(basename "$PKG")"

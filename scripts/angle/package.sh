#!/bin/sh
# Packs a build.sh build as a release asset: OUT/angle-OS-ARCH.tar.gz,
# holding the two libraries and ANGLE's licence, and prints its SHA-256
# (for pin).
#
#   scripts/angle/package.sh WORKDIR CPU OS-ARCH OUT
#
# e.g. package.sh ~/angle x64 linux-amd64 dist
set -e
[ $# -eq 4 ] || { echo "usage: $0 WORKDIR CPU OS-ARCH OUT" >&2; exit 2; }
src=$1/angle
mkdir -p "$4"
out=$(cd "$4" && pwd)/angle-$3.tar.gz
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp "$src"/out/"$2"/libEGL_angle.* "$src"/out/"$2"/libGLESv2_angle.* "$stage"/
cp "$src/LICENSE" "$stage/LICENSE.angle"
# Only the libraries themselves (not ninja's .TOC files and the like).
find "$stage" -name '*.TOC' -delete
cd "$stage"
# Fixed times and owners, files in order: the same build packs the same.
TZ=UTC touch -t 200001010000 ./*
files=$(ls | LC_ALL=C sort)
if tar --version 2>/dev/null | grep -q GNU; then
	tar --owner=0 --group=0 --numeric-owner -cf - $files | gzip -9n > "$out"
else
	tar --uid 0 --gid 0 -cf - $files | gzip -9n > "$out"
fi
if command -v sha256sum >/dev/null; then
	sha256sum "$out"
else
	shasum -a 256 "$out"
fi

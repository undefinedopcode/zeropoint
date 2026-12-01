#!/usr/bin/env bash
# Builds libghostty-vt for zeropoint's ghostty package (the Terminal engine)
# and builds the demo with it, linked statically.
#
# libghostty-vt comes from a pinned Ghostty revision, the one the Go binding
# (go.mitchellh.com/libghostty in go.mod) pins, built with Zig 0.17.x (0.17.1
# or later) into .build/ghostty-<target>. A build there of the same revision
# (its REVISION file says which) is used as is, so Zig is needed only when the
# revision changes. A GHOSTTY_PREFIX you set is always used as is: point it at
# another project's build of the same revision to share it. The system
# libghostty-vt is never used: its headers rarely match the Go binding.
#
#   scripts/build.sh            build bin/zeropoint-demo with terminals (and on
#                               a Mac, bin/Zeropoint Demo.app)
#   scripts/build.sh env        print the environment for go build/test/vet
#   eval "$(scripts/build.sh env)"; go test -tags ghostty ./...
#
# An app depending on zeropoint runs it from the module cache, where the
# library is built in ~/.cache/zeropoint (or $ZEROPOINT_BUILD_DIR):
#
#   eval "$(bash "$(go list -m -f '{{.Dir}}' github.com/undefinedopcode/zeropoint)/scripts/build.sh" env)"
#   go build -tags ghostty .
#
# Adapted from atlantis's scripts/build.sh.
set -euo pipefail

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"
revision=74d1983f27eb004ef442c8353bd703eba19c93b6
archive_sha=6e4c62593405c7fa53096c3ccba39b140cfe6d615ee59f01a7e09737da211fcd
# Ghostty's own check: the same major and minor, and at least this patch.
zig_minor=0.17
zig_patch=1
# In the checkout; from the module cache (an app depending on zeropoint
# runs this from there, read-only), in the user's cache.
if [[ -w $root ]]; then
  build_dir=${ZEROPOINT_BUILD_DIR:-"$root/.build"}
else
  build_dir=${ZEROPOINT_BUILD_DIR:-"${XDG_CACHE_HOME:-$HOME/.cache}/zeropoint"}
fi
target=$(go env GOOS)-$(go env GOARCH)
case "$target" in
  linux-amd64) zig_target=x86_64-linux-gnu ;;
  linux-arm64) zig_target=aarch64-linux-gnu ;;
  darwin-arm64) zig_target=aarch64-macos ;;
  darwin-amd64) zig_target=x86_64-macos ;;
  windows-amd64) zig_target=x86_64-windows-gnu ;;
  *) echo "Unsupported target: $target" >&2; exit 1 ;;
esac
# Zig names the static library for the target's toolchain.
lib_name=libghostty-vt.a
exe=zeropoint-demo
if [[ $target == windows-* ]]; then
  lib_name=ghostty-vt-static.lib
  exe=zeropoint-demo.exe
fi
mkdir -p "$build_dir"
if [[ -n ${GHOSTTY_PREFIX:-} ]]; then
  need_build=$([[ -f "$GHOSTTY_PREFIX/lib/$lib_name" ]] && echo no || echo yes)
else
  export GHOSTTY_PREFIX="$build_dir/ghostty-$target"
  # A build of another revision (or one from before REVISION was written)
  # doesn't match go.mod's binding: start again.
  if [[ -f "$GHOSTTY_PREFIX/lib/$lib_name" && $(cat "$GHOSTTY_PREFIX/REVISION" 2>/dev/null) == "$revision" ]]; then
    need_build=no
  else
    need_build=yes
    rm -rf "$GHOSTTY_PREFIX"
  fi
fi

if [[ $need_build == yes ]]; then
  zig=${ZIG:-zig}
  if [[ "$zig" != /* ]]; then zig=$(command -v "$zig"); fi
  zig_version=$("$zig" version)
  if [[ ${zig_version%.*} != "$zig_minor" || ! ${zig_version##*.} =~ ^[0-9]+$ || ${zig_version##*.} -lt $zig_patch ]]; then
    echo "Ghostty $revision needs Zig $zig_minor.$zig_patch or a later $zig_minor.x to build libghostty-vt (found $zig_version). Set ZIG to it." >&2
    exit 1
  fi
  archive="$build_dir/ghostty-$revision.tar.gz"
  if [[ ! -f "$archive" ]]; then
    curl --fail --location --retry 3 "https://codeload.github.com/ghostty-org/ghostty/tar.gz/$revision" -o "$archive.part"
    mv "$archive.part" "$archive"
  fi
  if command -v sha256sum >/dev/null; then sum=$(sha256sum "$archive"); else sum=$(shasum -a 256 "$archive"); fi
  if [[ "${sum%% *}" != "$archive_sha" ]]; then
    echo "Ghostty archive checksum mismatch: $archive" >&2
    exit 1
  fi
  source_dir="$build_dir/ghostty-$revision"
  [[ -d "$source_dir" ]] || tar -xzf "$archive" -C "$build_dir"
  (cd "$source_dir" && "$zig" build -Demit-lib-vt=true -Demit-xcframework=false \
    -Doptimize=ReleaseFast -Dtarget="$zig_target" --prefix "$GHOSTTY_PREFIX" \
    --cache-dir "$build_dir/zig-cache-$target" -j"${JOBS:-4}")
  echo "$revision" > "$GHOSTTY_PREFIX/REVISION"
fi

# The Go binding asks pkg-config for libghostty-vt-static; answer with the
# pinned static library. Every other package (on Linux: Wayland, EGL,
# xkbcommon, FreeType, fontconfig) goes to the real pkg-config; macOS
# needs no other (zeropoint uses only the system's frameworks there).
real_pkg_config=${ZEROPOINT_PKG_CONFIG:-$(command -v pkg-config || command -v pkgconf || true)}
if [[ -z $real_pkg_config && $target != darwin-* ]]; then
  echo "pkg-config is needed (for Wayland, EGL, xkbcommon, freetype2 and fontconfig)" >&2
  exit 1
fi
export PKG_CONFIG="$build_dir/pkg-config-ghostty"
cat > "$PKG_CONFIG" <<'SH'
#!/bin/sh
ghostty=no
for arg in "$@"; do
  case "$arg" in libghostty-vt*) ghostty=yes ;; esac
done
if [ "$ghostty" = no ]; then
  exec "${ZEROPOINT_PKG_CONFIG:?}" "$@"
fi
for arg in "$@"; do
  case "$arg" in
    --cflags) printf '%s\n' "-I${GHOSTTY_PREFIX:?}/include"; exit 0 ;;
    --libs) printf '%s\n' "${GHOSTTY_PREFIX:?}/lib/${GHOSTTY_LIB:?}"; exit 0 ;;
    --modversion) echo 0.1.0-dev; exit 0 ;;
  esac
done
exit 0
SH
chmod +x "$PKG_CONFIG"
export CGO_ENABLED=1 GHOSTTY_LIB="$lib_name" ZEROPOINT_PKG_CONFIG="$real_pkg_config"
# Windows from elsewhere: Zig's C compiler for the target (cgo needs one).
if [[ $target == windows-* && $(uname -s) != MINGW* && $(uname -s) != MSYS* && -z ${CC:-} ]]; then
  zig=${ZIG:-zig}
  export CC="$zig cc -target $zig_target"
fi

if [[ ${1:-} == env ]]; then
  printf 'export GHOSTTY_PREFIX=%q GHOSTTY_LIB=%q PKG_CONFIG=%q ZEROPOINT_PKG_CONFIG=%q CGO_ENABLED=1\n' "$GHOSTTY_PREFIX" "$lib_name" "$PKG_CONFIG" "$real_pkg_config"
  [[ -n ${CC:-} ]] && printf 'export CC=%q\n' "$CC"
  exit 0
fi
mkdir -p "$root/bin"
go build -tags ghostty -trimpath -o "$root/bin/$exe" ./cmd/zeropoint-demo
echo "$root/bin/$exe"
# On a Mac, an app bundle as well: open "bin/Zeropoint Demo.app".
if [[ $target == darwin-* && $(uname -s) == Darwin ]]; then
  go run ./cmd/zeropoint-bundle -name "Zeropoint Demo" -id dev.zeropoint.demo \
    -icon cmd/zeropoint-demo/icon.png "$root/bin/$exe"
fi

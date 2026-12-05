#!/bin/sh
# Fetches the pinned ANGLE build (pin) for this system from the
# release, checks its SHA-256, and unpacks it into DIR (by default the
# cache directory web/internal/angle looks in:
# ~/.cache/zeropoint/angle/REVISION, or ~/Library/Caches/… on macOS).
# Prints the directory.
#
#   scripts/angle/fetch.sh [DIR]
set -e
here=$(cd "$(dirname "$0")" && pwd)
. "$here/pin"
case $(uname -s) in
Linux) os=linux cache=${XDG_CACHE_HOME:-$HOME/.cache} ;;
Darwin) os=darwin cache=$HOME/Library/Caches ;;
*) echo "$0: no ANGLE build for $(uname -s)" >&2; exit 1 ;;
esac
case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) echo "$0: no ANGLE build for $(uname -m)" >&2; exit 1 ;;
esac
want=$(eval echo "\$sha256_${os}_$arch")
[ -n "$want" ] || { echo "$0: no ANGLE build for $os-$arch in $release" >&2; exit 1; }
dir=${1:-$cache/zeropoint/angle/$revision}
if [ -f "$dir/.sha256" ] && [ "$(cat "$dir/.sha256")" = "$want" ]; then
	echo "$dir"
	exit 0
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL -o "$tmp/a.tar.gz" "https://github.com/undefinedopcode/zeropoint/releases/download/$release/angle-$os-$arch.tar.gz"
if command -v sha256sum >/dev/null; then
	got=$(sha256sum "$tmp/a.tar.gz" | cut -d' ' -f1)
else
	got=$(shasum -a 256 "$tmp/a.tar.gz" | cut -d' ' -f1)
fi
[ "$got" = "$want" ] || { echo "$0: angle-$os-$arch.tar.gz: SHA-256 $got, want $want" >&2; exit 1; }
mkdir -p "$dir"
tar -xzf "$tmp/a.tar.gz" -C "$dir"
echo "$want" > "$dir/.sha256"
echo "$dir"

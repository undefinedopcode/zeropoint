#!/bin/sh
# Builds ANGLE's libEGL_angle and libGLESv2_angle for WebGL
# (docs/canvas-design.md), at the pinned revision (pin), reproducibly:
# two builds give the same bytes.
#
#   scripts/angle/build.sh WORKDIR [CPU]
#
# On Linux it builds for x64 (over Vulkan and GLES); on macOS for CPU
# (arm64, the default, or x64; over Metal and desktop GL). WORKDIR holds
# the checkout (about 17 GB with the toolchain it pins; not /tmp). The
# libraries end up in WORKDIR/angle/out/CPU. Fetching needs the network;
# building takes a couple of minutes on 16 cores.
set -e
here=$(cd "$(dirname "$0")" && pwd)
. "$here/pin"
[ -n "$1" ] || { echo "usage: $0 WORKDIR [CPU]" >&2; exit 2; }
case $(uname -s) in
Linux)
	host=linux64 cpu=${2:-x64} ext=so
	platform='
  angle_enable_vulkan=true
  angle_use_x11=false
  angle_use_wayland=false'
	;;
Darwin)
	host=mac cpu=${2:-arm64} ext=dylib
	platform='
  angle_enable_metal=true
  angle_enable_vulkan=false'
	;;
*)
	echo "$0: no ANGLE build for $(uname -s)" >&2
	exit 1
	;;
esac
mkdir -p "$1"
cd "$1"
if [ ! -d angle ]; then
	git clone https://chromium.googlesource.com/angle/angle
fi
cd angle
if [ "$(git rev-parse HEAD)" != "$revision" ] || [ ! -d third_party/depot_tools ]; then
	git fetch origin
	git checkout -q "$revision"
	python3 scripts/bootstrap.py
	# gclient comes with the checkout once bootstrapped.
	PATH="$PWD/third_party/depot_tools:$PATH" DEPOT_TOOLS_UPDATE=0 DEPOT_TOOLS_METRICS=0 \
		gclient sync --no-history --shallow -j 8
fi
# The gn, ninja and clang the checkout pins (not depot_tools' wrappers).
buildtools/$host/gn gen "out/$cpu" --args="
  target_cpu=\"$cpu\"
  is_debug=false
  is_component_build=false
  symbol_level=0
  angle_libs_suffix=\"_angle\"
  angle_enable_gl=true
  angle_enable_swiftshader=false
  angle_enable_null=false
  angle_build_tests=false
  angle_has_frame_capture=false
  build_angle_deqp_tests=false
$platform
"
third_party/ninja/ninja -C "out/$cpu" libEGL libGLESv2
cd "out/$cpu"
if command -v sha256sum >/dev/null; then
	sha256sum libEGL_angle.$ext libGLESv2_angle.$ext
else
	shasum -a 256 libEGL_angle.$ext libGLESv2_angle.$ext
fi

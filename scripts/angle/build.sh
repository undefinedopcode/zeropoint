#!/bin/sh
# Builds ANGLE's libEGL_angle.so and libGLESv2_angle.so for Linux, for
# WebGL (docs/canvas-design.md), at the pinned revision, reproducibly:
# two builds give the same bytes.
#
#   scripts/angle/build.sh WORKDIR
#
# WORKDIR holds the checkout (about 17 GB with the toolchain it pins;
# not /tmp). The libraries end up in WORKDIR/angle/out/Release. Fetching
# needs the network; building takes a couple of minutes on 16 cores.
set -e
REVISION=63ca6dbc76b6aa53f74bec8d8b522dcdc966f7c8
[ -n "$1" ] || { echo "usage: $0 WORKDIR" >&2; exit 2; }
mkdir -p "$1"
cd "$1"
if [ ! -d angle ]; then
	git clone https://chromium.googlesource.com/angle/angle
fi
cd angle
if [ "$(git rev-parse HEAD)" != "$REVISION" ] || [ ! -d third_party/depot_tools ]; then
	git fetch origin
	git checkout -q "$REVISION"
	python3 scripts/bootstrap.py
	# gclient comes with the checkout once bootstrapped.
	PATH="$PWD/third_party/depot_tools:$PATH" DEPOT_TOOLS_UPDATE=0 DEPOT_TOOLS_METRICS=0 \
		gclient sync --no-history --shallow -j 8
fi
# The gn, ninja and clang the checkout pins (not depot_tools' wrappers).
buildtools/linux64/gn gen out/Release --args='
  is_debug=false
  is_component_build=false
  symbol_level=0
  angle_libs_suffix="_angle"
  angle_enable_gl=true
  angle_enable_vulkan=true
  angle_enable_swiftshader=false
  angle_enable_null=false
  angle_build_tests=false
  angle_has_frame_capture=false
  angle_use_x11=false
  angle_use_wayland=false
  build_angle_deqp_tests=false
'
third_party/ninja/ninja -C out/Release libEGL libGLESv2
sha256sum out/Release/libEGL_angle.so out/Release/libGLESv2_angle.so

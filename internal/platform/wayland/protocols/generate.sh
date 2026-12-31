#!/bin/sh
# Regenerates the C protocol glue (proto_*.c / proto_*.h) in the parent directory.
set -e
cd "$(dirname "$0")"
for p in xdg-shell xdg-decoration-unstable-v1 fractional-scale-v1 viewporter cursor-shape-v1 tablet-unstable-v2 primary-selection-unstable-v1 text-input-unstable-v3 xdg-activation-v1 appmenu ext-background-effect-v1 xdg-output-unstable-v1 pointer-constraints-unstable-v1 relative-pointer-unstable-v1 idle-inhibit-unstable-v1 xdg-session-management-v1; do
	wayland-scanner client-header "$p.xml" "../proto_$p.h"
	wayland-scanner private-code "$p.xml" "../proto_$p.c"
done

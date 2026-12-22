#!/usr/bin/env bash
# hidden.sh cmd...: run cmd on a private virtual display (a kwin_wayland
# of its own), so the windows it opens don't show on the desktop. Without
# kwin_wayland it just runs cmd.
set -u
if ! command -v kwin_wayland >/dev/null || ! command -v dbus-run-session >/dev/null; then exec "$@"; fi
D=$(mktemp -d /tmp/zp-hidden.XXXXXX)
# A bus that starts no services: the desktop's own (portals) would start
# in the real session, and stay.
cat >"$D/bus.conf" <<'XML'
<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:tmpdir=/tmp</listen><auth>EXTERNAL</auth>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>
XML
export XDG_RUNTIME_DIR=$D
unset DISPLAY WAYLAND_DISPLAY
setsid dbus-run-session --config-file "$D/bus.conf" -- bash -c '
	kwin_wayland --virtual --no-lockscreen --no-global-shortcuts --no-kactivities --width 1600 --height 1200 --socket zp-hidden >"$XDG_RUNTIME_DIR/kwin.log" 2>&1 &
	k=$!
	trap "kill $k 2>/dev/null; wait $k 2>/dev/null; exit" TERM
	echo "$DBUS_SESSION_BUS_ADDRESS" >"$XDG_RUNTIME_DIR/bus"
	wait $k' &
G=$!
trap 'kill -- -$G 2>/dev/null; wait $G 2>/dev/null; rm -rf "$D"' EXIT
for _ in $(seq 100); do [ -S "$D/zp-hidden" ] && break; sleep 0.1; done
if [ ! -S "$D/zp-hidden" ]; then
	echo "hidden.sh: the display didn't start:" >&2
	tail -5 "$D/kwin.log" >&2
	exit 1
fi
DBUS_SESSION_BUS_ADDRESS=$(cat "$D/bus") WAYLAND_DISPLAY=zp-hidden "$@"

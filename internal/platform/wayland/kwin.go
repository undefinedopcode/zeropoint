//go:build linux

package wayland

// #include "gp.h"
import "C"

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// KWin before 6.8.5 takes a blur region from the window geometry's
// corner, not the surface's (its bug 529559, fixed by 66623b13a4 on
// Plasma/6.8 and 8bd4598834 on master): there, glass moves by the
// geometry's offset to suit. ZP_GLASS_FROM_FRAME=1 or 0 says so instead
// of asking.
//
// Once old KWins are rare, this can go.

// glassFromFrame reports whether the compositor takes the blur region
// from the window geometry's corner; it's decided the first time it's
// asked (as a window first has glass).
func (d *Display) glassFromFrame() bool {
	if !d.fromFrameKnown {
		d.fromFrameKnown = true
		d.fromFrame = decideFromFrame(os.Getenv("ZP_GLASS_FROM_FRAME"), C.gp_is_kwin(d.d) != 0, kwinInfo)
	}
	return d.fromFrame
}

// decideFromFrame is glassFromFrame's answer, given the environment
// variable, whether the compositor is KWin, and how to ask KWin for its
// support information.
func decideFromFrame(env string, kwin bool, info func() (string, error)) bool {
	switch env {
	case "1":
		return true
	case "0":
		return false
	}
	if !kwin {
		return false
	}
	s, err := info()
	if err != nil {
		return false // (can't tell: as fixed)
	}
	return kwinBlurFromFrame(s)
}

// kwinBlurFromFrame reports whether the KWin whose support information
// this is has the bug: a version before 6.8.5, or a 6.8 development one
// (6.8.80 and on, what became 6.9) is fixed.
func kwinBlurFromFrame(info string) bool {
	const key = "KWin version:"
	i := strings.Index(info, key)
	if i < 0 {
		return false
	}
	v := strings.Fields(info[i+len(key):])
	if len(v) == 0 {
		return false
	}
	var n [3]int
	parts := strings.Split(v[0], ".")
	for j := range min(3, len(parts)) {
		p := parts[j]
		// (its leading digits: "5" of "5-rc")
		if k := strings.IndexFunc(p, func(r rune) bool { return r < '0' || r > '9' }); k >= 0 {
			p = p[:k]
		}
		x, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		n[j] = x
	}
	switch {
	case n[0] != 6:
		return n[0] < 6
	case n[1] != 8:
		return n[1] < 8
	default:
		return n[2] < 5
	}
}

// kwinInfo is KWin's support information, which says its version: the
// running KWin's, whatever's installed.
func kwinInfo() (string, error) {
	conn, err := dbus.SessionBusPrivate()
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if err := conn.Auth(nil); err != nil {
		return "", err
	}
	if err := conn.Hello(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var s string
	err = conn.Object("org.kde.KWin", "/KWin").CallWithContext(ctx, "org.kde.KWin.supportInformation", 0).Store(&s)
	return s, err
}

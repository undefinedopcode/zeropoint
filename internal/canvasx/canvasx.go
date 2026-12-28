// Package canvasx lets the module's own packages (the web engine) draw
// through a zp.Painter with what its public methods don't offer: shaped
// glyph runs.
package canvasx

import (
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Target is where a Painter draws: its list and text system, the origin
// of its content box in physical pixels, its scale and opacity.
type Target struct {
	List    *render.List
	Text    *text.System
	X, Y    float32
	Scale   float32
	Opacity float32
}

// Of is the Target of a *zp.Painter (set by package zeropoint).
var Of func(p any) Target

// Source is a *zp.ImageData's pixels (nil if it has none yet).
var Source func(img any) *render.ImageSource

// NewPainter is a *zp.Painter drawing into l, w by h logical pixels at
// scale physical ones each, with its origin at l's (0, 0): for drawing
// apart from a window's frame (a web page recorded on its own thread),
// and putting the list in later (render.List.Append). Set by package
// zeropoint.
var NewPainter func(l *render.List, ts *text.System, w, h, scale float32, now time.Time, reduced bool) any

// Zoomed runs f with p drawing z times larger: its scale times z, its
// size over z (a zoomed iframe's page, drawn in its own CSS px). Set by
// package zeropoint.
var Zoomed func(p any, z float32, f func(p any))

// Rescale has p draw at another scale from another origin (its Target's X
// and Y), its size in logical pixels as it was. Set by package zeropoint.
var Rescale func(p any, x, y, scale float32)

// Animated says whether a painter from NewPainter was asked for another
// frame (Painter.Animate).
var Animated func(p any) bool

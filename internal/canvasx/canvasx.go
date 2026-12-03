// Package canvasx lets the module's own packages (the web engine) draw
// through a zp.Painter with what its public methods don't offer: shaped
// glyph runs.
package canvasx

import (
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

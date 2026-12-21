package web

import (
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// A page's picture is recorded into a list of its own, then put into
// the window's frame (render.List.Append): drawn apart from the window,
// it can be drawn on another thread, and the window paint the last one
// recorded while the page is busy (docs/page-thread-design.md).

// pageFrame is a recorded picture of the page: what it drew, in the
// view's physical pixels from its top left.
type pageFrame struct {
	list render.List
	// animate: something on it moves, and wants the next frame.
	animate bool
	// atlas is the glyph atlas's generation the glyphs were placed in:
	// if the atlas has been cleared since, they're gone.
	atlas int
}

// record lays the page out if it must, and draws it into a new frame,
// w by h logical pixels at scale.
func (z *Zero) record(ts *text.System, w, h, scale float32, now time.Time, reduced bool) *pageFrame {
	f := z.recs[z.recN%2]
	if f == nil {
		f = &pageFrame{}
		z.recs[z.recN%2] = f
	}
	z.recN++
	z.recordInto(f, ts, w, h, scale, now, reduced)
	return f
}

// recordInto draws the page into f.
func (z *Zero) recordInto(f *pageFrame, ts *text.System, w, h, scale float32, now time.Time, reduced bool) {
	f.list.Reset()
	p := canvasx.NewPainter(&f.list, ts, w, h, scale, now, reduced).(*zp.Painter)
	f.atlas = ts.AtlasGeneration()
	z.paint(p)
	f.animate = canvasx.Animated(p)
	z.vtFrame(f, now)
}

// put draws the frame into t, its top left at t's origin.
func (f *pageFrame) put(t canvasx.Target) {
	l := t.List
	if t.Opacity < 1 {
		ly := l.BeginLayer(render.Rect{})
		m := l.Mark()
		l.Append(&f.list, t.X, t.Y)
		l.Layers[ly].Rect = l.Bounds(m)
		l.EndLayer(ly, t.Opacity)
		return
	}
	l.Append(&f.list, t.X, t.Y)
}

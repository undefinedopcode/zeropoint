package web

import (
	"slices"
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
	// srcs are the pictures' versions as it was recorded (a canvas's
	// source goes on changing).
	srcs []uint64
}

// same says whether f shows just what g does (what's drawn by a function
// can't be told: no).
func (f *pageFrame) same(g *pageFrame) bool {
	a, b := &f.list, &g.list
	return f.atlas == g.atlas &&
		len(a.Customs)+len(b.Customs)+len(a.Drop)+len(b.Drop) == 0 &&
		slices.Equal(a.Batches, b.Batches) && slices.Equal(a.Quads, b.Quads) && slices.Equal(a.Glyphs, b.Glyphs) &&
		slices.Equal(a.Shadows, b.Shadows) && slices.Equal(a.Images, b.Images) && slices.Equal(f.srcs, g.srcs) &&
		slices.Equal(a.Slots, b.Slots) && slices.Equal(a.Kepts, b.Kepts) && slices.Equal(a.Backdrops, b.Backdrops) &&
		eqList(a.Layers, b.Layers)
}

// record lays the page out if it must, and draws it into a new frame,
// w by h logical pixels at scale.
func (z *Zero) record(ts *text.System, w, h, scale float32, now time.Time, reduced bool) *pageFrame {
	f := z.freeRec()
	z.recN++
	z.recordInto(f, ts, w, h, scale, now, reduced)
	return f
}

// freeRec is a frame to record into: not the last one committed, which
// the window may take at any time, nor the one it has taken, and may be
// painting. (It can only take the last, so this one stays free.)
func (z *Zero) freeRec() *pageFrame {
	var latest, shown *pageFrame
	if th := z.th; th != nil {
		th.frameMu.Lock()
		if th.latest != nil {
			latest = th.latest.pageFrame
		}
		if th.shown != nil {
			shown = th.shown.pageFrame
		}
		th.frameMu.Unlock()
	}
	for i, f := range z.recs {
		if f == nil {
			f = &pageFrame{}
			z.recs[i] = f
		}
		if f != latest && f != shown {
			return f
		}
	}
	panic("web: no frame to record into") // (there are three)
}

// recordInto draws the page into f.
func (z *Zero) recordInto(f *pageFrame, ts *text.System, w, h, scale float32, now time.Time, reduced bool) {
	f.list.Reset()
	f.list.Vector = z.vector
	p := canvasx.NewPainter(&f.list, ts, w, h, scale, now, reduced).(*zp.Painter)
	f.atlas = ts.AtlasGeneration()
	z.paint(p)
	f.animate = canvasx.Animated(p)
	f.srcs = f.srcs[:0]
	for i := range f.list.Images {
		s := f.list.Images[i].Src
		f.srcs = append(f.srcs, s.ID, s.Version)
	}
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

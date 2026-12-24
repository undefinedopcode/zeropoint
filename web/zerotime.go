package web

import (
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// LayoutTimes is how long styling, building the box tree, and laying it
// out took, on average.
type LayoutTimes struct {
	Style, Build, Layout time.Duration
	Boxes                int // in the box tree
}

// TimeLayout styles and lays out the page as it is n times over, from
// scratch, and says how long that took (for measuring the engine: the
// page is laid out again as usual afterwards). Call it where the page is
// laid out (the window's goroutine).
func (z *Zero) TimeLayout(n int) LayoutTimes {
	d, ts := z.cur, z.viewed.ts
	var t LayoutTimes
	if d == nil || ts == nil || n <= 0 {
		return t
	}
	for range n {
		t0 := time.Now()
		if r := d.dom.DocumentElement(); r != nil {
			r.MarkStyle(true)
		}
		d.styler.Compute(d.dom)
		t1 := time.Now()
		root := layout.BuildWith(d.dom, d.resolveSrc, z.imageEnv(d), z.shownValue)
		t2 := time.Now()
		z.newLayout(d, ts).Run(root, z.viewed.w, z.viewed.h)
		t3 := time.Now()
		t.Style += t1.Sub(t0)
		t.Build += t2.Sub(t1)
		t.Layout += t3.Sub(t2)
		if t.Boxes == 0 {
			var count func(b *layout.Box)
			count = func(b *layout.Box) {
				t.Boxes++
				for _, k := range b.Children {
					count(k)
				}
			}
			count(root)
		}
	}
	t.Style /= time.Duration(n)
	t.Build /= time.Duration(n)
	t.Layout /= time.Duration(n)
	z.need(dueLayout) // the next frame lays it out as usual
	return t
}

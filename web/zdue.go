package web

import (
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What a document's page still needs (docs/rendering-review.md, step 3).
//
// A document is styled, its boxes are built and laid out, and it's
// painted. What's changed in the tree is marked on its nodes (style and
// layout both go by those marks). What no node can say is said by need,
// and kept till it's done. The rest is compared with what the page was
// laid out for. Zero.due is all of it, the one place that knows; and
// layoutDoc is the one place that does it, a stage at a time.
//
// None of this asks for a frame: restyled does (and changed says that
// the picture isn't what the window has).

// due is a set of things a document needs.
type due uint32

// Said by need, from when they happen:
const (
	// dueTree: a script changed the tree: its fields are found again.
	dueTree due = 1 << iota
	// dueSheets: its style sheets changed: a styler's made of them.
	dueSheets
	// dueLate: sheets that came too late for it have come: styled again
	// with all of them, by a frame. (From any goroutine.)
	dueLate
	// dueFonts: a face has come, or one in use has gone or changed: its
	// text is laid out again. (From any goroutine.)
	dueFonts
	// dueLayout: only laid out again: something else it's laid out by
	// changed (the theme, a video's size).
	dueLayout
)

// Found by looking (Zero.due):
const (
	// dueDoc: it isn't the document laid out.
	dueDoc due = 1 << (iota + 16)
	// dueSize: the view is another size.
	dueSize
	// dueImages: images it's laid out with have come.
	dueImages
	// dueMotion: its animations have moved on: a script changed one, or
	// had them stepped to read a style.
	dueMotion
	// dueStyle: elements are marked to be styled.
	dueStyle
)

// dueOther are those by which the page laid out is for something else:
// it's laid out afresh. (So it is for what takeNeeds takes.)
const dueOther = dueDoc | dueSize | dueImages

// needs is what a document needs, as said. (Any goroutine may add to it;
// the page's takes from it.)
type needs struct{ v atomic.Uint32 }

func (n *needs) add(d due) { n.v.Or(uint32(d)) }

// has says whether any of d is needed.
func (n *needs) has(d due) bool { return due(n.v.Load())&d != 0 }

// take is has, and it's then no longer needed: it's being done.
func (n *needs) take(d due) bool { return due(n.v.And(^uint32(d)))&d != 0 }

// need notes that the page shown needs d.
func (z *Zero) need(d due) {
	if z.cur != nil {
		z.cur.needs.add(d)
	}
}

// laidFor is what a page is laid out for: the view, its text system, and
// how many of the images have come (imgGen).
type laidFor struct {
	ts   *text.System
	w, h float32
	img  int
}

// due is all d needs to be as it should in v.
func (z *Zero) due(d *zeroDoc, v laidFor) due {
	n := due(d.needs.v.Load())
	if d != z.cur || z.page == nil {
		n |= dueDoc
	}
	if v.w != z.laid.w || v.h != z.laid.h {
		n |= dueSize
	}
	if v.img > z.laid.img {
		n |= dueImages
	}
	if d.motion.unshown() {
		n |= dueMotion
	}
	if d.dom.Root.Dirty&dom.ChildStyleDirty != 0 || d.styler != nil && d.styler.ContainersUnlaid() {
		n |= dueStyle
	}
	return n
}

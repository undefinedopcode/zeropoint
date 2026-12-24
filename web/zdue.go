package web

import "sync/atomic"

// What a document's page still needs (docs/rendering-review.md, step 3).
//
// A document is styled, its boxes are built and laid out, and it's
// painted. What's changed in the tree is marked on its nodes (style and
// layout both go by those marks); what no node can say is said here, by
// need, and the next layout does it: layoutDoc is the one place that
// takes it. Two things are compared instead, as they're what the last
// layout was made with: the view's size, and the count of images come.
//
// None of this asks for a frame: restyled does (and changed says that
// the picture isn't what the window has).

// due is a set of things a document needs.
type due uint32

const (
	// dueTree: a script changed the tree: its fields are found again.
	dueTree due = 1 << iota
	// dueSheets: its style sheets changed: a styler's made of them.
	dueSheets
	// dueLate: sheets that came too late for it have come: styled again
	// with all of them. (From any goroutine.)
	dueLate
	// dueLayout: only laid out again: something else it's laid out by
	// changed (the theme, a font).
	dueLayout
)

// needs is what a document needs. (Any goroutine may add to it; the
// page's takes from it.)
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

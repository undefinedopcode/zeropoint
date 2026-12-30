package dom

import (
	"unicode/utf16"
	"unicode/utf8"
	"weak"
)

// Range is a live range (the DOM's): its boundary points move as the
// tree changes, by the DOM's steps for inserting, removing, replacing
// data, splitting text and normalizing. Offsets are child indexes, or in
// a character data node UTF-16 code units. Ranges are held weakly: one
// nothing else holds goes.
type Range struct {
	SC, EC *Node
	SO, EO int
	doc    *Document // the document it's kept in
	// Composed says its ends may be in different trees of the document,
	// shadow trees among them: they leave with a tree's host.
	Composed bool
}

// NewRange is a range at (n, 0), live.
func NewRange(n *Node) *Range {
	r := &Range{SC: n, EC: n}
	r.keep()
	return r
}

// Set sets both boundary points (the caller checks they're valid and in
// order).
func (r *Range) Set(sc *Node, so int, ec *Node, eo int) {
	r.SC, r.SO, r.EC, r.EO = sc, so, ec, eo
	r.keep()
}

// keep has r kept live by its start node's document.
func (r *Range) keep() {
	d := r.SC.doc
	if r.SC.Type == DocumentNode && r.SC.doc == nil {
		d = nil
	}
	if d == nil || d == r.doc {
		return
	}
	r.doc = d
	d.ranges = append(d.ranges, weak.Make(r))
	if len(d.ranges) > 2*d.rangesLive+16 {
		d.pruneRanges()
	}
}

func (d *Document) pruneRanges() {
	out := d.ranges[:0]
	for _, w := range d.ranges {
		if r := w.Value(); r != nil && r.doc == d {
			out = append(out, w)
		}
	}
	clear(d.ranges[len(out):])
	d.ranges = out
	d.rangesLive = len(out)
}

// eachRange calls f with each of d's live ranges.
func (d *Document) eachRange(f func(r *Range)) {
	if d == nil || len(d.ranges) == 0 {
		return
	}
	dead := 0
	for _, w := range d.ranges {
		r := w.Value()
		if r == nil || r.doc != d {
			dead++
			continue
		}
		f(r)
	}
	if dead > len(d.ranges)/2 {
		d.pruneRanges()
	}
}

// Length is the DOM's length of n: its data's UTF-16 units, or its
// children.
func Length(n *Node) int {
	switch n.Type {
	case TextNode, CommentNode, ProcessingInstructionNode:
		return Len16(n.Data)
	case DoctypeNode:
		return 0
	}
	c := 0
	for k := n.FirstChild; k != nil; k = k.Next {
		c++
	}
	return c
}

// Len16 is s's length in UTF-16 code units.
func Len16(s string) int {
	n := 0
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		n += max(1, utf16.RuneLen(r))
	}
	return n
}

// Index is n's index among its parent's children.
func Index(n *Node) int {
	i := 0
	for x := n.Prev; x != nil; x = x.Prev {
		i++
	}
	return i
}

// ComposedParent is n's parent, or for a shadow root its host.
func (n *Node) ComposedParent() *Node {
	if n.Parent != nil {
		return n.Parent
	}
	return n.Host()
}

// ComposedContains says x is n or in it, in shadow trees too.
func (n *Node) ComposedContains(x *Node) bool {
	for ; x != nil; x = x.ComposedParent() {
		if x == n {
			return true
		}
	}
	return false
}

// ComposedOrder is where boundary point (a, ao) is against (b, bo), in
// one document but perhaps different trees of it: -1 before, 0 the same, 1
// after. A shadow tree comes before its host's children. ok: they are in
// one document.
func ComposedOrder(a *Node, ao int, b *Node, bo int) (order int, ok bool) {
	if a == b {
		return max(-1, min(ao-bo, 1)), true
	}
	via := map[*Node]*Node{} // a's ancestors, by what in them a's in
	for x, in := a, (*Node)(nil); x != nil; x, in = x.ComposedParent(), x {
		via[x] = in
	}
	at := func(in *Node) int {
		if in.Parent == nil {
			return -1 // (a shadow root)
		}
		return Index(in)
	}
	for x, in := b, (*Node)(nil); x != nil; x, in = x.ComposedParent(), x {
		ain, ok := via[x]
		switch {
		case !ok:
			continue
		case ain == nil: // (a's x's own)
			if ao <= at(in) {
				return -1, true
			}
			return 1, true
		case in == nil:
			if bo <= at(ain) {
				return 1, true
			}
			return -1, true
		case at(ain) < at(in):
			return -1, true
		}
		return 1, true
	}
	return 0, false
}

// inserted moves ranges after c's insertion (the DOM's insert, step 4:
// count 1).
func (n *Node) rangesInserted(c *Node) {
	d := n.doc
	if d == nil || len(d.ranges) == 0 {
		return
	}
	i := Index(c)
	d.eachRange(func(r *Range) {
		if r.SC == n && r.SO > i {
			r.SO++
		}
		if r.EC == n && r.EO > i {
			r.EO++
		}
	})
}

// rangesRemoving moves ranges before c's removal from n (the DOM's
// remove, steps 4 to 7).
func (n *Node) rangesRemoving(c *Node) {
	d := n.doc
	if d == nil || len(d.ranges) == 0 {
		return
	}
	i := Index(c)
	d.eachRange(func(r *Range) {
		if c.Contains(r.SC) || r.Composed && c.ComposedContains(r.SC) {
			r.SC, r.SO = n, i
		}
		if c.Contains(r.EC) || r.Composed && c.ComposedContains(r.EC) {
			r.EC, r.EO = n, i
		}
		if r.SC == n && r.SO > i {
			r.SO--
		}
		if r.EC == n && r.EO > i {
			r.EO--
		}
	})
}

// ReplaceData is the DOM's "replace data": count UTF-16 units of n's
// data at off replaced by s (off within its length; count clamped).
func (n *Node) ReplaceData(off, count int, s string) {
	u := utf16.Encode([]rune(n.Data))
	if off > len(u) {
		off = len(u)
	}
	count = max(0, min(count, len(u)-off))
	add := Len16(s)
	out := make([]uint16, 0, len(u)-count+add)
	out = append(append(append(out, u[:off]...), utf16.Encode([]rune(s))...), u[off+count:]...)
	n.setData(string(utf16.Decode(out)), off, count, add)
}

// rangesReplaced moves ranges in n after count units at off became add
// units.
func (n *Node) rangesReplaced(off, count, add int) {
	d := n.doc
	if d == nil || len(d.ranges) == 0 {
		return
	}
	d.eachRange(func(r *Range) {
		if r.SC == n && r.SO > off && r.SO <= off+count {
			r.SO = off
		}
		if r.EC == n && r.EO > off && r.EO <= off+count {
			r.EO = off
		}
		if r.SC == n && r.SO > off+count {
			r.SO += add - count
		}
		if r.EC == n && r.EO > off+count {
			r.EO += add - count
		}
	})
}

// SplitText is the DOM's "split a Text node": n keeps what's before off
// (UTF-16 units, within its length) and a new text node with the rest
// goes after it (if n has a parent), ranges moving with the text.
func (n *Node) SplitText(off int) *Node {
	u := utf16.Encode([]rune(n.Data))
	if off > len(u) {
		off = len(u)
	}
	nn := &Node{Type: TextNode, Data: string(utf16.Decode(u[off:])), doc: n.doc}
	if p := n.Parent; p != nil {
		p.InsertBefore(nn, n.Next)
		if d := n.doc; d != nil {
			i := Index(n)
			d.eachRange(func(r *Range) {
				if r.SC == n && r.SO > off {
					r.SC, r.SO = nn, r.SO-off
				}
				if r.EC == n && r.EO > off {
					r.EC, r.EO = nn, r.EO-off
				}
				if r.SC == p && r.SO == i+1 {
					r.SO++
				}
				if r.EC == p && r.EO == i+1 {
					r.EO++
				}
			})
		}
	}
	n.ReplaceData(off, len(u)-off, "")
	return nn
}

// rangesMerged moves ranges in sibling x (and at its place in its
// parent) into t, whose data was length units before x's was added (the
// DOM's normalize, step 6).
func (t *Node) rangesMerged(x *Node, length int) {
	d := t.doc
	if d == nil || len(d.ranges) == 0 {
		return
	}
	p, i := x.Parent, Index(x)
	d.eachRange(func(r *Range) {
		if r.SC == x {
			r.SC, r.SO = t, r.SO+length
		}
		if r.EC == x {
			r.EC, r.EO = t, r.EO+length
		}
		if r.SC == p && r.SO == i {
			r.SC, r.SO = t, length
		}
		if r.EC == p && r.EO == i {
			r.EC, r.EO = t, length
		}
	})
}

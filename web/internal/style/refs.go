package style

import (
	"hash/maphash"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Custom properties inherit, so one that changes high up changes for all
// that's under it; but most of that reads none of it. An element whose
// declarations don't name any that changed (nor its pseudo-elements'), and
// that sets none itself, is given its parent's new ones in the style it has
// (handed), its box and what it looks like as they were.

// refs are custom properties' names, hashed: a set that may seem to hold
// others too.
type refs [2]uint64

var (
	allRefs  = refs{^uint64(0), ^uint64(0)}
	refsSeed = maphash.MakeSeed()
)

func (r *refs) add(name string) {
	h := maphash.String(refsSeed, name) % 128
	r[h/64] |= 1 << (h % 64)
}

func (r refs) with(o refs) refs  { return refs{r[0] | o[0], r[1] | o[1]} }
func (r refs) meets(o refs) bool { return r[0]&o[0]|r[1]&o[1] != 0 }

// refsIn are the custom properties v can read: all of them, if it goes by
// more than it says (a function's, an attribute's text).
func refsIn(v []css.Token) (r refs) {
	if perElement(v) {
		return allRefs
	}
	for _, t := range v {
		if (t.Kind == css.Ident || t.Kind == css.Function) && strings.HasPrefix(t.Value, "--") {
			r.add(t.Value)
		}
	}
	return r
}

// refsOf are the custom properties es read: all, if they set any.
func refsOf(es []entry) (r refs) {
	for i := range es {
		switch d := es[i].d; {
		case strings.HasPrefix(d.name, "--"):
			return allRefs
		case d.pending:
			r = r.with(d.refs)
		}
	}
	return r
}

func refsNamed(names map[string]bool) (r refs) {
	for k := range names {
		r.add(k)
	}
	return r
}

// handed gives n, styled c, the custom properties of its parent's style,
// of which those in moved have changed, and is false if that's not all
// there is to it.
func (st *Styler) handed(n *dom.Node, c *Computed, parent *Style, moved refs) bool {
	s := c.Style
	if s.refs.meets(moved) || s.PositionTries != nil || c.Moves() || st.InMotion != nil && st.InMotion(n) {
		return false
	}
	s.Custom = st.customParent(parent.Custom).inherited()
	for _, p := range [...]*Style{c.Before, c.After, c.Marker} {
		if p != nil {
			p.Custom = st.customParent(s.Custom).inherited()
		}
	}
	c.lazy = nil
	return true
}

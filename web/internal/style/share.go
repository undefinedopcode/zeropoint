package style

import (
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Style sharing: elements with the same parent style and the same
// declarations matched (siblings of a kind: a list's items, a paragraph's
// links) have the same computed style, so the first one's is theirs too.
// It lasts one Compute (the environment and the root's font size may
// change between).

type shareKey struct {
	parent *Style
	root   bool
	top    bool // in the top layer
	n      int
	h      uint64
	// cw and ch are the containers its container units are of.
	cw, ch *dom.Node
	// tag is an element's whose display is its own to say (ownDisplay).
	tag string
	// pseudo is the pseudo-element of it that's styled, parent its own style.
	pseudo string
}

type shareItem struct {
	decls []*decl
	s     *Style
}

func (st *Styler) shareKeyOf(n *dom.Node, es []entry, parent *Style, root bool) (shareKey, bool) {
	k := shareKey{parent: parent, root: root, pseudo: st.pseudoName, top: n.State&dom.InTop != 0, n: len(es), h: 14695981039346656037}
	if st.cont.units && len(st.cont.sizes) > 0 {
		k.cw, k.ch = st.unitContainers(n)
	}
	if displaysOwn(n) {
		k.tag = n.Tag
	}
	for i := range es {
		if es[i].own || es[i].d.perEl {
			return k, false
		}
		k.h = (k.h ^ uint64(uintptr(unsafe.Pointer(es[i].d)))) * 1099511628211
	}
	return k, true
}

// sharedStyle is the style of an element styled before with these
// declarations over this parent, or nil.
func (st *Styler) sharedStyle(n *dom.Node, es []entry, parent *Style, root bool) *Style {
	k, ok := st.shareKeyOf(n, es, parent, root)
	if !ok {
		return nil
	}
next:
	for _, it := range st.shared[k] {
		for i := range es {
			if it.decls[i] != es[i].d {
				continue next
			}
		}
		return it.s
	}
	return nil
}

func (st *Styler) share(n *dom.Node, es []entry, parent *Style, root bool, s *Style) {
	k, ok := st.shareKeyOf(n, es, parent, root)
	if !ok {
		return
	}
	if st.shared == nil {
		st.shared = map[shareKey][]shareItem{}
	}
	ds := make([]*decl, len(es))
	for i := range es {
		ds[i] = es[i].d
	}
	st.shared[k] = append(st.shared[k], shareItem{ds, s})
}

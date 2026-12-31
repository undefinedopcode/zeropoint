package dom

import (
	"slices"

	"golang.org/x/net/html/atom"
)

// Which form a control is of: the one its form attribute names, or the one
// the parser was in when it made it (a <form> in a <table>, around its
// rows, holds nothing, but what's in the rows is its), or the nearest it's
// in.

// FormOwner is the form n is of, or nil.
func (n *Node) FormOwner() *Node {
	if !n.Is(atom.Img) && !n.Is(atom.Label) && n.HasAttr("form") && n.Connected() {
		if d := n.Doc(); d != nil {
			id, f := n.Attr("form"), (*Node)(nil)
			if r := n.RootOf(); r != d.Root && id != "" { // (a shadow tree's is in that)
				f = r.Find(func(x *Node) bool { return x.ID() == id })
			} else {
				f = d.ByID(id)
			}
			if f = f.RefTarget(); f != nil && f.Is(atom.Form) {
				return f
			}
		}
		return nil
	}
	if n.ce != nil && n.ce.form != nil {
		return n.ce.form
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Is(atom.Form) {
			return p
		}
	}
	return nil
}

// FormOwns are the controls form n has that aren't in it, as the parser
// left them.
func (n *Node) FormOwns() []*Node {
	if n.ce == nil {
		return nil
	}
	return n.ce.owned
}

// parserOwned makes n, just parsed and put in, form f's, if it isn't by
// being in it.
func (n *Node) parserOwned(f *Node) {
	if n.Parent == nil || n.HasAttr("form") && !n.Is(atom.Img) {
		return
	}
	root := n
	for ; root.Parent != nil; root = root.Parent {
		if root == f {
			return
		}
	}
	if f.RootOf() != root || n.doc == nil {
		return
	}
	n.info().form = f
	f.info().owned = append(f.ce.owned, n)
	n.doc.owned = true
}

// disown has n be no form's by the parser's doing.
func (n *Node) disown() {
	if n.ce == nil || n.ce.form == nil {
		return
	}
	in := n.ce.form.ce
	n.ce.form = nil
	if i := slices.Index(in.owned, n); i >= 0 {
		in.owned = slices.Delete(in.owned, i, i+1)
	}
}

// ownersRemoved takes controls from their forms where n, taken out of its
// parent, has the one but not the other: for good.
func (n *Node) ownersRemoved() {
	n.Walk(func(x *Node) bool {
		if x.ce == nil {
			return true
		}
		if f := x.ce.form; f != nil && f.RootOf() != n {
			x.disown()
		}
		for _, k := range slices.Clone(x.ce.owned) {
			if k.RootOf() != n {
				k.disown()
			}
		}
		return true
	})
}

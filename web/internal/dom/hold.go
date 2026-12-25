package dom

// hold is what HoldAfter keeps while nodes are out of the tree: enough to
// say what changed meanwhile can restyle of them, so that they needn't
// all be when they're back where they were.
type hold struct {
	chain map[*Node]bool // what they're in
	// all: they must be restyled whole. styled: some of the document was
	// without them there.
	all, styled bool
	redo        []func(inv Invalidator)
}

// mostRedo is how many changes are worth doing again, rather than
// restyling all that was held.
const mostRedo = 2000

// manyHeld is how many nodes held are worth looking at the place of, some
// of the document having been styled without them.
const manyHeld = 100

// heldIn notes that n is being restyled, and what's in it: so must what
// was held of it.
func (n *Node) heldIn() {
	if d := n.doc; d != nil {
		for _, h := range d.holds {
			h.all = h.all || h.chain[n]
		}
	}
}

// Restyled tells a document of n's being restyled, and whether what's in
// it is for that.
func (n *Node) Restyled(within bool) {
	if d := n.doc; d != nil && len(d.holds) > 0 {
		for _, h := range d.holds {
			h.styled = true
		}
		if within {
			n.heldIn()
		}
	}
}

// HeldStale has what's held (HoldAfter) restyled whole when it's back:
// the sheets changed, or boxes were made without it.
func (d *Document) HeldStale() {
	for _, h := range d.holds {
		h.all, h.styled = true, true // (what the sheets reach was looked for without it)
	}
}

// Redo has f, which marked for restyling what a change to n can reach, do
// so again when what's held is back: it can reach that too.
func (n *Node) Redo(f func(inv Invalidator)) {
	d := n.doc
	if d == nil || len(d.holds) == 0 || !n.Connected() {
		return // (put in the tree later, it's marked then)
	}
	for _, h := range d.holds {
		if len(h.redo) < mostRedo {
			h.redo = append(h.redo, f)
		}
	}
}

// heldStyles is an Invalidator while nodes are held.
type heldStyles struct{ Invalidator }

func (s heldStyles) AttrChanged(n *Node, name, old, value string) {
	s.Invalidator.AttrChanged(n, name, old, value)
	n.Redo(func(inv Invalidator) { inv.AttrChanged(n, name, old, value) })
}

func (s heldStyles) ChildrenChanged(p, prev, next, c *Node) {
	s.Invalidator.ChildrenChanged(p, prev, next, c)
	p.Redo(func(inv Invalidator) {
		if next == nil || next.Parent != p {
			// What's back is after it: after the last there was then.
			switch {
			case c != nil && c.Parent == p:
				next = c.Next
			case prev != nil && prev.Parent == p:
				next = prev.Next
			default:
				next = p.FirstChild
			}
		}
		inv.ChildrenChanged(p, prev, next, c)
	})
}

// holding begins a hold of what's in the nodes from p up.
func (d *Document) holding(p *Node) *hold {
	h := &hold{chain: map[*Node]bool{}}
	for x := p; x != nil; x = x.HostParent() {
		h.chain[x] = true
		h.all = h.all || x.shadow != nil // (its children are its slots' to show)
	}
	d.holds = append(d.holds, h)
	return h
}

// back ends h, the nodes held being back in the tree: kids[p] are those
// p was given.
func (d *Document) back(h *hold, kids []*Node) {
	for i, x := range d.holds {
		if x == h {
			d.holds = append(d.holds[:i:i], d.holds[i+1:]...)
			break
		}
	}
	switch {
	case d.Styles == nil:
		h.all, h.styled, h.redo = true, false, nil
	case h.styled && len(kids) > manyHeld || len(h.redo) >= mostRedo:
		for _, k := range kids {
			if k.Next == nil {
				k.Parent.MarkStyle(true)
			}
		}
		return
	}
	for _, k := range kids {
		if h.all {
			k.MarkStyle(true)
		} else if k.Dirty != 0 {
			markUp(k, ChildStyleDirty|ChildLayoutDirty, BoxDirty) // (those above may have been cleared)
		}
	}
	if h.styled {
		// What's before them isn't the last any more, nor :has() what it
		// had.
		for _, k := range kids {
			k.Parent.MarkStyle(false) // (it may have been :empty)
			d.Styles.ChildrenChanged(k.Parent, k.Prev, k.Next, k)
		}
	}
	for _, f := range h.redo {
		f(d.Styles) // (it may reach what wasn't held, by what was)
	}
}

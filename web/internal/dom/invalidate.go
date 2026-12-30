package dom

import "golang.org/x/net/html/atom"

// Invalidator marks for restyling what a change to the tree can reach,
// beyond what changed itself: the styler, which knows from its rules'
// selectors which attributes, classes and positions matter, and where.
// Without one (Document.Styles nil) a change restyles the changed
// node's subtree and its later siblings', as any selector might match
// differently.
type Invalidator interface {
	// AttrChanged: n's attribute name went from old to value (n's own
	// style is marked already).
	AttrChanged(n *Node, name, old, value string)
	// ChildrenChanged: a child of p was inserted or removed (or a text
	// child's text changed: c nil) between prev and next (p's style is
	// marked already, and an inserted child's subtree).
	ChildrenChanged(p, prev, next, c *Node)
	// StateChanged: n has state s, or no longer.
	StateChanged(n *Node, s State)
}

// bump counts a change and tells the document.
func (n *Node) bump() {
	if d := n.doc; d != nil {
		d.Version++
		if d.Changed != nil {
			d.Changed(n)
		}
	}
}

// styles is the invalidator for n's document, or nil.
func (n *Node) styles() Invalidator {
	if n.doc == nil {
		return nil
	}
	return n.doc.Styles
}

// childrenChanged records a child inserted into or removed from n (c),
// between prev and next; a text child's text changing has c nil.
func (n *Node) childrenChanged(prev, next, c *Node, inserted bool) {
	inv := n.styles()
	if inv == nil {
		n.changed(true) // :empty, :first-child, :nth-child… under n
		return
	}
	n.MarkStyle(false)
	if inserted && c.Type == ElementNode {
		c.MarkStyle(true)
	}
	// A host's children are its slots' to show: which shows what, or
	// its fallback, may change.
	if n.shadow != nil && c != nil {
		for _, s := range slotsOf(n.shadow) {
			s.MarkStyle(true)
		}
	}
	// A slot coming or going in a shadow tree reassigns its host's
	// children.
	if c != nil && c.Type == ElementNode && c.Find(isSlotEl) != nil {
		if r := ShadowRootOf(n); r != nil { // (a climb: only for a slot)
			r.host.MarkStyle(true)
		}
	}
	inv.ChildrenChanged(n, prev, next, c)
	n.bump()
}

// attrStyled records a change of n's attribute name for styling.
func (n *Node) attrStyled(name, old, value string) {
	inv := n.styles()
	if inv == nil {
		n.changed(true)
		return
	}
	n.MarkStyle(false)
	switch {
	case name == "slot" && n.Parent != nil && n.Parent.shadow != nil:
		// Moved to another slot: both show something else.
		for _, s := range slotsOf(n.Parent.shadow) {
			s.MarkStyle(true)
		}
	case name == "name" && IsSlot(n):
		ShadowRootOf(n).host.MarkStyle(true)
	}
	inv.AttrChanged(n, name, old, value)
	if validityAttrs[name] && n.Namespace == "" && (n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) || n.Is(atom.Button)) {
		n.validityUp(inv)
	}
	n.bump()
}

// validityAttrs are the attributes a form control's validity reads.
var validityAttrs = map[string]bool{"required": true, "pattern": true, "min": true, "max": true, "step": true, "type": true,
	"value": true, "minlength": true, "maxlength": true, "disabled": true, "readonly": true, "multiple": true, "checked": true}

// ValidityChanged records, for styling, that a form control's validity
// may have changed without an attribute's changing (its value, its
// custom error): as :valid, :invalid, :in-range and :out-of-range see
// it, and the forms and fieldsets it's in.
func (n *Node) ValidityChanged() {
	inv := n.styles()
	n.MarkStyle(false)
	if inv != nil {
		v := n.Attr("value")
		inv.AttrChanged(n, "value", v, v)
	}
	n.validityUp(inv)
}

// validityUp restyles the forms and fieldsets n is in (their :valid and
// :invalid are their controls').
func (n *Node) validityUp(inv Invalidator) {
	mark := func(x *Node) {
		x.MarkStyle(false)
		if inv != nil {
			v := x.Attr("value")
			inv.AttrChanged(x, "value", v, v)
		}
	}
	for x := n.Parent; x != nil; x = x.Parent {
		if x.Type == ElementNode && x.Namespace == "" && (x.Is(atom.Form) || x.Is(atom.Fieldset)) {
			mark(x)
		}
	}
	if n.ce != nil && n.ce.form != nil {
		mark(n.ce.form)
	}
}

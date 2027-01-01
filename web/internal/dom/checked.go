package dom

import (
	"slices"

	"golang.org/x/net/html/atom"
)

// Checkedness: whether a checkbox or a radio button is ticked. It's the
// element's own, in the page or not, whatever its type (one made a checkbox
// later has what it was given before): its checked attribute's till it's
// ticked, or a script sets it (dirty), and of a radio button's group at most
// one has it.

// IsChecked is input n's checkedness.
func (n *Node) IsChecked() bool {
	if n.State&CheckedSet != 0 {
		return n.State&Checked != 0
	}
	return n.HasAttr("checked")
}

// SetChecked gives input n its checkedness, as the user or a script does:
// its attribute no longer counts.
func (n *Node) SetChecked(on bool) {
	n.State |= CheckDirty
	n.check(on)
}

// ResetChecked gives input n the checkedness its attribute says, which
// counts again.
func (n *Node) ResetChecked() {
	n.State &^= CheckDirty
	n.check(n.HasAttr("checked"))
}

// check gives n its checkedness, and takes it from the others of its group.
func (n *Node) check(on bool) {
	was := n.IsChecked()
	n.tick(on)
	for _, x := range n.RadioGroup() {
		if on && x.IsChecked() {
			x.tick(false)
		}
		if on != was {
			x.ValidityChanged() // (one that's required is satisfied by any)
		}
	}
}

func (n *Node) tick(on bool) {
	was := n.IsChecked()
	n.State = n.State&^Checked | CheckedSet
	if on {
		n.State |= Checked
	}
	if on != was {
		n.ticked()
	}
}

// ticked tells of n's checkedness having changed.
func (n *Node) ticked() {
	if inv := n.styles(); inv != nil {
		inv.StateChanged(n, Checked)
	}
	n.ValidityChanged()
	n.bump()
	if d := n.doc; d != nil && d.CheckMoved != nil {
		d.CheckMoved(n)
	}
}

// IsRadio says whether n is an <input type=radio>.
func (n *Node) IsRadio() bool {
	return n.Type == ElementNode && n.Atom == atom.Input && n.Namespace == "" && LowerASCII(n.Attr("type")) == "radio"
}

// radioAlone unticks the others of n's group, n being a radio button that's
// ticked.
func (n *Node) radioAlone() {
	for _, x := range n.RadioGroup() {
		if x.IsChecked() {
			x.tick(false)
		}
	}
}

// RadioGroup are the other radio buttons of radio button n's group: those
// in the same tree and form, by the same name.
func (n *Node) RadioGroup() []*Node {
	set := n.RadioSet()
	var out []*Node
	for _, x := range set {
		if x != n {
			out = append(out, x)
		}
	}
	return out
}

// RadioSet is n's group with n, in order (nil: it has no name, and is by
// itself).
func (n *Node) RadioSet() []*Node {
	if !n.IsRadio() {
		return nil
	}
	name := n.Attr("name")
	if name == "" {
		return nil
	}
	var out []*Node
	form := n.FormOwner()
	for _, x := range n.doc.inputsOf(n.RootOf()) {
		if x.IsRadio() && x.Attr("name") == name && x.FormOwner() == form {
			out = append(out, x)
		}
	}
	return out
}

// inputsOf are the <input>s in the tree of root, in order.
func (d *Document) inputsOf(root *Node) []*Node {
	mine := d != nil && root == d.Root
	if mine && d.inputs != nil && d.inputsAt == d.Elements() {
		return d.inputs
	}
	out := []*Node{}
	root.Walk(func(x *Node) bool {
		if x.Type == ElementNode && x.Atom == atom.Input && x.Namespace == "" {
			out = append(out, x)
		}
		return true
	})
	if mine {
		d.inputs, d.inputsAt = out, d.Elements()
	}
	return out
}

// radiosIn has each ticked radio button in n, just put where it is, be the
// only one of its group: the last to come has it. (Out of the page, only a
// form's are so watched.)
func (n *Node) radiosIn() {
	in := func(x *Node) {
		if x.IsRadio() && x.IsChecked() && (x.FormOwner() != nil || x.Connected()) {
			x.radioAlone()
		}
	}
	if n.FirstChild == nil {
		in(n)
		return
	}
	n.Walk(func(x *Node) bool {
		in(x)
		return true
	})
}

// radiosOwned is radiosIn for those in root whose form attribute (one of
// ids, if there are any) may name another form now.
func (root *Node) radiosOwned(ids ...string) {
	if root.doc == nil || !root.doc.formAttrs {
		return
	}
	for _, x := range root.doc.inputsOf(root) {
		if x.HasAttr("form") && (len(ids) == 0 || slices.Contains(ids, x.Attr("form"))) {
			x.radiosIn()
		}
	}
}

// checkAttr is n's attribute name having changed (had: it was there).
func (n *Node) checkAttr(name string, had bool) {
	if n.Type != ElementNode || n.Atom != atom.Input || n.Namespace != "" {
		return
	}
	switch name {
	case "checked":
		if on := n.HasAttr("checked"); on != had && n.State&CheckDirty == 0 {
			if n.State&CheckedSet == 0 {
				if n.ticked(); on { // (it is as it says: only now that's another thing)
					n.radioAlone()
				}
			} else {
				n.check(on)
			}
		}
	case "type", "name", "form":
		if n.IsRadio() && n.IsChecked() {
			n.radioAlone()
		}
	}
}

// SetIndeterminate sets input n's indeterminate property.
func (n *Node) SetIndeterminate(on bool) {
	if on == (n.State&Indeterminate != 0) {
		return
	}
	n.State ^= Indeterminate
	if inv := n.styles(); inv != nil {
		inv.StateChanged(n, Indeterminate)
	}
	n.MarkStyle(false)
	n.bump()
	if d := n.doc; d != nil && d.CheckMoved != nil {
		d.CheckMoved(n)
	}
}

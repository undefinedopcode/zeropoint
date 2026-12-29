package dom

import "golang.org/x/net/html/atom"

// The ::picker(select) of a drop-down <select> the page draws
// (appearance: base-select on it or its picker): a pseudo-element's node,
// in the flat tree between the select and what's in it, but for the
// button the select shows. Styling makes it.

// Picker is select sel's picker, or nil.
func Picker(sel *Node) *Node {
	if sel.inner != nil && IsPicker(sel.inner) {
		return sel.inner
	}
	return nil
}

// SetPicker gives select sel a picker, or takes it away; it says whether
// that's a change.
func SetPicker(sel *Node, on bool) bool {
	if on == (sel.inner != nil) {
		return false
	}
	if sel.inner = nil; on {
		sel.inner = NewPseudo(sel, &PseudoElement{Of: sel, Name: "picker", Arg: "select"})
	}
	return true
}

// IsPicker says whether n is a select's picker.
func IsPicker(n *Node) bool { return n.Pseudo != nil && n.Pseudo.Name == "picker" }

// PickerIn is the open picker n is in (or is), or nil.
func PickerIn(n *Node) *Node {
	for ; n != nil; n = FlatParent(n) {
		if IsPicker(n) {
			if n.Pseudo.Of.State&PickerOpen != 0 {
				return n
			}
			return nil
		}
	}
	return nil
}

// SelectButton is the <button> select sel shows in place of its option's
// text: its first child element, if that's one.
func SelectButton(sel *Node) *Node {
	for c := sel.FirstChild; c != nil; c = c.Next {
		if c.Type == ElementNode {
			if c.Is(atom.Button) {
				return c
			}
			return nil
		}
	}
	return nil
}

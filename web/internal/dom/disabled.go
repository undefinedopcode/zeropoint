package dom

import "golang.org/x/net/html/atom"

// IsFormControl says whether e is a form control that can be disabled.
func IsFormControl(e *Node) bool {
	if e.Namespace != "" {
		return false
	}
	switch e.Atom {
	case atom.Button, atom.Input, atom.Select, atom.Textarea, atom.Optgroup, atom.Option, atom.Fieldset:
		return true
	}
	return e.State&FormAssociated != 0
}

// Disabled says whether e is a form control that's disabled: itself, or
// by the fieldset, optgroup or select it's in.
func Disabled(e *Node) bool {
	if !IsFormControl(e) {
		return false
	}
	if e.HasAttr("disabled") {
		return true
	}
	if e.Atom == atom.Option {
		sel := SelectOf(e)
		return OptionDisabled(e) || sel != nil && Disabled(sel)
	}
	// Inside a disabled fieldset (but not its first legend).
	if e.Atom == atom.Optgroup {
		sel := SelectOf(e)
		return sel != nil && Disabled(sel)
	}
	for c, p := e, e.ParentElement(); p != nil; c, p = p, p.ParentElement() {
		if p.Is(atom.Fieldset) && p.HasAttr("disabled") && !firstLegend(p, c) {
			return true
		}
	}
	return false
}

// firstLegend says whether c is fieldset p's first <legend>.
func firstLegend(p, c *Node) bool {
	for k := p.FirstChild; k != nil; k = k.Next {
		if k.Is(atom.Legend) && k.Namespace == "" {
			return k == c
		}
	}
	return false
}

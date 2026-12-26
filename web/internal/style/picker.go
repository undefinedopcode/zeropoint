package style

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// appearance: base-select: a <select> the page draws, and its
// ::picker(select), each of its own appearance. What the user agent's
// sheet gives them, and what's in them, goes by it (:-zp-base-select…):
// they're styled again when it turns out to be another than was thought.

// baseOf is the select whose base appearance n's style says: n, or whose
// picker it is; nil for any other.
func baseOf(n *dom.Node) *dom.Node {
	switch {
	case n.Is(atom.Select):
		return n
	case dom.IsPicker(n):
		return n.Pseudo.Of
	}
	return nil
}

// pickerOf is n's picker, if it's a select with one.
func pickerOf(n *dom.Node) *dom.Node {
	if n == nil || !n.Is(atom.Select) {
		return nil
	}
	return dom.Picker(n)
}

// inBasePicker says whether n is in a select whose options have base
// appearance.
func inBasePicker(n *dom.Node) bool {
	sel := dom.SelectOf(n)
	return sel != nil && sel.State&dom.BasePicker != 0
}

// based notes the base appearance that n, a select or a picker, has in
// style s; it says whether that's another than s was made for.
func (st *Styler) based(n *dom.Node, s *Style) bool {
	sel := baseOf(n)
	if sel == nil {
		return false
	}
	is := dom.State(0)
	if s.Appearance == "base-select" {
		is = dom.BaseSelect | dom.BasePicker
	}
	flag := dom.BasePicker
	if n == sel {
		if flag = dom.BaseSelect; dom.ListBox(sel) {
			flag |= dom.BasePicker
		}
	}
	was := sel.State
	sel.State = sel.State&^flag | is&flag
	return sel.State != was
}

// pickered gives select sel, whose style (or its picker's: n) was just
// computed, the picker it has now, to be styled next; it says whether it
// had none before, or no longer has.
func (st *Styler) pickered(n, sel *dom.Node) (changed bool) {
	if n != sel {
		return false
	}
	list := dom.ListBox(sel)
	changed = dom.SetPicker(sel, !list && (sel.State&dom.BaseSelect != 0 || st.stylesPickers()))
	if p := dom.Picker(sel); p != nil {
		p.Dirty |= dom.StyleDirty // (its rules are the select's)
		sel.Dirty |= dom.ChildStyleDirty
	} else if !list {
		sel.State &^= dom.BasePicker
	}
	return changed
}

// stylesPickers says whether a page's sheet has rules for ::picker().
func (st *Styler) stylesPickers() bool {
	for _, rs := range st.pseudo["picker"] {
		for _, r := range rs {
			if r.origin == Author {
				return true
			}
		}
	}
	for _, sc := range st.scopes {
		found := false
		sc.each(func(set *ruleSet, _ int) { found = found || len(set.pseudo["picker"]) > 0 })
		if found {
			return true
		}
	}
	return false
}

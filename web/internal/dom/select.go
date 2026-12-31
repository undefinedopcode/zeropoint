package dom

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"
)

// Which of a <select>'s options are selected: each option's selectedness,
// kept as the standard has it (an option put in, taken out, enabled or
// given a selected attribute can change it), and the <selectedcontent>
// elements showing copies of the selected one.

// optBits are an option's: known is that on is its selectedness (till
// then it's whether it has a selected attribute); dirty that a script or
// the user set it, so its attribute no longer does.
type optBits uint8

const (
	optKnown optBits = 1 << iota
	optOn
	optDirty
)

// selectInfo is a settled <select>'s: its selected option (nil: none, or
// it's a multiple one, whose options say), and whether its
// <selectedcontent>s are to be updated.
type selectInfo struct {
	cur     *Node
	pending bool
	held    bool // all in it is going: what that does waits till it has
}

func isSelectedContent(n *Node) bool {
	return n.Type == ElementNode && n.Namespace == "" && n.Tag == "selectedcontent"
}

// Options are <select> sel's options, in order: those in it, or in its
// optgroups, whatever else they're wrapped in, but for those in another
// option, a nested optgroup, an <hr>, a <datalist> or another select.
func Options(sel *Node) []*Node {
	var out []*Node
	var walk func(n *Node, group bool)
	walk = func(n *Node, group bool) {
		for k := n.FirstChild; k != nil; k = k.Next {
			switch {
			case k.Type != ElementNode:
			case k.Is(atom.Option):
				out = append(out, k)
			case k.Is(atom.Hr), k.Is(atom.Datalist), k.Is(atom.Select), isSelectedContent(k):
			case k.Is(atom.Optgroup):
				if !group {
					walk(k, true)
				}
			case k.FirstChild != nil:
				walk(k, group)
			}
		}
	}
	walk(sel, false)
	return out
}

// SelectOf is the select that option o is one of, or nil.
func SelectOf(o *Node) *Node {
	group := o.Is(atom.Optgroup) // (or that an optgroup's in)
	for p := o.Parent; p != nil; p = p.Parent {
		switch {
		case p.Is(atom.Select):
			return p
		case p.Is(atom.Option), p.Is(atom.Hr), p.Is(atom.Datalist), isSelectedContent(p):
			return nil
		case p.Is(atom.Optgroup):
			if group {
				return nil
			}
			group = true
		}
	}
	return nil
}

// OptionGroup is the optgroup option o is in, or nil.
func OptionGroup(o *Node) *Node {
	for p := o.Parent; p != nil && p.Type == ElementNode; p = p.Parent {
		switch {
		case p.Is(atom.Optgroup):
			return p
		case p.Is(atom.Select), p.Is(atom.Option), p.Is(atom.Hr), p.Is(atom.Datalist):
			return nil
		}
	}
	return nil
}

// OptionDisabled says whether option o is disabled, itself or by its
// optgroup.
func OptionDisabled(o *Node) bool {
	if o.HasAttr("disabled") {
		return true
	}
	g := OptionGroup(o)
	return g != nil && g.HasAttr("disabled")
}

// SelectDisabled says whether an option or optgroup is disabled by the
// select it belongs to.
func SelectDisabled(n *Node) bool {
	sel := SelectOf(n)
	return sel != nil && sel.HasAttr("disabled")
}

// ListBox says whether select sel shows as a list box (multiple, or a
// size over 1), not a drop-down, which has one selected if it can.
func ListBox(sel *Node) bool { return sel.HasAttr("multiple") || sizeOver1(sel) }

func sizeOver1(sel *Node) bool {
	sz, err := strconv.Atoi(strings.TrimSpace(sel.Attr("size")))
	return err == nil && sz > 1
}

func (o *Node) optOn() bool {
	if o.opt&optKnown == 0 {
		return o.HasAttr("selected")
	}
	return o.opt&optOn != 0
}

func (o *Node) setOpt(on bool) {
	o.opt |= optKnown
	if on {
		o.opt |= optOn
	} else {
		o.opt &^= optOn
	}
}

// pickFrom is which of a select's options a single one has selected: the
// last that says so, or for a drop-down the first enabled.
func pickFrom(sel *Node, os []*Node) *Node {
	for i := len(os) - 1; i >= 0; i-- {
		if os[i].optOn() {
			return os[i]
		}
	}
	return firstEnabled(sel, os)
}

func firstEnabled(sel *Node, os []*Node) *Node {
	if sizeOver1(sel) {
		return nil
	}
	for _, o := range os {
		if !OptionDisabled(o) {
			return o
		}
	}
	return nil
}

// settle works out what's selected in sel as it is, once; from then on
// changes keep it.
func (sel *Node) settle() *selectInfo {
	if sel.sel != nil {
		return sel.sel
	}
	sel.sel = &selectInfo{}
	if !sel.HasAttr("multiple") {
		os := Options(sel)
		sel.sel.cur = pickFrom(sel, os)
		for _, o := range os {
			o.setOpt(o == sel.sel.cur)
		}
	}
	return sel.sel
}

// SelectedOption is sel's (first) selected option, or nil. It changes
// nothing (styling asks).
func SelectedOption(sel *Node) *Node {
	switch {
	case sel.HasAttr("multiple"):
		for _, o := range Options(sel) {
			if o.optOn() {
				return o
			}
		}
		return nil
	case sel.sel != nil:
		return sel.sel.cur
	}
	return pickFrom(sel, Options(sel))
}

// Selected says whether option o is selected. It changes nothing.
func Selected(o *Node) bool {
	sel := SelectOf(o)
	if sel == nil || sel.HasAttr("multiple") {
		return o.optOn()
	}
	return SelectedOption(sel) == o
}

// optChanged records, for styling and the select's drawing, that option
// o's selectedness changed.
func (sel *Node) optChanged(o *Node) {
	o.MarkStyle(false)
	if inv := o.styles(); inv != nil {
		v := o.Attr("selected")
		inv.AttrChanged(o, "selected", v, v)
	}
	sel.selectMoved()
}

func (sel *Node) selectMoved() {
	sel.ValidityChanged()
	sel.bump()
	if d := sel.doc; d != nil && d.SelectChanged != nil {
		d.SelectChanged(sel)
	}
}

// choose makes o (nil: none) single select sel's selected option; it
// says whether that's a change.
func (sel *Node) choose(o *Node) bool {
	in := sel.settle()
	old := in.cur
	if old == o {
		return false
	}
	in.cur = o
	if old != nil {
		old.setOpt(false)
		sel.optChanged(old)
	}
	if o != nil {
		o.setOpt(true)
		sel.optChanged(o)
	}
	return true
}

// ask gives a drop-down with none selected its first enabled option.
func (sel *Node) ask() bool {
	if sel.HasAttr("multiple") || sel.settle().cur != nil {
		return false
	}
	o := firstEnabled(sel, Options(sel))
	return o != nil && sel.choose(o)
}

// PickOption selects option o of sel alone (nil: none), as setting its
// value does, or the user choosing one.
func PickOption(sel, o *Node) {
	if o != nil {
		o.opt |= optDirty
	}
	if sel.HasAttr("multiple") {
		sel.settle()
		for _, x := range Options(sel) {
			if x.optOn() != (x == o) {
				x.setOpt(x == o)
				sel.optChanged(x)
			}
		}
		return
	}
	sel.choose(o)
	sel.UpdateSelectedContent()
}

// SetSelected sets option o's selectedness, as its selected property and
// the user toggling it in a multiple select do.
func SetSelected(o *Node, on bool) {
	sel := SelectOf(o)
	if sel != nil {
		sel.settle()
	}
	o.opt |= optDirty
	switch {
	case sel == nil:
		o.setOpt(on)
	case sel.HasAttr("multiple"):
		if o.optOn() != on {
			o.setOpt(on)
			sel.optChanged(o)
		}
	default:
		if on {
			sel.choose(o)
		} else if sel.sel.cur == o {
			if f := firstEnabled(sel, Options(sel)); f != nil {
				sel.choose(f)
			} else {
				sel.choose(nil)
			}
		}
		sel.UpdateSelectedContent()
	}
}

// ResetSelect has sel's options selected as their attributes say, as its
// form's reset does.
func ResetSelect(sel *Node) {
	sel.settle()
	os := Options(sel)
	for _, o := range os {
		o.opt &^= optDirty
	}
	if sel.HasAttr("multiple") {
		for _, o := range os {
			if on := o.HasAttr("selected"); on != o.optOn() {
				o.setOpt(on)
				sel.optChanged(o)
			}
		}
		return
	}
	var pick *Node
	for _, o := range os {
		if o.HasAttr("selected") {
			pick = o
		}
	}
	if pick == nil {
		pick = firstEnabled(sel, os)
	}
	sel.choose(pick)
	sel.UpdateSelectedContent()
}

// selectAbove is the nearest select n is, or is in.
func (n *Node) selectAbove() *Node {
	for ; n != nil; n = n.Parent {
		if n.Is(atom.Select) {
			return n
		}
	}
	return nil
}

// selectAbove0 is the select n is in.
func (n *Node) selectAbove0() *Node { return n.Parent.selectAbove() }

// noteAttr notes that an element of d's has an attribute of that name.
func (d *Document) noteAttr(name string) {
	switch name {
	case "autofocus":
		d.Autofocus = true
	case "form":
		d.formAttrs = true
	case "inert":
		d.Inerts = true
	case "interestfor":
		d.Interests = true
	}
}

// selectMade notes n, now d's.
func (d *Document) selectMade(n *Node) {
	if d != nil {
		for i := range n.Attrs {
			d.noteAttr(n.Attrs[i].Name)
		}
	}
	if d != nil && !d.selectedContents && len(n.Tag) == len("selectedcontent") && isSelectedContent(n) {
		d.selectedContents = true
	}
}

// selectPart says whether c, put in or taken out, may matter to a select
// around it.
func selectPart(c *Node) bool {
	return c.Type == ElementNode && (c.FirstChild != nil || c.Is(atom.Option) || isSelectedContent(c))
}

// selectInserting is the settled select c is about to go in by n, or nil
// if it's in none, or can't matter.
func (n *Node) selectInserting(c *Node) *Node {
	if !selectPart(c) {
		return nil
	}
	sel := n.selectAbove()
	if sel != nil {
		sel.settle()
	}
	return sel
}

// selectInserted does what c, now in sel (nil: none), does to what's
// selected. Selects that came in c, if they're in the document now, show
// their selected options.
func (c *Node) selectInserted(sel *Node) {
	d := c.doc
	if sel != nil {
		changed, content := false, false
		multiple := sel.HasAttr("multiple")
		c.Walk(func(x *Node) bool {
			switch {
			case x.Is(atom.Option):
				if SelectOf(x) == sel && !multiple {
					if x.optOn() && sel.sel.cur != x {
						changed = sel.choose(x)
					} else if x.opt&optKnown == 0 {
						x.setOpt(x == sel.sel.cur)
					}
				}
				return false
			case isSelectedContent(x):
				content = content || x.selectedContentOf() == sel
			case x.Is(atom.Select):
				return x == c
			}
			return true
		})
		if !multiple && sel.sel.cur == nil {
			changed = sel.ask() || changed
		}
		if changed || content || sel.sel.pending {
			switch {
			case d != nil && d.parsing: // (once all that's come is in)
			case d != nil && d.Moving:
				sel.queueContent()
			case sel.Connected():
				sel.UpdateSelectedContent()
			}
		}
		return
	}
	if d == nil || !d.selectedContents || c.FirstChild == nil || !c.Connected() {
		return
	}
	var in []*Node
	c.Walk(func(x *Node) bool {
		if x.Is(atom.Select) {
			in = append(in, x)
		}
		return true
	})
	for _, s := range in {
		s.UpdateSelectedContent()
	}
}

// RemoveChildren takes everything out of n (as one removal, to a select
// it's in).
func (n *Node) RemoveChildren() {
	if n.FirstChild == nil {
		return
	}
	sel := n.selectAbove()
	if sel != nil && !sel.settle().held {
		sel.sel.held = true
		defer func() {
			sel.sel.held = false
			sel.selectRemoved()
		}()
	}
	d := n.doc
	for n.FirstChild != nil {
		if d != nil {
			d.Clearing = n.FirstChild.Next != nil
		}
		n.RemoveChild(n.FirstChild)
	}
}

// InitSelected gives option o the selectedness new Option() was asked
// for: till its attribute changes.
func InitSelected(o *Node, on bool) { o.setOpt(on) }

// selectRemoved does what taking something out of sel does to what's
// selected in it.
func (sel *Node) selectRemoved() {
	in := sel.sel
	if in.held || sel.HasAttr("multiple") {
		return
	}
	changed := false
	if in.cur != nil && SelectOf(in.cur) != sel {
		in.cur = nil // (it stays selected, wherever it goes)
		sel.selectMoved()
		changed = true
	}
	if sel.ask() || changed {
		sel.queueContent()
	}
}

// selectAttr does what n's attribute, set or removed (it was there if
// had), does to what's selected.
func (n *Node) selectAttr(name string, had bool) {
	if n.Type != ElementNode || n.Namespace != "" {
		return
	}
	switch n.Atom {
	case atom.Option:
		has := n.HasAttr(name)
		switch {
		case name == "selected" && has != had && n.opt&optDirty == 0:
			sel := SelectOf(n)
			switch {
			case sel == nil:
				n.setOpt(has)
				return
			case sel.HasAttr("multiple"):
				n.setOpt(has)
				sel.optChanged(n)
				return
			case sel.sel == nil:
				sel.settle()
				sel.optChanged(n)
				sel.UpdateSelectedContent()
				return
			}
			changed := false
			if has {
				changed = sel.choose(n)
			} else if sel.sel.cur == n {
				changed = sel.choose(firstEnabled(sel, Options(sel)))
			}
			if changed {
				sel.UpdateSelectedContent()
			}
		case name == "disabled" && had && !has:
			if sel := SelectOf(n); sel != nil && sel.ask() {
				sel.UpdateSelectedContent()
			}
		}
	case atom.Optgroup:
		if name == "disabled" && had && !n.HasAttr(name) {
			if sel := n.selectAbove(); sel != nil && sel.ask() {
				sel.UpdateSelectedContent()
			}
		}
	case atom.Select:
		if name != "multiple" && name != "size" || n.sel == nil {
			return
		}
		if n.HasAttr("multiple") {
			n.sel.cur = nil // (its options say)
			return
		}
		was := name == "multiple" && had
		if was {
			// The first selected stays.
			for _, o := range Options(n) {
				switch on := o.optOn(); {
				case on && n.sel.cur == nil:
					n.sel.cur = o
				case on:
					o.setOpt(false)
					n.optChanged(o)
				}
			}
		}
		if n.ask() || was {
			n.UpdateSelectedContent()
		}
	}
}

// selectedContentOf is the select whose selected option <selectedcontent>
// n shows; nil if it shows none: it's in no select, in more than one, in
// an option or in another.
func (n *Node) selectedContentOf() *Node {
	var sel *Node
	for p := n.Parent; p != nil; p = p.Parent {
		switch {
		case p.Is(atom.Select):
			if sel != nil {
				return nil
			}
			sel = p
		case p.Is(atom.Option), isSelectedContent(p):
			return nil
		}
	}
	return sel
}

// queueContent has sel's <selectedcontent>s updated in a while (a
// microtask), once.
func (sel *Node) queueContent() {
	d := sel.doc
	if d == nil || !d.selectedContents || sel.sel.pending {
		return
	}
	sel.sel.pending = true
	run := func() {
		if sel.sel.pending {
			sel.UpdateSelectedContent()
		}
	}
	if d.QueueSelect == nil {
		run()
		return
	}
	d.QueueSelect(run)
}

// UpdateSelectedContent has sel's <selectedcontent>s show its selected
// option: a copy of what's in it.
func (sel *Node) UpdateSelectedContent() {
	in := sel.settle()
	in.pending = false
	if sel.doc == nil || !sel.doc.selectedContents || sel.HasAttr("multiple") {
		return
	}
	var cs []*Node
	sel.Walk(func(x *Node) bool {
		if isSelectedContent(x) && x.selectedContentOf() == sel {
			cs = append(cs, x)
		}
		return true
	})
	for _, c := range cs {
		if c.selectedContentOf() != sel {
			continue
		}
		kids := optionCopy(in.cur)
		c.RemoveChildren()
		for _, k := range kids {
			c.AppendChild(k)
		}
	}
}

// optionCopy is a copy of what's in option o (nil: nothing), without
// what would run or load again.
func optionCopy(o *Node) []*Node {
	if o == nil {
		return nil
	}
	c := o.clone(o.doc, true, nil)
	var drop []*Node
	c.WalkShadow(func(x *Node) bool {
		if x.Type == ElementNode {
			switch x.Tag {
			case "script", "iframe", "frame", "embed", "object":
				drop = append(drop, x)
				return false
			}
		}
		return true
	})
	for _, x := range drop {
		x.Parent.unlink(x)
	}
	var kids []*Node
	for k := c.FirstChild; k != nil; k = c.FirstChild {
		c.unlink(k)
		k.Parent, k.Prev, k.Next = nil, nil, nil
		kids = append(kids, k)
	}
	return kids
}

// parsedSelects settles the selects among ns, just parsed, and gives
// their <selectedcontent>s their copies: quietly, for nodes nobody's been
// told of.
func parsedSelects(ns []*Node) {
	for _, sel := range ns {
		in := sel.settle()
		if sel.doc == nil || !sel.doc.selectedContents || sel.HasAttr("multiple") {
			continue
		}
		var cs []*Node
		sel.Walk(func(x *Node) bool {
			if isSelectedContent(x) && x.selectedContentOf() == sel {
				cs = append(cs, x)
			}
			return true
		})
		for _, c := range slices.Backward(cs) {
			for c.FirstChild != nil {
				k := c.FirstChild
				c.unlink(k)
				k.Parent, k.Prev, k.Next = nil, nil, nil
			}
			for _, k := range optionCopy(in.cur) {
				c.appendRaw(k)
			}
			c.Dirty |= ChildStyleDirty | ChildLayoutDirty
		}
	}
}

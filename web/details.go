package web

// <details> as HTML has it: its summary opens and closes it, a toggle
// event follows each change of its open attribute (one for several in a
// task), and of those with a name only one is open at a time.

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// summaryDetails is the <details> whose summary n is in (its first
// <summary> child), or nil.
func summaryDetails(n *dom.Node) *dom.Node {
	for x := element(n); x != nil && x.Type == dom.ElementNode; x = dom.FlatParentElement(x) {
		if x == n && x.Is(atom.Details) && x.Namespace == "" && !x.HasAttr("open") && !hasSummary(x) {
			return x // (closed, all that shows of it is the browser's own)
		}
		if !x.Is(atom.Summary) || x.Namespace != "" {
			continue
		}
		d := x.Parent
		if d == nil || !d.Is(atom.Details) || d.Namespace != "" {
			return nil
		}
		for ch := d.FirstChild; ch != nil; ch = ch.Next {
			if ch.Type == dom.ElementNode && ch.Is(atom.Summary) && ch.Namespace == "" {
				if ch == x {
					return d
				}
				return nil
			}
		}
	}
	return nil
}

// hasSummary says whether <details> d has a summary.
func hasSummary(d *dom.Node) bool {
	for ch := d.FirstChild; ch != nil; ch = ch.Next {
		if ch.Type == dom.ElementNode && ch.Is(atom.Summary) && ch.Namespace == "" {
			return true
		}
	}
	return false
}

// toggleDetails opens d, or closes it.
func toggleDetails(d *dom.Node) {
	if d.HasAttr("open") {
		d.RemoveAttr("open")
	} else {
		d.SetAttr("open", "")
	}
}

// detailsInserted closes the open <details> in n, just inserted (or
// named), that are in a group with one that's open already.
func (e *scriptEnv) detailsInserted(n *dom.Node) {
	n.Walk(func(d *dom.Node) bool {
		if !d.Is(atom.Details) || d.Namespace != "" || !d.HasAttr("open") || d.Attr("name") == "" {
			return true
		}
		if d.RootOf().Find(func(x *dom.Node) bool {
			return x != d && x.Is(atom.Details) && x.Namespace == "" && x.HasAttr("open") && x.Attr("name") == d.Attr("name")
		}) != nil {
			d.RemoveAttr("open")
		}
		return true
	})
}

// detailsToggled: d's open attribute came (or went; wasOpen says which
// it was).
func (e *scriptEnv) detailsToggled(d *dom.Node, wasOpen bool) {
	open := d.HasAttr("open")
	if open == wasOpen {
		return
	}
	if name := d.Attr("name"); open && name != "" {
		root := d
		for root.Parent != nil {
			root = root.Parent
		}
		root.Walk(func(x *dom.Node) bool {
			if x != d && x.Is(atom.Details) && x.Namespace == "" && x.HasAttr("open") && x.Attr("name") == name {
				x.RemoveAttr("open")
			}
			return true
		})
	}
	if _, queued := e.toggles[d]; queued {
		return // (the queued event reports the state it ends in)
	}
	if e.toggles == nil {
		e.toggles = map[*dom.Node]bool{}
	}
	e.toggles[d] = wasOpen
	e.post(func() {
		was := e.toggles[d]
		delete(e.toggles, d)
		state := func(o bool) string {
			if o {
				return "open"
			}
			return "closed"
		}
		e.fire(d, &jsEvent{typ: "toggle", kind: "ToggleEvent", trusted: true,
			init: map[string]any{"oldState": state(was), "newState": state(d.HasAttr("open"))}})
	})
}

// keyClick is a click the keyboard made on n (Enter or Space): its click
// event, then what a click does.
func (z *Zero) keyClick(n *dom.Node) {
	if z.scriptsOn() != nil {
		z.clickOn(n, true)
		return
	}
	if _, done := z.clickThen(pathOf(n), func() bool { return true }); !done {
		z.pageClick(n)
	}
}

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// offsetParent is n's offsetParent: the nearest positioned ancestor, or
// table cell or table when n's not positioned, or body; nil for a fixed
// element (or one out of the tree). It's looked for as they're laid out,
// through slots, but what's in a shadow tree n isn't in isn't said.
func offsetParent(n *dom.Node) *dom.Node {
	if n.Is(atom.Body) || !n.Connected() {
		return nil
	}
	holds := func(p *dom.Node) bool {
		c := style.Of(p)
		return c != nil && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayRuby && c.Display.Kind != style.DisplayNone && layout.HoldsFixed(c.Style)
	}
	held := func(p *dom.Node) bool { // (whether a fixed one's in something that holds it)
		for p = dom.FlatParentElement(p); p != nil; p = dom.FlatParentElement(p) {
			if holds(p) {
				return true
			}
		}
		return false
	}
	static, fixed := true, false
	if c := style.Of(n); c != nil {
		static, fixed = c.Position == "static", c.Position == "fixed"
	}
	if fixed && (n.State&dom.InTop != 0 || !held(n)) {
		return nil
	}
	seen, root := true, n.RootOf()
	for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
		if r := p.RootOf(); r != root {
			root, seen = r, inShadowIncluding(r, n)
		}
		c := style.Of(p)
		if !seen {
			if c != nil && c.Position == "fixed" && !held(p) {
				return nil
			}
			fixed = fixed && !holds(p) // (what holds it isn't said: the next will do)
			continue
		}
		switch {
		case holds(p):
			return p
		case fixed:
		case c != nil && c.Position != "static", p.Is(atom.Body), static && (p.Is(atom.Td) || p.Is(atom.Th) || p.Is(atom.Table)):
			return p
		}
	}
	return nil
}

package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// offsetParent is n's offsetParent: the nearest positioned ancestor, or
// table cell or table when n's not positioned, or body; nil for a fixed
// element (or one out of the tree).
func offsetParent(n *dom.Node) *dom.Node {
	holds := func(p *dom.Node) bool {
		c := style.Of(p)
		return c != nil && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayRuby && c.Display.Kind != style.DisplayNone && layout.HoldsFixed(c.Style)
	}
	if c := style.Of(n); c != nil && c.Position == "fixed" {
		if n.State&(dom.Modal|dom.PopoverOpen|dom.Fullscreen) != 0 {
			return nil
		}
		for p := n.Parent; p != nil && p.Type == dom.ElementNode; p = p.Parent {
			if holds(p) {
				return p
			}
		}
		return nil
	}
	static := true
	if c := style.Of(n); c != nil && c.Position != "static" {
		static = false
	}
	for p := n.Parent; p != nil && p.Type == dom.ElementNode; p = p.Parent {
		if c := style.Of(p); c != nil && c.Position != "static" || p.Is(atom.Body) || holds(p) {
			return p
		}
		if static && (p.Is(atom.Td) || p.Is(atom.Th) || p.Is(atom.Table)) {
			return p
		}
	}
	return nil
}

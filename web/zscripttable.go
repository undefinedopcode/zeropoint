//go:build !sobek

package web

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// Tables' properties (HTMLTableElement, HTMLTableSectionElement,
// HTMLTableRowElement, HTMLTableCellElement): their rows, sections and
// cells, and where a row or cell is among them. On the shared HTMLElement
// prototype, as the form controls' are; the methods that add and take
// away rows and cells are the prelude's.

// isSection says whether n is a thead, tbody or tfoot.
func isSection(n *dom.Node) bool {
	return n.Is(atom.Thead) || n.Is(atom.Tbody) || n.Is(atom.Tfoot)
}

// childrenIs are n's element children with tag a.
func childrenIs(n *dom.Node, a atom.Atom) []*dom.Node {
	var out []*dom.Node
	for _, c := range children(n) {
		if c.Is(a) {
			out = append(out, c)
		}
	}
	return out
}

// tableRows are a table's rows: its theads', its own and its tbodies',
// then its tfoots'; or a section's, its own.
func tableRows(n *dom.Node) []*dom.Node {
	if !n.Is(atom.Table) {
		return childrenIs(n, atom.Tr)
	}
	var out []*dom.Node
	for _, c := range childrenIs(n, atom.Thead) {
		out = append(out, childrenIs(c, atom.Tr)...)
	}
	for _, c := range children(n) {
		switch {
		case c.Is(atom.Tr):
			out = append(out, c)
		case c.Is(atom.Tbody):
			out = append(out, childrenIs(c, atom.Tr)...)
		}
	}
	for _, c := range childrenIs(n, atom.Tfoot) {
		out = append(out, childrenIs(c, atom.Tr)...)
	}
	return out
}

// rowCells are a row's cells (td and th).
func rowCells(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	for _, c := range children(n) {
		if c.Is(atom.Td) || c.Is(atom.Th) {
			out = append(out, c)
		}
	}
	return out
}

// firstChildIs is n's first element child with tag a, or nil.
func firstChildIs(n *dom.Node, a atom.Atom) *dom.Node {
	for _, c := range children(n) {
		if c.Is(a) {
			return c
		}
	}
	return nil
}

func indexOf(ns []*dom.Node, n *dom.Node) int {
	for i, x := range ns {
		if x == n {
			return i
		}
	}
	return -1
}

func (e *scriptEnv) setupTables() {
	html := e.protos["HTMLElement"]
	e.acc(html, "rows", func(n *dom.Node) any {
		if n.Is(atom.Table) || isSection(n) {
			return e.live(n, "HTMLCollection", "rows", true, tableRows)
		}
		v, _ := attrValue(n, "rows") // a textarea's
		i, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0
		}
		return i
	}, func(n *dom.Node, v js.Value) {
		if !n.Is(atom.Table) && !isSection(n) {
			n.SetAttr("rows", strconv.Itoa(int(v.ToInteger())))
		}
	})
	e.acc(html, "tBodies", func(n *dom.Node) any {
		if !n.Is(atom.Table) {
			return nil
		}
		return e.live(n, "HTMLCollection", "tBodies", true, func(n *dom.Node) []*dom.Node { return childrenIs(n, atom.Tbody) })
	}, nil)
	for name, a := range map[string]atom.Atom{"tHead": atom.Thead, "tFoot": atom.Tfoot, "caption": atom.Caption} {
		e.acc(html, name, func(n *dom.Node) any {
			if !n.Is(atom.Table) {
				return nil
			}
			if c := firstChildIs(n, a); c != nil {
				return c
			}
			return nil
		}, nil)
	}
	e.acc(html, "cells", func(n *dom.Node) any {
		if !n.Is(atom.Tr) {
			return nil
		}
		return e.live(n, "HTMLCollection", "cells", true, rowCells)
	}, nil)
	e.acc(html, "rowIndex", func(n *dom.Node) any {
		p := n.Parent
		if !n.Is(atom.Tr) || p == nil {
			return -1
		}
		if isSection(p) {
			p = p.Parent
		}
		if p == nil || !p.Is(atom.Table) {
			return -1
		}
		return indexOf(tableRows(p), n)
	}, nil)
	e.acc(html, "sectionRowIndex", func(n *dom.Node) any {
		if p := n.Parent; n.Is(atom.Tr) && p != nil && (p.Is(atom.Table) || isSection(p)) {
			return indexOf(tableRows(p), n)
		}
		return -1
	}, nil)
	e.acc(html, "cellIndex", func(n *dom.Node) any {
		if p := n.Parent; (n.Is(atom.Td) || n.Is(atom.Th)) && p != nil && p.Is(atom.Tr) {
			return indexOf(rowCells(p), n)
		}
		return -1
	}, nil)
}

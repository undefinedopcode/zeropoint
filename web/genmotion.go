package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Motion of ::before and ::after: each that has any gets a node of its own
// (a dom.PseudoElement's, which nothing walking the document finds), for
// its transitions and animations to be kept and stepped by as elements'
// are. Its steps go into its element's computed style.

// generatedNames are the pseudo-elements that move, in the order their
// animations are listed.
var generatedNames = [2]string{"before", "after"}

// notShown is the style of a pseudo-element that makes no box.
var notShown = &style.Style{Display: style.Display{Kind: style.DisplayNone}}

// generated says whether n is a ::before's or ::after's node.
func generated(n *dom.Node) bool {
	return n.Pseudo != nil && (n.Pseudo.Name == "before" || n.Pseudo.Name == "after")
}

// generatedOf is where c has the style of its pseudo-element name.
func generatedOf(c *style.Computed, name string) **style.Style {
	if name == "before" {
		return &c.Before
	}
	return &c.After
}

// genNode is the node n's pseudo-element name moves by, made if there's
// none yet.
func (m *motion) genNode(n *dom.Node, name string) *dom.Node {
	i := 0
	if name == "after" {
		i = 1
	}
	if m.gen == nil {
		m.gen = map[*dom.Node]*[2]*dom.Node{}
	}
	g := m.gen[n]
	if g == nil {
		g = &[2]*dom.Node{}
		m.gen[n] = g
	}
	if g[i] == nil {
		g[i] = dom.NewPseudo(n, &dom.PseudoElement{Of: n, Name: name})
	}
	return g[i]
}

// genStyled is styled for n's ::before and ::after.
func (m *motion) genStyled(n *dom.Node, old, c *style.Computed) {
	have := m.gen[n]
	for i, name := range generatedNames {
		now, was := *generatedOf(c, name), (*style.Style)(nil)
		if old != nil {
			was = *generatedOf(old, name)
		}
		if (have == nil || have[i] == nil) && (was == nil || !was.Moves()) && (now == nil || !now.Moves()) {
			continue
		}
		g := m.genNode(n, name)
		ch := style.Change{Node: g, New: &style.Computed{Style: now}}
		if now == nil {
			ch.New.Style = notShown
		}
		if old != nil {
			ch.Old = &style.Computed{Style: was}
			if was == nil {
				ch.Old.Style = notShown
			}
		}
		g.Style = ch.New
		if m.els[g] != nil || len(m.scripts[g]) > 0 || ch.Old != nil && ch.Old.Moves() || ch.New.Moves() {
			m.pending = append(m.pending, ch)
		}
	}
}

// genStep puts a step of pseudo-element g's, from shown to next, into its
// element's style.
func genStep(g *dom.Node, shown, next *style.Style) (ch style.Change, ok bool) {
	of := g.Pseudo.Of
	c := style.Of(of)
	if c == nil {
		return ch, false
	}
	at := generatedOf(c, g.Pseudo.Name)
	if *at == nil {
		return ch, false
	}
	whole := func() *style.Computed {
		return &style.Computed{Style: c.Style, Before: c.Before, After: c.After, Marker: c.Marker}
	}
	ch = style.Change{Node: of, Old: whole()}
	*at = next
	of.MarkBox()
	ch.New = whole()
	return ch, true
}

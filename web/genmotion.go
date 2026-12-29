package web

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Motion of ::before and ::after (and the others below): each that has any gets a node of its own
// (a dom.PseudoElement's, which nothing walking the document finds), for
// its transitions and animations to be kept and stepped by as elements'
// are. Its steps go into its element's computed style.

// generatedNames are the pseudo-elements that move, in the order their
// animations are listed.
var generatedNames = [6]string{"marker", "before", "after", "checkmark", "picker-icon", "backdrop"}

// notShown is the style of a pseudo-element that makes no box.
var notShown = &style.Style{Display: style.Display{Kind: style.DisplayNone}}

// generated says whether n is a generated box's (a ::before's…) node.
func generated(n *dom.Node) bool {
	return n.Pseudo != nil && slices.Contains(generatedNames[:], n.Pseudo.Name)
}

// transitional says whether n is a view transition's pseudo-element's.
func transitional(n *dom.Node) bool {
	return n.Pseudo != nil && strings.HasPrefix(n.Pseudo.Name, "view-transition")
}

// generatedOf is where c has the style of its pseudo-element name.
func generatedOf(c *style.Computed, name string) **style.Style {
	switch name {
	case "marker":
		return &c.Marker
	case "backdrop":
		return &c.Backdrop
	case "before":
		return &c.Before
	case "checkmark":
		return &c.Check
	case "picker-icon":
		return &c.Icon
	}
	return &c.After
}

// genNode is the node n's pseudo-element name moves by, made if there's
// none yet.
func (m *motion) genNode(n *dom.Node, name string) *dom.Node {
	i := slices.Index(generatedNames[:], name)
	if m.gen == nil {
		m.gen = map[*dom.Node]*[len(generatedNames)]*dom.Node{}
	}
	g := m.gen[n]
	if g == nil {
		g = &[len(generatedNames)]*dom.Node{}
		m.gen[n] = g
	}
	if g[i] == nil {
		g[i] = dom.NewPseudo(n, &dom.PseudoElement{Of: n, Name: name})
	}
	return g[i]
}

// genStyled is styled for n's generated boxes.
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
	ch = style.Change{Node: of, Old: c.With(c.Style)}
	*at = next
	of.MarkBox()
	ch.New = c.With(c.Style)
	return ch, true
}

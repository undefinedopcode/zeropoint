package style

import (
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// Hider says what the user has hidden of a page, beyond the style sheets
// of theirs: so many classes and IDs that rules for them would be most of
// the Styler's. What it hides has display: none !important, the user's.
type Hider interface {
	Class(name string) bool // elements of a class (not in shadow trees)
	ID(name string) bool    // the elements with an ID
	Link(href string) bool  // <a>s with an href
	Element(n *dom.Node) bool
}

var hideDecl = sync.OnceValue(func() *decl {
	st := &Styler{initial: initialStyle()}
	return &st.prepare(css.ParseDecls("display: none !important"))[0]
})

func (st *Styler) hidden(n *dom.Node, inShadow bool) bool {
	if !inShadow {
		if id := n.ID(); id != "" && st.Hider.ID(id) {
			return true
		}
		for _, c := range n.Classes() {
			if st.Hider.Class(c) {
				return true
			}
		}
	}
	if n.Is(atom.A) && n.Namespace == "" {
		return st.Hider.Link(n.Attr("href"))
	}
	return st.Hider.Element(n)
}

// hiderAttr marks n if a change of its class, ID or href changes whether
// it's hidden.
func (st *Styler) hiderAttr(n *dom.Node, name, old, value string) {
	hides := func(v string) bool {
		switch name {
		case "id":
			return st.Hider.ID(v)
		case "href":
			return n.Is(atom.A) && st.Hider.Link(v)
		}
		for _, c := range strings.Fields(v) {
			if st.Hider.Class(c) {
				return true
			}
		}
		return false
	}
	if hides(old) != hides(value) {
		n.MarkStyle(false)
	}
}

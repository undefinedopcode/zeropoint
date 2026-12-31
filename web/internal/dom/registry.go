package dom

import "strings"

// Custom element registries: which registry an element's (or a shadow
// root's) custom elements are defined in. Nearly all are their document's
// global one, and nodes say nothing about it; what's otherwise (a scoped
// registry, none, or an upgraded element's definition) is in Node.ce.

// Registry is a custom element registry.
type Registry struct {
	// Scoped is one scripts made (new CustomElementRegistry), not a
	// window's own.
	Scoped bool
	// Host is what the script engine keeps for it.
	Host any
}

// CEState is an element's custom element state, beyond Custom.
type CEState uint8

const (
	CEUndefined CEState = iota // (or uncustomized)
	CEFailed
	CEPrecustomized
	CECustom
)

// ceInfo is what a node has of its own about custom elements.
type ceInfo struct {
	reg  *Registry // nil: none
	own  bool      // reg is what it has; else it's its document's global one
	keep bool      // "keep custom element registry null"
	st   CEState
	def  any
	is   string // its is value
	isOK bool   // it has one
	// queue is the reactions waiting to run for it.
	queue []func()
	// form is the form the parser gave it, though it isn't in it, and
	// owned those a form was given (see FormOwner).
	form  *Node
	owned []*Node
	// given are what slot.assign gave a slot, slot the slot that was given
	// a node so.
	given []*Node
	slot  *Node
}

// DropIsValue takes n's is value back (markup being sanitized).
func (n *Node) DropIsValue() {
	if n.ce != nil {
		n.ce.is, n.ce.isOK = "", false
	}
}

// React puts f after the custom element reactions waiting for n.
func (n *Node) React(f func()) { n.info().queue = append(n.ce.queue, f) }

// NextReaction takes the first of the reactions waiting (nil: none).
func (n *Node) NextReaction() func() {
	if n.ce == nil || len(n.ce.queue) == 0 {
		return nil
	}
	f := n.ce.queue[0]
	n.ce.queue = n.ce.queue[1:]
	return f
}

// DropReactions forgets those waiting.
func (n *Node) DropReactions() {
	if n.ce != nil {
		n.ce.queue = nil
	}
}

// IsValue is the name of the customized built-in n is (or may be), as it
// was made: its is attribute when it was parsed, or createElement's.
func (n *Node) IsValue() (string, bool) {
	if n.ce == nil {
		return "", false
	}
	return n.ce.is, n.ce.isOK
}

// SetIsValue sets IsValue.
func (n *Node) SetIsValue(s string) { n.info().is, n.ce.isOK = s, true }

// global is d's registry, if it's a window's (nil: none, or scoped).
func (d *Document) global() *Registry {
	if d != nil && d.Reg != nil && !d.Reg.Scoped {
		return d.Reg
	}
	return nil
}

// Registry is n's custom element registry (an element's, a shadow root's
// or a document's), or nil.
func (n *Node) Registry() *Registry {
	if n.Type == DocumentNode {
		if n.doc == nil {
			return nil
		}
		return n.doc.Reg
	}
	if n.ce != nil && n.ce.own {
		return n.ce.reg
	}
	if n.Type == ElementNode || n.sr != nil {
		return n.doc.global()
	}
	return nil
}

// RegistryIn is what n's Registry will be once it's in d.
func (n *Node) RegistryIn(d *Document) *Registry {
	if n.ce != nil && n.ce.own {
		return n.ce.reg
	}
	return d.global()
}

// SetRegistry makes r (nil: none) n's registry.
func (n *Node) SetRegistry(r *Registry) {
	if n.Type == DocumentNode {
		if n.doc != nil {
			n.doc.Reg = r
		}
		return
	}
	if r == n.doc.global() && (r != nil || !n.KeepsNull()) {
		if n.ce != nil {
			n.ce.reg, n.ce.own = nil, false
		}
		return
	}
	n.info().reg, n.ce.own = r, true
}

func (n *Node) info() *ceInfo {
	if n.ce == nil {
		n.ce = &ceInfo{}
	}
	return n.ce
}

// KeepsNull says whether n keeps having no registry when it's cloned or
// adopted (the customelementregistry attribute, as it was parsed).
func (n *Node) KeepsNull() bool { return n.ce != nil && n.ce.keep }

// SetKeepsNull sets KeepsNull.
func (n *Node) SetKeepsNull(on bool) {
	if on || n.ce != nil {
		n.info().keep = on
	}
}

// CEState is element n's custom element state.
func (n *Node) CEState() CEState {
	if n.ce == nil {
		return CEUndefined
	}
	return n.ce.st
}

// Definition is what n was upgraded by, as SetDefinition had it.
func (n *Node) Definition() any {
	if n.ce == nil {
		return nil
	}
	return n.ce.def
}

// SetDefinition notes n's custom element state and definition.
func (n *Node) SetDefinition(st CEState, def any) {
	i := n.info()
	i.st, i.def = st, def
	n.SetState(Custom, st == CECustom)
	if inv := n.styles(); inv != nil {
		inv.StateChanged(n, Custom)
	}
}

// globalOf is r if it's a window's own registry, or nil.
func globalOf(r *Registry) *Registry {
	if r != nil && !r.Scoped {
		return r
	}
	return nil
}

// fragment says whether n is a DocumentFragment that's no shadow root.
func (n *Node) fragment() bool { return n.Type == FragmentNode && n.host == nil }

// adoptRegistry gives x, now in d (in from before), the registry it has
// there: one that was a window's, or none, is d's window's (or what x's
// parent has, if x had none, unless x is the top of what's adopted).
func (x *Node) adoptRegistry(from, d *Document, top bool) {
	if x.ce == nil && (top || x.Parent == nil || x.Parent.ce == nil || from.global() != nil) {
		return // (its document's, as before)
	}
	if x.Type != ElementNode && x.sr == nil {
		return
	}
	had := from.global()
	if x.ce != nil && x.ce.own {
		had = x.ce.reg
	}
	if had != nil && had.Scoped {
		return
	}
	if had == nil && x.KeepsNull() {
		x.ce.reg, x.ce.own = nil, true
		return
	}
	r := d.global()
	if had == nil && x.Type == ElementNode && !top && x.Parent != nil && !x.Parent.fragment() {
		r = globalOf(x.Parent.Registry())
	}
	x.SetRegistry(r)
}

// cloneRegistry gives c, a copy of n made in d, its registry: n's, but
// for a window's d's, and fallback if n has none.
func (n *Node) cloneRegistry(c *Node, d *Document, fallback *Registry) {
	r := n.Registry()
	if r == nil && !n.KeepsNull() {
		r = fallback
	}
	if r != nil && !r.Scoped {
		r = d.global()
	}
	c.SetKeepsNull(n.KeepsNull())
	c.SetRegistry(r)
}

// parsedRegistries gives the elements under n, just parsed, their
// registries: their parents', and none for those with the
// customelementregistry attribute.
func (n *Node) parsedRegistries() {
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type != ElementNode {
			continue
		}
		if c.Namespace == "" && c.HasAttr("customelementregistry") {
			c.SetKeepsNull(true)
			c.info().reg, c.ce.own = nil, true
		} else if n.ce != nil && n.ce.own {
			// (none, said to be: the document's may not be known yet)
			c.info().reg, c.ce.own = n.ce.reg, true
		}
		if s := c.shadow; s != nil {
			s.parsedRegistries()
		}
		if s := c.content; s != nil {
			s.parsedRegistries()
		}
		c.parsedRegistries()
	}
}

// writesNull says whether n is serialized with a customelementregistry
// attribute it hasn't: its registry isn't what it would inherit when
// parsed, and is none, or a scoped one.
func (n *Node) writesNull() bool {
	if n.ce == nil && (n.Parent == nil || n.Parent.ce == nil) || n.Namespace != "" || n.HasAttr("customelementregistry") {
		return false
	}
	r := n.Registry()
	if globalOf(r) != nil {
		return false
	}
	p := n.Parent
	if p == nil || p.fragment() {
		return n.doc == nil || r != n.doc.Reg
	}
	return r != p.Registry()
}

// WritesNull is writesNull, for a serializer elsewhere.
func (n *Node) WritesNull() bool { return n.writesNull() }

// CustomName says whether s is a valid custom element name: a valid
// element name that starts with a lowercase letter, with a hyphen and no
// capitals in it, and not one of the names SVG and MathML have.
func CustomName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' || !strings.Contains(s, "-") || strings.ContainsAny(s, "\t\n\f\r /\x00>") {
		return false
	}
	switch s {
	case "annotation-xml", "color-profile", "font-face", "font-face-src", "font-face-uri", "font-face-format",
		"font-face-name", "missing-glyph":
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			return false
		}
	}
	return true
}

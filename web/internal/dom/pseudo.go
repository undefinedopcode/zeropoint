package dom

// PseudoElement says what pseudo-element a node stands for, where the
// engine gives one a node of its own (a view transition's), to style,
// animate and lay it out as elements are. Its node has its parent
// pseudo-element's (or its originating element's) node as its Parent, but
// isn't among that one's children where that's an element: nothing that
// walks the document finds it.
type PseudoElement struct {
	Of      *Node    // the originating element
	Name    string   // "view-transition-group"…
	Arg     string   // its argument: ::view-transition-group(Arg); "" for none
	Classes []string // what a class selector in its argument matches
	Only    bool     // it's its parent's only child
	Also    string   // another name for Arg: ::scroll-button(inline-end) is (right)…
	Col     int      // it's one of Of's columns', the first being 1 (::column::scroll-marker)
	Off     bool     // it's :disabled (a ::scroll-button() that can't scroll)
	// UA are declarations the engine gives it, as if from a rule of the
	// user agent's sheet for it alone.
	UA string
}

// Selector is the pseudo-element as scripts name it.
func (p *PseudoElement) Selector() string {
	if p.Arg == "" {
		return "::" + p.Name
	}
	return "::" + p.Name + "(" + p.Arg + ")"
}

// NewPseudo is a node for a pseudo-element in parent: another
// pseudo-element's node (it's added to its children), or p.Of.
func NewPseudo(parent *Node, p *PseudoElement) *Node {
	n := &Node{Type: ElementNode, Tag: "::" + p.Name, doc: p.Of.doc, Pseudo: p}
	if parent.Pseudo == nil {
		n.Parent = parent
		return n
	}
	n.Parent, n.Prev = parent, parent.LastChild
	if n.Prev != nil {
		n.Prev.Next = n
	} else {
		parent.FirstChild = n
	}
	parent.LastChild = n
	return n
}

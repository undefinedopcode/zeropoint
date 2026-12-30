package dom

// What scripts say of elements to assistive technology that their
// attributes don't have: the elements given to ariaLabelledByElements and
// its like, and the defaults a custom element's ElementInternals give it.

type ariaSaid struct {
	els      map[string][]*Node // by the attribute, "aria-" left out
	defaults map[string]string  // "role", or as els
}

func (n *Node) aria() *ariaSaid {
	if n.doc == nil {
		return nil
	}
	return n.doc.aria[n]
}

// AriaElements are the elements given for n's aria-name (nil: none).
func (n *Node) AriaElements(name string) []*Node {
	if a := n.aria(); a != nil {
		return a.els[name]
	}
	return nil
}

// AriaDefault is what n's ElementInternals have for aria-name, or "role".
func (n *Node) AriaDefault(name string) string {
	if a := n.aria(); a != nil {
		return a.defaults[name]
	}
	return ""
}

func (n *Node) ariaMade() *ariaSaid {
	d := n.doc
	if d.aria == nil {
		d.aria = map[*Node]*ariaSaid{}
	}
	a := d.aria[n]
	if a == nil {
		a = &ariaSaid{els: map[string][]*Node{}, defaults: map[string]string{}}
		d.aria[n] = a
	}
	return a
}

// SetAriaElements gives n the elements for its aria-name (nil: takes them
// away).
func (n *Node) SetAriaElements(name string, xs []*Node) {
	if n.doc == nil || xs == nil && n.aria() == nil {
		return
	}
	if a := n.ariaMade(); xs == nil {
		delete(a.els, name)
	} else {
		a.els[name] = xs
	}
}

// SetAriaDefault gives n its ElementInternals' aria-name, or "role".
func (n *Node) SetAriaDefault(name, v string) {
	if n.doc == nil {
		return
	}
	n.ariaMade().defaults[name] = v
}

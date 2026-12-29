package dom

import "golang.org/x/net/html/atom"

// An element's inner node: a pseudo-element's that's in the flat tree
// between it and what's in it, but for the one child it shows apart. A
// select's ::picker(select) (picker.go) is one, its button apart; a
// <details>' ::details-content the other, its summary apart. Styling
// makes them.

// Inner is n's inner node, or nil.
func Inner(n *Node) *Node { return n.inner }

// IsInner says whether n is an element's inner node.
func IsInner(n *Node) bool { return IsPicker(n) || IsDetailsContent(n) }

// IsDetailsContent says whether n is a <details>' ::details-content.
func IsDetailsContent(n *Node) bool { return n.Pseudo != nil && n.Pseudo.Name == "details-content" }

// IsDetails says whether n is a <details>.
func IsDetails(n *Node) bool { return n.Namespace == "" && n.Is(atom.Details) }

// DetailsContent is <details> d's ::details-content, or nil: not styled
// yet, or no <details>.
func DetailsContent(d *Node) *Node {
	if d.inner != nil && IsDetailsContent(d.inner) {
		return d.inner
	}
	return nil
}

// SetDetailsContent gives <details> d its ::details-content; it says
// whether it had none.
func SetDetailsContent(d *Node) bool {
	if d.inner != nil {
		return false
	}
	d.inner = NewPseudo(d, &PseudoElement{Of: d, Name: "details-content"})
	return true
}

// Summary is the <summary> that <details> d shows: its first.
func Summary(d *Node) *Node {
	for c := d.FirstChild; c != nil; c = c.Next {
		if c.Type == ElementNode && c.Namespace == "" && c.Is(atom.Summary) {
			return c
		}
	}
	return nil
}

// apart is the child of n that isn't in its inner node.
func apart(n *Node) *Node {
	if IsPicker(n.inner) {
		return SelectButton(n)
	}
	return Summary(n)
}

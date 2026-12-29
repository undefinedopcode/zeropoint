package dom

import (
	"strings"

	"golang.org/x/net/html/atom"
)

// IsPushButton says whether n is a button: a <button>, or an <input> that
// is one.
func IsPushButton(n *Node) bool {
	if n.Namespace != "" {
		return false
	}
	if n.Is(atom.Input) {
		switch strings.ToLower(n.Attr("type")) {
		case "submit", "reset", "button":
			return true
		}
		return false
	}
	return n.Is(atom.Button)
}

// ButtonLabel is what <input> button n says.
func ButtonLabel(n *Node) string {
	if n.HasAttr("value") {
		return n.Attr("value")
	}
	switch strings.ToLower(n.Attr("type")) {
	case "submit":
		return "Submit"
	case "reset":
		return "Reset"
	}
	return ""
}

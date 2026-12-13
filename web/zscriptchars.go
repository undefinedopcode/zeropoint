package web

import (
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// CharacterData's offsets and counts are in UTF-16 code units, as
// scripts' strings are; Data's UTF-8.

func u16(s string) []uint16 { return utf16.Encode([]rune(s)) }

func charsLen(n *dom.Node) int { return len(u16(n.Data)) }

// replaceChars is CharacterData's "replace data": count units at off
// replaced by repl. ok is false when off is past the end (an
// IndexSizeError).
func replaceChars(n *dom.Node, off, count uint32, repl string) bool {
	d := u16(n.Data)
	if int64(off) > int64(len(d)) {
		return false
	}
	end := min(int64(off)+int64(count), int64(len(d)))
	out := append(append(append([]uint16(nil), d[:off]...), u16(repl)...), d[end:]...)
	n.SetData(string(utf16.Decode(out)))
	return true
}

// substringChars is substringData: ok as replaceChars's.
func substringChars(n *dom.Node, off, count uint32) (string, bool) {
	d := u16(n.Data)
	if int64(off) > int64(len(d)) {
		return "", false
	}
	end := min(int64(off)+int64(count), int64(len(d)))
	return string(utf16.Decode(d[off:end])), true
}

// splitText is Text's: n keeps what's before off, and a new text node
// with the rest goes after it. nil when off's past the end.
func splitText(n *dom.Node, off uint32) *dom.Node {
	d := u16(n.Data)
	if int64(off) > int64(len(d)) {
		return nil
	}
	rest := n.Doc().NewText(string(utf16.Decode(d[off:])))
	if p := n.Parent; p != nil {
		p.InsertBefore(rest, n.Next)
	}
	n.SetData(string(utf16.Decode(d[:off])))
	return rest
}

// wholeText is a text node's text with its adjacent text nodes'.
func wholeText(n *dom.Node) string {
	first := n
	for first.Prev != nil && first.Prev.Type == dom.TextNode {
		first = first.Prev
	}
	s := ""
	for x := first; x != nil && x.Type == dom.TextNode; x = x.Next {
		s += x.Data
	}
	return s
}

// validPI says target and data make a processing instruction:
// target's an XML name and data hasn't ?> in it.
func validPI(target, data string) bool {
	if !validElementName(target) || len(target) == 0 {
		return false
	}
	for i := 0; i+1 < len(data); i++ {
		if data[i] == '?' && data[i+1] == '>' {
			return false
		}
	}
	return true
}

// preInsert is the DOM's "ensure pre-insertion validity" of putting
// node into parent before child (nil: at the end), or with replacing,
// its checks for node replacing child: the DOMException's name and
// message when it isn't valid, else "".
func preInsert(parent, node, child *dom.Node, replacing bool) (string, string) {
	switch parent.Type {
	case dom.DocumentNode, dom.FragmentNode, dom.ElementNode:
	default:
		return "HierarchyRequestError", "This node type does not support this method."
	}
	if node.Contains(parent) || hostIncludes(node, parent) {
		return "HierarchyRequestError", "The new child element contains the parent."
	}
	if child != nil && child.Parent != parent {
		return "NotFoundError", "The node before which the new node is to be inserted is not a child of this node."
	}
	switch node.Type {
	case dom.FragmentNode, dom.DoctypeNode, dom.ElementNode, dom.TextNode, dom.CommentNode, dom.ProcessingInstructionNode:
	default:
		return "HierarchyRequestError", "Nodes of type '" + nodeName(node) + "' may not be inserted inside nodes of type '" + nodeName(parent) + "'."
	}
	if node.Type == dom.TextNode && parent.Type == dom.DocumentNode || node.Type == dom.DoctypeNode && parent.Type != dom.DocumentNode {
		return "HierarchyRequestError", "Nodes of type '" + nodeName(node) + "' may not be inserted inside nodes of type '" + nodeName(parent) + "'."
	}
	if parent.Type != dom.DocumentNode {
		return "", ""
	}
	bad := func(why string) (string, string) { return "HierarchyRequestError", why }
	elementChild := func() bool {
		for k := parent.FirstChild; k != nil; k = k.Next {
			if k.Type == dom.ElementNode && !(replacing && k == child) {
				return true
			}
		}
		return false
	}
	doctypeAtOrAfter := func(c *dom.Node) bool {
		for k := c; k != nil; k = k.Next {
			if k.Type == dom.DoctypeNode {
				return true
			}
		}
		return false
	}
	switch node.Type {
	case dom.FragmentNode:
		els := 0
		for k := node.FirstChild; k != nil; k = k.Next {
			switch k.Type {
			case dom.ElementNode:
				els++
			case dom.TextNode:
				return bad("Nodes of type '#text' may not be inserted inside nodes of type '#document'.")
			}
		}
		if els > 1 || els == 1 && (elementChild() || child != nil && (!replacing && child.Type == dom.DoctypeNode || doctypeAtOrAfter(child.Next))) {
			return bad("Only one element on document allowed.")
		}
	case dom.ElementNode:
		if elementChild() || child != nil && (!replacing && child.Type == dom.DoctypeNode || doctypeAtOrAfter(child.Next)) {
			return bad("Only one element on document allowed.")
		}
	case dom.DoctypeNode:
		for k := parent.FirstChild; k != nil; k = k.Next {
			if k.Type == dom.DoctypeNode && !(replacing && k == child) {
				return bad("Only one doctype on document allowed.")
			}
		}
		if !replacing && child == nil && elementChild() {
			return bad("Doctype must come before the document element.")
		}
		for k := parent.FirstChild; child != nil && k != nil && k != child; k = k.Next {
			if k.Type == dom.ElementNode {
				return bad("Doctype must come before the document element.")
			}
		}
	}
	return "", ""
}

// hostIncludes says a is a host-including ancestor of b: an ancestor,
// or (through shadow roots' hosts) one of a host's.
func hostIncludes(a, b *dom.Node) bool {
	for x := b; x != nil; {
		if x == a {
			return true
		}
		if x.Parent != nil {
			x = x.Parent
		} else if x.IsShadowRoot() {
			x = x.Host()
		} else {
			return false
		}
	}
	return false
}

// loneAttr is an Attr made by createAttribute: its value till it's
// set on an element (el), then the element's attribute.
type loneAttr struct {
	value string
	el    *dom.Node
}

// resolve is r as it stands: a created Attr that's been set on an
// element is that element's.
func (r attrRef) resolve() attrRef {
	if r.own != nil && r.own.el != nil {
		return attrRef{n: r.own.el, name: r.name}
	}
	return r
}

// tokensOf is a DOMTokenList's tokens: the attribute's, split on ASCII
// whitespace, without repeats (the ordered set).
func tokensOf(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r' }) {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// arrayIndex is k as an array index ("0", "1", ...; not "01" or "-1").
func arrayIndex(k string) (int, bool) {
	if k == "" || len(k) > 9 || k[0] == '0' && len(k) > 1 {
		return 0, false
	}
	i := 0
	for _, c := range k {
		if c < '0' || c > '9' {
			return 0, false
		}
		i = i*10 + int(c-'0')
	}
	return i, true
}

// argsMsg is the TypeError's message for too few arguments.
func argsMsg(got int, method, iface string, want int) string {
	plural := "s"
	if want == 1 {
		plural = ""
	}
	return "Failed to execute '" + method + "' on '" + iface + "': " + strconv.Itoa(want) + " argument" + plural +
		" required, but only " + strconv.Itoa(got) + " present."
}

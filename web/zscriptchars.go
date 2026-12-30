package web

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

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
	n.ReplaceData(int(off), int(min(int64(count), int64(len(d))-int64(off))), repl)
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
	return n.SplitText(int(off))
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

// badPI says why target and data make no processing instruction ("":
// they do): target's no XML name, or data has ?> in it.
func badPI(target, data string) string {
	if !xmlName(target) {
		return "The target provided ('" + target + "') is not a valid name."
	}
	if strings.Contains(data, "?>") {
		return "The data provided ('" + data + "') contains '?>'."
	}
	return ""
}

// xmlName says whether s is a name by XML 1.0's rules as they first were,
// by letters' categories, which are the ones Chrome goes by here.
func xmlName(s string) bool {
	compat := func(c rune) bool { // (rules c and d: compatibility characters)
		return c >= 0xF900 && c < 0xFFFE || c >= 0x80 && norm.NFKD.String(string(c)) != norm.NFD.String(string(c))
	}
	for i, c := range s {
		switch {
		case c == utf8.RuneError:
			return false
		case c == ':' || c == '_' || c >= 0x2BB && c <= 0x2C1 || c == 0x559 || c == 0x6E5 || c == 0x6E6:
		case unicode.In(c, unicode.Ll, unicode.Lu, unicode.Lo, unicode.Lt, unicode.Nl) && !compat(c):
		case i > 0 && (c == '-' || c == '.' || c == 0xB7 || c == 0x387):
		case i > 0 && unicode.In(c, unicode.Mn, unicode.Mc, unicode.Me, unicode.Lm, unicode.Nd) && !compat(c):
		default:
			return false
		}
	}
	return s != ""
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
		} else if t := x.ContentOf(); t != nil {
			x = t
		} else {
			return false
		}
	}
	return false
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

// tokenInvalid is the DOMException (its name and message) a
// DOMTokenList's method throws for tokens ts: one empty, or with ASCII
// white space in it; "" if they're all good.
func tokenInvalid(method string, ts []string) (string, string) {
	pre := "Failed to execute '" + method + "' on 'DOMTokenList': "
	for _, t := range ts {
		if t == "" {
			return "SyntaxError", pre + "The token provided must not be empty."
		}
	}
	for _, t := range ts {
		if strings.ContainsAny(t, " \t\n\f\r") {
			return "InvalidCharacterError", pre + "The token provided ('" + t + "') contains HTML space characters, which are not valid in tokens."
		}
	}
	return "", ""
}

// tokenAt is t's place in the token set cs (-1: not in it).
func tokenAt(cs []string, t string) int {
	for i, x := range cs {
		if x == t {
			return i
		}
	}
	return -1
}

// tokenReplace is the token set cs with t replaced by u (the DOM's
// "replace" of an ordered set: u, where the first of t and u was, the
// other gone); false if t isn't in it.
func tokenReplace(cs []string, t, u string) ([]string, bool) {
	if tokenAt(cs, t) < 0 {
		return cs, false
	}
	var out []string
	placed := false
	for _, x := range cs {
		if x != t && x != u {
			out = append(out, x)
		} else if !placed {
			out = append(out, u)
			placed = true
		}
	}
	return out, true
}

// tokenWithout is the token set cs without the tokens ts.
func tokenWithout(cs, ts []string) []string {
	var out []string
	for _, x := range cs {
		if tokenAt(ts, x) < 0 {
			out = append(out, x)
		}
	}
	return out
}

// shadowIncludingRoot is the root of n's tree, past shadow roots to their
// hosts' trees.
func shadowIncludingRoot(n *dom.Node) *dom.Node {
	r := n.RootOf()
	for r.Host() != nil {
		r = r.Host().RootOf()
	}
	return r
}

// moveCheck is the DOM's checks before moveBefore(node, child) on
// parent: the DOMException's name and message, or "" to go on.
func moveCheck(parent, node, child *dom.Node) (string, string) {
	if shadowIncludingRoot(parent) != shadowIncludingRoot(node) {
		return "HierarchyRequestError", "The new child is not in the same tree as the parent."
	}
	for x := parent; x != nil; x = x.HostParent() {
		if x == node {
			return "HierarchyRequestError", "The new child contains the parent."
		}
	}
	if child != nil && child.Parent != parent {
		return "NotFoundError", "The node before which the new node is to be moved is not a child of this node."
	}
	if node.Type != dom.ElementNode && !node.IsCharacterData() {
		return "HierarchyRequestError", "Only elements and character data can be moved."
	}
	if parent.Type == dom.DocumentNode {
		if node.Type == dom.TextNode {
			return "HierarchyRequestError", "Text can't be a document's child."
		}
		if node.Type == dom.ElementNode {
			for k := parent.FirstChild; k != nil; k = k.Next {
				if k.Type == dom.ElementNode && k != node {
					return "HierarchyRequestError", "Only one element on Document allowed."
				}
			}
			if child != nil && child.Type == dom.DoctypeNode {
				return "HierarchyRequestError", "An element can't come before the doctype."
			}
			for k := child; k != nil; k = k.Next {
				if k.Type == dom.DoctypeNode {
					return "HierarchyRequestError", "An element can't come before the doctype."
				}
			}
		}
	}
	return "", ""
}

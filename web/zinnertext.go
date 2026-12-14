package web

// innerText: an element's text as it's rendered (HTML's "rendered text
// collection steps"): what display: none and visibility: hidden hide
// left out, line breaks where <br>s, blocks and paragraphs make them,
// tabs between table cells, white space collapsed as its white-space
// collapses it, and text-transform applied. An element not rendered
// gives its textContent.

import (
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// rendered says n has a box: it's styled, in a document, with neither it
// nor an ancestor display: none.
func rendered(n *dom.Node) bool {
	if !n.Connected() {
		return false
	}
	for x := n; x != nil && x.Type == dom.ElementNode; x = x.ParentElement() {
		c := style.Of(x)
		if c == nil || c.Display.Kind == style.DisplayNone {
			return false
		}
	}
	return true
}

// textItem is one of what an element's rendered text is made of: text,
// or (breaks > 0) a run of line breaks it needs at least so many of.
type textItem struct {
	text   string
	breaks int
}

// collapsible marks white space its white-space collapses: a run of them
// is one space, and none at a line's start or end.
const collapsible = '\x00'

// innerText is n's rendered text (its styles up to date).
func innerText(n *dom.Node) string {
	if n.Type != dom.ElementNode || !rendered(n) {
		return n.TextContent()
	}
	var items []textItem
	for k := n.FirstChild; k != nil; k = k.Next {
		items = collectText(k, items)
	}
	// Runs of breaks are the most any asks for; none at the start or end.
	var sb strings.Builder
	pending, started := 0, false
	for _, it := range items {
		if it.breaks > 0 {
			pending = max(pending, it.breaks)
			continue
		}
		if it.text == "" {
			continue
		}
		if started && pending > 0 {
			sb.WriteString(strings.Repeat("\n", pending))
		}
		pending, started = 0, true
		sb.WriteString(it.text)
	}
	return collapseSpaces(sb.String())
}

// collapseSpaces makes each run of collapsible white space one space,
// and drops those at a line's start or end.
func collapseSpaces(s string) string {
	if !strings.ContainsRune(s, collapsible) {
		return s
	}
	var sb strings.Builder
	space := false // a collapsible run waits
	lineStart := true
	for _, r := range s {
		switch {
		case r == collapsible:
			space = true
			continue
		case r == '\n':
			space = false
			lineStart = true
			sb.WriteRune(r)
			continue
		}
		if space && !lineStart && r != ' ' {
			sb.WriteByte(' ')
		}
		space, lineStart = false, false
		sb.WriteRune(r)
	}
	return sb.String()
}

// collectText adds what node n gives to items.
func collectText(n *dom.Node, items []textItem) []textItem {
	switch n.Type {
	case dom.TextNode:
		p := n.ParentElement()
		if p == nil {
			return items
		}
		c := style.Of(p)
		if c == nil || c.Visibility != "" && c.Visibility != "visible" {
			return items
		}
		return append(items, textItem{text: transformText(whiteSpaced(n.Data, c.WhiteSpaceCollapse), c.TextTransform)})
	case dom.ElementNode:
	default:
		return items
	}
	c := style.Of(n)
	if c == nil || c.Display.Kind == style.DisplayNone {
		return items
	}
	switch {
	case n.Is(atom.Br) && n.Namespace == "":
		return append(items, textItem{text: "\n"})
	case n.Namespace == "" && (n.Is(atom.Canvas) || n.Is(atom.Video) || n.Is(atom.Audio) || n.Is(atom.Iframe) ||
		n.Is(atom.Object) || n.Is(atom.Embed) || n.Is(atom.Img) || n.Is(atom.Select) || n.Is(atom.Textarea) ||
		n.Is(atom.Input) || n.Is(atom.Datalist) || n.Is(atom.Noscript) || n.Is(atom.Template)):
		return items // replaced, or a control: no text of its children's
	}
	before, after := 0, 0
	if n.Is(atom.P) && n.Namespace == "" {
		before, after = 2, 2
	} else if blockLevel(c.Display.Kind) {
		before, after = 1, 1
	}
	if before > 0 {
		items = append(items, textItem{breaks: before})
	}
	for k := n.FirstChild; k != nil; k = k.Next {
		items = collectText(k, items)
	}
	switch c.Display.Kind {
	case style.DisplayTableCell:
		if !lastOf(n, style.DisplayTableCell) {
			items = append(items, textItem{text: "\t"})
		}
	case style.DisplayTableRow:
		if !lastOf(n, style.DisplayTableRow) {
			items = append(items, textItem{text: "\n"})
		}
	}
	if after > 0 {
		items = append(items, textItem{breaks: after})
	}
	return items
}

// blockLevel says a display makes a block-level box (or a table caption).
func blockLevel(k style.DisplayKind) bool {
	switch k {
	case style.DisplayBlock, style.DisplayFlowRoot, style.DisplayListItem, style.DisplayFlex, style.DisplayGrid,
		style.DisplayTable, style.DisplayTableCaption:
		return true
	}
	return false
}

// lastOf says no rendered sibling after n has display k.
func lastOf(n *dom.Node, k style.DisplayKind) bool {
	for x := n.Next; x != nil; x = x.Next {
		if x.Type != dom.ElementNode {
			continue
		}
		if c := style.Of(x); c != nil && c.Display.Kind == k {
			return false
		}
	}
	return true
}

// whiteSpaced is text as its white-space-collapse leaves it: runs of
// collapsible white space marked (newlines kept where it keeps breaks).
func whiteSpaced(s, collapse string) string {
	switch collapse {
	case "preserve", "break-spaces":
		return s
	case "preserve-spaces":
		return strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
	}
	keepBreaks := collapse == "preserve-breaks"
	var sb strings.Builder
	for _, r := range s {
		switch r {
		case '\n':
			if keepBreaks {
				sb.WriteRune('\n')
				continue
			}
			sb.WriteRune(collapsible)
		case ' ', '\t', '\r', '\f':
			sb.WriteRune(collapsible)
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// transformText applies a text-transform.
func transformText(s, t string) string {
	switch t {
	case "uppercase":
		return strings.ToUpper(s)
	case "lowercase":
		return strings.ToLower(s)
	case "capitalize":
		var sb strings.Builder
		word := false
		for _, r := range s {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				if !word {
					r = unicode.ToTitle(r)
				}
				word = true
			} else {
				word = false
			}
			sb.WriteRune(r)
		}
		return sb.String()
	}
	return s
}

// renderedText is innerText's: n's rendered text, its page styled.
func (e *scriptEnv) renderedText(n *dom.Node) string {
	if o := e.envOf(n); o != nil && o.z != nil {
		o.z.scriptStyled()
	}
	return innerText(n)
}

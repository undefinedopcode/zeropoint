package web

// innerText: an element's text as it's rendered (HTML's "rendered text
// collection steps"): what display: none and visibility: hidden hide
// left out, line breaks where <br>s, blocks and paragraphs make them,
// tabs between table cells, white space collapsed as its white-space
// collapses it, and text-transform applied. An element not rendered
// gives its textContent.

import (
	"strings"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/casing"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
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

// skippedIn says whether what's in n isn't rendered, n or something it's
// in skipping its content (content-visibility: hidden).
func skippedIn(n *dom.Node) bool {
	for ; n != nil; n = dom.FlatParent(n) {
		if c := style.Of(n); c != nil && c.ContentVisibility == "hidden" && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents {
			return true
		}
	}
	return false
}

// textItem is one of what an element's rendered text is made of: text,
// or (breaks > 0) a run of line breaks it needs at least so many of.
type textItem struct {
	text   string
	breaks int
	flush  bool // (rangeEnd's) it's after the breaks before it
}

// collapsible marks white space its white-space collapses: a run of them
// is one space, and none at a line's start or end.
const collapsible = '\x00'

// innerText is n's rendered text (its styles up to date).
func innerText(n *dom.Node) string {
	if n.Type != dom.ElementNode || !rendered(n) {
		return n.TextContent()
	}
	var w textWalk
	w.children(n)
	return joinText(w.items, false)
}

// joinText is items' text: runs of breaks the most any asks for, none at
// the start or end; white space collapsed. ranged says it's a range's.
func joinText(items []textItem, ranged bool) string {
	var sb strings.Builder
	pending, started, start := 0, false, false
	last := byte(0) // what's been written ends in
	for _, it := range items {
		if it.breaks > 0 {
			pending = max(pending, it.breaks)
			continue
		}
		switch it.text {
		case "":
			continue
		case rangeStart: // (it's at what comes next)
			start = true
			continue
		case rangeEnd: // (and it's at what came before)
			if start {
				sb.WriteString(rangeStart)
				start = false
			}
			if started && it.flush {
				sb.WriteString(strings.Repeat("\n", pending))
				pending = 0
			}
			sb.WriteString(rangeEnd)
			continue
		}
		if (pending > 0 || !started) && strings.Trim(it.text, string(collapsible)) == "" {
			continue // white space between blocks
		}
		if ranged && last == '\n' && pending > 0 {
			pending-- // (the line's ended)
		}
		if started && pending > 0 {
			sb.WriteString(strings.Repeat("\n", pending))
		}
		pending, started = 0, true
		if start {
			sb.WriteString(rangeStart)
			start = false
		}
		sb.WriteString(it.text)
		last = it.text[len(it.text)-1]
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
	held := ""     // the range's ends after it
	lineStart := true
	for _, r := range s {
		switch {
		case r == collapsible:
			space = true
			continue
		case r == rune(rangeStart[0]) || r == rune(rangeEnd[0]):
			if space {
				held += string(r)
			} else {
				sb.WriteRune(r)
			}
			continue
		case r == '\n':
			sb.WriteString(held)
			space, held = false, ""
			lineStart = true
			sb.WriteRune(r)
			continue
		}
		if space && !lineStart && r != ' ' {
			sb.WriteByte(' ')
		}
		sb.WriteString(held)
		space, lineStart, held = false, false, ""
		sb.WriteRune(r)
	}
	sb.WriteString(held)
	return sb.String()
}

// rangeStart and rangeEnd mark a range's ends in what's collected.
const (
	rangeStart = "\x01"
	rangeEnd   = "\x02"
)

// textWalk collects rendered text: an element's (innerText's), or a
// range's if r isn't nil, whose ends it marks.
type textWalk struct {
	items []textItem
	r     *dom.Range
	// hidden and fixed (a range's): in what isn't rendered, or can't be
	// selected.
	hidden, fixed bool
	// last is the character before.
	last rune
}

func (w *textWalk) add(it textItem) {
	if !w.hidden {
		w.items = append(w.items, it)
	}
}

// ends marks the range's ends if they're before n's child i.
func (w *textWalk) ends(n *dom.Node, i int) {
	if w.r == nil {
		return
	}
	if w.r.SC == n && w.r.SO == i {
		w.items = append(w.items, textItem{text: rangeStart})
	}
	if w.r.EC == n && w.r.EO == i {
		w.items = append(w.items, textItem{text: rangeEnd, flush: i == 0 && n.FirstChild != nil})
	}
}

func (w *textWalk) children(n *dom.Node) {
	i := 0
	for k := n.FirstChild; k != nil; k = k.Next {
		w.ends(n, i)
		w.node(k)
		i++
	}
	w.ends(n, i)
}

// text adds a text node's.
func (w *textWalk) text(n *dom.Node) {
	p := n.ParentElement()
	var c *style.Computed
	if p != nil {
		c = style.Of(p)
	}
	if c == nil || c.Visibility != "" && c.Visibility != "visible" || w.hidden || w.fixed || w.r != nil && dom.Inert(p) || skippedIn(dom.FlatParent(n)) {
		if w.r != nil && w.r.SC == n {
			w.items = append(w.items, textItem{text: rangeStart})
		}
		if w.r != nil && w.r.EC == n {
			w.items = append(w.items, textItem{text: rangeEnd})
		}
		return
	}
	data := n.Data
	if w.r != nil && (w.r.SC == n || w.r.EC == n) {
		u := utf16.Encode([]rune(data))
		a, b := 0, len(u)
		if w.r.EC == n {
			b = min(w.r.EO, b)
		}
		if w.r.SC == n {
			a = min(w.r.SO, b)
		}
		s := string(utf16.Decode(u[:a]))
		if w.r.SC == n {
			s += rangeStart
		}
		s += string(utf16.Decode(u[a:b]))
		if w.r.EC == n {
			s += rangeEnd
		}
		data = s + string(utf16.Decode(u[b:]))
	}
	data = whiteSpaced(data, c.WhiteSpaceCollapse)
	w.add(textItem{text: transformText(data, n, c.TextTransform, w.last)})
	w.last = casing.Last([]rune(data), w.last)
}

// node adds what node n gives.
func (w *textWalk) node(n *dom.Node) {
	switch n.Type {
	case dom.TextNode:
		w.text(n)
		return
	case dom.ElementNode:
	default:
		w.ends(n, 0)
		return
	}
	c := style.Of(n)
	skip := c == nil || c.Display.Kind == style.DisplayNone
	switch {
	case skip:
	case n.Is(atom.Br) && n.Namespace == "":
		if !w.fixed && !(w.r != nil && dom.Inert(n)) {
			w.add(textItem{text: "\n"})
		}
		w.last = 0
		w.ends(n, 0)
		return
	case n.Is(atom.Wbr) && n.Namespace == "": // (nothing, whatever its display)
		w.ends(n, 0)
		return
	case n.Namespace == "" && (n.Is(atom.Canvas) || n.Is(atom.Video) || n.Is(atom.Audio) || n.IsFrame() ||
		n.Is(atom.Object) && n.Embeds() != dom.EmbedsNone || n.Is(atom.Embed) || n.Is(atom.Img) || n.Is(atom.Select) || n.Is(atom.Textarea) ||
		n.Is(atom.Input) || n.Is(atom.Datalist) || n.Is(atom.Noscript) || n.Is(atom.Template)):
		skip = true // replaced, or a control: no text of its children's
	}
	if skip {
		if c != nil && c.Display.Kind != style.DisplayNone {
			w.last = 0
		}
		if w.r != nil { // (its ends may be in there)
			old := w.hidden
			w.hidden = true
			w.children(n)
			w.hidden = old
		}
		return
	}
	if w.r != nil {
		defer func(old bool) { w.fixed = old }(w.fixed)
		w.fixed = unselectable(c, w.fixed)
	}
	before, after := 0, 0
	if n.Is(atom.P) && n.Namespace == "" {
		before, after = 2, 2
		if w.r != nil {
			before = 1 // (as Chrome has a selection's)
		}
	} else if blockLevel(c.Display.Kind) || w.r != nil && n.Namespace == "svg" && n.Tag == "text" {
		before, after = 1, 1
	}
	if c.Display.InlineLevel() && c.Display.Kind != style.DisplayInline {
		w.last = 0 // (what's after it goes on from its text)
	}
	if before > 0 {
		w.add(textItem{breaks: before})
		w.last = 0
	}
	w.children(n)
	switch c.Display.Kind {
	case style.DisplayTableCell:
		if !lastOf(n, style.DisplayTableCell) {
			w.add(textItem{text: "\t"})
		}
	case style.DisplayTableRow:
		if !lastOf(n, style.DisplayTableRow) {
			w.add(textItem{text: "\n"})
		}
	}
	if after > 0 {
		w.add(textItem{breaks: after})
		w.last = 0
	}
}

// unselectable says whether user-select keeps text styled c from being
// selected, was having been so of its parent's.
func unselectable(c *style.Computed, was bool) bool {
	switch c.UserSelect {
	case "none":
		return true
	case "", "auto":
		return was
	}
	return false
}

// rangeText is the text in r as it's rendered (a selection's: its styles
// up to date).
func rangeText(r *dom.Range) string {
	if r.SC == r.EC && r.SO == r.EO {
		return ""
	}
	// The block it's all in, for what's around its ends to say which
	// white space is seen.
	top := r.SC
	for top != nil && !top.Contains(r.EC) {
		top = top.Parent
	}
	for ; top != nil && top.Parent != nil; top = top.Parent {
		if c := style.Of(top); top.Type == dom.ElementNode && c != nil && (blockLevel(c.Display.Kind) || c.Display.Kind == style.DisplayTableCell) {
			break
		}
	}
	if top == nil {
		return ""
	}
	w := textWalk{r: r}
	if top.Type == dom.ElementNode {
		if !rendered(top) {
			return ""
		}
		var up []*style.Computed
		for x := top; x != nil; x = x.ParentElement() {
			if c := style.Of(x); c != nil {
				up = append(up, c)
			}
		}
		for i := len(up) - 1; i >= 0; i-- {
			w.fixed = unselectable(up[i], w.fixed)
		}
	}
	w.children(top)
	_, s, ok := strings.Cut(joinText(w.items, true), rangeStart)
	if !ok {
		return ""
	}
	s, _, _ = strings.Cut(s, rangeEnd)
	if r.EC.Type != dom.TextNode && r.EO > 0 {
		s = strings.TrimSuffix(s, "\n") // (a last <br>'s)
	}
	return s
}

// selectionText is Selection's toString(): r's text, its page styled.
func (e *scriptEnv) selectionText(r *dom.Range) string {
	if o := e.envOf(r.SC); o != nil && o.z != nil {
		o.z.scriptStyled()
	}
	return rangeText(r)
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

// transformText applies n's text-transform to its text s, before the
// character before it.
func transformText(s string, n *dom.Node, t string, before rune) string {
	switch t {
	case "uppercase", "lowercase", "capitalize":
		out, _ := casing.Transform([]rune(s), t, layout.LangOf(n), before)
		return string(out)
	case "math-auto":
		if rs := []rune(s); len(rs) == 1 {
			return string(casing.Math(rs[0]))
		}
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

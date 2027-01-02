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

// collapsibleLine is a new line collapsed so: by a zero-width space (or a
// <wbr>, wordBreak) it's nothing, with the white space around it.
const (
	collapsibleLine = '\x06'
	wordBreak       = "\x07"
)

// innerText is n's rendered text (its styles up to date).
func innerText(n *dom.Node) string {
	if n.Type != dom.ElementNode || !rendered(n) {
		return n.TextContent()
	}
	w := textWalk{last: lastBefore(n)}
	switch {
	case n.Is(atom.Select):
		w.options(n)
	case !textless(n) && !embeds(n):
		w.children(n)
	}
	return joinText(w.items, false)
}

// lastBefore is the character before n in its line, 0 if it starts one.
func lastBefore(n *dom.Node) rune {
	for x := n; x != nil; x = x.ParentElement() {
		if c := style.Of(x); c == nil || c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents {
			return 0
		}
		for p := x.Prev; p != nil; p = p.Prev {
			switch p.Type {
			case dom.TextNode:
				if r := casing.Last([]rune(p.Data), 0); r != 0 {
					return r
				}
			case dom.ElementNode:
				c := style.Of(p)
				if c == nil || c.Display.Kind == style.DisplayNone || aside(c) {
					continue
				}
				if c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents || p.Is(atom.Br) || textless(p) {
					return 0
				}
				if r := casing.Last([]rune(p.TextContent()), 0); r != 0 {
					return r
				}
			}
		}
	}
	return 0
}

// embeds says whether n's an object showing what it's of, not the content
// it has for want of that.
func embeds(n *dom.Node) bool { return n.Is(atom.Object) && n.Embeds() != dom.EmbedsNone }

// joinText is items' text: runs of breaks the most any asks for, none at
// the start or end; white space collapsed. ranged says it's a range's.
func joinText(items []textItem, ranged bool) string {
	var sb strings.Builder
	pending, started, start := 0, false, false
	last := byte(0) // what's been written ends in
	held := ""      // boxes, and white space by them, before a line's first text
	for _, it := range items {
		if it.breaks > 0 {
			pending, held = max(pending, it.breaks), ""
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
		if pending > 0 || !started {
			switch it.text {
			case boxed, boxStart, boxEnd, wordBreak:
				held += it.text
				continue
			}
			if strings.Trim(it.text, string(collapsible)+string(collapsibleLine)) == "" {
				if held != "" {
					held += it.text
				}
				continue // white space between blocks
			}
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
		sb.WriteString(held)
		held = ""
		sb.WriteString(it.text)
		last = it.text[len(it.text)-1]
	}
	return collapseSpaces(sb.String())
}

// collapseSpaces makes each run of collapsible white space one space,
// and drops those at a line's start or end.
func collapseSpaces(s string) string {
	if !strings.ContainsAny(s, string(collapsible)+string(collapsibleLine)+wordBreak+boxed+boxStart+boxEnd) {
		return s
	}
	var sb strings.Builder
	space := false // a collapsible run waits
	held := ""     // the range's ends after it
	lineStart := true
	zero, line, by := false, false, false // after a zero-width space; the run has a new line; and is after one
	for _, r := range s {
		switch {
		case r == collapsible || r == collapsibleLine:
			if !space {
				line, by = false, zero
			}
			line = line || r == collapsibleLine
			space = true
			continue
		case r == rune(wordBreak[0]):
			zero = zero || !space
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
		case r == rune(boxEnd[0]): // (a line's end in it)
			space, lineStart = false, false
			sb.WriteString(held)
			held = ""
			continue
		case r == rune(boxed[0]) || r == rune(boxStart[0]):
			if space && !lineStart {
				sb.WriteByte(' ')
			}
			sb.WriteString(held)
			space, held, lineStart = false, "", r == rune(boxStart[0])
			continue
		}
		zero = r == '\u200b'
		if space && !lineStart && r != ' ' && !(line && (by || zero)) {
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

// boxed is a box in a line with no text, an image; boxStart and boxEnd are
// around the text of one that has some, an inline block. White space beside
// them stays; that at the ends of what's in one goes.
const (
	boxed    = "\x03"
	boxStart = "\x04"
	boxEnd   = "\x05"
)

// textless says whether what's in n isn't text of the page's: it's
// replaced, or a control.
func textless(n *dom.Node) bool {
	return n.Namespace == "" && (n.Is(atom.Canvas) || n.Is(atom.Video) || n.Is(atom.Audio) || n.IsFrame() ||
		embeds(n) || n.Is(atom.Embed) || n.Is(atom.Img) || n.Is(atom.Select) || n.Is(atom.Textarea) ||
		n.Is(atom.Input) || n.Is(atom.Datalist) || n.Is(atom.Noscript) || n.Is(atom.Template))
}

// options adds a <select>'s options, a line each: only theirs, whatever
// they're in, but for a group in another group.
func (w *textWalk) options(n *dom.Node) {
	for k := n.FirstChild; k != nil; k = k.Next {
		switch {
		case k.Type != dom.ElementNode, k.Is(atom.Optgroup) && inGroup(k):
		case k.Is(atom.Option):
			w.add(textItem{breaks: 1})
			w.children(k)
			w.add(textItem{breaks: 1})
		case k.Is(atom.Optgroup):
			w.add(textItem{breaks: 1})
			w.options(k)
			w.add(textItem{breaks: 1})
		default:
			w.options(k)
		}
	}
}

// inGroup says whether k's in an <optgroup> of its <select>'s.
func inGroup(k *dom.Node) bool {
	for p := k.Parent; p != nil && !p.Is(atom.Select); p = p.Parent {
		if p.Is(atom.Optgroup) {
			return true
		}
	}
	return false
}

// tablePart says whether k's a table or a part of one that only holds
// parts: white space in it isn't shown.
func tablePart(k style.DisplayKind) bool {
	switch k {
	case style.DisplayTable, style.DisplayInlineTable, style.DisplayTableRowGroup, style.DisplayTableHeaderGroup,
		style.DisplayTableFooterGroup, style.DisplayTableRow, style.DisplayTableColumnGroup, style.DisplayTableColumn:
		return true
	}
	return false
}

// aside says whether a box styled c is out of its line: floated, or
// placed absolutely.
func aside(c *style.Computed) bool {
	return c.Float != "" && c.Float != "none" || c.Position == "absolute" || c.Position == "fixed"
}

// svgText says whether text in p, an SVG element, is drawn.
func svgText(p *dom.Node) bool {
	for ; p != nil && p.Namespace == "svg"; p = p.ParentElement() {
		if p.Tag == "text" {
			return true
		}
	}
	return false
}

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
	// from and to are, by what holds them, the nodes the range's start and
	// end are in (rangeText): what's far from them isn't gone into. whole:
	// all is all the same (tests).
	from, to map[*dom.Node]*dom.Node
	whole    bool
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
	first, last := w.near(n)
	on := first == nil
	for k := n.FirstChild; k != nil; k = k.Next {
		w.ends(n, i)
		if on = on || k == first; on {
			w.node(k)
		}
		if i++; k == last {
			return // (nothing after it says anything of what's in the range)
		}
	}
	w.ends(n, i)
}

// near is which of n's children a range's text goes by, if its ends are in
// n: from the last block with text that's before its start to the first
// that's after its end, as what's beyond a block with text has no say in
// what of the white space, or the lines, after or before it there is. nil:
// from the first, or to the last.
func (w *textWalk) near(n *dom.Node) (first, last *dom.Node) {
	if w.r == nil || w.whole || w.hidden || w.fixed {
		return nil, nil
	}
	child := func(c *dom.Node, i int) (at, before *dom.Node) { // n's child i, and the one before it
		for at = c.FirstChild; at != nil && i > 0; at, i = at.Next, i-1 {
			before = at
		}
		return at, before
	}
	k := w.from[n]
	if k != nil {
		k = k.Prev
	} else if w.r.SC == n {
		_, k = child(n, w.r.SO)
	}
	for ; k != nil && first == nil; k = k.Prev {
		if solid(k) {
			first = k
		}
	}
	if k = w.to[n]; k != nil {
		k = k.Next
	} else if w.r.EC == n {
		if k, _ = child(n, w.r.EO); k != nil && w.r.EO == 0 {
			k = k.Next // (an end before all there is goes by what's first: flush)
		}
	}
	for ; k != nil && last == nil; k = k.Next {
		if solid(k) {
			last = k
		}
	}
	return first, last
}

// solid says whether n is a block with text of its own that shows, that isn't
// white space.
func solid(n *dom.Node) bool {
	if n.Type != dom.ElementNode || n.Namespace != "" || textless(n) {
		return false
	}
	c := style.Of(n)
	if c == nil || !blockLevel(c.Display.Kind) || c.Display.Kind == style.DisplayTable {
		return false
	}
	var any func(n *dom.Node) bool
	any = func(n *dom.Node) bool {
		c := style.Of(n)
		if c == nil || c.Display.Kind == style.DisplayNone || c.Display.Kind == style.DisplayContents || c.ContentVisibility == "hidden" || textless(n) || n.Namespace != "" || dom.Inert(n) || c.UserSelect == "none" {
			return false
		}
		for k := n.FirstChild; k != nil; k = k.Next {
			if k.Type == dom.TextNode {
				if (c.Visibility == "" || c.Visibility == "visible") && strings.Trim(k.Data, " \t\r\n\f\u200b\u00ad") != "" && !skippedIn(n) {
					return true
				}
			} else if k.Type == dom.ElementNode && any(k) {
				return true
			}
		}
		return false
	}
	return any(n)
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
	if w.r == nil && (tablePart(c.Display.Kind) && strings.Trim(n.Data, " \t\r\n\f") == "" || p.Namespace == "svg" && !svgText(p)) {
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
	default: // (a comment: an end anywhere in it is where it is)
		if w.r != nil && w.r.SC == n {
			w.items = append(w.items, textItem{text: rangeStart})
		}
		if w.r != nil && w.r.EC == n {
			w.items = append(w.items, textItem{text: rangeEnd})
		}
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
		w.add(textItem{text: wordBreak})
		w.ends(n, 0)
		return
	case textless(n), w.r == nil && embeds(n):
		skip = true // no text of its children's
		if w.r != nil {
			break
		}
		aside := aside(c)
		if n.Is(atom.Select) || aside {
			w.add(textItem{text: boxed})
		}
		if n.Is(atom.Select) {
			w.options(n)
			if !aside {
				w.add(textItem{text: boxed})
			}
			break
		}
		if blockLevel(c.Display.Kind) {
			w.add(textItem{breaks: 1})
			w.add(textItem{breaks: 1})
			break
		}
		w.add(textItem{text: boxed})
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
	if w.r == nil {
		switch {
		case aside(c):
			w.add(textItem{text: boxed})
		case n.IsSVG("svg") && !(n.Parent != nil && n.Parent.Namespace == "svg"):
			w.add(textItem{text: boxed})
			defer w.add(textItem{text: boxed})
		case c.Display.Kind == style.DisplayTableCell:
			w.add(textItem{text: boxStart})
		}
	}
	if n.Is(atom.P) && n.Namespace == "" && (w.r != nil || c.Visibility == "" || c.Visibility == "visible") {
		before, after = 2, 2
		if w.r != nil {
			before = 1 // (as Chrome has a selection's)
		}
	} else if blockLevel(c.Display.Kind) || n.IsSVG("text") {
		before, after = 1, 1
	}
	if c.Display.InlineLevel() && c.Display.Kind != style.DisplayInline {
		w.last = 0 // (what's after it goes on from its text)
		switch c.Display.Kind {
		case style.DisplayInlineBlock, style.DisplayInlineFlex, style.DisplayInlineGrid:
			if w.r == nil {
				w.add(textItem{text: boxStart})
				defer w.add(textItem{text: boxEnd})
			}
		}
	}
	if before > 0 {
		w.add(textItem{breaks: before})
		w.last = 0
	}
	w.children(n)
	switch c.Display.Kind {
	case style.DisplayTableCell:
		if w.r == nil {
			w.add(textItem{text: boxEnd})
		}
		if !lastOf(n, style.DisplayTableCell) {
			w.add(textItem{text: "\t"})
		}
	case style.DisplayTableRow:
		if !lastRow(n) {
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
func rangeText(r *dom.Range) string { return rangeTextOf(r, false) }

// rangeTextOf is rangeText; whole: found by all the text there is round it.
func rangeTextOf(r *dom.Range, whole bool) string {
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
	up := func(n *dom.Node) map[*dom.Node]*dom.Node {
		m := map[*dom.Node]*dom.Node{}
		for ; n != nil && n != top; n = n.Parent {
			m[n.Parent] = n
		}
		return m
	}
	w := textWalk{r: r, whole: whole, from: up(r.SC), to: up(r.EC)}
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

// lastRow says whether n's the last row of its table.
func lastRow(n *dom.Node) bool {
	for {
		if !lastOf(n, style.DisplayTableRow) {
			return false
		}
		p := n.ParentElement()
		if p == nil {
			return true
		}
		switch c := style.Of(p); {
		case c == nil:
			return true
		case c.Display.Kind == style.DisplayTableRowGroup, c.Display.Kind == style.DisplayTableHeaderGroup, c.Display.Kind == style.DisplayTableFooterGroup:
		default:
			return true
		}
		for x := p.Next; x != nil; x = x.Next { // (a later section's)
			if c := style.Of(x); x.Type == dom.ElementNode && c != nil && tablePart(c.Display.Kind) {
				for k := x.FirstChild; k != nil; k = k.Next {
					if c := style.Of(k); k.Type == dom.ElementNode && c != nil && c.Display.Kind == style.DisplayTableRow {
						return false
					}
				}
			}
		}
		n = p
	}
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
			sb.WriteRune(collapsibleLine)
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
		rs := []rune(strings.Trim(s, rangeStart+rangeEnd))
		if len(rs) == 1 {
			return strings.Replace(s, string(rs[0]), string(casing.Math(rs[0])), 1)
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

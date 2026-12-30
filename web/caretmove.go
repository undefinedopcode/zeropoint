package web

import (
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/wordseg"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Where the caret goes by words, sentences and paragraphs, as Chrome moves
// it: a paragraph is a block's text, or what's between line breaks in it;
// words are Intl.Segmenter's, with what's between them (but spaces) as
// words too.

// caretStops is the places the caret can be, by paragraph.
type caretStops struct {
	at   []layout.CaretStop
	para []int // which paragraph each is in
	// In an editing host: where each is in it, and its fixed pieces' text.
	marks []stopMark
	fixed []string
}

// paragraphs finds the paragraphs of c's stops.
func (c caretStops) paragraphs() caretStops {
	stops := c.at
	c.para = make([]int, len(stops))
	block := func(n *dom.Node) *dom.Node {
		for p := n.Parent; p != nil; p = p.Parent {
			if s := style.Of(p); s != nil && (blockLevel(s.Display.Kind) || s.Display.Kind == style.DisplayTableCell || s.Display.Kind == style.DisplayInlineBlock) {
				return p
			}
		}
		return nil
	}
	var last, lastBlock *dom.Node
	for i, s := range stops {
		if i == 0 {
			last, lastBlock = s.Node, block(s.Node)
			continue
		}
		split := false
		switch p := stops[i-1]; {
		case s.Node.Type != dom.TextNode || p.Node.Type != dom.TextNode:
			split = c.marks == nil || c.marks[i].line != c.marks[i-1].line // (an empty line, or by a fixed piece)
			last, lastBlock = s.Node, block(s.Node)
		case s.Node == last:
			split = strings.Contains(u16Cut(s.Node.Data, p.Off, s.Off), "\n") && keepsBreaks(s.Node)
		default:
			b := block(s.Node)
			split = b != lastBlock
			for x, n := last, 0; !split && x != nil && x != s.Node && n < 10000; x, n = nextInOrder(x), n+1 {
				split = x.Is(atom.Br)
			}
			last, lastBlock = s.Node, b
		}
		c.para[i] = c.para[i-1]
		if split {
			c.para[i]++
		}
	}
	return c
}

// keepsBreaks says newlines in text n break lines.
func keepsBreaks(n *dom.Node) bool {
	s := style.Of(n.Parent)
	return s != nil && s.WhiteSpaceCollapse != "" && s.WhiteSpaceCollapse != "collapse"
}

// u16Cut is s between two UTF-16 offsets.
func u16Cut(s string, a, b int) string {
	u := u16(s)
	a, b = max(0, min(a, len(u))), max(0, min(b, len(u)))
	if a >= b {
		return ""
	}
	return string(utf16.Decode(u[a:b]))
}

// ends is the first and last stop of stop i's paragraph.
func (c caretStops) ends(i int) (a, b int) {
	a, b = i, i
	for a > 0 && c.para[a-1] == c.para[i] {
		a--
	}
	for b+1 < len(c.at) && c.para[b+1] == c.para[i] {
		b++
	}
	return a, b
}

// same says stops i and j, with only such stops between them, are one
// place in the text: an offset's, or one text's end and the next's start.
func (c caretStops) same(i, j int) bool {
	if i > j {
		i, j = j, i
	}
	a, b := c.at[i], c.at[j]
	switch {
	case a.Node == b.Node:
		return a.Off == b.Off
	case a.Node.Type != dom.TextNode || b.Node.Type != dom.TextNode || c.para[i] != c.para[j] || caretHostOf(a.Node) != caretHostOf(b.Node):
		return false
	}
	return a.Off == dom.Length(a.Node) && b.Off == 0 && c.between(i) == ""
}

// rtlParagraph says n is in a block written right to left: the left arrow
// goes on in its text, whichever way the words there run.
func rtlParagraph(n *dom.Node) bool {
	for ; n != nil; n = n.Parent {
		if s := style.Of(n); s != nil && n.Type == dom.ElementNode && s.Display.Kind != style.DisplayInline && s.Display.Kind != style.DisplayContents {
			return s.Direction == "rtl"
		}
	}
	return false
}

// between is the text of the fixed pieces between stop j and the next.
func (c caretStops) between(j int) string {
	if c.marks == nil || j+1 >= len(c.marks) || c.marks[j].fixed >= c.marks[j+1].fixed {
		return ""
	}
	return strings.Join(c.fixed[c.marks[j].fixed:c.marks[j+1].fixed], "")
}

// text is the text of stops a to b, and where in it (UTF-16) each is.
func (c caretStops) text(a, b int) (string, []int) {
	var sb strings.Builder
	at, off := make([]int, b-a+1), 0
	for j := a; j < b; j++ {
		p, s := c.at[j], c.at[j+1]
		from := p.Off
		if s.Node != p.Node {
			from = 0
		}
		t := ""
		if s.Node.Type == dom.TextNode {
			t = u16Cut(s.Node.Data, from, s.Off)
		}
		if t != "" && strings.TrimSpace(t) == "" {
			t = " "
		}
		fixed := c.between(j)
		sb.WriteString(fixed)
		sb.WriteString(t)
		off += u16len(fixed) + u16len(t)
		at[j-a+1] = off
	}
	return sb.String(), at
}

// step is the stop one of by ("word", "sentence") on from stop i, or back.
// inside: it stays in the paragraph.
func (c caretStops) step(i int, by string, fwd, inside bool) int {
	a, b := c.ends(i)
	switch {
	case fwd && i == b:
		if inside || b+1 >= len(c.at) {
			return i
		}
		return b + 1
	case !fwd && i == a:
		if inside || a == 0 {
			return i
		}
		if by == "word" {
			return a - 1
		}
		i = a - 1 // (the last sentence of the one before)
		a, b = c.ends(i)
		if a == b {
			return a
		}
	}
	text, at := c.text(a, b)
	breaks := sentenceStops
	if by == "word" {
		breaks = wordStops
	}
	pos := at[i-a]
	if fwd {
		for _, s := range breaks(text) {
			if s[1] > pos {
				for j := i - a + 1; j < len(at); j++ {
					if at[j] >= s[1] {
						if at[j] == s[1] && a+j < b && c.between(a+j) != "" {
							j++ // (over the fixed piece there)
						}
						return a + j
					}
				}
			}
		}
		return b
	}
	to := 0
	for _, s := range breaks(text) {
		if s[0] < pos {
			to = s[0]
		}
	}
	for j := range at {
		if at[j] >= to {
			if at[j] > to && j > 0 && c.between(a+j-1) != "" {
				j-- // (a fixed piece's word: before the piece)
			}
			return a + j
		}
	}
	return a
}

// wordStops are the words of s, start and end (UTF-16), what's between
// them but spaces among them.
func wordStops(s string) (out [][2]int) {
	rs := []rune(s)
	at := make([]int, len(rs)+1)
	for i, r := range rs {
		at[i+1] = at[i] + max(1, utf16.RuneLen(r))
	}
	for _, w := range wordseg.Stops(rs) {
		out = append(out, [2]int{at[w.From], at[w.To]})
	}
	return out
}

// sentenceStops are the sentences of s, start and end (UTF-16; UAX #29's,
// near enough).
func sentenceStops(s string) (out [][2]int) {
	rs := []rune(s)
	from, at := 0, 0
	for i := 0; i < len(rs); {
		r := rs[i]
		w := func(r rune) { at += max(1, utf16.RuneLen(r)) }
		w(r)
		i++
		full := r == '.'
		if !full && !strings.ContainsRune("?!‽。！？．", r) {
			continue
		}
		for i < len(rs) && strings.ContainsRune(".?!。！？", rs[i]) {
			full = rs[i] == '.'
			w(rs[i])
			i++
		}
		for i < len(rs) && (strings.ContainsRune("\"'", rs[i]) || unicode.In(rs[i], unicode.Pe, unicode.Pf)) {
			w(rs[i])
			i++
		}
		spaced := false
		for i < len(rs) && unicode.IsSpace(rs[i]) {
			spaced = true
			w(rs[i])
			i++
		}
		if i == len(rs) {
			break
		}
		if full {
			// (an abbreviation, or a number)
			next := i
			for next < len(rs) && !unicode.IsLetter(rs[next]) && !strings.ContainsRune(".?!", rs[next]) {
				next++
			}
			if !spaced || next < len(rs) && unicode.IsLower(rs[next]) {
				continue
			}
		}
		out = append(out, [2]int{from, at})
		from = at
	}
	if at > from {
		out = append(out, [2]int{from, at})
	}
	return out
}

// outOfFixed is (n, off) but, at the start or end of a fixed piece's text
// in host h, beside the piece: there what's typed goes in.
func outOfFixed(h, n *dom.Node, off int) (*dom.Node, int) {
	if n.Type != dom.TextNode || off != 0 && off != dom.Length(n) {
		return n, off
	}
	for x := n; x != nil && x != h; x = x.Parent {
		if p := x.Parent; p != nil && x.Type == dom.ElementNode && fixedPiece(x) && (p == h || isEditable(p)) {
			if off == 0 {
				return p, dom.Index(x)
			}
			return p, dom.Index(x) + 1
		}
		if off == 0 && x.Prev != nil || off != 0 && x.Next != nil {
			break
		}
	}
	return n, off
}

// stopMark is where a stop is in its editing host: which line (as the
// document breaks them, not as they wrap), and how many fixed pieces come
// before it.
type stopMark struct{ line, fixed int }

// fixedPiece says x, in what's being edited, is one thing to the caret, in
// a line with text: what isn't editable (a mention, say), or an image.
func fixedPiece(x *dom.Node) bool {
	c := style.Of(x)
	if c == nil || c.Display.Kind == style.DisplayNone || c.Display.Kind == style.DisplayContents || blockLevel(c.Display.Kind) || c.Position == "absolute" || c.Position == "fixed" {
		return false
	}
	switch {
	case x.Is(atom.Br), x.Is(atom.Wbr):
		return false
	case x.Is(atom.Img), x.Is(atom.Video), x.Is(atom.Canvas), x.Is(atom.Iframe), x.Is(atom.Input), x.Is(atom.Select), x.Is(atom.Textarea), x.Is(atom.Button):
		return true
	}
	if ceState(x) != "false" {
		return false
	}
	own := false // (an editor in it is gone into)
	x.Walk(func(n *dom.Node) bool {
		own = own || n != x && n.Type == dom.ElementNode && isEditingHost(n)
		return !own
	})
	return !own
}

// hostStops puts the places that aren't in text among editing host h's
// stops: its empty lines (before their <br>), and either side of its
// fixed pieces where no text is.
func (z *Zero) hostStops(h *dom.Node, stops []layout.CaretStop) caretStops {
	in := map[*dom.Node]bool{} // text with stops
	for _, s := range stops {
		in[s.Node] = true
	}
	type place struct {
		n    int
		mark stopMark
	}
	at := map[*dom.Node]place{} // where text with stops is in the tree
	var lines []layout.CaretStop
	var where []place
	var fixed []string
	n, line := 0, 0
	fresh := true       // nothing on the line yet
	var after *dom.Node // the fixed piece last on the line
	add := func(p *dom.Node, i int, br *dom.Node) {
		x, top, ht, ok := z.caretPlace(h, p, i)
		if !ok {
			return
		}
		if br != nil {
			if pl, found := z.page.PlaceOf(br); found && pl.H > 0 {
				top = pl.Y
			}
		}
		lines, where = append(lines, layout.CaretStop{Node: p, Off: i, X: x, Y: top, H: ht}), append(where, place{n, stopMark{line, len(fixed)}})
	}
	beside := func() {
		if after != nil {
			add(after.Parent, dom.Index(after)+1, nil)
			after = nil
		}
	}
	end := func() {
		beside()
		line++
		fresh = true
	}
	var walk func(p *dom.Node)
	walk = func(p *dom.Node) {
		for x := p.FirstChild; x != nil; x = x.Next {
			switch {
			case x.Type == dom.TextNode:
				n++
				at[x] = place{n, stopMark{line, len(fixed)}}
				if in[x] {
					after = nil
				}
				if in[x] || strings.TrimSpace(x.Data) != "" || x.Data != "" && keepsBreaks(x) {
					fresh = false
				}
			case x.Type != dom.ElementNode:
			case x.Is(atom.Br):
				n++
				if fresh && (isEditable(x) || h.EditContext != nil) {
					add(p, dom.Index(x), x)
				}
				end()
			case h.EditContext == nil && fixedPiece(x):
				n++
				if after != nil {
					beside()
				} else if fresh {
					add(p, dom.Index(x), nil)
				}
				t := strings.TrimSpace(x.TextContent())
				if t == "" {
					t = "\uFFFC"
				}
				fixed = append(fixed, t)
				fresh, after = false, x
			default:
				n++
				c := style.Of(x)
				if c != nil && c.Display.Kind == style.DisplayNone {
					continue
				}
				block := c != nil && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents
				if block {
					end()
				} else if x.Is(atom.Img) {
					fresh = false
				}
				walk(x)
				if block {
					end()
				}
			}
		}
	}
	walk(h)
	beside()
	c := caretStops{fixed: fixed}
	k := 0
	upTo := func(n int) {
		for ; k < len(lines) && where[k].n < n; k++ {
			c.at, c.marks = append(c.at, lines[k]), append(c.marks, where[k].mark)
		}
	}
	for _, s := range stops {
		pl := at[s.Node]
		upTo(pl.n)
		c.at, c.marks = append(c.at, s), append(c.marks, pl.mark)
	}
	upTo(n + 1)
	return c
}

// besideFixed is where the caret's drawn at (n, off), beside a fixed piece
// with no text on its other side.
func (z *Zero) besideFixed(n *dom.Node, off int) (x, y, h float32, ok bool) {
	if n.Type != dom.ElementNode {
		return
	}
	var prev, next *dom.Node
	next = n.FirstChild
	for i := 0; i < off && next != nil; i++ {
		prev, next = next, next.Next
	}
	text := func(t *dom.Node, off int) bool {
		if t == nil || t.Type != dom.TextNode {
			return false
		}
		_, _, _, ok := z.page.CaretRect(t, off)
		return ok
	}
	if text(next, 0) || prev != nil && text(prev, dom.Length(prev)) {
		return
	}
	s := style.Of(n)
	rtl := s != nil && s.Direction == "rtl"
	piece, right := next, rtl
	if piece == nil || piece.Type != dom.ElementNode || !fixedPiece(piece) {
		piece, right = prev, !rtl
	}
	if piece == nil || piece.Type != dom.ElementNode || !fixedPiece(piece) {
		return
	}
	pl, found := z.page.PlaceOf(piece)
	if !found {
		return
	}
	x, y, h = pl.X, pl.Y, pl.H
	if right {
		x += pl.W
	}
	// (as high as the text in it, if it has any)
	piece.Walk(func(t *dom.Node) bool {
		if t.Type == dom.TextNode && !ok {
			if _, ty, th, shown := z.page.CaretRect(t, 0); shown {
				y, h, ok = ty, th, true
			}
		}
		return !ok
	})
	return x, y, h, true
}

package web

import (
	"strings"
	"unicode"
	"unicode/utf16"

	"golang.org/x/net/html/atom"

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
}

// paragraphs finds the paragraphs of stops.
func paragraphs(stops []layout.CaretStop) caretStops {
	c := caretStops{stops, make([]int, len(stops))}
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
			split = true // (an empty line)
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
		sb.WriteString(t)
		off += u16len(t)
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
			return a + j
		}
	}
	return a
}

// wordStops are the words of s, start and end (UTF-16), what's between
// them but spaces among them.
func wordStops(s string) (out [][2]int) {
	u := u16(s)
	seg := segmentUTF16(s, "word")
	glued := false // the last was punctuation, just before
	for i := 0; i < len(seg); i += 2 {
		from, to := seg[i], len(u)
		if i+2 < len(seg) {
			to = seg[i+2]
		}
		word := seg[i+1] == 1
		if !word && strings.TrimSpace(string(utf16.Decode(u[from:to]))) == "" {
			glued = false
			continue
		}
		if !word && glued {
			out[len(out)-1][1] = to
			continue
		}
		out = append(out, [2]int{from, to})
		glued = !word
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

// emptyLines puts the empty lines of editing host h among stops: where the
// caret is before their <br>.
func (z *Zero) emptyLines(h *dom.Node, stops []layout.CaretStop) []layout.CaretStop {
	order := map[*dom.Node]int{} // where nodes with stops are in the tree
	var lines []layout.CaretStop
	var where []int
	n := 0
	fresh := true // nothing on the line yet
	var walk func(p *dom.Node)
	walk = func(p *dom.Node) {
		for x := p.FirstChild; x != nil; x = x.Next {
			n++
			switch {
			case x.Type == dom.TextNode:
				order[x] = n
				if strings.TrimSpace(x.Data) != "" || x.Data != "" && keepsBreaks(x) {
					fresh = false
				}
			case x.Type != dom.ElementNode:
			case x.Is(atom.Br):
				if fresh && (isEditable(x) || h.EditContext != nil) {
					i := dom.Index(x)
					if at, top, ht, ok := z.caretPlace(h, p, i); ok {
						if pl, found := z.page.PlaceOf(x); found && pl.H > 0 {
							top = pl.Y
						}
						lines, where = append(lines, layout.CaretStop{Node: p, Off: i, X: at, Y: top, H: ht}), append(where, n)
					}
				}
				fresh = true
			default:
				c := style.Of(x)
				if c != nil && c.Display.Kind == style.DisplayNone {
					continue
				}
				block := c != nil && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayContents
				if block {
					fresh = true
				} else if x.Is(atom.Img) {
					fresh = false
				}
				walk(x)
				if block {
					fresh = true
				}
			}
		}
	}
	walk(h)
	if len(lines) == 0 {
		return stops
	}
	out := make([]layout.CaretStop, 0, len(stops)+len(lines))
	k := 0
	for _, s := range stops {
		for k < len(lines) && where[k] < order[s.Node] {
			out = append(out, lines[k])
			k++
		}
		out = append(out, s)
	}
	return append(out, lines[k:]...)
}

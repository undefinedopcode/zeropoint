package zeropoint

import (
	"regexp"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Links in a terminal: the program's own (OSC 8, which the engine marks
// TermLink and looks up with LinkAt) and URLs in the text. Holding Ctrl
// over one underlines it; Ctrl+click opens it, and a right click over one
// reports it too, for a context menu.

// TerminalLink reports a link clicked in a terminal: Ctrl+left click (to
// open it) or a right click (to offer Open and Copy Link; the Click for
// the context menu follows).
type TerminalLink struct {
	ID     string
	URL    string
	Button MouseButton
}

func (TerminalLink) isEvent() {}

// termLink is a link's place: cells From..To (exclusive) of Row.
type termLink struct {
	url           string
	row, from, to int
}

// urlRE finds URLs in text. Trailing punctuation is trimmed after.
var urlRE = regexp.MustCompile(`\b(?:https?|ftp|file)://[^\s<>"'` + "`" + `]+|\bmailto:[^\s<>"'` + "`" + `]+`)

// linkAt is the link at cell (col, row), if any.
func (ts *termState) linkAt(col, row int) (termLink, bool) {
	sc := &ts.screen
	if row < 0 || row >= sc.Rows || col < 0 || col >= sc.Cols {
		return termLink{}, false
	}
	cells := sc.Row(row)
	if cells[col].Attrs&TermLink != 0 {
		from, to := col, col+1
		for from > 0 && cells[from-1].Attrs&TermLink != 0 {
			from--
		}
		for to < len(cells) && cells[to].Attrs&TermLink != 0 {
			to++
		}
		if url := ts.eng.LinkAt(col, row); url != "" {
			return termLink{url, row, from, to}, true
		}
	}
	// The row's text, with each byte's cell.
	var sb strings.Builder
	var cellOf []int
	for x := 0; x < len(cells); x++ {
		t := cells[x].Text
		if t == "" {
			t = " "
		}
		sb.WriteString(t)
		for range len(t) {
			cellOf = append(cellOf, x)
		}
		if cells[x].Attrs&TermWide != 0 {
			x++
		}
	}
	text := sb.String()
	for _, m := range urlRE.FindAllStringIndex(text, -1) {
		end := m[1] - trimURL(text[m[0]:m[1]])
		if end <= m[0] {
			continue
		}
		from, to := cellOf[m[0]], cellOf[end-1]+1
		if cells[to-1].Attrs&TermWide != 0 {
			to++
		}
		if col >= from && col < to {
			return termLink{text[m[0]:end], row, from, to}, true
		}
	}
	return termLink{}, false
}

// trimURL is how many bytes of trailing punctuation to drop from a URL
// found in text: sentence punctuation, and closing brackets that weren't
// opened in it.
func trimURL(u string) int {
	n := 0
	for len(u) > 0 {
		c := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?'\"", c) >= 0:
		case c == ')' && strings.Count(u, "(") < strings.Count(u, ")"),
			c == ']' && strings.Count(u, "[") < strings.Count(u, "]"),
			c == '}' && strings.Count(u, "{") < strings.Count(u, "}"):
		default:
			return n
		}
		u, n = u[:len(u)-1], n+1
	}
	return n
}

// termLinkHover updates the link under the pointer, shown while ctrl is
// held.
func (w *Window) termLinkHover(n *node, ctrl bool) {
	ts := n.term
	var l termLink
	ok := false
	if ctrl && termReady(n) && n.hovered {
		m := w.termMouse(n, TermMouseMove, ButtonLeft, false)
		if m.X >= 0 && m.Y >= 0 && m.X < float32(ts.cols)*ts.cellW && m.Y < float32(ts.rows)*ts.cellH {
			l, ok = ts.linkAt(m.Col, m.Row)
		}
	}
	if !ok {
		l = termLink{}
	}
	if l != ts.link {
		ts.link = l
		w.dirty = true
		w.updateCursor()
	}
}

// termLinkClick reports the link under the pointer, if any.
func (w *Window) termLinkClick(n *node, b MouseButton) bool {
	if !termReady(n) || n.el.id == "" {
		return false
	}
	m := w.termMouse(n, TermMousePress, b, false)
	if m.X < 0 || m.Y < 0 || m.X >= float32(n.term.cols)*n.term.cellW || m.Y >= float32(n.term.rows)*n.term.cellH {
		return false
	}
	l, ok := n.term.linkAt(m.Col, m.Row)
	if ok {
		w.emit(TerminalLink{ID: n.el.id, URL: l.url, Button: b})
	}
	return ok
}

// paintLink underlines the hovered link.
func (ts *termState) paintLink(l *render.List, c *frameCtx, ox, oy, op float32) {
	k := ts.link
	if k.url == "" || k.row >= ts.screen.Rows {
		return
	}
	col := c.theme.Accent
	y := oy + float32(k.row)*ts.cellH + min(ts.base+ts.line, ts.cellH-ts.line)
	l.AddQuad(render.Quad{Rect: render.Rect{X: ox + float32(k.from)*ts.cellW, Y: y, W: float32(k.to-k.from) * ts.cellW, H: ts.line}, Fill: col.r(), Opacity: op})
}

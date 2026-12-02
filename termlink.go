package zeropoint

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Links in a terminal: the program's own (OSC 8, which the engine marks
// TermLink and looks up with LinkAt) and URLs in the text. Holding Ctrl
// over one underlines it; Ctrl+click opens it, and a right click over one
// reports it too, for a context menu.

// TerminalLink reports a link clicked in a terminal: Ctrl+left click (to
// open it; Mods says what else was held) or a right click (to offer Open
// and Copy Link; the Click for the context menu follows). A file path
// (FileLinks) is File, its URL the path as shown ("src/main.go"), and
// Line and Col what followed it ("main.go:12:5"), if anything.
type TerminalLink struct {
	ID        string
	URL       string
	Button    MouseButton
	Mods      Mods
	File      bool
	Line, Col int
}

func (TerminalLink) isEvent() {}

// TermLinkInfo is a link shown in a terminal (TerminalLinks): as in
// TerminalLink, and its place, cells From..To (exclusive) of Row.
type TermLinkInfo struct {
	URL           string
	File          bool
	Line, Col     int
	Row, From, To int
}

// TerminalLinks lists the links shown in a terminal, asked for with
// Window.ListLinks: top to bottom, and Pointer the index of the one under
// the pointer (-1 for none).
type TerminalLinks struct {
	ID      string
	Links   []TermLinkInfo
	Pointer int
}

func (TerminalLinks) isEvent() {}

// ListLinks asks for the links shown in the terminal with this ID, sent
// as TerminalLinks: for a viewer that steps through them. Safe from any
// goroutine.
func (w *Window) ListLinks(id string) { w.queueTermOp(termOp{id: id, links: true}) }

// FileLinks makes file paths in a terminal links, as URLs are: absolute
// ones, ~/ and ./ ones, and relative ones with a slash ("src/main.go"),
// with any :line:col after. A bare name ("main.go", as ls prints) is one
// only if exists says so (called with it as shown, on the window's
// goroutine; nil: never). The app resolves the path, against the
// terminal's directory.
func (e *El) FileLinks(on bool, exists func(name string) bool) *El {
	e.termFiles, e.termFileExists = on, exists
	return e
}

// termLink is a link's place: cells From..To (exclusive) of Row.
type termLink struct {
	url           string
	row, from, to int
	file          bool
	line, col     int
}

func (l termLink) info() TermLinkInfo {
	return TermLinkInfo{URL: l.url, File: l.file, Line: l.line, Col: l.col, Row: l.row, From: l.from, To: l.to}
}

// urlRE finds URLs in text. Trailing punctuation is trimmed after.
var urlRE = regexp.MustCompile(`\b(?:https?|ftp|file)://[^\s<>"'` + "`" + `]+|\bmailto:[^\s<>"'` + "`" + `]+`)

// fileRE finds file paths in text: absolute, ~/ and ./ ones; relative
// ones with a slash; and bare names with an extension (the second group,
// links only if they exist). Then any :line[:col].
var fileRE = regexp.MustCompile(`(?:(?:~|\.{1,2})?/[^\s'"<>|;(){}\[\]` + "`" + `:]+` +
	`|[\w@+.-]+(?:/[\w@+.-]+)+/?` +
	`|([\w@+-][\w@+.-]*\.[A-Za-z][A-Za-z0-9]{0,7}))` +
	`(?::(\d+)(?::(\d+))?)?`)

// linkAt is the link at cell (col, row), if any.
func (ts *termState) linkAt(col, row int, files bool, exists func(string) bool) (termLink, bool) {
	for _, l := range ts.rowLinks(row, files, exists) {
		if col >= l.from && col < l.to {
			return l, true
		}
	}
	return termLink{}, false
}

// rowLinks are a row's links, left to right: the program's (OSC 8), URLs,
// and with files, file paths.
func (ts *termState) rowLinks(row int, files bool, exists func(string) bool) []termLink {
	sc := &ts.screen
	if row < 0 || row >= sc.Rows {
		return nil
	}
	cells := sc.Row(row)
	var out []termLink
	taken := func(from, to int) bool {
		for _, l := range out {
			if from < l.to && to > l.from {
				return true
			}
		}
		return false
	}
	for x := 0; x < len(cells); x++ {
		if cells[x].Attrs&TermLink == 0 {
			continue
		}
		from := x
		for x < len(cells) && cells[x].Attrs&TermLink != 0 {
			x++
		}
		if url := ts.eng.LinkAt(from, row); url != "" {
			out = append(out, termLink{url: url, row: row, from: from, to: x})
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
	span := func(a, b int) (int, int) {
		from, to := cellOf[a], cellOf[b-1]+1
		if cells[to-1].Attrs&TermWide != 0 {
			to++
		}
		return from, to
	}
	for _, m := range urlRE.FindAllStringIndex(text, -1) {
		end := m[1] - trimURL(text[m[0]:m[1]])
		if end <= m[0] {
			continue
		}
		if from, to := span(m[0], end); !taken(from, to) {
			out = append(out, termLink{url: text[m[0]:end], row: row, from: from, to: to})
		}
	}
	if files {
		for _, m := range fileRE.FindAllStringSubmatchIndex(text, -1) {
			if l, ok := fileLink(text, m, exists); ok {
				l.row = row
				if l.from, l.to = span(l.from, l.to); !taken(l.from, l.to) {
					out = append(out, l)
				}
			}
		}
		slices.SortFunc(out, func(a, b termLink) int { return a.from - b.from })
	}
	return out
}

// fileLink makes a file link of fileRE's match m in text (its from and to
// in bytes), or says it isn't one: in a word (a@b/c, x=y/z is fine), all
// punctuation, or a bare name that doesn't exist.
func fileLink(text string, m []int, exists func(string) bool) (termLink, bool) {
	a, b := m[0], m[1]
	if a > 0 {
		if c := text[a-1]; c == '@' || c == '.' || c == '-' || c == '_' || c == '+' ||
			c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == ':' {
			return termLink{}, false // part of something else (a URL's host, user@host:path)
		}
	}
	pathEnd := b
	if m[4] >= 0 { // :line
		pathEnd = m[4] - 1
	}
	path := text[a:pathEnd]
	if m[4] < 0 { // trailing punctuation isn't the path's
		path = path[:len(path)-trimURL(path)]
		b = a + len(path)
	}
	if strings.Trim(path, "./~") == "" {
		return termLink{}, false
	}
	if m[2] == a && m[3] == pathEnd { // a bare name
		if exists == nil || !exists(path) {
			return termLink{}, false
		}
	}
	l := termLink{url: path, file: true, from: a, to: b}
	if m[4] >= 0 {
		l.line, _ = strconv.Atoi(text[m[4]:m[5]])
	}
	if m[6] >= 0 {
		l.col, _ = strconv.Atoi(text[m[6]:m[7]])
	}
	return l, true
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
			l, ok = ts.linkAt(m.Col, m.Row, n.el.termFiles, n.el.termFileExists)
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
	l, ok := n.term.linkAt(m.Col, m.Row, n.el.termFiles, n.el.termFileExists)
	if ok {
		w.emit(TerminalLink{ID: n.el.id, URL: l.url, Button: b, Mods: appMods(Mods(w.app.sys.Mods())),
			File: l.file, Line: l.line, Col: l.col})
	}
	return ok
}

// listLinks sends the links a terminal shows (ListLinks).
func (w *Window) listLinks(n *node) {
	ev := TerminalLinks{ID: n.el.id, Pointer: -1}
	ts := n.term
	if ts == nil || !termReady(n) {
		w.emit(ev)
		return
	}
	col, row := -1, -1
	if n.hovered {
		m := w.termMouse(n, TermMouseMove, ButtonLeft, false)
		if m.X >= 0 && m.Y >= 0 {
			col, row = m.Col, m.Row
		}
	}
	for y := range ts.screen.Rows {
		for _, l := range ts.rowLinks(y, n.el.termFiles, n.el.termFileExists) {
			if y == row && col >= l.from && col < l.to {
				ev.Pointer = len(ev.Links)
			}
			ev.Links = append(ev.Links, l.info())
		}
	}
	w.emit(ev)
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

package zeropoint

import (
	"strings"
	"testing"
	"time"
)

// A text area's lines wrap at its width: its rows are what the arrow
// keys, Home and End and clicks go by, a row that broke at a space ends
// before it, and the text doesn't scroll sideways. A newline still ends a
// line.
func TestTextAreaWraps(t *testing.T) {
	long := strings.Repeat("word ", 30) + "end"
	h := newHarness(t, Col(TextArea(&DarkTheme, "notes", long+"\nshort").W(Px(200)).H(Px(300))).Padding(20))
	in := h.node("notes")
	h.click(in)
	h.frame()
	ed := in.edit
	rows := ed.lineCount()
	if rows < 5 {
		t.Fatalf("%d rows", rows)
	}
	for k := range rows {
		if w := ed.line(k).Width; w > ed.wrapW+0.5 {
			t.Errorf("row %d is %v wide, past %v", k, w, ed.wrapW)
		}
	}
	if last := ed.lineStartOf(rows - 1); string(ed.text[last:]) != "short" {
		t.Errorf("the last row starts %q", string(ed.text[last:]))
	}
	if ed.width() > ed.wrapW || ed.scrollX != 0 {
		t.Errorf("width %v (wrap %v), scrolled %v", ed.width(), ed.wrapW, ed.scrollX)
	}
	// Home and End go to the row's ends; End stops before the space it
	// broke at.
	h.key(KeyHome, "", ModCtrl)
	h.key(KeyEnd, "", 0)
	row1 := ed.lineStartOf(1)
	if ed.caret != row1-1 || ed.text[ed.caret] != ' ' {
		t.Fatalf("end: caret %d, the second row at %d", ed.caret, row1)
	}
	if k, _ := ed.lineOf(ed.caret); k != 0 {
		t.Fatalf("end: on row %d", k)
	}
	// Down goes to the next row of the same line.
	h.key(KeyHome, "", 0)
	h.key(KeyDown, "", 0)
	if ed.caret != row1 {
		t.Fatalf("down: caret %d, want %d", ed.caret, row1)
	}
	// A click on the third row puts the caret on it.
	h.w.lastClickAt = time.Time{}
	lh := in.block.LineHeight
	h.at((in.textX+2)/h.w.scale, (in.textY+lh*2.5)/h.w.scale)
	h.press()
	h.release()
	h.frame()
	if k, _ := ed.lineOf(ed.caret); k != 2 {
		t.Fatalf("click: caret %d on row %d", ed.caret, k)
	}
	// Typing rewraps.
	h.key(KeyHome, "", ModCtrl)
	h.typeText(strings.Repeat("x", 12) + " ")
	h.frame()
	if ed.lineCount() <= rows-1 {
		t.Errorf("rows %d after typing (were %d)", ed.lineCount(), rows)
	}
	// Wider, fewer rows.
	h.show(Col(TextArea(&DarkTheme, "notes", string(ed.text)).W(Px(600)).H(Px(300))).Padding(20))
	h.frame()
	if n := ed.lineCount(); n >= rows {
		t.Errorf("%d rows at 600px, %d at 200", n, rows)
	}
}

// Tabs in a text area are laid out to stops, not shown as a space.
func TestTextAreaTabs(t *testing.T) {
	h := newHarness(t, Col(TextArea(&DarkTheme, "notes", "\tx\n x")).Padding(20))
	h.frame()
	ed := h.node("notes").edit
	if tab, sp := ed.colX(0, 1), ed.colX(1, 1); tab < 3*sp {
		t.Errorf("a tab is %v wide, a space %v", tab, sp)
	}
}

// A text area with a Syntax stays prose, wrapping, with its text in the
// syntax's colours: each row's own, however far into its line it is.
func TestTextAreaSyntax(t *testing.T) {
	long := strings.Repeat("word ", 25) + "func " + strings.Repeat("word ", 25) + "func 7"
	asked := 0
	h := newHarness(t, Col(TextArea(&DarkTheme, "notes", long+"\nfunc").Wrap().Syntax(wordSyntax{&asked}).W(Px(200)).H(Px(600))).Padding(20))
	in := h.node("notes")
	ed := in.edit
	if ed.code || ed.lineCount() < 6 {
		t.Fatalf("code %v, %d rows", ed.code, ed.lineCount())
	}
	cols := glyphColors(h)
	if k, n := cols[DarkSyntax[SyntaxKeyword]], cols[DarkSyntax[SyntaxNumber]]; k != 12 || n != 1 {
		t.Fatalf("%d keyword glyphs (want 12), %d numbers (want 1)", k, n)
	}
	// Which glyphs: the keyword ones are all f, u, n or c.
	for _, g := range h.w.list.Glyphs {
		if Color(g.Color) == DarkSyntax[SyntaxKeyword] && g.Rect.Y < in.textY+in.block.LineHeight {
			t.Fatalf("a keyword glyph on the first row, which has none")
		}
	}
}

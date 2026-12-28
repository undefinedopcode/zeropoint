package zeropoint

import (
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// fakeSet lays each character out 10 wide, 5 to a row, rows 20 high (30
// for one with a T), starting 7 across.
func fakeSet(adorned *int) *Typesetting {
	rows := func(ts *text.System, line string, first bool, scale float32) (out []text.Row) {
		rs := []rune(line)
		var y float32
		for {
			n := min(5, len(rs))
			cells := make([]text.Cell, n)
			for i := range cells {
				cells[i] = text.Cell{From: 7 + 10*float32(i), To: 17 + 10*float32(i)}
			}
			h := float32(20)
			if strings.ContainsRune(string(rs[:n]), 'T') {
				h = 30
			}
			out = append(out, text.Row{Line: text.Compose(cells, 7+10*float32(n), nil, scale, 15*scale, h*scale), Top: y * scale, Height: h * scale,
				CaretTop: 2 * scale, CaretHeight: 16 * scale,
				Adorn: func(*render.List, float32, float32, float32, bool) { *adorned++ }})
			y += h
			if rs = rs[n:]; len(rs) == 0 {
				return out
			}
		}
	}
	return &Typesetting{Key: 1, Rows: rows, Placeholder: rows}
}

func TestTypesetField(t *testing.T) {
	var adorned int
	h := newHarness(t, Col(TextArea(&DarkTheme, "f", "abcdefgTij\nxyz").Typeset(fakeSet(&adorned)).W(Px(200)).H(Px(300))).Padding(20))
	in := h.node("f")
	h.click(in)
	h.frame()
	ed, sc := in.edit, h.w.scale
	if n := ed.lineCount(); n != 3 {
		t.Fatalf("%d rows", n)
	}
	if adorned == 0 {
		t.Error("nothing adorned")
	}
	for k, want := range []float32{0, 20, 50, 70} {
		if got := ed.rowTop(k) / sc; got != want {
			t.Errorf("row %d at %v; want %v", k, got, want)
		}
	}
	for _, c := range []struct {
		x, y float32
		want int
	}{{8, 5, 0}, {28, 5, 2}, {28, 45, 7}, {28, 55, 13}, {90, 200, 14}, {0, 21, 5}} {
		h.w.lastClickAt = time.Time{}
		h.at((in.textX)/sc+c.x, in.textY/sc+c.y)
		h.press()
		h.release()
		h.frame()
		if ed.caret != c.want {
			t.Errorf("a click at %v, %v: the caret's at %d; want %d", c.x, c.y, ed.caret, c.want)
		}
	}
	// Down and up the rows, keeping its place across.
	ed.moveTo(3, false)
	for _, want := range []int{8, 14, 14} {
		h.key(KeyDown, "", 0)
		if ed.caret != want {
			t.Errorf("down: at %d; want %d", ed.caret, want)
		}
	}
	h.key(KeyUp, "", 0)
	h.key(KeyUp, "", 0)
	if ed.caret != 3 {
		t.Errorf("up: at %d", ed.caret)
	}
	h.key(Key('q'), "q", 0)
	if got := string(ed.text); got != "abcqdefgTij\nxyz" || ed.lineCount() != 4 {
		t.Errorf("%q in %d rows", got, ed.lineCount())
	}
	// What's being composed takes room.
	ed.setPreedit("12345", 5)
	h.frame()
	if line, x, _ := ed.caretPos(); ed.lineCount() != 5 || x/sc < 7 || line > 2 {
		t.Errorf("composing: the caret's on %d at %v, %d rows", line, x, ed.lineCount())
	}
	ed.setPreedit("", 0)
	// Another layout of the same text.
	h.frame()
	if n := ed.lineCount(); n != 4 {
		t.Errorf("%d rows after", n)
	}
}

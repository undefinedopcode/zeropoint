package layout

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A field's text is laid out as the page's is: its rows have all of its
// characters, each with its place, and are where its styles say.
func TestFieldText(t *testing.T) {
	const long = "Straße zwei  drei vier fünf sechs sieben acht "
	src := page + `<div id=div style="font:20px/30px Liberation Sans,Arial,sans-serif;width:200px;white-space:pre-wrap">` + long + `</div>
<style>textarea,input{font:20px/30px "Liberation Sans",Arial,sans-serif;width:200px;padding:0;border:0}</style>
<textarea id=plain></textarea><textarea id=right style="text-align:right"></textarea><textarea id=mid style="text-align:center;text-indent:40px"></textarea>
<textarea id=rtl dir=rtl></textarea><textarea id=off wrap=off></textarea><textarea id=up style="text-transform:uppercase;letter-spacing:3px"></textarea>
<textarea id=normal style="white-space:normal;text-align:justify"></textarea>
<input id=one style="line-height:3px"><input id=tall style="line-height:50px"><input id=dots style="text-overflow:ellipsis">`
	p, doc := lay(t, src, 600)
	ts := text.New(256, nil)
	rows := func(id, line string, first, one, dots bool) []text.Row {
		s := style.Of(doc.ByID(id)).Style
		f := NewFieldText(ts, s, "de", 200, one, dots, nil, 0)
		return f.Rows(ts, line, first, 2)
	}
	for _, id := range []string{"plain", "right", "mid", "rtl", "off", "up", "normal"} {
		for _, line := range []string{long, "", " ", "  x", "שלום abc עולם 123 שלום abc עולם", "a\u00adb\tc", "eine\u0301 👩‍👩‍👧 fi"} {
			n, bottom := 0, float32(0)
			for i, r := range rows(id, line, true, false, false) {
				if near(r.Top, bottom) != true || r.Height != 60 {
					t.Errorf("%s %q: row %d at %v, %v high; want %v, 60", id, line, i, r.Top, r.Height, bottom)
				}
				bottom = r.Top + r.Height
				n += r.Line.Runes
				for k := range r.Line.Runes + 1 {
					if x := r.Line.CaretX(k); math.IsNaN(float64(x)) || id != "off" && (x < -20 || x > 420) {
						t.Errorf("%s %q: row %d: the caret before %d is at %v", id, line, i, k, x)
					}
				}
				for _, g := range r.Line.Glyphs {
					if g.Cluster >= r.Line.Runes {
						t.Errorf("%s %q: a glyph of %d, of %d", id, line, g.Cluster, r.Line.Runes)
					}
				}
			}
			if want := len([]rune(line)); n != want {
				t.Errorf("%s %q: %d characters; want %d", id, line, n, want)
			}
		}
	}
	at := func(id, line string, k int, first bool) float32 {
		return rows(id, line, first, false, false)[0].Line.CaretX(k)
	}
	for _, c := range []struct {
		what      string
		got, want float32
	}{
		{"plain", at("plain", "", 0, true), 0}, {"right, empty", at("right", "", 0, true), 400}, {"right", at("right", "abc", 3, true), 400},
		{"centred, empty", at("mid", "", 0, false), 200}, {"centred, indented", at("mid", "", 0, true), 240},
		{"right to left", at("rtl", "אבג", 0, true), 400}, {"right to left, empty", at("rtl", "", 0, true), 400},
	} {
		if !near(c.got, c.want) {
			t.Errorf("%s: the caret's at %v; want %v", c.what, c.got, c.want)
		}
	}
	if n := len(rows("off", long, true, false, false)); n != 1 {
		t.Errorf("wrap=off: %d rows", n)
	}
	if n := len(rows("plain", long, true, false, false)); n != len(p.BoxOf(doc.ByID("div")).Lines) {
		t.Errorf("%d rows; not as many as the page's", n)
	}
	// ß is both of the letters it's shown as.
	r := rows("up", "aßb", true, false, false)[0].Line
	if w := r.CaretX(2) - r.CaretX(1); w < 1.8*(r.CaretX(1)-r.CaretX(0)) {
		t.Errorf("ß is %v wide", w)
	}
	// An input's lines are no closer than its font's.
	if h := rows("one", "x", true, true, false)[0].Height; h < 40 || h > 50 {
		t.Errorf("line-height: 3px: %v", h)
	}
	if h := rows("tall", "x", true, true, false)[0].Height; h != 100 {
		t.Errorf("line-height: 50px: %v", h)
	}
	if r := rows("dots", long, true, true, true); len(r) != 1 || r[0].Line.Glyphs[len(r[0].Line.Glyphs)-1].Cluster != -1 {
		t.Error("not cut short")
	}
}

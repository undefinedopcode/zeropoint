package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// How big selects are, as Chrome has them: by their options' text as
// it's shown, their groups', and the arrow's room unless they've none.
func TestSelectSizes(t *testing.T) {
	font := "font:20px/24px sans-serif;border:0;padding:0;"
	p, doc := lay(t, page+`<select id=a style="`+font+`"><option>ab</select>
<select id=none style="`+font+`appearance:none"><option>ab</select>
<select id=spaced style="`+font+`letter-spacing:5px"><option>ab</select>
<select id=up style="`+font+`text-transform:uppercase"><option>ab</select><select id=AB style="`+font+`"><option>AB</select>
<select id=in style="`+font+`"><optgroup label=long-label><option>ab</optgroup></select>
<select id=tall style="`+font+`appearance:none;line-height:50px"><option>ab</select>
<select id=not style="`+font+`line-height:50px"><option>ab</select>`, 900)
	box := func(id string) *Box { return p.BoxOf(doc.ByID(id)) }
	a := box("a")
	if w := box("none").W; !near(a.W-20, w) {
		t.Errorf("with the arrow %v wide, without %v", a.W, w)
	}
	if w := box("spaced").W; !near(w, a.W+10) {
		t.Errorf("spaced: %v; want %v", w, a.W+10)
	}
	if w, want := box("up").W, box("AB").W; !near(w, want) {
		t.Errorf("in capitals: %v; want %v", w, want)
	}
	if w := box("in").W; w <= a.W+10 || w > a.W+40 {
		t.Errorf("in a group: %v; want a little more than %v", w, a.W)
	}
	if h := box("tall").H; !near(h, 50) {
		t.Errorf("its own line height: %v", h)
	}
	if b := box("not"); !near(b.H, a.H) || b.Style.LineHeight.Kind != style.LineNormal {
		t.Errorf("the browser's: %v high (%v); want %v", b.H, b.Style.LineHeight, a.H)
	}
}

// A select the page styles is drawn as it says: its choice in its own
// colour, and the arrow unless it says none.
func TestSelectFace(t *testing.T) {
	for _, c := range []struct {
		css    string
		glyphs int
	}{{"", 3}, {"appearance:none", 3}, {"visibility:hidden", 0}} {
		p, _ := lay(t, page+`<select style="color:rgb(255,0,0);border:0;`+c.css+`"><option>a<option selected>bcd</select>`, 300)
		n := 0
		for _, g := range painted(p, 1, 0).Glyphs {
			if g.Color.R > 0.9 && g.Color.B < 0.1 {
				n++
			}
		}
		if n != c.glyphs {
			t.Errorf("%q: %d letters drawn; want %d", c.css, n, c.glyphs)
		}
	}
}

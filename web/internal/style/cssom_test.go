package style

import "testing"

// Specified values and declaration blocks serialize as Chrome's do.
func TestCSSOMBlock(t *testing.T) {
	for _, c := range []struct{ name, value, get, text string }{
		{"color", "rgb(0,0,255)", "rgb(0, 0, 255)", "color: rgb(0, 0, 255);"},
		{"color", "RED", "red", "color: red;"},
		{"color", "#ABCDEF", "rgb(171, 205, 239)", "color: rgb(171, 205, 239);"},
		{"color", "#0008", "rgba(0, 0, 0, 0.533)", ""},
		{"margin", "1px 2px 1px 2px", "1px 2px", "margin: 1px 2px;"},
		{"background", "url(a.png) no-repeat red", `url("a.png") no-repeat red`, `background: url("a.png") no-repeat red;`},
		{"transform", "rotate(45DEG)", "rotate(45deg)", "transform: rotate(45deg);"},
		{"font", "bold 12px/1.5 serif", "bold 12px / 1.5 serif", "font: bold 12px / 1.5 serif;"},
		{"grid-template-columns", "repeat(2,1fr)", "repeat(2, 1fr)", ""},
		{"--x", "  {a}  ", "{a}", "--x: {a};"},
		{"margin-inline", "1px", "1px", "margin-inline: 1px;"},
		{"font-family", "'Open Sans', Arial", `"Open Sans", Arial`, ""},
		{"opacity", ".50", "0.5", ""},
		{"-webkit-transform", "scale(2)", "scale(2)", "transform: scale(2);"},
		{"border", "1px solid red", "1px solid red", "border: 1px solid red;"},
		{"padding", "var(--p)", "var(--p)", "padding: var(--p);"},
		{"color", "hsl(120, 50%, 50%)", "rgb(64, 191, 64)", ""},
		{"color", "oklch(50% 0.1 120)", "oklch(50% 0.1 120)", ""},
	} {
		b := &Block{}
		b.Set(c.name, c.value, false, nil)
		if g := b.Get(c.name); g != c.get {
			t.Errorf("%s: %q: got %q, want %q", c.name, c.value, g, c.get)
		}
		if c.text != "" && b.Text() != c.text {
			t.Errorf("%s: %q: text %q, want %q", c.name, c.value, b.Text(), c.text)
		}
	}
	b := ParseBlock("margin:1px 2px", nil)
	b.Set("margin-top", "5px", false, nil)
	if got := [3]string{b.Get("margin-right"), b.Text(), b.Item(0)}; got != [3]string{"2px", "margin: 5px 2px 1px;", "margin-top"} || b.Len() != 4 {
		t.Errorf("margin then margin-top: %q (%d)", got, b.Len())
	}
	b = ParseBlock("color: red !important; color: blue; width: 1px", nil)
	if b.Text() != "width: 1px; color: red !important;" {
		t.Errorf("importance: %q", b.Text())
	}
}

// A shorthand set with var() whose longhands were partly taken over
// stays in the text, before what took them over.
func TestCSSOMPendingShorthand(t *testing.T) {
	b := ParseBlock("border-style: dashed; border-left: var(--b1); border-width: var(--w)", nil)
	b.Set("border-left", "var(--b2)", false, nil)
	if got := b.Text(); got != "border-width: var(--w); border-top-style: dashed; border-right-style: dashed; border-bottom-style: dashed; border-left: var(--b2);" {
		t.Errorf("got %q", got)
	}
}

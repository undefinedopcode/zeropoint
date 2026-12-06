package zeropoint

import (
	"strings"
	"testing"
)

func sheetHarness(t *testing.T, css string, root *El) *harness {
	t.Helper()
	ss, err := ParseStyleSheet(css)
	if err != nil {
		t.Fatal(err)
	}
	if p := ss.Check(&DarkTheme); len(p) > 0 {
		t.Fatalf("problems: %v", p)
	}
	h := newHarness(t, root)
	h.w.setSheet(ss)
	h.frame()
	return h
}

// hoverNode moves the pointer to n's centre.
func (h *harness) hoverNode(n *node) {
	sc := h.w.scale
	h.at((n.abs.X+n.abs.W/2)/sc, (n.abs.Y+n.abs.H/2)/sc)
	h.frame()
}

func TestStyleSheetCascade(t *testing.T) {
	th := &DarkTheme
	red, blue, green := Hex("#ff0000"), Hex("#0000ff"), Hex("#00ff00")
	h := sheetHarness(t, `
		/* a widget's look, restyled */
		.button { background: red; border-radius: 2px; padding: 1px 2px 3px 4px }
		.button:hover { background: #00ff00 }
		#special { background: rgb(0, 0, 255) }
		.button.loud { color: var(--accent) }
		.side .title { font-size: 20px }
		.side > .direct { font-weight: bold }
		:root { --gap: 7px }
		.side { gap: var(--gap); }
		.gone { display: none }
	`, Row(
		Button(th, "a", "A"),
		Button(th, "b", "B").Bg(Hex("#123456")), // the app's own setting wins
		Button(th, "special", "S").Class("button"),
		Button(th, "c", "C").Class("loud"),
		Col(
			Text("deep").Class("title"),
			Col(Text("deeper").Class("title direct")).ID("inner"),
			Text("direct").Class("direct").ID("d1"),
		).Class("side").ID("side"),
		Text("hidden").Class("gone").ID("gone"),
	).Gap(10).Padding(20))

	a := h.node("a")
	if a.bg.to != red || a.style.Radius[0] != 2 || a.style.Padding != (Edges{1, 2, 3, 4}) {
		t.Fatalf("sheet didn't restyle the button: bg %+v radius %v padding %+v", a.bg.to, a.style.Radius, a.style.Padding)
	}
	if b := h.node("b"); b.bg.to != Hex("#123456") {
		t.Fatalf("the app's Bg lost to the sheet: %+v", b.bg.to)
	}
	if s := h.node("special"); s.bg.to != blue {
		t.Fatalf("#id lost to .class: %+v", s.bg.to)
	}
	if c := h.node("c"); c.style.Foreground != th.Accent {
		t.Fatalf("var(--accent) gave %+v", c.style.Foreground)
	}
	side := h.node("side")
	if side.style.Gap != 7 {
		t.Fatalf(":root variable: gap %v", side.style.Gap)
	}
	deep, deeper := side.kids[0], h.node("inner").kids[0]
	if deep.style.FontSize != 20 || deeper.style.FontSize != 20 {
		t.Fatalf("descendant selector: %v %v", deep.style.FontSize, deeper.style.FontSize)
	}
	if deeper.style.Bold || !h.node("d1").style.Bold {
		t.Fatalf("child selector: deeper bold %v, direct bold %v", deeper.style.Bold, h.node("d1").style.Bold)
	}
	if !h.node("gone").style.Hidden {
		t.Fatal("display: none")
	}

	// Hover: the sheet's :hover beats the widget's hover style.
	h.hoverNode(a)
	if !a.hovered || a.bg.to != green {
		t.Fatalf("hovered %v, bg %+v", a.hovered, a.bg.to)
	}
	// ...and the app's Hover beats the sheet's.
	h.show(Row(Button(th, "a", "A").Hover(func(s *Style) { s.Background = blue })).Padding(20))
	a = h.node("a")
	h.hoverNode(a)
	if a.bg.to != blue {
		t.Fatalf("app hover lost: %+v", a.bg.to)
	}
	// Removing the sheet restores the widget's look.
	h.w.setSheet(nil)
	h.at(0, 0)
	h.frame()
	if a.bg.to != haloRaised(th) {
		t.Fatalf("without a sheet: %+v", a.bg.to)
	}
}

func TestStyleSheetProblems(t *testing.T) {
	ss, err := ParseStyleSheet(`
		@media (min-width: 100px) { .a { color: red } }
		.a:nth-child(2) { color: red }
		p { color: red }
		.b { colour: red; color: notacolour; width: var(--nope); margin: 1px 2px; }
	`)
	if err != nil {
		t.Fatal(err)
	}
	p := strings.Join(ss.Check(&DarkTheme), "\n")
	for _, want := range []string{"at-rule", "nth-child", `"p"`, "colour", "notacolour", "--nope"} {
		if !strings.Contains(p, want) {
			t.Errorf("no problem mentions %s:\n%s", want, p)
		}
	}
	if strings.Contains(p, "margin") {
		t.Errorf("margin flagged:\n%s", p)
	}
	if _, err := ParseStyleSheet(".a { color: red"); err == nil {
		t.Fatal("no error for an unclosed block")
	}
}

func TestStyleSheetValues(t *testing.T) {
	h := sheetHarness(t, `
		.x {
			width: 50%; height: 2em; min-width: auto; flex: 1 0 10px;
			border: 2px solid #00f; box-shadow: 0 4px 12px rgba(0,0,0,.5), 1px 1px red;
			transition: background 150ms ease; transform: scale(.5) translate(3px, 4px);
			backdrop-filter: blur(6px); cursor: pointer; overflow: hidden;
			white-space: nowrap; text-overflow: ellipsis; opacity: .25;
			align-items: center; justify-content: space-between; flex-direction: column;
			font-family: "Fira Sans", sans-serif;
		}
	`, Col(Col().Class("x").ID("x")))
	s := h.node("x").style
	checks := []struct {
		name string
		ok   bool
	}{
		{"width", s.Width == Pct(50)},
		{"height", s.Height == Px(2*DarkTheme.FontSize)},
		{"flex", s.Grow == 1 && s.Shrink == 0 && s.Basis == Px(10)},
		{"border", s.BorderWidth == 2 && s.BorderColor == Hex("#0000ff")},
		{"shadows", len(s.Shadows) == 2 && s.Shadows[0].Blur == 12 && s.Shadows[1].Color == Hex("#ff0000")},
		{"transition", s.Transition.Milliseconds() == 150},
		{"transform", s.Scale == 0.5 && s.TranslateX == 3 && s.TranslateY == 4},
		{"backdrop", s.BackdropBlur == 6},
		{"cursor", s.CursorOn && s.Cursor == CursorPointer},
		{"overflow", s.Clip},
		{"text", s.NoWrap && s.Ellipsis},
		{"opacity", s.Opacity == 0.25},
		{"flexbox", s.Align == Center && s.Justify == SpaceBetween && s.Column},
		{"font", s.Font == "Fira Sans"},
	}
	for _, c := range checks {
		if !c.ok {
			t.Errorf("%s: %+v", c.name, s)
		}
	}
}

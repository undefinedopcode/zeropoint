package zeropoint

import (
	"strings"
	"testing"
	"time"
)

func TestRichText(t *testing.T) {
	th := DarkTheme
	spans := []Span{{Text: "Read the "}, {Text: "install guide", Link: "docs/INSTALL.md"},
		{Text: ", then run "}, {Text: "make build", Code: true}, {Text: " — it's "}, {Text: "quick", Bold: true, Italic: true}, {Text: "."}}
	h := newHarness(t, Col(RichText(&th, "p", spans...)).W(Px(160)).Padding(10))
	p := h.node("p")
	if p.rich == nil || len(p.rich.block.Lines) < 3 {
		t.Fatalf("160px wide: want it wrapped over lines")
	}
	if p.abs.H < 3*p.rich.block.LineHeight-1 {
		t.Fatalf("laid out %vpx high for %d lines", p.abs.H, len(p.rich.block.Lines))
	}
	// Find a point on the link, and one off it.
	var lx, ly float32
	found := false
	for y := p.abs.Y; y < p.abs.Y+p.abs.H && !found; y += 2 {
		for x := p.abs.X; x < p.abs.X+p.abs.W; x += 2 {
			if p.richLinkAt(x, y) == 1 {
				lx, ly, found = x, y, true
				break
			}
		}
	}
	if !found {
		t.Fatal("no point on the link")
	}
	if p.richLinkAt(p.abs.X+1, p.abs.Y+1) >= 0 {
		t.Fatal("\"Read\" counted as the link")
	}
	h.at(lx/h.w.scale, ly/h.w.scale)
	if p.rich.hover != 1 {
		t.Fatalf("pointer on the link: hover %d", p.rich.hover)
	}
	h.press()
	h.release()
	h.frame()
	evs := h.events()
	if len(evs) != 1 || evs[0] != (LinkClicked{ID: "p", URL: "docs/INSTALL.md"}) {
		t.Fatalf("clicked the link: %v", evs)
	}
	h.at(p.abs.X/h.w.scale+1, p.abs.Y/h.w.scale+1)
	h.press()
	h.release()
	h.frame()
	for _, e := range h.events() {
		if _, ok := e.(LinkClicked); ok {
			t.Fatal("clicked off the link: sent LinkClicked")
		}
	}
}

func TestRichTextSelect(t *testing.T) {
	th := DarkTheme
	h := newHarness(t, Col(RichText(&th, "", Span{Text: "copy "}, Span{Text: "this", Bold: true}, Span{Text: " text"})).Padding(10).Align(Start))
	var p *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.rich != nil {
			p = n
		}
		return p == nil
	})
	b := p.rich.block
	line := b.Lines[0]
	at := func(i int) (float32, float32) {
		return (p.rich.x + line.CaretX(i)) / h.w.scale, (p.rich.y + b.LineHeight/2) / h.w.scale
	}
	h.at(at(5))
	h.press()
	h.at(at(9))
	h.release()
	h.frame()
	if got := p.richSelected(); got != "this" {
		t.Fatalf("dragged over \"this\": selected %q", got)
	}
	if h.w.primary != "this" {
		t.Fatalf("primary selection %q", h.w.primary)
	}
	h.key(Key('c'), "c", ModCtrl)
	if got, _ := h.w.app.sys.Clipboard(false); got != "this" {
		t.Fatalf("Ctrl+C: clipboard %q", got)
	}
	h.at(at(1))
	h.press()
	h.release()
	if _, _, ok := p.richSelection(); ok {
		t.Fatal("clicked: still selected")
	}
}

func TestAnchorsAndLinks(t *testing.T) {
	th := DarkTheme
	fill := func() []*El {
		var f []*El
		for range 40 {
			f = append(f, Text("filler"))
		}
		return f
	}
	filler := fill()
	doc := Col(append(append([]*El{RichText(&th, "doc", Span{Text: "Go to "}, Span{Text: "usage", Link: "#usage"})}, filler...),
		Text("Usage").Anchor("usage").ID("usage"),
		Text("logo").LinkURL("https://e.com").ID("img"),
		IconButton(&th, "copy", IconCopy).CopyOnClick("make build"))...).Kids(fill()...)
	h := newHarness(t, Col(Scroll(doc).ID("scroll").H(Px(200))))
	p := h.node("doc")
	var lx, ly float32
	for x := p.abs.X; x < p.abs.X+p.abs.W; x++ {
		if p.richLinkAt(x, p.abs.Y+p.abs.H/2) == 1 {
			lx, ly = x, p.abs.Y+p.abs.H/2
			break
		}
	}
	h.at(lx/h.w.scale, ly/h.w.scale)
	h.press()
	h.release()
	h.frame()
	if evs := h.events(); len(evs) != 0 {
		t.Fatalf("clicked #usage: sent %v; want it handled", evs)
	}
	sc, u := h.node("scroll"), h.node("usage")
	if top := u.abs.Y - sc.abs.Y; top < 0 || top > 20*h.w.scale {
		t.Fatalf("clicked #usage: Usage %vpx from the view's top; want it at the top", top)
	}
	h.click(h.node("img"))
	if evs := h.events(); len(evs) != 1 || evs[0] != (LinkClicked{ID: "img", URL: "https://e.com"}) {
		t.Fatalf("clicked a LinkURL: %v", evs)
	}
	h.click(h.node("copy"))
	h.events()
	if got, _ := h.w.app.sys.Clipboard(false); got != "make build" {
		t.Fatalf("clicked copy: clipboard %q", got)
	}
}

func TestSelectAcross(t *testing.T) {
	th := DarkTheme
	doc := Col(
		RichText(&th, "", Span{Text: "First paragraph."}).ID("a"),
		RichText(&th, "", Span{Text: "Second "}, Span{Text: "one", Bold: true}, Span{Text: "."}).ID("b"),
		Button(&th, "btn", "Copy"),
		RichText(&th, "", Span{Text: "Third."}).ID("c"),
	).Gap(20).SelectableText()
	h := newHarness(t, Col(doc).Padding(10).W(Px(300)))
	a, b, c := h.node("a"), h.node("b"), h.node("c")
	caret := func(n *node, i int) (float32, float32) {
		l := n.rich.block.Lines[0]
		return (n.rich.x + l.CaretX(i)) / h.w.scale, (n.rich.y + n.rich.block.LineHeight/2) / h.w.scale
	}
	// From "paragraph." in the first to "Second" in the second.
	h.at(caret(a, 6))
	h.press()
	h.at(caret(b, 6))
	h.release()
	h.frame()
	if got := h.w.selectedText(); got != "paragraph.\nSecond" {
		t.Fatalf("dragged across: %q", got)
	}
	h.key(Key('c'), "c", ModCtrl)
	if got, _ := h.w.app.sys.Clipboard(false); got != "paragraph.\nSecond" {
		t.Fatalf("Ctrl+C: %q", got)
	}
	// Backwards, from the third, starting in the gap above it, to the second's middle.
	gx, gy := caret(c, 0)
	h.at(gx, gy-c.rich.block.LineHeight/h.w.scale)
	h.press()
	h.at(caret(b, 7))
	h.release()
	if got := h.w.selectedText(); got != "one." { // the gap is the end of the text above it
		t.Fatalf("dragged up from the gap: %q", got)
	}
	// A control in it still clicks, and clears the selection.
	h.click(h.node("btn"))
	var clicked bool
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "btn" {
			clicked = true
		}
	}
	if !clicked || h.w.selectedText() != "" {
		t.Fatalf("clicked the button: clicked %v, selection %q", clicked, h.w.selectedText())
	}
}

func TestSelectAutoscroll(t *testing.T) {
	th := DarkTheme
	var paras []*El
	for i := range 30 {
		paras = append(paras, RichText(&th, "", Span{Text: "Paragraph " + string(rune('A'+i%26)) + "."}))
	}
	h := newHarness(t, Col(Scroll(Col(paras...).Gap(10).SelectableText()).ID("sc").H(Px(150))).Padding(10))
	sc := h.node("sc")
	var p0 *node
	sc.walk(func(n *node) bool {
		if n.el.rich != nil && p0 == nil {
			p0 = n
		}
		return p0 == nil
	})
	h.at((p0.abs.X+2)/h.w.scale, (p0.abs.Y+p0.abs.H/2)/h.w.scale)
	h.press()
	// Below the view, held there.
	h.at((p0.abs.X+2)/h.w.scale, (sc.abs.Y+sc.abs.H)/h.w.scale+40)
	for range 20 {
		h.now = h.now.Add(16 * time.Millisecond)
		h.paint()
	}
	if sc.sy.cur <= 0 {
		t.Fatal("held below the view: it didn't scroll")
	}
	before := len(strings.Split(h.w.selectedText(), "\n"))
	for range 20 {
		h.now = h.now.Add(16 * time.Millisecond)
		h.paint()
	}
	if after := len(strings.Split(h.w.selectedText(), "\n")); after <= before {
		t.Fatalf("held longer: %d paragraphs selected, was %d", after, before)
	}
	// Back inside: it stops.
	h.at((p0.abs.X+2)/h.w.scale, (sc.abs.Y+sc.abs.H/2)/h.w.scale)
	h.paint()
	y := sc.sy.cur
	for range 5 {
		h.now = h.now.Add(16 * time.Millisecond)
		h.paint()
	}
	if sc.sy.cur != y {
		t.Fatal("pointer back in the view: still scrolling")
	}
	h.release()
}

// A table (a Grid of auto columns) narrower than its text: the long
// cell wraps to fit, and short ones, code too, stay on one line.
func TestGridCellsWrap(t *testing.T) {
	th := DarkTheme
	cell := func(id string, s Span) *El { return Row(RichText(&th, "", s).ID(id)).Padding(6, 12) }
	long := "Shows Markdown files as their source text rather than rendered, which is handy when editing the document."
	g := Grid([]Track{TrackAuto, TrackAuto, TrackAuto},
		cell("key", Span{Text: "quickViewSource", Code: true}), cell("long", Span{Text: long}), cell("def", Span{Text: "false", Code: true}),
	).ID("grid")
	h := newHarness(t, Col(Col(g).Align(Start)).W(Px(400)))
	for _, id := range []string{"key", "def"} {
		if n := len(h.node(id).rich.block.Lines); n != 1 {
			t.Errorf("%s: %d lines, want 1", id, n)
		}
	}
	if n := len(h.node("long").rich.block.Lines); n < 2 {
		t.Errorf("long: %d lines, want it wrapped", n)
	}
	if w := h.node("grid").abs.W / h.w.scale; w > 400 {
		t.Errorf("grid %vpx wide in 400", w)
	}
}

// A RichText with no spans (an empty heading, "#" in markdown) draws
// nothing, rather than panic.
func TestRichTextEmpty(t *testing.T) {
	th := DarkTheme
	h := newHarness(t, Col(RichText(&th, "p"), RichText(&th, "q", Span{Text: ""})).W(Px(160)).Padding(10))
	h.frame()
}

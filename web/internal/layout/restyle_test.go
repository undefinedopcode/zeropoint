package layout

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func TestRestyleState(t *testing.T) {
	src := `<!doctype html><style>
a:hover { color: red; text-decoration: none; background: yellow }
p:hover { padding: 10px }
.w:hover > span { color: green }
li:hover + li { outline: 1px solid blue }
</style><a id="a" href="x">link</a><p id="p">para</p>
<div class="w" id="w">text <div>block</div> <span id="s">s</span></div>
<ul><li id="l1">1</li><li id="l2">2</li></ul>` + "<p>more</p><p>more</p><p>more</p>"
	doc, err := dom.ParseString(src)
	if err != nil {
		t.Fatal(err)
	}
	st := style.New(css.Env{Width: 400, Height: 600, Scale: 1})
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	pg := (&Layout{Text: sys}).Run(Build(doc, nil), 400, 600)

	hover := func(id string, on bool) ([]style.Change, bool) {
		n := doc.ByID(id)
		self, desc, sib, all, up := st.StateReach(n, dom.Hover)
		n.SetStateReach(dom.Hover, on, self, desc, sib, up, all)
		st.Track, st.Changes, st.Restyled = true, nil, 0
		st.Compute(doc)
		st.Track = false
		return st.Changes, pg.Restyle(st.Changes)
	}
	textBox := func(n *dom.Node) *Box {
		var found *Box
		var walk func(b *Box)
		walk = func(b *Box) {
			if b.Kind == Text && b.Node != nil && b.Node.Parent == n {
				found = b
			}
			for _, k := range b.Children {
				walk(k)
			}
		}
		walk(pg.Root)
		return found
	}

	ch, ok := hover("a", true)
	if !ok || len(ch) != 1 || st.Restyled > 2 {
		t.Fatalf("a:hover: paint only %v, %d changes, %d restyled", ok, len(ch), st.Restyled)
	}
	tb := textBox(doc.ByID("a"))
	if tb.Style.Color.String() != "rgb(255, 0, 0)" || len(tb.Deco) != 0 {
		t.Errorf("hovered link's text: %s, deco %v", tb.Style.Color, tb.Deco)
	}
	if _, ok := hover("a", false); !ok || len(textBox(doc.ByID("a")).Deco) != 1 {
		t.Error("unhovering doesn't bring the underline back")
	}
	if _, ok := hover("p", true); ok {
		t.Error("padding on hover counted as paint only")
	}
	hover("p", false)
	// A descendant rule: the span's style changes, the text in the
	// anonymous wrapper keeps up.
	ch, ok = hover("w", true)
	if !ok || st.Restyled > 6 {
		t.Errorf(".w:hover > span: paint only %v, restyled %d", ok, st.Restyled)
	}
	if c := textBox(doc.ByID("s")).Style.Color.String(); c != "rgb(0, 128, 0)" {
		t.Errorf("span in hovered .w: %s", c)
	}
	_ = ch
	// A sibling rule reaches the next item.
	if _, ok := hover("l1", true); !ok || style.Of(doc.ByID("l2")).Outline.Width != 1 {
		t.Error("li:hover + li")
	}
}

func TestPaintOnly(t *testing.T) {
	a := &style.Style{}
	b := *a
	b.Color = style.Color{R: 1, A: 1}
	b.Opacity = 0.5
	if !paintOnly(a, &b) {
		t.Error("colour and opacity")
	}
	c := *a
	c.Width = style.Px(3)
	if paintOnly(a, &c) {
		t.Error("width")
	}
	d := *a
	d.Border[0].Width = 2
	if paintOnly(a, &d) {
		t.Error("border width")
	}
}

func TestSelectionText(t *testing.T) {
	pg, _ := lay(t, `<!doctype html><body style="margin:0;width:200px;font:16px Arial">
<p style="margin:0">Hello <b>bold</b> world, wrapping onto another line here</p>
<div>Second block</div><pre>pre one
pre two</pre></body>`, 400)
	all := pg.Text(pg.All())
	want := "Hello bold world, wrapping onto another line here\nSecond block\npre one\npre two"
	if all != want {
		t.Errorf("all:\n%q\nwant\n%q", all, want)
	}
	// Kept white space: its lines' new lines, indented lines' and blank
	// ones too; none where a long line wrapped (JSON, as a text file's
	// shown); and a <br>'s.
	pg2, _ := lay(t, `<!doctype html><body style="margin:0;font:16px Arial">
<pre style="white-space:pre-wrap;word-break:break-all;width:100px">{
  "a": 1,

  "k": "0123456789abcdef0123456789abcdef0123456789abcdef"
}</pre><p>one<br>two</p></body>`, 400)
	if got, want := pg2.Text(pg2.All()), "{\n  \"a\": 1,\n\n  \"k\": \"0123456789abcdef0123456789abcdef0123456789abcdef\"\n}\none\ntwo"; got != want {
		t.Errorf("kept white space:\n%q\nwant\n%q", got, want)
	}
	found := pg.Find("WORLD, wrap")
	if len(found) != 1 || pg.Text(found[0]) != "world, wrap" {
		t.Fatalf("find: %v %q", found, func() string {
			if len(found) > 0 {
				return pg.Text(found[0])
			}
			return ""
		}())
	}
	if n := len(pg.Find("line")); n != 1 {
		t.Errorf("find line: %d", n)
	}
	if got := pg.Find("here second"); len(got) != 1 {
		t.Errorf("find across blocks: %v", got)
	}
	// The word under a point, from the first line's start.
	p, ok := pg.TextAt(3, 8, 0)
	if !ok {
		t.Fatal("no text at the first line")
	}
	if w := pg.Text(pg.WordAt(p)); w != "Hello" {
		t.Errorf("word at start: %q", w)
	}
	// Past the end of a line: its last place.
	p, _ = pg.TextAt(399, 8, 0)
	q, _ := pg.TextAt(0, 8, 0)
	if s := pg.Text(TextRange{q, p}); !strings.HasPrefix(s, "Hello bold world") || strings.Contains(s, "line") {
		t.Errorf("first line by points: %q", s)
	}
}

// A restyle that makes a layer of a box, or moves one, is painted in its
// new order (the order's kept between paints).
func TestRestyleOrder(t *testing.T) {
	p, doc := lay(t, page+`<style>div{width:50px;height:50px;position:absolute;left:0;top:0}</style>
<div id="a" style="z-index:1"></div><div id="b" style="z-index:2"></div>`, 800)
	a, b := boxOf(t, p, doc, "a"), boxOf(t, p, doc, "b")
	if n := p.HitTest(20, 20); n != b.Node {
		t.Fatalf("hit %v first", n)
	}
	old := a.Style
	s := *old
	s.ZIndex = 3
	if !p.Restyle([]style.Change{{Node: a.Node, Old: &style.Computed{Style: old}, New: &style.Computed{Style: &s}, Props: []string{"z-index"}}}) {
		t.Fatal("not restyled")
	}
	if n := p.HitTest(20, 20); n != a.Node {
		t.Errorf("raised, it's not on top: %v", n)
	}
}

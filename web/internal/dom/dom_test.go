package dom

import (
	"strings"
	"testing"

	"golang.org/x/net/html/atom"
)

func TestParse(t *testing.T) {
	d, err := ParseString(`<!doctype html><html><head><title> A   title </title></head>
<body><p id="a" class="x  y">one <b>two</b></p><svg viewBox="0 0 1 1"><foreignObject/><a xlink:href="#q"/></svg><p id="a">dup</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	if d.Quirks {
		t.Error("an HTML5 doctype is not quirks mode")
	}
	if d.Title() != "A title" {
		t.Errorf("title %q", d.Title())
	}
	p := d.ByID("a")
	if p == nil || !p.Is(atom.P) || p.TextContent() != "one two" {
		t.Fatalf("ByID: %+v", p)
	}
	if got := p.Classes(); len(got) != 2 || !p.HasClass("y") || p.HasClass("z") {
		t.Errorf("classes %v", got)
	}
	svg := d.Body().Find(func(n *Node) bool { return n.Tag == "svg" })
	if svg == nil || svg.Namespace != "svg" || svg.Atom != atom.Svg {
		t.Fatalf("svg: %+v", svg)
	}
	fo := svg.FirstElement()
	if fo.Tag != "foreignObject" {
		t.Errorf("SVG keeps its tag's case: %q", fo.Tag)
	}
	if a := fo.NextElement(); a == nil || a.Attr("xlink:href") != "#q" {
		t.Errorf("namespaced attribute: %+v", a)
	}
	if d.Head() == nil || d.Body() == nil || d.DocumentElement().Tag != "html" {
		t.Error("head, body or html missing")
	}
	for _, q := range []string{``, `<!doctype html public "-//W3C//DTD HTML 4.01 Transitional//EN">`} {
		d, _ := ParseString(q + "<p>x")
		if !d.Quirks {
			t.Errorf("%q is quirks mode", q)
		}
	}
	d, _ = ParseString(`<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Transitional//EN"><p>`)
	if d.Quirks {
		t.Error("XHTML transitional is limited-quirks, laid out as standards")
	}
}

func TestMutation(t *testing.T) {
	d, _ := ParseString(`<!doctype html><body><ul id="l"><li id="a">a</li><li id="b">b</li><li id="c">c</li></ul><div id="far"><span id="deep">x</span></div>`)
	clear := func() { d.Root.ClearDirty(StyleDirty | ChildStyleDirty | LayoutDirty | ChildLayoutDirty) }
	clear()
	changes := 0
	d.Changed = func(*Node) { changes++ }
	v := d.Version

	a, b, c := d.ByID("a"), d.ByID("b"), d.ByID("c")
	a.SetAttr("class", "on")
	if a.Dirty&StyleDirty == 0 || b.Dirty&StyleDirty == 0 || c.Dirty&StyleDirty == 0 {
		t.Error("an attribute change marks the element and the siblings after it (for + and ~)")
	}
	if d.ByID("l").Dirty&ChildStyleDirty == 0 || d.Body().Dirty&ChildStyleDirty == 0 {
		t.Error("ancestors not marked as having work below")
	}
	if d.ByID("deep").Dirty&StyleDirty != 0 {
		t.Error("an unrelated subtree was marked")
	}
	if d.Version == v || changes != 1 {
		t.Errorf("version %d→%d, %d changes", v, d.Version, changes)
	}
	a.SetAttr("class", "on")
	if changes != 1 {
		t.Error("setting the same value counted as a change")
	}

	clear()
	n := d.NewElement("LI")
	n.SetAttr("id", "new")
	n.AppendChild(d.NewText("new"))
	d.ByID("l").InsertBefore(n, b)
	if got := ids(d.ByID("l")); got != "a new b c" {
		t.Errorf("after insert: %s", got)
	}
	if d.ByID("new") != n || n.Doc() != d || n.FirstChild.Doc() != d {
		t.Error("an inserted node joins the document")
	}
	if b.Dirty&StyleDirty == 0 {
		t.Error("an insertion marks what follows (:nth-child)")
	}
	d.ByID("far").AppendChild(b) // a move
	if got := ids(d.ByID("l")); got != "a new c" {
		t.Errorf("after move: %s", got)
	}
	if b.Parent != d.ByID("far") || b.Prev != d.ByID("deep") {
		t.Error("moved node's links")
	}
	d.ByID("l").RemoveChild(a)
	if a.Parent != nil || a.Next != nil || d.ByID("l").FirstChild != n {
		t.Error("removal")
	}
	if d.ByID("a") != nil {
		t.Error("ByID found a detached node")
	}
	c.SetAttr("id", "renamed")
	if d.ByID("renamed") != c || d.ByID("c") != nil {
		t.Error("ByID after an id change")
	}
	c.RemoveAttr("id")
	if d.ByID("renamed") != nil || c.HasAttr("id") {
		t.Error("RemoveAttr")
	}

	clear()
	txt := n.FirstChild
	txt.SetData("changed")
	if n.Dirty&LayoutDirty == 0 || n.TextContent() != "changed" {
		t.Error("text change")
	}
	clear()
	d.ByID("deep").SetState(Hover, true)
	if d.ByID("deep").State&Hover == 0 || d.ByID("deep").Dirty&StyleDirty == 0 {
		t.Error("SetState")
	}
	d.ByID("deep").MarkLayout()
	if d.ByID("far").Dirty&ChildLayoutDirty == 0 {
		t.Error("MarkLayout ancestors")
	}
}

func ids(n *Node) string {
	var out []string
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.IsElement() {
			out = append(out, c.ID())
		}
	}
	return strings.Join(out, " ")
}

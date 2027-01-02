package layout

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Layers deep in blocks that have only moved are painted, and hit, where they
// are, though nothing's come to what they're in.
func TestLateLayers(t *testing.T) {
	env := css.Env{Width: 600, Height: 500, Scale: 1}
	for _, in := range []string{
		`<div id=x style="position:relative">one</div>`,
		`<div id=x style="position:relative;z-index:2">one <i>two</i></div>`,
		`<div id=x style="position:relative;z-index:-1">one</div>`,
		`<div id=x style="opacity:.5">one<p>two</p></div>`,
		`<div id=x style="transform:translate(9px,4px)">one<p>two</p></div>`,
		`some <span id=x style="position:relative;z-index:1">text <b>here</b></span>`,
		`<div style="position:relative"><div><div id=x style="position:absolute;top:3px;left:5px">one</div></div></div>`,
		`<div style="float:left"><div id=x style="position:relative">one</div></div>`,
		`some <span style="position:relative;top:9px;left:5px">text <b id=x style="float:left;height:30px">here</b></span>`,
		`some <span style="position:relative;top:9px"><b id=x style="float:left;height:30px">here</b></span>`,
		`<div style="perspective:300px"><div id=x style="transform:rotateY(20deg);transform-style:preserve-3d"><p>one</p><p style="transform:translateZ(9px)">two</p></div></div>`,
		`<div style="columns:2"><p id=x style="position:relative">one</p><p>two</p></div>`,
		`<div style="writing-mode:vertical-rl"><p id=x style="position:relative">one</p><p>two</p></div>`,
		`<table style="border-collapse:collapse"><tr><td style="border:3px solid">a<td id=x style="position:relative;border:1px solid">b</table>`,
		`<div style="overflow:auto;height:30px"><div id=x style="position:relative">one<p>two</p></div></div>`,
		`<div style="height:60px"><div id=x style="position:sticky;top:0">one</div></div>`,
	} {
		doc, err := dom.ParseString(`<style>body{margin:0;background:#eee}#x{background:red}</style><div id=up style="height:10px"></div>
<div><div><div style="height:20px">before</div><div>` + in + `</div><p>after</p></div></div>`)
		if err != nil {
			t.Fatal(err)
		}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Track = true
		memo := NewMemo()
		for _, h := range []int{10, 130, 55, 230} {
			doc.ByID("up").SetAttr("style", fmt.Sprintf("height:%dpx", h))
			st.Compute(doc)
			page := (&Layout{Text: sys, Memo: memo, Late: true}).Lay(doc, nil, env, nil, 600, 500)
			if h != 10 && !page.Root.late && !page.Root.lateIn && !strings.Contains(in, "writing-mode") { // (that's placed at once)
				t.Errorf("%s: nothing's late", in)
			}
			fl := &Layout{Text: sys}
			fresh := fl.Run(buildFor(fl, doc, nil, env, nil), 600, 500)
			if h == 55 { // (pointed at first)
				for y := float32(50); y < 180; y += 9 {
					for x := float32(3); x < 90; x += 20 {
						a, _, _ := page.At(x, y, 0)
						if b, _, _ := fresh.At(x, y, 0); a != b {
							t.Fatalf("%s: at %v,%v there's %s, not %s", in, x, y, nameOf(a), nameOf(b))
						}
					}
				}
			}
			if s := shownApart(shown(page, float32(h-10), false), shown(fresh, float32(h-10), true)); s != "" {
				t.Errorf("%s, down %d: %s", in, h, s)
			}
		}
	}
}

// The text of blocks laid out again and again is kept from one layout to the
// next, and let go of once they aren't.
func TestTextKeptWhilePanelMoves(t *testing.T) {
	env := css.Env{Width: 600, Height: 500, Scale: 1}
	doc, err := dom.ParseString(`<div id=p>` + strings.Repeat("<p>some words that go on for more than a line of it, or may</p>", 80) + `</div><div id=q>x</div>`)
	if err != nil {
		t.Fatal(err)
	}
	st := style.New(env)
	st.LoadDocument(doc, nil, nil)
	doc.Styles = st
	st.Track = true
	memo := NewMemo()
	lay := func(id, s string) int {
		doc.ByID(id).SetAttr("style", s)
		st.Compute(doc)
		page := (&Layout{Text: sys, Memo: memo, Late: true}).Lay(doc, nil, env, nil, 600, 500)
		fl := &Layout{Text: sys}
		if s := Differ(page, fl.Run(buildFor(fl, doc, nil, env, nil), 600, 500), 0.001); s != "" {
			t.Error(s)
		}
		return len(memo.resizing.text)
	}
	lay("p", "")
	if n := lay("p", "width:300px"); n > 0 {
		t.Errorf("the text of %d blocks kept at the first change", n)
	}
	n := 0
	for i := range 6 {
		n = lay("p", fmt.Sprintf("width:%dpx", 290-7*i))
	}
	if n < 80 {
		t.Errorf("the text of %d blocks kept, moving", n)
	}
	for i := range resizeStill + 2 {
		n = lay("q", fmt.Sprintf("height:%dpx", 20+i))
	}
	if n > 0 {
		t.Errorf("the text of %d blocks kept, still", n)
	}
}

// A line's its block's all across the column it's in, and not past it, as in
// Chrome: nor is it out of reach in a column that overflows.
func TestHitBesideColumns(t *testing.T) {
	env := css.Env{Width: 800, Height: 500, Scale: 1}
	for _, c := range []struct{ style, text, want string }{
		{"", "one<br>two<br>three<br>four", "0:a 400:body"},
		{"position:relative", "one<br>two<br>three<br>four", "0:a 400:body"},
		{"height:40px", "one<br>two<br>three<br>four<br>five<br>six", "0:a 400:body 420:a 610:body"},
		{"direction:rtl;margin-left:300px", "one<br>two<br>three<br>four", "0:body 300:a 700:body"},
		{"padding:0 30px", "one<br>two<br>three<br>four", "0:a 460:body"},
	} {
		doc, err := dom.ParseString(`<style>body{margin:0;font:16px/20px sans-serif}</style><div id=a style="columns:2;width:400px;column-gap:20px;` + c.style + `">` + c.text + `</div>`)
		if err != nil {
			t.Fatal(err)
		}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Compute(doc)
		pg := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 800, 500)
		for _, y := range []float32{5, 25} {
			var got []string
			was := ""
			for x := float32(0); x < 800; x += 2 {
				n, _, _ := pg.At(x, y, 0)
				if n.Type == dom.TextNode {
					n = n.Parent
				}
				if is := cmp.Or(n.Attr("id"), n.Tag); is != was {
					got, was = append(got, fmt.Sprint(x, ":", is)), is
				}
			}
			if s := strings.Join(got, " "); s != c.want {
				t.Errorf("%s, %v down: %s, want %s", c.style, y, s, c.want)
			}
		}
	}
}

// A line that overflows its block is only hit as far as what's on it, in all
// its height; and an inline box's clip-path cuts what's hit of it. As Chrome.
func TestHitOverflowingLines(t *testing.T) {
	env := css.Env{Width: 800, Height: 500, Scale: 1}
	const w = `<i style="display:inline-block;width:30px;height:10px"></i>`
	for _, c := range []struct {
		body string
		y    float32
		want string
	}{
		{`<div id=a style="width:60px;height:30px">` + w + `<br>` + w + `<br>` + w + `</div>`, 25, "0:a 60:body"},
		{`<div id=a style="width:60px;height:30px">` + w + `<br>` + w + `<br>` + w + `</div>`, 42, "0:a 30:body"},
		{`<div id=a style="float:left;width:60px;height:30px">` + w + `<br>` + w + `<br>` + w + `</div>`, 42, "0:a 30:body"},
		{`<b id=a style="clip-path:circle(10px)">` + w + w + `</b>`, 8, "0:body 22:a 40:body"},
	} {
		doc, err := dom.ParseString(`<style>body{margin:0;font:16px/20px sans-serif}i{pointer-events:none}</style>` + c.body)
		if err != nil {
			t.Fatal(err)
		}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Compute(doc)
		pg := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 800, 500)
		var got []string
		was := ""
		for x := float32(0); x < 800; x += 2 {
			n, _, _ := pg.At(x, c.y, 0)
			if n.Type == dom.TextNode {
				n = n.Parent
			}
			if is := cmp.Or(n.Attr("id"), n.Tag); is != was {
				if is == "html" {
					is = "body" // (the page is no taller than what's in the flow)
				}
				if is != was {
					got, was = append(got, fmt.Sprint(x, ":", is)), is
				}
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s, %v down: %s, want %s", c.body, c.y, s, c.want)
		}
	}
}

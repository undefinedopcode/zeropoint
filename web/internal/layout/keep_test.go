package layout

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// keepStyles are what TestKeptBoxes gives elements, besides what
// randPage's have.
func (p *randPage) keepStyle() string {
	return p.pick("float:left;width:40%", "clear:left", "margin:-12px 0 5px", "margin:20px 4%", "display:none", "display:contents", "position:absolute", "position:absolute;right:10px;width:50%",
		"position:absolute;inset:5px", "position:fixed;top:3px;left:10%", "position:relative", "height:50%", "min-height:30%;width:70%", "display:table", "display:table-cell;vertical-align:middle", "display:table-row",
		"display:inline-block;width:45%", "display:grid;grid-template-columns:1fr 2fr;gap:3px", "display:grid;grid-template-columns:subgrid;grid-column:span 2", "display:flex;flex-wrap:wrap;gap:4px;align-items:center",
		"display:flex;flex-direction:column;height:200px", "display:list-item;margin-left:20px;list-style:decimal", "counter-increment:c", "counter-reset:c 4", "display:flow-root", "overflow:hidden;max-height:50px",
		"text-align:-webkit-center", "color:red", "text-decoration:underline", "aspect-ratio:2;width:30%", "content-visibility:hidden", "transform:rotate(3deg)", "contain:size;height:20px",
		"border-collapse:collapse;display:table;border:2px solid", "margin:auto;width:fit-content", "direction:rtl", "position:sticky;top:0", "columns:3", "display:inline")
}

const keepCSS = `body{font:14px sans-serif;margin:8px} .c{padding:4px;font-size:17px} .d::before{content:counter(c) ". ";counter-increment:c} .d{border:1px solid}
.e > div{margin-top:7px} .e::after{content:"after";display:block;position:absolute;right:0} .d + div{width:80%} ol{border:1px solid}`

func (p *randPage) keepPage() string {
	for range 3 {
		p.block(2)
		switch p.r.IntN(5) {
		case 0:
			p.b.WriteString("<table>")
			for range 1 + p.r.IntN(3) {
				p.b.WriteString("<tr>")
				for range 1 + p.r.IntN(3) {
					fmt.Fprintf(&p.b, `<td id=e%d style="%s">`, p.n, p.pick("", "border:1px solid", "width:30%", "vertical-align:bottom", "height:60px"))
					p.n++
					p.block(1)
				}
			}
			p.b.WriteString("</table>")
		case 1:
			p.b.WriteString("<ol>")
			for range 1 + p.r.IntN(4) {
				fmt.Fprintf(&p.b, `<li id=e%d>`, p.n)
				p.n++
				p.inline(1)
				p.block(1)
			}
			p.b.WriteString("</ol>")
		case 2:
			fmt.Fprintf(&p.b, `<button id=e%d style="height:70px">`, p.n)
			p.n++
			p.inline(1)
			p.b.WriteString("</button><svg width=20 height=10><rect width=5 height=5 /></svg>")
		}
	}
	return "<!doctype html><style>" + keepCSS + "</style>" + p.b.String()
}

// Random pages, changed at random every way a script changes one, are
// laid out with the boxes kept as they are afresh. ($ZP_KEEP_SEEDS: how
// many, $ZP_KEEP_FROM: from which.)
func TestKeptBoxes(t *testing.T) {
	seeds := 40
	from, _ := strconv.Atoi(os.Getenv("ZP_KEEP_FROM"))
	if n, err := strconv.Atoi(os.Getenv("ZP_KEEP_SEEDS")); err == nil {
		seeds = n
	}
	reused, bad := 0, 0
	for seed := from; seed < from+seeds && bad < 5; seed++ {
		p := &randPage{r: rand.New(rand.NewPCG(uint64(seed), 2))}
		src := p.keepPage()
		doc, err := dom.ParseString(src)
		if err != nil {
			t.Fatal(err)
		}
		imgs := map[string][2]int{"i0.png": {40, 30}, "i1.png": {10, 90}}
		images := func(u string) (int, int, bool) { s, ok := imgs[u]; return s[0], s[1], ok }
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Track = true
		memo := NewMemo()
		var page *Page
		var log []string
		for step := range 16 {
			n := doc.ByID(fmt.Sprintf("e%d", p.r.IntN(p.n)))
			m := doc.ByID(fmt.Sprintf("e%d", p.r.IntN(p.n)))
			what := ""
			if n == nil || m == nil || step == 0 {
				n = nil
				what = "nothing"
			} else {
				switch p.r.IntN(11) {
				case 0, 1:
					what = "text"
					if c := n.FirstChild; c != nil && c.Type == dom.TextNode {
						c.SetData(p.words())
					}
				case 2:
					s := p.blockStyle()
					what = "style " + s
					n.SetAttr("style", s)
				case 3:
					s := p.inlineStyle()
					what = "style " + s
					n.SetAttr("style", s)
				case 4, 5, 6:
					s := p.keepStyle()
					what = "style " + s
					n.SetAttr("style", s)
				case 7:
					s := p.pick("", "c", "d", "e", "d e")
					what = "class " + s
					n.SetAttr("class", s)
				case 8:
					what = "image"
					imgs[fmt.Sprintf("i%d.png", p.r.IntN(3))] = [2]int{1 + p.r.IntN(120), 1 + p.r.IntN(60)}
				case 9:
					what = "removed"
					n.Parent.RemoveChild(n)
				case 10:
					what = "moved"
					in := false
					for x := m; x != nil; x = x.Parent {
						in = in || x == n
					}
					if !in && m.Parent != nil {
						what = "moved before #" + m.Attr("id")
						m.Parent.InsertBefore(n, m)
					}
				}
			}
			if n != nil {
				log = append(log, fmt.Sprintf("%d: #%s %s", step, n.Attr("id"), what))
			}
			st.Compute(doc)
			if page != nil && len(st.Changes) > 0 && p.r.IntN(2) == 0 {
				page.Restyle(st.Changes) // (taken in, or not)
			}
			st.Changes = nil
			page = (&Layout{Text: sys, Images: images, Memo: memo}).Lay(doc, nil, env, nil, 600, 500)
			fresh := (&Layout{Text: sys, Images: images}).Run(BuildIn(doc, nil, env), 600, 500)
			reused += memo.reused
			if s := Differ(page, fresh, 0.001); s != "" {
				bad++
				t.Errorf("seed %d: %s\n%v", seed, s, log)
				if os.Getenv("ZP_KEEP_PAGE") != "" {
					t.Log(src)
				}
				break
			}
		}
	}
	if reused < seeds*30 {
		t.Errorf("only %d boxes kept", reused)
	}
	t.Logf("%d boxes kept", reused)
}

// Changes whose effect is on boxes that aren't changed themselves.
func TestKeptBoxesBeside(t *testing.T) {
	set := func(id, name, v string) func(*dom.Document) {
		return func(d *dom.Document) { d.ByID(id).SetAttr(name, v) }
	}
	for _, c := range []struct {
		name, src string
		do        []func(*dom.Document)
	}{
		{"decoration from an ancestor", `<div id=a><div><p>Some text</p></div></div>`,
			[]func(*dom.Document){set("a", "style", "text-decoration:underline"), set("a", "style", "text-decoration:line-through"), set("a", "style", "")}},
		{"a float a negative margin reaches", `<div id=f style="float:left;width:100px;height:50px"></div><div style="height:60px"></div>
<div style="border-top:1px solid"><div style="margin-top:-30px">Beside the float</div></div>`,
			[]func(*dom.Document){set("f", "style", "float:left;width:200px;height:50px"), set("f", "style", "float:left;width:20px;height:50px")}},
		{"a neighbour's collapsed border", `<style>table{border-collapse:collapse}td{border:1px solid;padding:0}</style><table><tr><td><p>One</p><td id=n><p>Two</p><td><p>Three</p></table>`,
			[]func(*dom.Document){set("n", "style", "border:12px solid"), set("n", "style", "border:6px solid"), set("n", "style", "")}},
		{"changed while hidden", `<div id=a><div><p id=b>Some text</p></div></div>`,
			[]func(*dom.Document){set("a", "style", "display:none"), func(d *dom.Document) { d.ByID("b").FirstChild.SetData("Other, longer text") }, set("a", "style", "")}},
		{"a counter before", `<style>body{counter-reset:c}h2{counter-increment:c}h2::before{content:counter(c) ". "}</style><h2 id=a>One</h2><section><h2>Two</h2></section><section><h2>Three</h2></section>`,
			[]func(*dom.Document){set("a", "style", "counter-increment:c 9"), set("a", "style", "display:none"), set("a", "style", "")}},
		{"slotted", `<div id=h><template shadowrootmode=open><section><p>Before</p><slot></slot></section></template><p id=s>Slotted</p></div>`,
			[]func(*dom.Document){func(d *dom.Document) { d.ByID("s").FirstChild.SetData("Slotted, with more text") }, set("s", "style", "padding:20px")}},
		{"in a picture", `<div><p>A picture <svg width=20 height=10><g><rect id=r width=5 height=5 /></g></svg></p></div>`,
			[]func(*dom.Document){set("r", "width", "9"), set("r", "width", "10")}},
		{"in a table's ancestors", `<div id=o style="float:left"><div><table><tr><td width="30%">a<td>b b b</table></div></div>`,
			[]func(*dom.Document){set("o", "style", "display:flex"), set("o", "style", "width:300px")}},
	} {
		doc, err := dom.ParseString("<!doctype html><body style='font:14px sans-serif'>" + c.src)
		if err != nil {
			t.Fatal(err)
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		memo := NewMemo()
		for i, do := range append([]func(*dom.Document){func(*dom.Document) {}}, c.do...) {
			do(doc)
			st.Compute(doc)
			page := (&Layout{Text: sys, Memo: memo}).Lay(doc, nil, env, nil, 600, 500)
			if s := Differ(page, (&Layout{Text: sys}).Run(BuildIn(doc, nil, env), 600, 500), 0); s != "" {
				t.Errorf("%s, step %d: %s", c.name, i, s)
				break
			}
		}
	}
}

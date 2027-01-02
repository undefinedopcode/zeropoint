package layout

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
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
		"border-collapse:collapse;display:table;border:2px solid", "margin:auto;width:fit-content", "direction:rtl", "position:sticky;top:0", "columns:3", "display:inline",
		"box-shadow:0 0 30px red", "outline:9px solid", "position:relative;z-index:-1", "position:relative;z-index:2", "opacity:.5", "filter:blur(4px)", "position:relative;overflow:auto;height:60px",
		"width:50vw", "height:20vh;overflow:auto", "margin-left:-5vw", "position:fixed;bottom:2vh;right:0", "font-size:3vw")
}

const keepCSS = `body{font:14px sans-serif;margin:8px} .c{padding:4px;font-size:17px} .d::before{content:counter(c) ". ";counter-increment:c} .d{border:1px solid}
.e > div{margin-top:7px} .e::after{content:"after";display:block;position:absolute;right:0} .d + div{width:80%} ol{border:1px solid}`

func (p *randPage) keepPage() string {
	for range 3 {
		if p.r.IntN(4) == 0 {
			p.b.WriteString(`<div style="float:left;width:30px;height:50px"></div><div class=c>one <ruby>漢字<rt>かんじ</rt></ruby> two <ruby><b>base</b><rt>annotated</rt></ruby>s<br clear=left>three</div>`)
		}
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
	reused, bad, lates := 0, 0, 0
	defer func(n int) { resizeAgain = n }(resizeAgain)
	kept := 0
	defer func(n, m int) { aheadBoxes, aheadRun = n, m }(aheadBoxes, aheadRun)
	aheadBoxes, aheadRun = 2, 2 // (laid out on a few threads wherever it may be)
	resizeAgain = 1             // (text kept from one layout to the next, too)
	for seed := from; seed < from+seeds && bad < 5; seed++ {
		p := &randPage{r: rand.New(rand.NewPCG(uint64(seed), 2))}
		ask := rand.New(rand.NewPCG(uint64(seed), 9))
		late, asked := ask.IntN(2) == 0, false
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
		vw, vh := float32(600), float32(500)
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
			if page != nil && !asked { // (as painting it does)
				page.settled()
				seen(page.Root, page)
			}
			if n != nil {
				log = append(log, fmt.Sprintf("%d: #%s %s", step, n.Attr("id"), what))
			}
			// The window's another size, by itself or with the change.
			sized := page != nil && p.r.IntN(3) == 0
			if sized {
				switch p.r.IntN(3) {
				case 0:
					vw = float32(300 + p.r.IntN(500))
				case 1:
					vh = float32(200 + p.r.IntN(500))
				default:
					vw, vh = 600, 500
				}
				env.Width, env.Height = float64(vw), float64(vh)
				st.SetEnv(env)
				log = append(log, fmt.Sprintf("%vx%v", vw, vh))
			}
			st.Compute(doc)
			if page != nil && !sized && len(st.Changes) > 0 && p.r.IntN(2) == 0 {
				page.Restyle(st.Changes) // (taken in, or not)
			}
			st.Changes = nil
			if page != nil && !sized && !asked {
				if s := page.stale(); s != "" {
					bad++
					t.Errorf("seed %d, restyled: %s\n%v", seed, s, log)
					break
				}
			}
			page = (&Layout{Text: sys, Images: images, Memo: memo, Late: late}).Lay(doc, nil, env, nil, vw, vh)
			fl := &Layout{Text: sys, Images: images}
			fresh := fl.Run(buildFor(fl, doc, nil, env, nil), vw, vh)
			reused += memo.reused
			if len(memo.resizing.text) > 0 {
				kept++
			}
			// Some of the time it's only asked where a few things are, and
			// what's late is left so for the steps that follow.
			if asked = late && ask.IntN(2) == 0; asked {
				s := ""
				if page.W != fresh.W || abs32(page.Height-fresh.Height) > 0.001 || abs32(page.Width-fresh.Width) > 0.001 {
					s = fmt.Sprintf("the page is %vx%v, not %vx%v", page.Width, page.Height, fresh.Width, fresh.Height)
				}
				doc.Root.Walk(func(n *dom.Node) bool {
					if n.Type != dom.ElementNode || s != "" || ask.IntN(5) > 0 {
						return s == ""
					}
					sy := float32(ask.IntN(200))
					a, ok := page.View(page, 0, sy, vh).Rect(n)
					b, ok2 := fresh.View(fresh, 0, sy, vh).Rect(n)
					for i := range a {
						if ok != ok2 || abs32(a[i]-b[i]) > 0.01 {
							s = fmt.Sprintf("#%s is at %v (%v), not %v (%v)", n.Attr("id"), a, ok, b, ok2)
						}
					}
					return s == ""
				})
				// Painted, and pointed at, with what isn't come to left late.
				if ask.IntN(2) == 0 {
					sy := []float32{0, 150, page.Height - 100}[ask.IntN(3)]
					if s == "" {
						if s = shownApart(shown(page, sy, false), shown(fresh, sy, true)); s != "" {
							s = fmt.Sprintf("painted at %v: %s", sy, s)
						}
					}
				}
				for range 4 {
					x, y, sy := float32(ask.IntN(600)), float32(ask.IntN(500)), float32(ask.IntN(300))
					a, _, _ := page.At(x, y, sy)
					b, _, _ := fresh.At(x, y, sy)
					if a != b && s == "" {
						s = fmt.Sprintf("at %v,%v (%v) there's %s, not %s", x, y, sy, nameOf(a), nameOf(b))
					}
				}
				if s != "" {
					bad++
					t.Errorf("seed %d, asked: %s\n%v", seed, s, log)
					break
				}
				lates++
				continue
			}
			if s := Differ(page, fresh, 0.001); s != "" {
				bad++
				t.Errorf("seed %d: %s\n%v", seed, s, log)
				if os.Getenv("ZP_KEEP_PAGE") != "" {
					t.Log(src)
				}
				break
			}
			s := answersApart(page, doc)
			if s == "" {
				s = page.stale()
			}
			for _, sy := range []float32{0, 150, page.Height - 100} {
				if s == "" {
					s = shownApart(shown(page, sy, false), shown(fresh, sy, true))
				}
			}
			if s != "" {
				bad++
				t.Errorf("seed %d, painted: %s\n%v", seed, s, log)
				if os.Getenv("ZP_KEEP_PAGE") != "" {
					t.Log(doc.Root.HTML(true))
				}
				break
			}
		}
	}
	if reused < seeds*30 {
		t.Errorf("only %d boxes kept", reused)
	}
	if kept == 0 {
		t.Error("no text kept")
	}
	t.Logf("%d boxes kept, %d pages left late, %d with their text kept", reused, lates, kept)
}

func nameOf(n *dom.Node) string {
	if n == nil {
		return "nothing"
	}
	return n.Tag + "#" + n.Attr("id")
}

// answersApart asks pg about each of doc's nodes, from their own boxes and
// from maps of the whole page.
func answersApart(pg *Page, doc *dom.Document) (bad string) {
	all := *pg
	all.nodes, all.index = false, indexes{}
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		say := func(what string, a, b any) {
			if x, y := fmt.Sprint(a), fmt.Sprint(b); x != y && bad == "" {
				bad = fmt.Sprintf("%s of %s#%s: %s, not %s (direct %v)", what, n.Tag, n.Attr("id"), x, y, pg.direct())
			}
		}
		pg.index = indexes{}
		if a, b := pg.BoxOf(n), all.BoxOf(n); a != b {
			say("the box", fmt.Sprintf("%p", a), fmt.Sprintf("%p", b))
		}
		if a, b := pg.styledBy(n), all.styledBy(n); !sameBoxes(a, b) {
			say("boxes styled", len(a), fmt.Sprint(len(b), " others"))
		}
		r, ok := pg.RectOf(n)
		r2, ok2 := all.RectOf(n)
		say("the rectangle", fmt.Sprint(r, ok), fmt.Sprint(r2, ok2))
		v, v2 := pg.View(pg, 5, 60, 300), all.View(&all, 5, 60, 300)
		say("the pieces", v.Boxes(n), v2.Boxes(n))
		if n.Type == dom.TextNode {
			say("the text", v.Text(n, 1, 9), v2.Text(n, 1, 9))
		}
		p, ok := pg.PlaceOf(n)
		p2, ok2 := all.PlaceOf(n)
		say("the place", fmt.Sprint(p, ok), fmt.Sprint(p2, ok2))
		return bad == ""
	})
	return bad
}

// seen has all that painting keeps of b, and what's in it, kept.
func seen(b *Box, pg *Page) {
	pg.extentOf(b)
	new(overflow).whole(b)
	hasLayers(b)
	for _, c := range b.Children {
		seen(c, pg)
	}
}

type mark struct {
	kind render.Kind
	r    render.Rect
	uv   [4]float32
	c    render.Color
}

// shown is what a 600 by 200 view of pg at sy shows, in order: what's
// drawn in view (all: with nothing passed over in the painting).
func shown(pg *Page, sy float32, all bool) []mark {
	was := noCull
	noCull = all
	defer func() { noCull = was }()
	var l render.List
	pg.Paint(canvasx.NewPainter(&l, sys, 600, 200, 1, time.Time{}, false).(*zp.Painter), sy, nil)
	var out []mark
	var in []*render.Layer
	add := func(k render.Kind, r render.Rect, clip render.Clip, uv [4]float32, c render.Color) {
		v := r
		if clip != (render.Clip{}) {
			v = v.Intersect(clip.Rect)
		}
		for i := len(in) - 1; i >= 0 && !v.Empty(); i-- {
			y := *in[i]
			y.Rect = v.Intersect(y.Rect)
			if v = y.Transformed(); y.Clip != (render.Clip{}) {
				v = v.Intersect(y.Clip.Rect)
			}
		}
		if v.Empty() || v.X+v.W <= 0 || v.Y+v.H <= 0 || v.X >= 600 || v.Y >= 200 {
			return
		}
		if turned(in) && !reaches(r, clip, in) {
			return // (only the box round it is in view)
		}
		out = append(out, mark{k, r, uv, c})
	}
	for _, b := range l.Batches {
		for i := b.Start; i < b.End; i++ {
			switch b.Kind {
			case render.KindQuad:
				if q := &l.Quads[i]; q.Fill.A == 0 && q.BorderWidth == 0 {
					continue
				}
				add(b.Kind, l.Quads[i].Rect, l.Quads[i].Clip, [4]float32{}, l.Quads[i].Fill)
			case render.KindShadow:
				add(b.Kind, l.Shadows[i].Bounds(), l.Shadows[i].Clip, [4]float32{}, l.Shadows[i].Color)
			case render.KindGlyph:
				add(b.Kind, l.Glyphs[i].Rect, l.Glyphs[i].Clip, l.Glyphs[i].UV, l.Glyphs[i].Color)
			case render.KindLayerBegin:
				in = append(in, &l.Layers[i])
			case render.KindLayerEnd:
				in = in[:len(in)-1]
			}
		}
	}
	return out
}

// turned says whether any of the layers is.
func turned(in []*render.Layer) bool {
	for _, y := range in {
		if y.Transform != [6]float32{} {
			return y.Persp == [3]float32{}
		}
	}
	return false
}

// reaches says whether any of r, in the layers in, is in view: it goes by
// points of it.
func reaches(r render.Rect, clip render.Clip, in []*render.Layer) bool {
	holds := func(r render.Rect, x, y float32) bool { return x >= r.X && y >= r.Y && x <= r.X+r.W && y <= r.Y+r.H }
	const n = 40
	for i := range n + 1 {
	next:
		for j := range n + 1 {
			x, y := r.X+r.W*float32(i)/n, r.Y+r.H*float32(j)/n
			if clip != (render.Clip{}) && !holds(clip.Rect, x, y) {
				continue
			}
			for l := len(in) - 1; l >= 0; l-- {
				if !holds(in[l].Rect, x, y) {
					continue next
				}
				if t := in[l].Transform; t != [6]float32{} {
					x, y = t[0]*x+t[2]*y+t[4], t[1]*x+t[3]*y+t[5]
				}
				if in[l].Clip != (render.Clip{}) && !holds(in[l].Clip.Rect, x, y) {
					continue next
				}
			}
			if x >= 0 && y >= 0 && x <= 600 && y <= 200 {
				return true
			}
		}
	}
	return false
}

func shownApart(a, b []mark) string {
	for i := range max(len(a), len(b)) {
		if i >= len(a) || i >= len(b) {
			return fmt.Sprintf("%d things shown, not %d", len(a), len(b))
		}
		x, y := a[i], b[i]
		if x.kind != y.kind || x.uv != y.uv || x.c != y.c || differ([]float32{x.r.X, x.r.Y, x.r.W, x.r.H}, []float32{y.r.X, y.r.Y, y.r.W, y.r.H}, 1.01) != "" {
			return fmt.Sprintf("%d: %+v, not %+v (of %d, %d)", i, x, y, len(a), len(b))
		}
	}
	return ""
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
		{"the room above ruby", `<div id=a>text</div><div>one <ruby>two<rt>three</rt></ruby></div>`,
			[]func(*dom.Document){set("a", "style", "line-height:60px"), set("a", "style", "line-height:22px"), set("a", "style", "")}},
		{"a marker's colour", `<ol id=a><li>One</li><li dir=rtl>Two</li><li style="list-style-position:inside">Three</li></ol><div style="height:9px;writing-mode:vertical-rl"></div>`,
			[]func(*dom.Document){set("a", "style", "color:red"), set("a", "style", "")}},
		{"the end of a line cut short", `<div id=a style="width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">A line cut short</div>`,
			[]func(*dom.Document){set("a", "style", "width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;color:red")}},
		{"decoration of what splits it", `<span id=a>Some <div>split</div> text</span>`,
			[]func(*dom.Document){set("a", "style", "text-decoration:underline"), set("a", "style", "")}},
		{"slotted", `<div id=h><template shadowrootmode=open><section><p>Before</p><slot></slot></section></template><p id=s>Slotted</p></div>`,
			[]func(*dom.Document){func(d *dom.Document) { d.ByID("s").FirstChild.SetData("Slotted, with more text") }, set("s", "style", "padding:20px")}},
		{"text slotted", `<style>#h{color:red}#h[c]{color:green}</style><div id=h><template shadowrootmode=open><section><slot></slot></section></template>Slotted</div>`,
			[]func(*dom.Document){set("h", "c", ""), set("h", "c2", "")}},
		{"in a picture", `<div><p>A picture <svg width=20 height=10><g><rect id=r width=5 height=5 /></g></svg></p></div>`,
			[]func(*dom.Document){set("r", "width", "9"), set("r", "width", "10")}},
		{"in a table's ancestors", `<div id=o style="float:left"><div><table><tr><td width="30%">a<td>b b b</table></div></div>`,
			[]func(*dom.Document){set("o", "style", "display:flex"), set("o", "style", "width:300px")}},
		{"placed out of what clips", `<div style="height:300px"></div><div style="overflow:hidden;height:20px"><div style="opacity:.5">In<p style="position:absolute;top:40px">Placed</p></div></div>`, nil},
		{"placed, moving out of view and in", `<div><div style="height:20px"><p id=p style="position:absolute;top:900px">Placed</p></div></div><p>More</p>`,
			[]func(*dom.Document){set("p", "style", "position:absolute;top:30px"), set("p", "style", "position:absolute;top:900px"), set("p", "style", "position:absolute;top:100px")}},
		{"placed by one that grows", `<div style="position:relative"><section style="opacity:.5"><div style="height:20px"><p style="position:absolute;bottom:0;margin:0">Placed</p></div></section><div id=g style="height:20px"></div></div>`,
			[]func(*dom.Document){set("g", "style", "height:350px"), set("g", "style", "height:80px"), set("g", "style", "height:900px")}},
		{"a cell taller with its row", `<table><tr><td style="background:red;vertical-align:top;position:relative"><div>a</div><td><p id=t>b</table>`,
			[]func(*dom.Document){set("t", "style", "height:900px"), set("t", "style", "height:20px")}},
		{"a layer, or not", `<div style="height:20px"><section><div><p id=p style="color:red">Text</p></div></section></div><p style="margin-top:-20px">Over</p>`,
			[]func(*dom.Document){set("p", "style", "color:red;opacity:.5"), set("p", "style", "color:red"), set("p", "style", "color:red;opacity:.4")}},
		{"a shadow reaching into view", `<div style="height:260px"></div><section><div><p id=p style="height:20px">Text</p></div></section>`,
			[]func(*dom.Document){set("p", "style", "height:20px;box-shadow:0 -100px red"), set("p", "style", "height:20px")}},
		{"turned in what's turned", `<div style="height:900px;transform:rotate(180deg)"><div style="height:700px;transform:rotate(180deg)"><p>One</p><p>Two</p><p>Three</p></div><p style="margin-top:120px">Last</p></div>`, nil},
		{"a marker of what's hidden", `<ul style="margin:0"><li style="content-visibility:hidden;height:0;font-size:30px">Text</ul><p>More</p>`, nil},
	} {
		doc, err := dom.ParseString("<!doctype html><body style='font:14px sans-serif'>" + c.src)
		if err != nil {
			t.Fatal(err)
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Track = true
		memo := NewMemo()
		var page *Page
		// (as a page restyled, where that does, and laid out each time)
		for i, do := range append([]func(*dom.Document){func(*dom.Document) {}}, c.do...) {
			shape := doc.Shape
			do(doc)
			st.Compute(doc)
			fresh := (&Layout{Text: sys}).Run(BuildIn(doc, nil, env), 600, 500)
			same := func(how string) {
				s := Differ(page, fresh, 0)
				for _, sy := range []float32{0, 5, 11, 17, 100, 310} {
					if s == "" {
						s = shownApart(shown(page, sy, false), shown(fresh, sy, true))
					}
				}
				if s != "" {
					t.Errorf("%s, step %d, %s: %s", c.name, i, how, s)
				}
			}
			if page != nil && doc.Shape == shape && page.Restyle(st.Changes) {
				same("restyled")
			}
			st.Changes = nil
			page = (&Layout{Text: sys, Memo: memo}).Lay(doc, nil, env, nil, 600, 500)
			same("laid out")
		}
	}
}

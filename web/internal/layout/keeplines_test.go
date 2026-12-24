package layout

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// randPage is a page of random content, elements e0, e1... in it.
type randPage struct {
	r *rand.Rand
	b strings.Builder
	n int
}

func (p *randPage) pick(s ...string) string { return s[p.r.IntN(len(s))] }

func (p *randPage) words() string {
	var w []string
	for range 1 + p.r.IntN(14) {
		w = append(w, p.pick("a", "few", "words", "of", "text", "unbreakablelongword", "שלום", "עולם", "x-y", "2.[8]", "tab\tbed", "soft­hyphen", "end.", "\n"))
	}
	return strings.Join(w, " ")
}

func (p *randPage) blockStyle() string {
	return p.pick("", "", "", "width:200px", "width:60%", "padding:5px 3%", "text-align:justify", "text-align:center", "direction:rtl", "text-indent:20px",
		"white-space:pre-wrap", "white-space:nowrap;overflow:hidden;text-overflow:ellipsis", "columns:2", "height:120px", "display:flex", "display:grid;grid-template-columns:1fr auto",
		"position:relative;left:3px", "overflow:auto;height:60px", "line-height:2", "display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden",
		"clear:both", "margin:10px 0", "writing-mode:vertical-rl;height:150px", "font-size:20px", "display:list-item;margin-left:30px", "text-align-last:right")
}

func (p *randPage) inlineStyle() string {
	return p.pick("", "", "font-weight:bold", "padding:2px 6px;border:1px solid", "display:inline-block;width:40px;height:50%", "display:inline-block;padding:3px",
		"vertical-align:super", "vertical-align:top", "position:absolute", "position:absolute;display:block", "float:left;width:60px", "float:right", "position:relative;top:10%", "letter-spacing:2px",
		"display:inline-flex", "font-size:24px", "margin-left:-5px", "text-transform:uppercase", "display:inline-block;vertical-align:middle;margin:4px 10%", "unicode-bidi:isolate;direction:rtl")
}

func (p *randPage) inline(depth int) {
	for range 1 + p.r.IntN(4) {
		switch k := p.r.IntN(10); {
		case k < 5 || depth <= 0:
			p.b.WriteString(p.words())
		case k == 5:
			p.b.WriteString("<br>")
		case k == 6:
			fmt.Fprintf(&p.b, `<img id=e%d src="i%d.png" style="%s">`, p.n, p.r.IntN(3), p.pick("", "width:30px", "height:40%", "float:right"))
			p.n++
		default:
			fmt.Fprintf(&p.b, `<span id=e%d style="%s">`, p.n, p.inlineStyle())
			p.n++
			p.inline(depth - 1)
			p.b.WriteString("</span>")
		}
	}
}

func (p *randPage) block(depth int) {
	fmt.Fprintf(&p.b, `<div id=e%d style="%s">`, p.n, p.blockStyle())
	p.n++
	if depth <= 0 || p.r.IntN(3) == 0 {
		p.inline(2)
	} else {
		for range 1 + p.r.IntN(4) {
			p.block(depth - 1)
		}
	}
	p.b.WriteString("</div>")
}

// allLines are the lines in b and what's in it, in order, each by the
// element it's in.
func allLines(b *Box, f func(b *Box, lines []*Line)) {
	if b == nil {
		return
	}
	f(b, b.Lines)
	allLines(b.Marker, f)
	for _, c := range b.Children {
		allLines(c, f)
	}
}

// lineDump is everything lines say, but for which layout's boxes they
// are of.
func lineDump(p *Page) []string {
	var out []string
	allLines(p.Root, func(b *Box, lines []*Line) {
		s := fmt.Sprintf("%v %v %q %v %v %v %v", b.Kind, name(b), b.Pseudo, b.X, b.Y, b.W, b.H)
		for _, ln := range lines {
			s += fmt.Sprintf("\n  line %v %v %v %v base %v empty %v forced %v", ln.X, ln.Y, ln.W, ln.H, ln.Baseline, ln.Empty, ln.Forced)
			for _, f := range ln.Frags {
				s += fmt.Sprintf("\n    %v %s %v %v %v %v base %v %q %v %v %v %v %v %v", f.Kind, name(f.Box), f.X, f.Y, f.W, f.H, f.Baseline, f.Text, f.Src, f.SrcEnd, f.C0, f.Start, f.End, f.RTL)
				for _, g := range f.Glyphs {
					s += fmt.Sprintf(" %v@%v,%v", g.Cluster, g.X, g.Y)
				}
			}
		}
		out = append(out, s)
	})
	return out
}

func name(b *Box) string {
	if n := b.Element(); n != nil {
		return n.Data + "#" + n.Attr("id")
	}
	return "-"
}

// Random pages changed at random and laid out again with the lines kept
// are as they're laid out afresh, to the glyph. ($ZP_KEEPLINES_SEEDS: how
// many pages, $ZP_KEEPLINES_FROM: from which.)
func TestKeptLines(t *testing.T) {
	seeds := 12
	from, _ := strconv.Atoi(os.Getenv("ZP_KEEPLINES_FROM"))
	if n, err := strconv.Atoi(os.Getenv("ZP_KEEPLINES_SEEDS")); err == nil {
		seeds = n
	}
	hits := 0
	for seed := from; seed < from+seeds; seed++ {
		p := &randPage{r: rand.New(rand.NewPCG(uint64(seed), 1))}
		for range 4 {
			p.block(2)
		}
		src := "<!doctype html><style>body{font:14px sans-serif;margin:8px} .c{padding:4px;font-size:17px}</style>" + p.b.String()
		doc, err := dom.ParseString(src)
		if err != nil {
			t.Fatal(err)
		}
		imgs := map[string][2]int{"i0.png": {40, 30}, "i1.png": {10, 90}}
		images := func(u string) (int, int, bool) { s, ok := imgs[u]; return s[0], s[1], ok }
		st := style.New(css.Env{Width: 600, Height: 500, Scale: 1})
		st.LoadDocument(doc, nil, nil)
		memo := NewMemo()
		width := float32(600)
		layOut := func(m *Memo) *Page {
			st.Compute(doc)
			return (&Layout{Text: sys, Images: images, Memo: m}).Run(Build(doc, nil), width, 500)
		}
		layOut(memo)
		what := ""
		for step := range 12 {
			n := doc.ByID(fmt.Sprintf("e%d", p.r.IntN(p.n)))
			switch p.r.IntN(7) {
			case 0:
				what = "nothing"
			case 1, 2:
				what = "text"
				if c := n.FirstChild; c != nil && c.Type == dom.TextNode {
					c.SetData(p.words())
				}
			case 3:
				what = "block style"
				n.SetAttr("style", p.blockStyle())
			case 4:
				what = "inline style"
				n.SetAttr("style", p.inlineStyle())
			case 5:
				what = "class"
				n.SetAttr("class", p.pick("", "c"))
			case 6:
				what = "image"
				imgs[fmt.Sprintf("i%d.png", p.r.IntN(3))] = [2]int{1 + p.r.IntN(120), 1 + p.r.IntN(60)}
			}
			kept, fresh := lineDump(layOut(memo)), lineDump(layOut(nil))
			for i := range max(len(kept), len(fresh)) {
				if i >= len(kept) || i >= len(fresh) || kept[i] != fresh[i] {
					t.Fatalf("seed %d, step %d (%s of #%s): kept\n%s\nafresh\n%s\npage: %s", seed, step, what, n.Attr("id"), kept[i], fresh[i], src)
				}
			}
		}
		hits += memo.lineHits
	}
	if hits < seeds*20 {
		t.Errorf("only %d paragraphs kept", hits)
	}
	t.Logf("%d paragraphs kept", hits)
}

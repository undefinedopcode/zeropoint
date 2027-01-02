package layout

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Random pages' elements, scrolled, turned and stuck, are where they're
// painted, by what scripts are told and by what a click hits. (Each has a
// background of its own colour to know it by. $ZP_KEEP_SEEDS: how many,
// $ZP_KEEP_FROM: from which.)
func TestShownWhereDrawn(t *testing.T) {
	seeds := 60
	from, _ := strconv.Atoi(os.Getenv("ZP_KEEP_FROM"))
	if n, err := strconv.Atoi(os.Getenv("ZP_KEEP_SEEDS")); err == nil {
		seeds = n
	}
	seen, bad := 0, 0
	for seed := from; seed < from+seeds && bad < 8; seed++ {
		p := &randPage{r: rand.New(rand.NewPCG(uint64(seed), 7))}
		src := p.keepPage()
		doc, err := dom.ParseString(src)
		if err != nil {
			t.Fatal(err)
		}
		more := []string{"position:sticky;top:0", "position:sticky;bottom:4px", "overflow:auto;height:70px", "overflow:auto;height:70px;position:relative", "transform:rotate(20deg)", "transform:translate(9px,30px)",
			"transform:scale(1.5) translateX(8px)", "perspective:300px", "transform:rotateY(30deg)", "position:fixed;top:20px;left:30px", "position:absolute;top:30px", "position:relative;left:9px", "transform:skewX(10deg);overflow:hidden",
			"position:fixed;bottom:0;transform:rotate(5deg)", "transform-style:preserve-3d;transform:rotateX(20deg)", "filter:blur(1px)", "opacity:.8"}
		colour := map[render.Color]*dom.Node{}
		for i := range p.n {
			n := doc.ByID(fmt.Sprintf("e%d", i))
			if n == nil {
				continue
			}
			if p.r.IntN(4) == 0 {
				n.SetAttr("style", n.Attr("style")+";"+more[p.r.IntN(len(more))])
			}
			n.SetAttr("style", n.Attr("style")+fmt.Sprintf(";background:rgb(%d,%d,7)", 1+i%250, 1+i/250))
			colour[render.Color{R: float32(1+i%250) / 255, G: float32(1+i/250) / 255, B: 7.0 / 255, A: 1}] = n
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Compute(doc)
		pg := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 500)
		pg.Scroll = map[*dom.Node][2]float32{}
		for _, n := range colour {
			pg.Scroll[n] = [2]float32{0, float32(p.r.IntN(60))}
		}
		sy := float32(p.r.IntN(int(max(1, pg.Height-400))))
		var l render.List
		was := noCull
		noCull = true
		pg.Paint(canvasx.NewPainter(&l, sys, 600, 500, 1, time.Time{}, false).(*zp.Painter), sy, nil)
		noCull = was
		drawn := map[*dom.Node][]render.Rect{}
		var in []*render.Layer
		for _, b := range l.Batches {
			switch b.Kind {
			case render.KindLayerBegin:
				in = append(in, &l.Layers[b.Start])
			case render.KindLayerEnd:
				in = in[:len(in)-1]
			case render.KindQuad:
				for i := b.Start; i < b.End; i++ {
					n := colour[l.Quads[i].Fill]
					if n == nil {
						continue
					}
					r := l.Quads[i].Rect
					m := identityH
					if slices.ContainsFunc(in, func(y *render.Layer) bool { return y.Rect.Empty() }) {
						continue // (nothing of it shows: it's not turned)
					}
					for _, y := range in {
						if f := y.Transform; f != [6]float32{} {
							g := homog{float64(f[0]), float64(f[2]), float64(f[4]), float64(f[1]), float64(f[3]), float64(f[5]), 0, 0, 1}
							if y.Persp != [3]float32{} {
								g[6], g[7], g[8] = float64(y.Persp[0]), float64(y.Persp[1]), float64(y.Persp[2])
							}
							m = m.mul(g)
						}
					}
					r.X, r.Y, r.W, r.H = m.round(r.X, r.Y, r.W, r.H)
					drawn[n] = append(drawn[n], r)
				}
			}
		}
		v := pg.View(pg, 0, sy, 500)
		for _, n := range colour {
			ds := drawn[n]
			columns := false
			for b := pg.BoxOf(n); b != nil; b = b.Parent {
				columns = columns || b.cols != nil
			}
			if len(ds) == 0 || columns {
				continue // (it may be drawn once a column)
			}
			r, ok := v.Rect(n)
			ps := pg.piecesOf(n)
			if len(ps) != len(ds) || slices.ContainsFunc(ps, func(p part) bool { return p.w <= 0 || p.h <= 0 }) {
				continue // (lines out of view aren't drawn, nor what has no size)
			}
			vertical := false
			for b := pg.BoxOf(n); b != nil; b = b.Parent {
				way, _ := turnedIn(b)
				vertical = vertical || isAbs(b) && way != 0
			}
			if vertical {
				continue // (what's placed out of vertical text is painted turned about elsewhere: to do)
			}
			x0, y0, x1, y1 := ds[0].X, ds[0].Y, ds[0].X+ds[0].W, ds[0].Y+ds[0].H
			for _, d := range ds[1:] {
				x0, y0, x1, y1 = min(x0, d.X), min(y0, d.Y), max(x1, d.X+d.W), max(y1, d.Y+d.H)
			}
			seen++
			half := 0.5 // what's drawn is at whole pixels, before it's scaled
			for a := n; a != nil; a = a.Parent {
				if strings.Contains(a.Attr("style"), "scale(1.5)") {
					half *= 1.5
				}
			}
			off := func(a, b float32) bool { return math.Abs(float64(a-b)) > max(1.6, half+0.1) }
			if !ok || off(r[0], x0) || off(r[1], y0) || off(r[0]+r[2], x1) || off(r[1]+r[3], y1) {
				bad++
				t.Errorf("seed %d, at %v: %s#%s %q is told it's at %v (%v), drawn at [%v %v %v %v] (%d pieces)", seed, sy, n.Tag, n.Attr("id"), n.Attr("style"), r, ok, x0, y0, x1-x0, y1-y0, len(ds))
				for a := n.Parent; a != nil && a.Tag != "html"; a = a.Parent {
					t.Logf("   in %s#%s %q scrolled %v", a.Tag, a.Attr("id"), a.Attr("style"), pg.ScrollAt(a))
				}
				break
			}
		}
	}
	if seen < seeds*8 {
		t.Errorf("only %d elements seen", seen)
	}
	t.Logf("%d elements", seen)
}

// A float goes with the positioned inline box it's in, and is painted with it:
// told of, and hit, where it's drawn.
func TestFloatsInPositionedInlines(t *testing.T) {
	for _, c := range []struct {
		style  string
		scroll float32
		y      float32 // where Chrome has it
		to     float32 // its last row that shows
	}{
		{"position:sticky;bottom:4px", 0, 48, 69},
		{"position:relative;top:9px;left:-7px", 0, 69, 69},
		{"position:relative;top:-29px", 0, 31, 60},
		{"position:relative;top:-29px;z-index:1", 0, 31, 60},
	} {
		doc, err := dom.ParseString(`<style>body{margin:0;font:16px/20px sans-serif}</style><div id=s style="overflow:auto;height:70px;width:300px;position:relative"><div style="height:60px">a</div>x <span style="` + c.style + `">in <span id=f style="float:right;width:40px;height:30px"></span>line</span><div style="height:200px"></div></div>`)
		if err != nil {
			t.Fatal(err)
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Compute(doc)
		pg := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 500)
		f := doc.ByID("f")
		r, _ := pg.View(pg, 0, 0, 500).Rect(f)
		first, last := float32(-1), float32(-1)
		for y := float32(0); y < 100; y++ {
			if n, _, _ := pg.At(r[0]+20, y+0.5, 0); n == f {
				if first < 0 {
					first = y
				}
				last = y
			}
		}
		if abs32(r[1]-c.y) > 1.01 || abs32(first-r[1]) > 1.01 || last != c.to {
			t.Errorf("%s: told it's at %v, hit from %v to %v; Chrome has it at %v to %v", c.style, r[1], first, last, c.y, c.to)
		}
	}
}

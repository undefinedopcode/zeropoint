package layout

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// (Every test's boxes have a kidSpans, to be found wanting.)
func init() { manyKids = 2 }

// Hit tests that pass over what isn't near find what those that ask of
// everything do; and a card with a list, columns, a field and a badge in it
// has bounds.
func TestNearKids(t *testing.T) {
	kinds := []string{
		`<div class=card id=%[1]s><div class=row><b>aa</b><button>Go</button><input value=x></div><p>lorem <a href="#">ipsum</a></p><ul class=cols><li>a<li>b<li>cc</ul><i class=b>x</i></div>`,
		`<p id=%[1]s style="margin:%[2]dpx 0">text</p>`,
		`<div id=%[1]s style="height:10px"><div style="margin-top:%[2]dpx;height:30px;width:60px">over</div></div>`,
		`<div id=%[1]s style="float:left;width:50px;height:%[3]dpx">f</div>`,
		`<div id=%[1]s style="position:relative;top:%[2]dpx;height:12px">r</div>`,
		`<div id=%[1]s style="transform:translateY(%[2]dpx);height:12px">t</div>`,
		`<span id=%[1]s>in<div style="height:9px">split</div>line</span>`,
		`<div id=%[1]s style="overflow:hidden;height:14px"><input><p>cut</p></div>`,
		`<ul id=%[1]s><li>one<li>two</ul>`,
	}
	for seed := range 30 {
		r := rand.New(rand.NewSource(int64(seed)))
		var sb strings.Builder
		sb.WriteString(`<!doctype html><style>body{margin:0;font:14px/1.4 sans-serif}.card{border:1px solid;padding:8px;margin:6px;position:relative}.row{display:flex}.b{position:absolute;right:4px;top:4px}.cols{columns:2}</style><div id=h>`)
		for i := range 40 {
			fmt.Fprintf(&sb, strings.ReplaceAll(kinds[r.Intn(len(kinds))], "%[3]", "%[3]")+"%.0[3]d%.0[2]d%.0[1]s", fmt.Sprint("k", i), r.Intn(160)-80, r.Intn(90))
		}
		p, _ := lay(t, sb.String()+"</div>", 500)
		for range 60 {
			x, y, sy := float32(r.Intn(500)), float32(r.Intn(600)), float32(r.Intn(900))
			at := func(culls bool) *hitState {
				h := hitState{x: x, y: y, vx: x, vy: y}
				pt := &painter{pg: p, sy: sy, dy: -sy, vw: p.W, vh: p.H, hit: &h, culls: culls}
				pt.root()
				return pt.hit
			}
			if a, b := at(true), at(false); a.node != b.node || a.box != b.box {
				t.Fatalf("seed %d at %v,%v (%v): %v, want %v", seed, x, y, sy, a.node, b.node)
			}
		}
	}

	_, doc := lay(t, `<!doctype html><div id=m style="position:relative"><input><ul style="columns:2"><li>a<li>b</ul><i style="position:absolute">x</i></div>`, 500)
	p := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, css.Env{Width: 500, Height: 600, Scale: 1}, nil, 500, 600)
	if e := p.inkOf(p.BoxOf(doc.ByID("m"))); e.all || !e.ctl {
		t.Errorf("%+v, want bounds and a control", e)
	}
}

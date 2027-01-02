package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

const ruled = `<!doctype html><style>body{margin:0;font:10px/10px sans-serif}</style>`

// Rules are drawn in the middle of a grid's gaps, not through an item
// across them.
func TestGridRules(t *testing.T) {
	p, _ := lay(t, ruled+`<div style="display:grid;grid-template:20px 20px/30px 30px;gap:10px;column-rule:4px solid #f00">
		<b style="grid-column:span 2"></b><b></b><b></b></div>`, 200)
	for _, r := range quadsOf(p, style.Color{R: 1, G: 0, B: 0, A: 1}) {
		if r.X != 33 || r.W != 4 {
			t.Errorf("column rule at %v, want x 33, 4 wide", r)
		}
	}
	if len(quadsOf(p, style.Color{R: 1, G: 0, B: 0, A: 1})) == 0 {
		t.Error("no column rules drawn")
	}
}

// Columns in rows, each column-height tall.
func TestColumnRows(t *testing.T) {
	p, doc := lay(t, ruled+`<div id=m style="width:110px;columns:2;column-gap:10px;row-gap:10px;column-height:20px;column-wrap:wrap;row-rule:2px solid #00f">
		<p style="margin:0;height:20px"></p><p style="margin:0;height:20px"></p><p style="margin:0;height:20px"></p></div>`, 200)
	if b := boxOf(t, p, doc, "m"); b.H != 50 {
		t.Errorf("two rows are %v tall, want 50", b.H)
	}
	got := quadsOf(p, style.Color{R: 0, G: 0, B: 1, A: 1})
	if len(got) == 0 || got[0].Y != 24 || got[0].H != 2 {
		t.Errorf("row rule at %v, want y 24, 2 tall", got)
	}
}

// Rows without a height of their own are as tall as what's in them.
func TestColumnRowsAuto(t *testing.T) {
	p, doc := lay(t, ruled+`<div id=m style="width:100px;columns:2;gap:10px 0;column-wrap:wrap">
		<div style="break-after:column;height:20px"></div><div style="break-after:column;height:20px"></div>
		<div style="break-after:column;height:50px"></div><div style="break-after:column;height:50px"></div>
		<div style="break-after:column;height:10px"></div><div style="height:10px"></div></div>`, 200)
	if b := boxOf(t, p, doc, "m"); b.H != 100 {
		t.Errorf("three rows are %v tall, want 100", b.H)
	}
}

// Orphans and widows keep lines together at a break.
func TestOrphansWidows(t *testing.T) {
	for _, c := range []struct {
		css  string
		want float32
	}{{"orphans:1;widows:1", 20}, {"orphans:3;widows:1", 30}, {"orphans:1;widows:3", 30}, {"orphans:2;widows:3", 20}} {
		p, doc := lay(t, ruled+`<div id=m style="width:100px;columns:2;column-gap:0;`+c.css+`">a<br>b<br>c<br>d</div>`, 200)
		if b := boxOf(t, p, doc, "m"); b.H != c.want {
			t.Errorf("%s: %v tall, want %v", c.css, b.H, c.want)
		}
	}
}

// A multicol box's baseline is its highest column's.
func TestColumnsBaseline(t *testing.T) {
	p, doc := lay(t, ruled+`<div style="display:flex;align-items:baseline"><div id=a>x</div>
		<div id=m style="width:50px;columns:2;orphans:1;widows:1"><div style="break-inside:avoid;height:10px"></div>a<br>b<br>c</div></div>`, 200)
	if a, m := boxOf(t, p, doc, "a"), boxOf(t, p, doc, "m"); a.Y != m.Y {
		t.Errorf("text at %v, columns at %v: want them level", a.Y, m.Y)
	}
}

// What spans the columns from inside a block is as wide as they are
// together, between sets of them, and none of its block's height.
func TestNestedSpanner(t *testing.T) {
	p, doc := lay(t, ruled+`<div id=m style="width:220px;columns:2;column-gap:20px"><div id=w style="margin:0 5px;height:80px">
		<div style="height:20px"></div><div id=s style="column-span:all;margin:5px 0;height:10px"></div><div style="height:20px"></div></div></div>`, 300)
	m, s := boxOf(t, p, doc, "m"), boxOf(t, p, doc, "s")
	if m.H != 60 { // 10 in each column, the spanner and its margins, 30 in each
		t.Errorf("the columns are %v tall, want 60", m.H)
	}
	if s.X != m.X || s.W != 220 {
		t.Errorf("the spanner's at %v, %v wide: want %v, 220", s.X, s.W, m.X)
	}
	rs := p.document().Boxes(doc.ByID("w"))
	want := [][4]float32{{5, 0, 90, 10}, {125, 0, 90, 10}, {5, 30, 90, 30}, {125, 30, 90, 30}}
	if len(rs) != len(want) {
		t.Fatalf("its block's in %v, want %v", rs, want)
	}
	for i := range want {
		if rs[i] != want[i] {
			t.Errorf("part %d of its block is %v, want %v", i, rs[i], want[i])
		}
	}
}

// Grids, flexboxes and what overflows a box go on in the next column, and
// what goes on fills its column.
func TestColumnsBreak(t *testing.T) {
	const m = ruled + `<style>#m{width:320px;columns:3;column-gap:10px;column-fill:auto;height:50px}</style><div id=m>`
	for _, c := range []struct {
		name, html string
		want       [][4]float32
	}{
		{"grid", `<div id=w style="display:grid"><p style="margin:0;height:30px"></p><p style="margin:0;height:40px"></p></div>`,
			[][4]float32{{0, 0, 100, 50}, {110, 0, 100, 20}}},
		{"avoid", `<div id=w><p style="margin:0;height:30px"></p><p style="margin:0;height:40px;break-inside:avoid"></p></div>`,
			[][4]float32{{0, 0, 100, 50}, {110, 0, 100, 40}}},
		{"overflow", `<div style="height:10px"><div id=w style="height:70px"></div></div>`,
			[][4]float32{{0, 0, 100, 50}, {110, 0, 100, 20}}},
		{"placed", `<div style="position:relative;height:10px"><div id=w style="position:absolute;top:0;width:20px;height:70px"></div></div>`,
			[][4]float32{{0, 0, 20, 50}, {110, 0, 20, 20}}},
	} {
		p, doc := lay(t, m+c.html, 400)
		rs := p.document().Boxes(doc.ByID("w"))
		if len(rs) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, rs, c.want)
			continue
		}
		for i := range rs {
			if rs[i] != c.want[i] {
				t.Errorf("%s: part %d is %v, want %v", c.name, i, rs[i], c.want[i])
			}
		}
	}
}

// Nothing's noted of gaps nothing's drawn in (gap has their rules none).
func TestGapsUnruled(t *testing.T) {
	for _, d := range []string{"grid", "flex"} {
		p, doc := lay(t, `<div id=m style="display:`+d+`;gap:4px"><p>a</p><p>b</p></div>`, 200)
		if b := boxOf(t, p, doc, "m"); b.gaps != nil {
			t.Errorf("%s: gaps noted", d)
		}
	}
}

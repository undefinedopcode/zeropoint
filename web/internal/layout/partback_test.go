package layout

import (
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// quadsOf are the rectangles p paints in colour c.
func quadsOf(p *Page, c style.Color) (out []render.Rect) {
	for _, q := range painted(p, 1, 0).Quads {
		if f := q.Fill; f.R == c.R && f.G == c.G && f.B == c.B && f.A > 0 {
			out = append(out, q.Rect)
		}
	}
	return out
}

// A table's parts' backgrounds are painted behind cells, not in the spacing
// between them nor where there's none.
func TestTablePartBackgrounds(t *testing.T) {
	const css = `<!DOCTYPE html><style>body{margin:0}table{border-spacing:10px}td{width:30px;height:20px;padding:0}.r{background:#f00}</style>`
	red := style.Color{R: 1, A: 1}
	a, b, c, d := render.Rect{X: 10, Y: 10, W: 30, H: 20}, render.Rect{X: 50, Y: 10, W: 30, H: 20}, render.Rect{X: 10, Y: 40, W: 30, H: 20}, render.Rect{X: 50, Y: 40, W: 30, H: 20}
	for _, w := range []struct {
		src  string
		want []render.Rect
	}{
		{`<table><tr class=r><td><td><tr class=r><td></table>`, []render.Rect{a, b, c}},
		{`<table><tbody class=r><tr><td><td><tr><td><td></table>`, []render.Rect{a, b, c, d}},
		{`<table><col><col class=r><tr><td><td><tr><td><td></table>`, []render.Rect{b, d}},
		{`<table><colgroup class=r><col></colgroup><tr><td><td><tr><td><td></table>`, []render.Rect{a, c}},
		{`<table><tr class=r><td><td style="visibility:hidden"></table>`, []render.Rect{a}},
		{`<table><tr class=r><td colspan=2><tr><td><td></table>`, []render.Rect{{X: 10, Y: 10, W: 70, H: 20}}},
		{`<table><tr class=r><td rowspan=2><td><tr><td></table>`, []render.Rect{{X: 10, Y: 10, W: 30, H: 50}, b}},
	} {
		p, _ := lay(t, css+w.src, 400)
		if got := quadsOf(p, red); !slices.Equal(got, w.want) {
			t.Errorf("%s\n paints %v\nnot %v", w.src, got, w.want)
		}
	}
}

// A fieldset's legend stays on its border as the rest of it scrolls, which
// is what its scrollHeight is of.
func TestHeldLegend(t *testing.T) {
	p, doc := lay(t, `<!DOCTYPE html><style>body{margin:0}</style><fieldset id="f" style="margin:0;border:10px solid;padding:0;width:200px;height:60px;overflow:auto">
<legend id="l" style="padding:0;height:30px;width:50px;background:#f00"></legend><div id="d" style="height:200px;background:#0f0"></div></fieldset>`, 400)
	if _, h := Extent(boxOf(t, p, doc, "f")); h != 200 {
		t.Errorf("scrollHeight %v, not 200", h)
	}
	p.SetScrollY(doc.ByID("f"), 40)
	if got := quadsOf(p, style.Color{R: 1, A: 1}); len(got) != 1 || got[0].Y != 0 {
		t.Errorf("the legend's at %v", got)
	}
	if got := quadsOf(p, style.Color{G: 1, A: 1}); len(got) != 1 || got[0].Y != -10 {
		t.Errorf("what scrolls is at %v", got)
	}
}

// What underlines text underlines a button's too if it's said to be inline,
// and not one that's an inline-block.
func TestInlineControlDecoration(t *testing.T) {
	for d, want := range map[string]int{"inline": 1, "inline-block": 0} {
		p, doc := lay(t, `<u><button id="b" style="display:`+d+`">x</button></u>`, 400)
		n := 0
		var walk func(b *Box)
		walk = func(b *Box) {
			if b.Kind == Text {
				n += len(b.Deco)
			}
			for _, c := range b.Children {
				walk(c)
			}
		}
		walk(boxOf(t, p, doc, "b"))
		if n != want {
			t.Errorf("display: %s: %d underlines, not %d", d, n, want)
		}
	}
}

// calc-size(auto, …) as a flex item's minimum is of its automatic one.
func TestFlexCalcSizeMinimum(t *testing.T) {
	p, doc := lay(t, `<!DOCTYPE html><div style="display:flex;width:200px"><div id="a" style="min-width:calc-size(auto,max(size,24px))"><div style="width:120px"></div></div>
<div style="width:400px"></div></div>`, 400)
	if r := rect(t, p, doc, "a"); r[2] != 120 {
		t.Errorf("%v wide, not 120", r[2])
	}
}

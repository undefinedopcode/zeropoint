package layout

import (
	"encoding/base64"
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

// An inline box's opacity fades all that's in it, together: its text and
// inline boxes, blocks it's split by and positioned boxes too.
func TestInlineOpacity(t *testing.T) {
	const red = `background:rgb(255,0,0)`
	for _, c := range []struct {
		src  string
		want float32
	}{
		{`<span style="opacity:.5;` + red + `">x</span>`, .5},
		{`<span style="opacity:.5"><b style="` + red + `">x</b></span>`, .5},
		{`<span style="opacity:.5">a <b style="opacity:.5;` + red + `">x</b></span>`, .25},
		{`<span style="opacity:.5">a <b style="display:inline-block;` + red + `">x</b></span>`, .5},
		{`<span style="opacity:.5">a <b style="display:inline-block;position:relative;` + red + `">x</b></span>`, .5},
		{`<span style="opacity:.5">a <b style="position:absolute;opacity:.5;` + red + `">x</b></span>`, .25},
		{`<span style="opacity:.5">a <div style="` + red + `">x</div></span>`, .5},
		{`<span style="opacity:.5">a</span> <b style="` + red + `">x</b>`, 1},
		{`<span style="filter:opacity(.25);` + red + `">x</span>`, .25},
	} {
		p, _ := lay(t, page+c.src, 600)
		var l render.List
		p.Paint(canvasx.NewPainter(&l, sys, 600, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
		op, seen := float32(1), false
		var in []float32
		for _, b := range l.Batches {
			switch b.Kind {
			case render.KindLayerBegin:
				in = append(in, op)
				op *= l.Layers[b.Start].Opacity
			case render.KindLayerEnd:
				op, in = in[len(in)-1], in[:len(in)-1]
			case render.KindQuad:
				for _, q := range l.Quads[b.Start:b.End] {
					if q.Fill.R == 1 && q.Fill.G == 0 {
						seen = true
						if got := op * q.Opacity; got != c.want {
							t.Errorf("%s: drawn at %v, want %v", c.src, got, c.want)
						}
					}
				}
			}
		}
		if !seen {
			t.Errorf("%s: not drawn", c.src)
		}
	}
}

// What's in an <svg> restyled has the <svg> drawn again, without a layout.
func TestRestyleInSVG(t *testing.T) {
	doc, err := dom.ParseString(page + `<style>.on{transform:rotate(45deg);fill:red}</style><svg id="s" width="50" height="50"><rect width="9" height="9"/></svg>`)
	if err != nil {
		t.Fatal(err)
	}
	env := css.Env{Width: 600, Height: 400, Scale: 1}
	st := style.New(env)
	st.LoadDocument(doc, nil, nil)
	doc.Styles = st
	st.Compute(doc)
	p := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 400)
	r := doc.ByID("s").FirstChild
	url := func() string {
		_, b64, _ := strings.Cut(p.BoxOf(doc.ByID("s")).Replaced.URL, "base64,")
		b, _ := base64.StdEncoding.DecodeString(b64)
		return string(b)
	}
	if strings.Contains(url(), "-zp-transform") {
		t.Errorf("a transform it hasn't: %s", url())
	}
	old := r.Style.(*style.Computed)
	r.SetAttr("class", "on")
	st.Compute(doc)
	if !p.Restyle([]style.Change{{Node: r, Old: old, New: r.Style.(*style.Computed)}}) {
		t.Fatal("laid out again")
	}
	if u := url(); !strings.Contains(u, "-zp-transform:0.707106") || !strings.Contains(u, "fill:rgb(255, 0, 0)") {
		t.Errorf("not drawn as styled: %s", u)
	}
}

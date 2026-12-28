package layout

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What's in a preserve-3d box is drawn from the back to the front.
func TestSceneOrder(t *testing.T) {
	const face = `position:absolute;left:0;top:0;width:50px;height:50px;`
	box := func(color, css string) string {
		c := map[string]string{"r": "rgb(255,0,0)", "g": "rgb(0,255,0)", "b": "rgb(0,0,255)"}[color]
		return `<div style="` + face + css + `;background:` + c + `"></div>`
	}
	for _, c := range []struct{ what, outer, in, want string }{
		{"in depth", "transform-style:preserve-3d", box("r", "transform:translateZ(9px)") + box("g", "transform:translateZ(-9px)") + box("b", "transform:translateZ(1px)"), "gbr"},
		{"flat", "", box("r", "transform:translateZ(9px)") + box("g", "transform:translateZ(-9px)"), "rg"},
		{"from behind", "transform-style:preserve-3d;transform:rotateY(180deg)", box("r", "transform:translateZ(9px)") + box("g", "transform:translateZ(-9px)"), "rg"},
		{"cut off", "transform-style:preserve-3d;overflow:hidden", box("r", "transform:translateZ(9px)") + box("g", "transform:translateZ(-9px)"), "rg"},
		{"in one plane", "transform-style:preserve-3d", box("r", "transform:translateX(3px)") + box("g", "transform:translateX(9px)") + box("b", "z-index:-1;transform:translateX(9px)"), "brg"},
		{"a scene in it", "transform-style:preserve-3d", `<div style="` + face + `transform-style:preserve-3d;transform:translateZ(-5px)">` + box("r", "transform:translateZ(20px)") + box("g", "") + `</div>` + box("b", "transform:translateZ(5px)"), "gbr"},
		{"backs hidden", "transform-style:preserve-3d;transform:rotateY(180deg)", box("r", "backface-visibility:hidden") + box("g", "transform:rotateY(180deg);backface-visibility:hidden"), "g"},
	} {
		p, _ := lay(t, page+`<div style="position:relative;width:50px;height:50px;`+c.outer+`">`+c.in+`</div>`, 600)
		var l render.List
		p.Paint(canvasx.NewPainter(&l, sys, 600, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
		var got strings.Builder
		hidden := 0
		for _, b := range l.Batches {
			switch b.Kind {
			case render.KindLayerBegin:
				if hidden > 0 || l.Layers[b.Start].Opacity == 0 {
					hidden++
				}
			case render.KindLayerEnd:
				hidden = max(0, hidden-1)
			case render.KindQuad:
				for _, q := range l.Quads[b.Start:b.End] {
					if hidden > 0 {
						continue
					}
					switch f := q.Fill; {
					case f.R == 1 && f.G == 0:
						got.WriteByte('r')
					case f.G == 1 && f.R == 0:
						got.WriteByte('g')
					case f.B == 1 && f.R == 0:
						got.WriteByte('b')
					}
				}
			}
		}
		if got.String() != c.want {
			t.Errorf("%s: drawn %s, want %s", c.what, got.String(), c.want)
		}
	}
}

// Planes that cut through each other are cut in two: each half is drawn
// on its side of the other.
func TestSceneCut(t *testing.T) {
	p, _ := lay(t, page+`<div style="position:relative;width:50px;height:50px;transform-style:preserve-3d">`+
		`<div style="position:absolute;inset:0;transform:rotateY(45deg)">x</div><div style="position:absolute;inset:0;transform:rotateY(-45deg)">y</div></div>`, 600)
	var l render.List
	p.Paint(canvasx.NewPainter(&l, sys, 600, 400, 1, time.Time{}, false).(*zp.Painter), 0, nil)
	masked := 0
	for _, y := range l.Layers {
		if len(y.Mask) == 1 {
			masked++
		}
	}
	if masked != 2 {
		t.Errorf("%d halves, want 2 (of the plane that's cut)", masked)
	}
}

// A border as thick as its box is a triangle, to its point.
func TestBorderTriangle(t *testing.T) {
	red := side{w: 40, style: "solid", c: style.RGB8(255, 0, 0)}
	none := side{w: 20, style: "solid"}
	cv := icon.NewCanvas(40, 40)
	drawBorderCPU(cv, 0, 0, 40, 40, [4]side{{}, none, red, none}, corners{}, 1, 0, 0)
	for _, c := range []struct {
		x, y int
		in   bool
	}{{20, 3, true}, {20, 20, true}, {2, 38, true}, {37, 38, true}, {12, 6, false}, {28, 6, false}, {4, 20, false}} {
		if got := cv.Pix[4*(c.y*40+c.x)+3] > .5; got != c.in {
			t.Errorf("(%d, %d) is in it: %v, want %v", c.x, c.y, got, c.in)
		}
	}
}

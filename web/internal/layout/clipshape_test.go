package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/canvasx"
)

// A clip-path's mask covers its shape, at device pixels, in its reference
// box; what it cuts off isn't hit.
func TestShapeMask(t *testing.T) {
	pg, doc := lay(t, `<!doctype html><style>body{margin:0} div{width:80px;height:30px;padding:10px;margin:5px;border:0 solid}
#poly{clip-path:polygon(0 0,100% 0,100% 30px,80px 100%,0 100%)} #ell{clip-path:ellipse()} #path{clip-path:path("M0 0H50V50H0z")}
#shape{clip-path:shape(from 0 0,hline to 50%,vline by 100%,hline to left,close)} #inset{clip-path:inset(0 round 50px 0 0 0/25px 0 0 0)}
#content{clip-path:content-box} #cut{clip-path:inset(10px 50% 0 0)} #none{clip-path:circle(0)}</style>
<div id=poly></div><div id=ell></div><div id=path></div><div id=shape></div><div id=inset></div><div id=content></div><div id=cut></div><div id=none></div>`, 400)
	pt := &painter{t: canvasx.Target{Scale: 2}, pg: pg, vw: 400, vh: 300}
	for _, c := range []struct {
		id   string
		x, y float32 // in the border box, 100×50
		in   bool
	}{
		{"poly", 20, 25, true}, {"poly", 98, 48, false}, {"ell", 50, 25, true}, {"ell", 2, 2, false},
		{"path", 25, 25, true}, {"path", 75, 25, false}, {"shape", 25, 25, true}, {"shape", 75, 25, false},
		{"inset", 50, 25, true}, {"inset", 2, 2, false}, {"inset", 98, 2, true}, {"content", 50, 25, true}, {"content", 5, 5, false},
		{"cut", 25, 25, true}, {"cut", 25, 5, false}, {"cut", 75, 25, false}, {"none", 50, 25, false},
	} {
		b := boxOf(t, pg, doc, c.id)
		if clippedOff(b, c.x, c.y) == c.in {
			t.Errorf("%s: hit at %g,%g: %v, want %v", c.id, c.x, c.y, !c.in, c.in)
		}
		if _, _, _, _, _, rect := clipRect(b); rect {
			continue
		}
		im, ok := pt.shapeMask(b, 20, 10, 2)
		v := byte(0)
		if x, y := int(20+2*c.x-im.Rect.X), int(10+2*c.y-im.Rect.Y); ok && x >= 0 && y >= 0 && x < im.Src.W && y < im.Src.H {
			v = im.Src.Pix[4*(y*im.Src.W+x)+3]
		}
		if v != map[bool]byte{true: 255}[c.in] {
			t.Errorf("%s: mask at %g,%g is %d", c.id, c.x, c.y, v)
		}
	}
}

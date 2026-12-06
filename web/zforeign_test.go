package web

import (
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A <foreignObject>'s HTML is laid out as the page's: at its x, y in its
// <svg> (as the view box and transforms take it), its width wide; the
// <switch> it's in shows it, not its fallback; it's hit as the page's
// content is.
func TestForeignObject(t *testing.T) {
	z := laidOut(t, `<!doctype html><style>body { margin: 0 } svg { display: block }</style>
<svg width="400" height="200">
 <g transform="translate(100 50)">
  <switch>
   <foreignObject x="10" y="20" width="150" height="60" requiredExtensions="http://www.w3.org/1999/xhtml">
    <div xmlns="http://www.w3.org/1999/xhtml" id="d" style="height: 20px">Hello <a id="a" href="b.html">there</a></div>
   </foreignObject>
   <text id="fallback" x="0" y="0">fallback</text>
  </switch>
  <foreignObject x="0" y="100" width="50" height="10"><p id="cut" style="margin: 0; height: 40px">cut</p></foreignObject>
 </g>
</svg>
<svg width="400" height="200" viewBox="0 0 200 100"><foreignObject x="10" y="10" width="100" height="40"><div id="big" style="height: 10px">2x</div></foreignObject></svg>`)
	p := z.page.Places()
	d, ok := p[z.cur.dom.ByID("d")]
	if !ok {
		t.Fatal("the foreignObject's div isn't laid out")
	}
	if d.X != 110 || d.Y != 70 || d.W != 150 || d.H != 20 {
		t.Errorf("div at %v,%v %v×%v, want 110,70 150×20", d.X, d.Y, d.W, d.H)
	}
	// Hit: hovering its link.
	x, y := centre(t, z, "a")
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	if z.cur.dom.ByID("a").State&dom.Hover == 0 {
		t.Error("its link isn't hovered")
	}
	// Scaled 2×: by a transform, at 20, 220 (the second <svg>'s at 200).
	b, ok := p[z.cur.dom.ByID("big")]
	if !ok || b.X != 20 || b.Y != 220 || b.W != 100 {
		t.Errorf("scaled div at %+v, want 20,220 100 wide (2x by a transform)", b)
	}
	// What's drawn: the SVG's markup has the foreignObject, but its picture
	// draws neither it nor the switch's fallback (checked in the svg
	// package); its content's text is painted.
	z.mu.Lock()
	n := 0
	for k := range z.images {
		if isDataSVG(k) {
			n++
		}
	}
	z.mu.Unlock()
	if n == 0 {
		t.Error("no SVG")
	}
	if txt := pageText(z); !strings.Contains(txt, "Hello") || !strings.Contains(txt, "2x") {
		t.Errorf("text painted: %q", txt)
	}
}

// An inline-block's text is the page's once (find, select all).
func TestInlineBlockTextOnce(t *testing.T) {
	z := laidOut(t, `<p>a <span style="display:inline-block">b</span> c</p>`)
	if got := pageText(z); strings.Count(got, "b") != 1 {
		t.Errorf("page text %q", got)
	}
}

// A foreignObject's content mixing inline and block boxes (anonymous
// blocks wrap the inline ones), in an inline <svg>: all laid out, once.
func TestForeignObjectMixed(t *testing.T) {
	z := laidOut(t, `<!doctype html><p>x <svg width="300" height="100"><foreignObject width="300" height="100"><div>In a <i>box</i><ul><li>one</li></ul></div></foreignObject></svg></p>`)
	got := pageText(z)
	for _, want := range []string{"In a box", "one"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("%q in %q, want once", want, got)
		}
	}
}

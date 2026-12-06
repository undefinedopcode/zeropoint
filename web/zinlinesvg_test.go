package web

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// hoverChart is a chart's SVG, hovered over at point at (or not, -1).
func hoverChart(at int) string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" width="300" height="200">`)
	var d strings.Builder
	for i := range 100 {
		fmt.Fprintf(&d, "%s%d,%.1f", map[bool]string{true: "M", false: "L"}[i == 0], 3*i, 100+60*math.Sin(float64(i)/7))
	}
	fmt.Fprintf(&b, `<path d="%sL297,200L0,200Z" fill="#36c" fill-opacity="0.5"/><path d="%s" fill="none" stroke="#9cf" stroke-width="2"/>`, d.String(), d.String())
	if at >= 0 {
		fmt.Fprintf(&b, `<line x1="%d" x2="%d" y1="0" y2="200" stroke="#888"/><circle cx="%d" cy="%.1f" r="4" fill="#fff"/>`, 3*at, 3*at, 3*at, 100+60*math.Sin(float64(at)/7))
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// An <svg> the page changes (its data: URL each time another) is drawn in
// the frame it's first asked for in, the same as drawn whole, and in
// parts where it changed a little; the versions done with are forgotten.
func TestInlineSVGChanges(t *testing.T) {
	z := NewZero(ZeroOptions{})
	const w, h = 300, 200
	urlOf := func(src string) string {
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(src))
	}
	var first string
	for frame, at := range []int{-1, 10, 11, 40, 41, -1, 70} {
		z.mu.Lock()
		z.frames0++
		z.mu.Unlock()
		src := hoverChart(at)
		u := urlOf(src)
		if frame == 0 {
			first = u
		}
		if nw, nh, ok := (zeroPaint{z}).Natural(u); !ok || nw != w || nh != h {
			t.Fatalf("hover %d: size %v×%v %v", at, nw, nh, ok)
		}
		d := z.painted(u, w, h)
		if d == nil {
			t.Fatalf("hover %d: not drawn when first asked for", at)
		}
		doc, err := svg.Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		want := doc.Render(w, h)
		_, _, got := d.Pixels()
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("hover %d: pixel %d: %d, drawn whole %d", at, i/4, got[i], want[i])
			}
		}
	}
	if z.svgParts < 4 {
		t.Errorf("%d of 7 versions drawn in parts", z.svgParts)
	}
	for range 5 { // frames go by, and another version comes
		z.mu.Lock()
		z.frames0++
		z.mu.Unlock()
	}
	z.painted(urlOf(hoverChart(80)), w, h)
	z.mu.Lock()
	n, firstKept := 0, z.images[first] != nil
	for u := range z.images {
		if isDataSVG(u) {
			n++
		}
	}
	z.mu.Unlock()
	if n != 1 || firstKept {
		t.Errorf("%d versions kept (the first: %v), want only the last", n, firstKept)
	}
}

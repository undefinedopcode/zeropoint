package web

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"math"
	"net/http"
	"strings"
	"testing"

	"bytes"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
	"image"
	pngenc "image/png"
	"time"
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
		return layout.DrawnSVG + base64.StdEncoding.EncodeToString([]byte(src))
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

// An <svg>'s text takes its font from the page's style sheets and its
// attributes (and text-anchor from either), and is drawn.
func TestInlineSVGText(t *testing.T) {
	z := laidOut(t, `<style>body { font-family: sans-serif } .tick { font-size: 12px; text-anchor: end; letter-spacing: 1px }</style>
<svg width="200" height="60"><text class="tick" x="100" y="20">1,000</text><text x="10" y="50" font-size="20" font-weight="bold">Big<tspan font-style="italic">ger</tspan></text></svg>`)
	z.mu.Lock()
	var u string
	for k := range z.images {
		if isDataSVG(k) {
			u = k
		}
	}
	z.mu.Unlock()
	if u == "" {
		t.Fatal("no SVG")
	}
	data, err := dataURL(u)
	if err != nil {
		t.Fatal(err)
	}
	markup := string(data)
	for _, want := range []string{"font-size:12px;", "text-anchor:end", "font-size:20px;font-weight:700", "font-style:italic", "letter-spacing:1px", `font-family:&quot;sans-serif&quot;`} {
		if !strings.Contains(markup, want) {
			t.Errorf("no %q in %s", want, markup)
		}
	}
	d := z.painted(u, 200, 60)
	if d == nil {
		t.Fatal("not drawn")
	}
	_, _, pix := d.Pixels()
	// The tick's label ends at its x (anchored at its end), the other's
	// two runs are drawn from 10.
	ink := func(x0, x1, y0, y1 int) bool {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if pix[4*(y*200+x)+3] > 127 {
					return true
				}
			}
		}
		return false
	}
	if !ink(70, 100, 8, 22) || ink(101, 200, 0, 30) {
		t.Error("the tick's label isn't anchored at its end")
	}
	if !ink(10, 40, 30, 52) || !ink(50, 90, 30, 52) {
		t.Error("the bold text and its italic tspan aren't drawn")
	}
}

// An <svg>'s <image> is fetched (relative to the page) and drawn once
// it's here, the SVG drawn without it until then; markers set by the
// page's CSS are drawn.
func TestInlineSVGImageAndMarkers(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range img.Pix {
		img.Pix[i] = 255
		if i%4 == 0 || i%4 == 2 {
			img.Pix[i] = 0 // green
		}
	}
	var png bytes.Buffer
	if err := pngenc.Encode(&png, img); err != nil {
		t.Fatal(err)
	}
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"file:///d/a.html": `<style>.l { marker-end: url(#m) }</style>
<svg width="100" height="60"><defs><marker id="m" refX="5" refY="5" markerWidth="10" markerHeight="10" markerUnits="userSpaceOnUse"><rect width="10" height="10" fill="red"/></marker></defs>
<line class="l" x1="5" y1="30" x2="30" y2="30"/><image href="img/p.png" x="60" y="10" width="40" height="40"/></svg>`,
		"file:///d/img/p.png": png.String(),
	})})
	z.Load("file:///d/a.html")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.layoutIn(testText, 800, 600)
	z.mu.Lock()
	var u string
	for k := range z.images {
		if isDataSVG(k) {
			u = k
		}
	}
	z.mu.Unlock()
	at := func(x, y int) [4]byte {
		d := z.painted(u, 100, 60)
		if d == nil {
			t.Fatal("not drawn")
		}
		_, _, pix := d.Pixels()
		i := 4 * (y*100 + x)
		return [4]byte{pix[i], pix[i+1], pix[i+2], pix[i+3]}
	}
	if p := at(30, 30); p != [4]byte{255, 0, 0, 255} {
		t.Errorf("marker %v, want red", p)
	}
	at(80, 30) // (asks for the image)
	deadline := time.Now().Add(2 * time.Second)
	for z.ImagesPending() > 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if p := at(80, 30); p != [4]byte{0, 255, 0, 255} {
		t.Errorf("image %v, want green", p)
	}
}

// An <svg> uses what's in another <svg> of the page: a sprite's symbols
// (which take their colors from where they're used), displayed or not;
// and gradients, if theirs is displayed, as in Chrome.
func TestInlineSVGSprite(t *testing.T) {
	z := laidOut(t, `<style>.k { fill: #c800c8 }</style>
<svg width=60 height=40><use xlink:href="#s"></use></svg><svg width=61 height=40 style="color: #ffa500"><use href="#cc"></use></svg>
<svg width=62 height=40 fill="#008080"><use href="#in"></use></svg><svg width=63 height=40><use href="#kk"></use></svg>
<svg width=64 height=40><rect width=64 height=40 fill="url(#shown)"/></svg><svg width=65 height=40><rect width=65 height=40 fill="url(#hid)"/></svg>
<svg width=66 height=40><use href="#none"></use></svg>
<svg style="display: none"><symbol id=s viewBox="0 0 160 44" fill=none><g><path d="M0 0H160V44H0z" fill="#008000"/></g></symbol>
<symbol id=cc viewBox="0 0 10 10"><rect width=10 height=10 fill=currentColor /></symbol><symbol id=in viewBox="0 0 10 10"><rect width=10 height=10 /></symbol>
<symbol id=kk viewBox="0 0 10 10"><rect class=k width=10 height=10 /></symbol><linearGradient id=hid><stop stop-color=red /></linearGradient></svg>
<svg width=0 height=0><linearGradient id=shown><stop stop-color="#0000ff"/></linearGradient></svg>`)
	want := map[int]string{60: "008000ff", 61: "ffa500ff", 62: "008080ff", 63: "c800c8ff", 64: "0000ffff", 65: "00000000", 66: "00000000"}
	z.mu.Lock()
	urls := map[string]int{}
	for k, im := range z.images {
		if isDataSVG(k) && want[im.w] != "" {
			urls[k] = im.w
		}
	}
	z.mu.Unlock()
	if len(urls) != len(want) {
		t.Errorf("%d drawn, want %d", len(urls), len(want))
	}
	for u, w := range urls {
		d := z.painted(u, w, 40)
		if d == nil {
			t.Errorf("%d: not drawn", w)
			continue
		}
		_, _, pix := d.Pixels()
		o := 4 * (20*w + w/2)
		if got := hex.EncodeToString(pix[o : o+4]); got != want[w] {
			t.Errorf("%d: got %s, want %s", w, got, want[w])
		}
	}
}

// A <use> of another file's: its page is told once it's here (load, though
// it hasn't what's asked for), and may only use its own origin's.
func TestUseOtherFile(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><script>var got = [];</script>
<svg><use href="i.svg#a" onload="got.push('a')" onerror="got.push('no a')"/></svg>
<svg><use href="i.svg#none" onload="got.push('none')"/></svg>
<svg><use href="https://o.com/i.svg#a" onload="got.push('other')" onerror="got.push('no other')"/></svg>
<svg><use href="#here" onload="got.push('here')"/></svg><svg><use id=u onload="got.push('later')"/></svg>`,
		"https://e.com/i.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="5" height="5"><rect id="a" width="5" height="5"/></svg>`,
		"https://o.com/i.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="5" height="5"><rect id="a" width="5" height="5"/></svg>`,
	}, heads: map[string]http.Header{"https://e.com/i.svg": {"Content-Type": {"image/svg+xml"}}, "https://o.com/i.svg": {"Content-Type": {"image/svg+xml"}}}}, "https://e.com/")
	till(t, z, `document.readyState == "complete" ? "x" : ""`)
	z.EvalScript(`u.setAttribute("href", "i.svg#a")`)
	till(t, z, `got.includes("later") ? "x" : ""`)
	if got := eval(t, z, "got.sort().join()"); got != "a,later,no other,none" {
		t.Errorf("told %s", got)
	}
}

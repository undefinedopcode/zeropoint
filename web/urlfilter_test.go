package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// layout finds filters in the page's documents through what it paints with.
var _ layout.PaintDocs = zeroPaint{}
var _ layout.PaintMotion = zeroPaint{}

// A filtered inline box holds what's positioned in it, fixed too, and does
// or doesn't as it's restyled; a style sheet's filter is found from where
// the sheet is. As Chrome 159 has them.
func TestFilterBoxes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><link rel=stylesheet href="/css/a.css"><style>body{margin:20px}b{position:fixed;left:0;top:0}</style>
<div>one <span id=s style="filter:blur(0)">two<b id=b>x</b></span></div><p id=p>`,
		"https://e.com/css/a.css": `p{filter:url(f.svg#g) blur(2px);clip-path:url("#here")}`,
	}, heads: map[string]http.Header{"https://e.com/css/a.css": {"Content-Type": {"text/css"}}}}, "https://e.com/")
	at := func() string { return eval(t, z, "String(b.getBoundingClientRect().x > 20)") }
	if at() != "true" {
		t.Error("a filtered inline box doesn't hold what's fixed in it")
	}
	eval(t, z, "s.style.filter = ''; s.style.perspective = '10px'")
	if at() != "false" {
		t.Error("restyled without a filter, it holds it still")
	}
	eval(t, z, "s.style.willChange = 'filter'")
	if at() != "true" {
		t.Error("will-change: filter doesn't hold it")
	}
	if got := eval(t, z, "getComputedStyle(p).filter + getComputedStyle(p).clipPath"); !strings.Contains(got, "https://e.com/css/f.svg#g") || !strings.Contains(got, `"#here"`) {
		t.Errorf("a sheet's filter: %s", got)
	}
}

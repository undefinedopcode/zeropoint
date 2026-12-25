package web

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Malformed pages: whatever comes, the engine styles, lays out, hit-tests
// and animates it without panicking (or taking too long).

var fuzzPieces = []string{"<div", "<p>", "</p>", "<table><tr><td>", "<li>", "<ul>", "{", "}", "@media (", "display:flex",
	"grid-template-columns: repeat(auto-fill, minmax(10px, 1fr))", "margin: -5px auto", "width: 1e40px", "calc(",
	"var(--x)", "--x: var(--x);", "content: '\\", "::before", "<style>", "</style>", "colspan=0", "rowspan=999",
	"text", "<br>", "<pre>", "\t\n", "<img src=x alt=y>", "<input type=radio>", "<select><option>", "<a href=:>",
	"display:table-cell", "float:left", "float:right", "clear:both", "<form method=post>", "<textarea rows=99>",
	"<button>", "<input type=submit>", "<select><option selected>", "max-width: 50%", "<svg>", "position:fixed",
	"<!doctype html>",
	// Later features.
	"display:grid", "grid-template-areas: 'a b' 'c'", "grid-area: a", "grid-column: 1 / -1", "grid-row: span 99999",
	"flex: 1 1 0%", "flex-direction: column-reverse", "flex-wrap: wrap", "gap: 1e9px", "aspect-ratio: 0 / 0",
	"aspect-ratio: 16/9", "position:sticky; top: -1px", "position:absolute; inset: 0", "z-index: 2147483647",
	"transform: rotate(1turn) scale(0)", "filter: blur(1e6px)", "opacity: NaN", "overflow: auto", "columns: 3",
	"writing-mode: vertical-rl", "direction: rtl", "text-overflow: ellipsis", "white-space: nowrap",
	"transition: all 1s", "transition: width 0s 1e9s", "animation: k 1s infinite alternate", "animation: k 0s infinite",
	"@keyframes k { from { width: 0 } 50% { color: red } to { transform: scale(2) } }", "@keyframes k {",
	"@font-face { font-family: F; src: url(data:font/woff2;base64,d09GMgABAAAAAA) format('woff2') }",
	"@font-face { font-family: F; src: url(x.woff2); unicode-range: U+0-10FFFF, U+?????, U+FFFFFFFF }",
	"font-family: F", ":has(> p)", ":is(:where(", "a:not(:has(", "@container (width > 1px) {", "container-type: inline-size",
	"@supports (display:grid) {", "@layer a, b;", "@layer {", "&:hover", "& > p {", "<details open><summary>",
	"<dialog open>", "<video>", "<math>", "<template>", "<noscript>", "<object>", "<iframe src=x>", "<ol start=-5>",
	"list-style: decimal-leading-zero", "counter-increment: c 2147483647", "content: counter(c) attr(x)",
	"line-clamp: 2", "-webkit-line-clamp: 0", "object-fit: cover", "margin-inline: auto", "padding-block: 1em",
	"min-height: 100vh", "height: -1px", "width: max-content", "width: fit-content(1e9px)", "clip-path: inset(50%)",
}

func fuzzDoc(r *rand.Rand) string {
	var sb strings.Builder
	for range r.IntN(80) {
		p := fuzzPieces[r.IntN(len(fuzzPieces))]
		if strings.Contains(p, ":") && !strings.HasPrefix(p, "<") && !strings.HasPrefix(p, "@") && !strings.Contains(p, "{") {
			p = `<div style="` + p + `">x`
		}
		sb.WriteString(p)
	}
	return sb.String()
}

// exercise loads src and does what a view does with it.
func exercise(t testing.TB, src string) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{"file:///d/a.html": src})})
	defer z.Close()
	z.Load("file:///d/a.html")
	if !z.WaitLoaded(20 * time.Second) {
		t.Fatalf("not loaded: %q", src)
	}
	t0 := time.Unix(1000, 0)
	for i, w := range []float32{1, 7, 320, 1200} {
		z.frameNow = t0.Add(time.Duration(i) * 300 * time.Millisecond)
		z.layoutIn(testText, w, 600)
		if z.page == nil {
			continue
		}
		for _, p := range [][2]float32{{0, 0}, {w / 2, 10}, {w - 1, 599}} {
			z.page.HitTest(p[0], p[1])
		}
		// A restyle: the first element in the body, hovered.
		if b := z.cur.dom.Body(); b != nil && b.FirstChild != nil && b.FirstChild.Type == dom.ElementNode {
			b.FirstChild.SetAttr("class", "x")
		}
	}
}

func TestWebNeverPanics(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	n := 300
	if testing.Short() {
		n = 50
	}
	for i := range n {
		src := fuzzDoc(r)
		t0 := time.Now()
		exercise(t, src)
		if os.Getenv("ZP_FUZZ_LOG") != "" {
			fmt.Fprintf(os.Stderr, "doc %d: %v\n", i, time.Since(t0))
		}
		if d := time.Since(t0); d > 5*time.Second {
			t.Errorf("doc %d took %v: %q", i, d, src)
		}
	}
}

// Deep, wide and big: limits keep them in bounds.
func TestWebLimits(t *testing.T) {
	cases := map[string]string{
		"deep divs":   strings.Repeat("<div>", 100000) + "deep",
		"deep spans":  strings.Repeat("<span>", 100000) + "deep",
		"deep tables": strings.Repeat("<table><tr><td>", 20000) + "deep",
		"deep lists":  strings.Repeat("<ul><li>", 40000) + "deep",
		"deep css":    "<style>" + strings.Repeat("a{", 200000) + "color:red" + "</style><a>x</a>",
		"deep media":  "<style>" + strings.Repeat("@media all{", 100000) + "a{color:red}</style><a>x</a>",
		"deep is":     "<style>" + strings.Repeat(":is(", 100000) + "a" + strings.Repeat(")", 100000) + "{color:red}</style><a>x</a>",
		"deep calc":   `<div style="width:` + strings.Repeat("calc(", 100000) + "1px" + strings.Repeat(")", 100000) + `">x</div>`,
		"deep var": `<div style="` + func() string {
			var sb strings.Builder
			for i := range 2000 {
				sb.WriteString("--v" + itoa(i) + ": var(--v" + itoa(i+1) + ") var(--v" + itoa(i+1) + ");")
			}
			return sb.String()
		}() + `width: var(--v0)">x</div>`,
		"wide":          strings.Repeat("<p>para</p>", 100000),
		"long word":     strings.Repeat("x", 2_000_000),
		"many classes":  `<div class="` + strings.Repeat("c ", 100000) + `">x</div>`,
		"many attrs":    "<div " + strings.Repeat("a=b ", 50000) + ">x</div>",
		"nested flex":   strings.Repeat(`<div style="display:flex">`, 300) + "x",
		"nested grid":   strings.Repeat(`<div style="display:grid">`, 300) + "x",
		"nested inline": strings.Repeat(`<span style="display:inline-block">`, 300) + "x",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			t0 := time.Now()
			exercise(t, src)
			if d := time.Since(t0); d > 20*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

func FuzzZeroPage(f *testing.F) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 20 {
		f.Add(fuzzDoc(r))
	}
	for _, p := range fuzzPieces {
		f.Add(p)
	}
	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 1<<16 {
			return
		}
		exercise(t, src)
	})
}

// A tree scripts make deeper than pages parse is shown to the limit.
func TestScriptDeepTree(t *testing.T) {
	z := laidOut(t, `<!doctype html><div id=top>top</div>`)
	n := z.cur.dom.ByID("top")
	for range 100000 {
		c := z.cur.dom.NewElement("div")
		n.AppendChild(c)
		n = c
	}
	n.AppendChild(z.cur.dom.NewText("bottom"))
	t0 := time.Now()
	z.relayout()
	if d := time.Since(t0); d > 10*time.Second {
		t.Errorf("took %v", d)
	}
}

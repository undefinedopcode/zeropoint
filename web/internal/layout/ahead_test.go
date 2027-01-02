package layout

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func aheadPage(t *testing.T) *dom.Document {
	var b strings.Builder
	b.WriteString(`<!doctype html><style>body{margin:8px;font:14px sans-serif}.r{display:flex;gap:8px}.g{display:grid;grid-template-columns:1fr 2fr}.c{margin:6px 0}.c:nth-child(9n) p::first-line{color:red}</style>`)
	for i := range 80 {
		fmt.Fprintf(&b, `<div class=c id=c%d><p>Card %d has a line or two of text in it, to be broken</p><div class=r><b>one</b><span>two three</span></div><div class=g><i>a b c</i><img src=i.png></div></div>`, i, i)
	}
	doc, err := dom.ParseString(b.String())
	if err != nil {
		t.Fatal(err)
	}
	st := style.New(css.Env{Width: 600, Height: 500, Scale: 1})
	st.LoadDocument(doc, nil, nil)
	doc.Styles = st
	st.Compute(doc)
	return doc
}

// A long run of blocks is laid out on a few threads, and comes out as it
// does on one.
func TestAhead(t *testing.T) {
	lay := func(threads int, images Images) (*Layout, *Memo, []*Page) {
		defer func(n int) { aheadThreads = n }(aheadThreads)
		aheadThreads = threads
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
		doc, m := aheadPage(t), NewMemo()
		var l *Layout
		var ps []*Page
		for _, w := range []float32{600, 430, 250} {
			l = &Layout{Text: sys, Images: images, Memo: m}
			ps = append(ps, l.Lay(doc, nil, css.Env{Width: float64(w), Height: 500, Scale: 1}, nil, w, 500))
			fresh := (&Layout{Text: sys, Images: images}).Run(BuildWith(doc, nil, css.Env{Width: float64(w), Height: 500, Scale: 1}, nil), w, 500)
			if p := ps[len(ps)-1]; p.Height < 2000 {
				t.Fatalf("the page is %v tall", p.Height)
			}
			if s := Differ(ps[len(ps)-1], fresh, 0.001); s != "" {
				t.Errorf("%d threads, %v wide: %s", threads, w, s)
			}
		}
		return l, m, ps
	}
	images := func(string) (int, int, bool) { return 40, 30, true }
	if l, _, _ := lay(1, images); len(l.crew) != 0 {
		t.Error("one thread had helpers")
	}
	if l, _, _ := lay(4, images); len(l.crew) < 2 {
		t.Errorf("%d helpers", len(l.crew))
	}
}

// What fails on another thread fails on the page's, where it's seen to.
func TestAheadPanics(t *testing.T) {
	defer func() {
		if e := recover(); e != "no such picture" {
			t.Errorf("recovered %v", e)
		}
	}()
	doc := aheadPage(t)
	l := &Layout{Text: sys, Memo: NewMemo(), Images: func(string) (int, int, bool) {
		panic("no such picture")
	}}
	l.Lay(doc, nil, css.Env{Width: 600, Height: 500, Scale: 1}, nil, 600, 500)
	t.Error("laid out")
}

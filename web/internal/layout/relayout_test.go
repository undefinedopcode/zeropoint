package layout

import (
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// resultsPage is a page like a search's: n results of a heading, a line
// of links and badges and a paragraph.
func resultsPage(n int) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><style>
body { margin: 8px; font: 14px/1.5 sans-serif } main { display: flex; gap: 20px } #list { flex: 1 } aside { width: 240px }
.r { padding: 8px 0; border-bottom: 1px solid #ccc } h3 { margin: 0 0 4px; font-size: 18px } .m { color: #666 }
.badge { display: inline-block; padding: 1px 6px; border: 1px solid; border-radius: 4px; font-size: 11px }
</style><main><div id=list>`)
	for i := range n {
		fmt.Fprintf(&b, `<div class=r><h3><a href="#%d">Result number %d of the search</a></h3>
<div class=m><a href="#a%d">example.com</a> › docs › <span class=badge>New</span> page %d</div>
<p id=p%d>Some text about <b>result %d</b>, long enough that it wraps onto a second line in most windows, with an <i>emphasised part</i> and a <a href="#x">link to more</a> of the same kind at its end.</p></div>`, i, i, i, i, i, i)
	}
	b.WriteString(`</div><aside><p>Something at the side, <em>in a few words</em>.</p></aside></main>`)
	return b.String()
}

// One text of a long page changes, and it's laid out again.
func BenchmarkRelayout(b *testing.B) {
	doc, err := dom.ParseString(resultsPage(900))
	if err != nil {
		b.Fatal(err)
	}
	st := style.New(css.Env{Width: 1000, Height: 800, Scale: 1})
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	memo := NewMemo()
	l := func() { (&Layout{Text: sys, Memo: memo}).Lay(doc, nil, css.Env{}, nil, 1000, 800) }
	l()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		doc.ByID("p450").FirstChild.SetData(fmt.Sprint("Changed, ", i%10, " times "))
		st.Compute(doc)
		l()
	}
}

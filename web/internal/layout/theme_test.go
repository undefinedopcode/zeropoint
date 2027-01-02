package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A background given to an element that had none is only painted, unless
// the element's a control: that has the browser's look no longer.
func TestBackgroundGiven(t *testing.T) {
	for _, c := range []struct {
		html    string
		painted bool
	}{{"<div id=x>a</div>", true}, {"<body id=x>a", true}, {"<p>a <b id=x>b</b>", true}, {"<button id=x>b</button>", false},
		{"<input id=x>", false}, {"<progress id=x></progress>", false}, {"<select id=x><option>1</select>", false}} {
		doc, err := dom.ParseString("<!doctype html><style>.on { background: gold; color: red }</style>" + c.html)
		if err != nil {
			t.Fatal(err)
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Compute(doc)
		page := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 500)
		st.Track = true
		doc.ByID("x").SetAttr("class", "on")
		st.Compute(doc)
		if got := page.Restyle(st.Changes); got != c.painted {
			t.Errorf("%s: %v, not %v", c.html, got, c.painted)
		}
	}
}

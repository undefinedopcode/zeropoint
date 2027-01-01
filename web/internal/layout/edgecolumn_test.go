package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What's moved by a transform in a later column says how wide the page is
// from there, not from where it's laid out.
func TestPageWidthFromColumn(t *testing.T) {
	doc, err := dom.ParseString(`<!doctype html><style>body{margin:0} #c{columns:2;column-gap:0} .x{transform:translate(50px,0)}</style>
<div id=c><div style="height:50px"></div><div id=m class=x style="height:50px"></div></div>`)
	if err != nil {
		t.Fatal(err)
	}
	env := css.Env{Width: 600, Height: 500, Scale: 1}
	st := style.New(env)
	st.LoadDocument(doc, nil, nil)
	doc.Styles, st.Track = st, true
	st.Compute(doc)
	st.Changes = nil
	pg := (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 500)
	if pg.Width != 650 {
		t.Fatalf("moved: %v wide", pg.Width)
	}
	doc.ByID("m").SetAttr("style", "height:50px;transform:translate(0,0)")
	st.Compute(doc)
	if !pg.Restyle(st.Changes) || pg.Width != 600 {
		t.Errorf("moved back: %v wide", pg.Width)
	}
}

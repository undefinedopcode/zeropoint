package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Items' markers share a style: one restyled leaves the others' as they are.
func TestRestyledMarkerAlone(t *testing.T) {
	for _, noted := range []bool{true, false} {
		doc, err := dom.ParseString(`<!doctype html><style>.r{color:red}</style><ul><li id=a>1<li id=b>2<li id=c>3</ul><ol><li id=d>1<li id=e>2</ol>`)
		if err != nil {
			t.Fatal(err)
		}
		env := css.Env{Width: 600, Height: 500, Scale: 1}
		st := style.New(env)
		st.LoadDocument(doc, nil, nil)
		doc.Styles = st
		st.Track = true
		st.Compute(doc)
		page := (&Layout{Text: sys}).Run(BuildIn(doc, nil, env), 600, 500)
		if noted { // (the elements' boxes are on them)
			page = (&Layout{Text: sys, Memo: NewMemo()}).Lay(doc, nil, env, nil, 600, 500)
		}
		page.check = true
		st.Changes = nil
		for _, id := range []string{"b", "d"} {
			doc.ByID(id).SetAttr("class", "r")
		}
		st.Compute(doc)
		if !page.Restyle(st.Changes) {
			t.Fatal("a colour changed the layout")
		}
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			n := doc.ByID(id)
			bs := markersOf(page.Root, n)
			if len(bs) != 1 {
				t.Fatalf("#%s has %d markers", id, len(bs))
			}
			for _, b := range append(bs, bs[0].Children...) {
				if red := b.Style.Color.R > 0; red != (id == "b" || id == "d") {
					t.Errorf("#%s's marker (%s): red %v", id, b.Pseudo, red)
				}
			}
		}
	}
}

// markersOf are n's marker's boxes in b.
func markersOf(b *Box, n *dom.Node) (out []*Box) {
	if b.Pseudo == "marker" && b.Node == n {
		return []*Box{b}
	}
	if b.Marker != nil {
		out = markersOf(b.Marker, n)
	}
	for _, c := range b.Children {
		out = append(out, markersOf(c, n)...)
	}
	return out
}

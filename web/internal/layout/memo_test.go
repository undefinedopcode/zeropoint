package layout

import (
	"fmt"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Laid out again with a Memo after a change in a flex or grid item, a
// page is as it is laid out afresh: the measures the change touched are
// measured again (its text, a class deep in it, an attribute layout reads
// without a style, an image's size, a custom property a width is made
// of), and those it didn't are found.
func TestMemoRelayout(t *testing.T) {
	src := page + `<style>.wide { width: 300px } :root { --w: 100px }</style>
<div style="display:flex;width:700px;align-items:flex-start">
 <div id=a style="padding:3%"><p id=at>a few words in an item</p></div>
 <div id=b><div><span id=bs>deep</span></div></div>
 <div id=c><table><tr><td id=td>x</td><td>y</td></tr><tr><td>longer text</td><td>z</td></tr></table></div>
 <div id=d><img id=im src="i.png" style="width:auto"></div>
 <div id=e style="display:grid"><div id=ev style="width:var(--w)">sized by a custom property</div></div>
</div>
<div style="display:grid;grid-template-columns:auto 1fr;width:500px"><div id=g1>left</div><div id=g2>right side, longer</div></div>`
	for _, tc := range []struct {
		name   string
		change func(doc *dom.Document, imgs map[string][2]int)
	}{
		{"nothing", func(*dom.Document, map[string][2]int) {}},
		{"text", func(doc *dom.Document, _ map[string][2]int) {
			doc.ByID("at").FirstChild.SetData("many more words now in this item, enough to wrap it onto lines")
		}},
		{"class deep in an item", func(doc *dom.Document, _ map[string][2]int) { doc.ByID("bs").SetAttr("class", "wide") }},
		{"colspan", func(doc *dom.Document, _ map[string][2]int) { doc.ByID("td").SetAttr("colspan", "2") }},
		{"image size", func(_ *dom.Document, imgs map[string][2]int) { imgs["i.png"] = [2]int{240, 180} }},
		{"custom property on the root", func(doc *dom.Document, _ map[string][2]int) {
			doc.DocumentElement().SetAttr("style", "--w: 260px")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := dom.ParseString(src)
			if err != nil {
				t.Fatal(err)
			}
			imgs := map[string][2]int{"i.png": [2]int{40, 30}}
			images := func(u string) (int, int, bool) { s, ok := imgs[u]; return s[0], s[1], ok }
			st := style.New(css.Env{Width: 800, Height: 600, Scale: 1})
			st.LoadDocument(doc, nil, nil)
			memo := NewMemo()
			layOut := func(m *Memo) *Page {
				st.Compute(doc)
				l := &Layout{Text: sys, Quirks: doc.Quirks, Images: images, Memo: m}
				return l.Run(Build(doc, nil), 800, 600)
			}
			layOut(memo)
			tc.change(doc, imgs)
			memo.hits = 0
			kept := layOut(memo)
			fresh := layOut(nil)
			if memo.hits == 0 {
				t.Error("nothing was found in the memo")
			}
			kr, fr := kept.Rects(), fresh.Rects()
			for n, r := range fr {
				if id := n.Attr("id"); id != "" && fmt.Sprint(kr[n]) != fmt.Sprint(r) {
					t.Errorf("#%s at %v, laid out afresh %v", id, kr[n], r)
				}
			}
		})
	}
}

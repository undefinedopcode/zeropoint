package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

const restylesPage = `<!doctype html><html><head><style>.a { color: blue } .anim { animation-name: spin }</style></head>
<body><div id=w><p class=a>1</p><p class=b>2</p><span x=1>3</span><p class=anim>4</p><i>5</i><em class=c><b>6</b></em></div></body></html>`

// restyled is a new Styler for doc, its sheets changed, as a page's is:
// what old parsed reused, and only what the change reaches marked.
func restyled(t *testing.T, doc *dom.Document, old *Styler) (*Styler, bool) {
	t.Helper()
	st := New(testEnv)
	st.Reuse(old)
	st.LoadDocument(doc, nil, nil)
	ok := st.Restyles(old, doc)
	doc.Styles = st
	return st, ok
}

func addStyle(doc *dom.Document, text string) *dom.Node {
	el := doc.NewElement("style")
	el.AppendChild(doc.NewText(text))
	doc.Head().AppendChild(el)
	return el
}

// marked lists the elements (by their text) marked for restyling.
func marked(doc *dom.Document) string {
	s := ""
	doc.Root.Walk(func(n *dom.Node) bool {
		if n.Type == dom.ElementNode && n.Dirty&dom.StyleDirty != 0 && n.Tag != "head" && n.Parent != nil && n.Parent.Tag != "head" {
			s += n.Tag + n.TextContent() + " "
		}
		return true
	})
	return s
}

func value(t *testing.T, doc *dom.Document, sel, prop string) string {
	t.Helper()
	cs, err := css.ParseSelectorString(sel)
	if err != nil {
		t.Fatal(err)
	}
	n := doc.Root.Find(func(n *dom.Node) bool { return css.MatchesAny(cs, n) })
	v, _ := Value(Of(n).Style, prop)
	return v
}

// A sheet added restyles only the elements its rules can reach (and
// those animated by its keyframes), not the whole document; taken away
// again, the same.
func TestRestylesSheetAdded(t *testing.T) {
	doc, old := styled(t, restylesPage, testEnv)
	doc.Styles = old // (changes restyle what its rules reach, as a page's)
	sheet := addStyle(doc, `.b { color: red } [x] { margin-top: 3px } .c > b { color: green } .zz { color: red }
@keyframes spin { from { opacity: 0 } to { opacity: 1 } }`)
	st, ok := restyled(t, doc, old)
	if !ok {
		t.Fatal("restyled everything")
	}
	if m := marked(doc); m != "p2 span3 p4 b6 " {
		t.Errorf("marked %q", m)
	}
	st.Compute(doc)
	if v := value(t, doc, ".b", "color"); v != "rgb(255, 0, 0)" {
		t.Errorf(".b color %s", v)
	}
	if v := value(t, doc, "[x]", "margin-top"); v != "3px" {
		t.Errorf("[x] margin %s", v)
	}
	if v := value(t, doc, ".c > b", "color"); v != "rgb(0, 128, 0)" {
		t.Errorf(".c > b color %s", v)
	}
	if v := value(t, doc, ".a", "color"); v != "rgb(0, 0, 255)" {
		t.Errorf(".a color %s", v)
	}
	n := doc.Root.Find(func(n *dom.Node) bool { return n.Tag == "i" })
	if Of(n).st != st {
		t.Error("an element not restyled keeps the old Styler")
	}

	sheet.Parent.RemoveChild(sheet)
	st2, ok := restyled(t, doc, st)
	if !ok {
		t.Fatal("restyled everything for a sheet taken away")
	}
	if m := marked(doc); m != "p2 span3 p4 b6 " {
		t.Errorf("marked %q", m)
	}
	st2.Compute(doc)
	if v := value(t, doc, ".b", "color"); v != "rgb(0, 0, 0)" {
		t.Errorf(".b color %s, its rule gone", v)
	}
}

// What can't be told from the sheets restyles everything: no old
// Styler, the same sheets in another order, another viewport.
func TestRestylesFallsBack(t *testing.T) {
	doc, old := styled(t, restylesPage, testEnv)
	doc.Styles = old
	if _, ok := restyled(t, doc, nil); ok {
		t.Error("no old styler")
	}
	a := addStyle(doc, `.b { color: red }`)
	st, _ := restyled(t, doc, old)
	st.Compute(doc)
	b := addStyle(doc, `.b { color: green }`)
	st2, _ := restyled(t, doc, st)
	st2.Compute(doc)
	doc.Head().InsertBefore(b, a) // the same two, swapped
	if _, ok := restyled(t, doc, st2); ok {
		t.Error("sheets reordered")
	}
	moved := New(css.Env{Width: 500, Height: 768, Scale: 1})
	moved.LoadDocument(doc, nil, nil)
	if moved.Restyles(st2, doc) {
		t.Error("another viewport")
	}
}

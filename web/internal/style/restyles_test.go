package style

import (
	"fmt"
	"math/rand"
	"strings"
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
	if _, ok := restyled(t, doc, st2); !ok {
		t.Error("sheets reordered")
	}
	if m := marked(doc); m != "p2 " {
		t.Errorf("sheets reordered: marked %q", m)
	}
	doc.Head().InsertBefore(a, b)
	none := addStyle(doc, " ")
	st3, ok := restyled(t, doc, st2)
	if !ok {
		t.Error("an empty sheet")
	}
	doc.Head().InsertBefore(none, a)
	if _, ok := restyled(t, doc, st3); !ok {
		t.Error("an empty sheet moved")
	}
	moved := New(css.Env{Width: 500, Height: 768, Scale: 1})
	moved.LoadDocument(doc, nil, nil)
	if moved.Restyles(st2, doc) {
		t.Error("another viewport")
	}
}

// A new root font size restyles what's in rem anywhere below, past
// elements whose own font size keeps inherited values from changing
// (YouTube sets html's to 10px once its scripts run).
func TestRootFontSizeRestylesRem(t *testing.T) {
	doc, st := styled(t, `<!doctype html><html><head><style>
html[small] { font-size: 10px } .item { font-size: 16px } .title { font-size: 1.4rem; margin-left: 2rem }
</style></head><body><div class=item><span class=title>t</span></div></body></html>`, testEnv)
	doc.Styles = st
	if v := value(t, doc, ".title", "font-size"); v != "22.4px" {
		t.Fatalf("before: font-size %s, want 22.4px", v)
	}
	doc.DocumentElement().SetAttr("small", "")
	st.Compute(doc)
	if fs, ml := value(t, doc, ".title", "font-size"), value(t, doc, ".title", "margin-left"); fs != "14px" || ml != "20px" {
		t.Errorf("after: font-size %s margin-left %s, want 14px 20px", fs, ml)
	}
}

// A sheet added (a new Styler, the root not restyled) styles what it
// reaches in rem of the root's font size, not the initial 16px.
func TestSheetAddedKeepsRootFontSize(t *testing.T) {
	doc, old := styled(t, `<!doctype html><html style="font-size:10px"><head></head><body><p>x</p></body></html>`, testEnv)
	doc.Styles = old
	addStyle(doc, `p { font-size: 1.4rem }`)
	st, _ := restyled(t, doc, old)
	st.Compute(doc)
	if v := value(t, doc, "p", "font-size"); v != "14px" {
		t.Errorf("font-size %s, want 14px", v)
	}
}

// Sheets come and go, in the document and in shadow trees in it and in
// each other: what's restyled comes to what styling everything does, and
// a shadow tree doesn't have the document restyled.
func TestRestylesShadow(t *testing.T) {
	sheets := []string{
		`.a { color: red } .b b { margin-top: 1px }`, `:host { color: green; font-size: 20px } i { margin-left: 2px }`,
		`::slotted(.a) { margin-right: 3px } .c { padding-top: 1px }`, `::part(p) { margin-bottom: 4px }`,
		`:host(.b) .a { color: blue } * { line-height: 2 }`, `@layer x { .a { color: teal } } .b { font-size: 11px }`,
		`@layer y, x; @layer y { .a { color: navy } }`, `:host > .a, .c > i { color: gray }`, `b { --v: 1px } .c { margin-left: var(--v, 9px) }`,
		`@import url(none.css); .a { padding-left: 2px }`, `slot { color: maroon } .a:first-child { margin-top: 5px }`,
	}
	kept := 0
	for seed := range int64(300) {
		r := rand.New(rand.NewSource(seed))
		var body func(d int) string
		body = func(d int) string {
			var b strings.Builder
			for range 1 + r.Intn(3) {
				tag := []string{"b", "i", "div"}[r.Intn(3)]
				b.WriteString("<" + tag + ` class="` + []string{"a", "b", "c", "a c"}[r.Intn(4)] + `"` + []string{"", " part=p"}[r.Intn(2)] + ">")
				if tag == "div" && d > 0 {
					if r.Intn(2) == 0 {
						b.WriteString("<template shadowrootmode=open>" + body(d-1) + "<slot></slot></template>")
					}
					b.WriteString(body(d - 1))
				}
				b.WriteString("x</" + tag + ">")
			}
			return b.String()
		}
		doc, st := styled(t, "<!doctype html><html><head></head><body>"+body(3)+"</body></html>", testEnv)
		doc.Styles = st
		var added []*dom.Node
		for step := range 6 {
			for range 1 + r.Intn(2) {
				if len(added) > 1 && r.Intn(3) == 0 {
					a, b := added[r.Intn(len(added))], added[r.Intn(len(added))]
					if a != b {
						b.Parent.InsertBefore(a, b) // (from tree to tree, too)
					}
					continue
				}
				if len(added) > 0 && r.Intn(3) == 0 {
					i := r.Intn(len(added))
					added[i].Parent.RemoveChild(added[i])
					added = append(added[:i], added[i+1:]...)
					continue
				}
				el := doc.NewElement("style")
				el.AppendChild(doc.NewText(sheets[r.Intn(len(sheets))]))
				at := doc.Head()
				if rs := doc.Root.ShadowRoots(); len(rs) > 0 && r.Intn(3) > 0 {
					at = rs[r.Intn(len(rs))]
				}
				at.AppendChild(el)
				added = append(added, el)
			}
			var ok bool
			if st, ok = restyled(t, doc, st); ok {
				kept++
			}
			st.Compute(doc)
			got := shadowLooks(doc)
			fresh := New(testEnv)
			fresh.LoadDocument(doc, nil, nil)
			saved := map[*dom.Node]any{}
			doc.Root.WalkShadow(func(n *dom.Node) bool { saved[n] = n.Style; n.Style = nil; return true })
			fresh.Compute(doc)
			want := shadowLooks(doc)
			doc.Root.WalkShadow(func(n *dom.Node) bool {
				if c, _ := saved[n].(*Computed); c != nil {
					n.Style = c
				}
				return true
			})
			if got != want {
				t.Fatalf("seed %d, step %d (told apart: %v):\n%s\nnot\n%s", seed, step, ok, got, want)
			}
		}
	}
	t.Logf("%d of 1800 changes didn't restyle everything", kept)
	if kept < 600 {
		t.Error("too few to have tested it")
	}
}

func shadowLooks(doc *dom.Document) string {
	var b strings.Builder
	doc.Root.WalkShadow(func(n *dom.Node) bool {
		if c := Of(n); c != nil {
			v, _ := c.Custom.Get("--v")
			fmt.Fprintln(&b, n.Tag, n.Classes(), c.Color, c.Font.Size, c.LineHeight, c.Margin, c.Padding, css.Serialize(v))
		}
		return true
	})
	return b.String()
}

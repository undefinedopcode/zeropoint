package style

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

func styledDoc(t *testing.T, src string, set func(st *Styler)) (*Styler, *dom.Document) {
	t.Helper()
	doc, err := dom.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	st := New(css.Env{Width: 800, Height: 600})
	if set != nil {
		set(st)
	}
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	return st, doc
}

const aheadPage = `<!DOCTYPE html><style media="(min-width: 1px)">p { color: red }</style><style>
@property --reg { syntax: "<length>"; inherits: false; initial-value: 3px }
@property --inh { syntax: "<length>"; inherits: true; initial-value: 4px }
* { --a: 1px; --b: var(--a); --none: initial }
.x { --a: 2px; --reg: 5px; --inh: 6px }
.y { --b: initial; --reg: inherit; --inh: unset }
.z { --c: var(--d); --d: var(--c); --e: var(--c, 9px) }
.w { --a: 1px; --reg: 3px; --b: var(--a) }
:is(.x, #i, em) { margin-left: var(--a) } :is(.x, em):is(.x, .y) { margin-top: 7px }
[data-k] { margin-right: 4px } [data-k="v"] { margin-right: 5px } :link { padding-left: 6px }
:where([data-k], .y) b { margin-bottom: 8px } :is(b, [lang]) { margin-bottom: 9px }
@media (min-width: 1px) { p:not(.y) { line-height: 3 } }
</style><body><p class=x id=i>1<em class=x>2<b>3</b></em><p class="x y">4<em data-k=v>5<b lang=en>6</b></em>
<div class=x><div class=y><div class=z><div class=w><a href=#>7</a><svg><linearGradient class=x data-k></linearGradient></svg></div></div></div></div>
<div class=w><div class=w><i data-k>8</i></div></div>`

func looks(doc *dom.Document) (out []string) {
	doc.Root.Walk(func(n *dom.Node) bool {
		if c := Of(n); c != nil {
			vals := map[string]string{}
			c.Custom.Each(func(k string, v []css.Token) { vals[k] = css.Serialize(v) })
			out = append(out, fmt.Sprint(n.Tag, n.Classes(), vals, c.Margin, c.Padding, c.LineHeight, c.Color))
		}
		return true
	})
	return
}

// A page's the same styled with what it's to know kept, or not; and its
// sheets parsed ahead, or not.
func TestKeptTheSame(t *testing.T) {
	_, doc := styledDoc(t, aheadPage, nil)
	want := looks(doc)
	// (nothing kept from one element to the next)
	st := New(css.Env{Width: 800, Height: 600})
	doc.Root.Walk(func(n *dom.Node) bool { n.Style = nil; return true })
	st.LoadDocument(doc, nil, nil)
	st.OnStyle = func(*dom.Node, *Computed, *Computed) {
		st.declMemo, st.customMemo = nil, nil
		clear(st.shared)
	}
	st.Compute(doc)
	if got := looks(doc); !reflect.DeepEqual(got, want) {
		t.Errorf("nothing kept:\n%s\nkept:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	asked := 0
	st, doc = styledDoc(t, aheadPage, func(st *Styler) {
		st.Ahead = func(src string) *Ahead { asked++; return ParseAhead(src) }
	})
	if got := looks(doc); !reflect.DeepEqual(got, want) || asked != 2 {
		t.Errorf("parsed ahead (%d):\n%s\nnot:\n%s", asked, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	n := len(st.prepared)
	for _, sh := range st.parsed {
		for _, r := range sh.Rules {
			st.prepareRule(r)
		}
	}
	if len(st.prepared) != n {
		t.Errorf("%d rules' declarations weren't checked ahead", len(st.prepared)-n)
	}
	t.Log(strings.Join(want, "\n"))
}

// What sets what its parent has shares its parent's properties.
func TestSameCustomsShared(t *testing.T) {
	_, doc := styledDoc(t, `<!DOCTYPE html><style>* { --a: 1px; --b: var(--a) }</style><body><div><p>a`, nil)
	html := Of(doc.DocumentElement())
	doc.Root.Walk(func(n *dom.Node) bool {
		if c := Of(n); c != nil && c.Custom != html.Custom {
			t.Errorf("<%s> has its own", n.Tag)
		}
		return true
	})
}

// A font that comes restyles what goes by its measures, and what inherits
// from that.
func TestFontsCame(t *testing.T) {
	ch := float32(8)
	st, doc := styledDoc(t, `<!DOCTYPE html><style>.c { width: 10ch } .f { font-size: 2ex } p.b::before { content: "x"; margin-left: 1ch }
@property --l { syntax: "<length>"; inherits: true; initial-value: 0px } .r { --l: 1ch }</style>
<body><div class=c><i>1</i></div><div class=f><b>2</b></div><div><p>3<p class=b>4</div><div class=r><u style="width: var(--l)">5</u></div>`,
		func(st *Styler) {
			st.Metrics = func(f *Font) (FontUnits, bool) { return FontUnits{Ch: ch, Ex: ch, Cap: ch, Ic: ch, Normal: ch}, true }
		})
	if st.MetricsUsed {
		t.Error("asked for by no element")
	}
	var got []string
	st.OnStyle = func(n *dom.Node, _, _ *Computed) { got = append(got, n.Tag+strings.Join(n.Classes(), "")) }
	ch = 10
	st.FontsCame(doc)
	st.Compute(doc)
	if want := "divc divf b pb divr u"; strings.Join(got, " ") != want {
		t.Errorf("restyled %v, not %s", got, want)
	}
	doc.Root.Walk(func(n *dom.Node) bool {
		if c := Of(n); c != nil {
			switch {
			case n.HasClass("c") && c.Width.Px != 100, n.Tag == "b" && c.Font.Size != 20,
				n.HasClass("b") && c.Before.Margin[3].Px != 10, n.Tag == "u" && c.Width.Px != 10:
				t.Errorf("<%s>: %v %v", n.Tag, c.Width, c.Font.Size)
			}
		}
		return true
	})
}

// A font size and a registered property that go by each other are both
// unset, a fallback or not, whichever's worked out first.
func TestFontSizeCycle(t *testing.T) {
	for range 30 {
		_, doc := styledDoc(t, `<!DOCTYPE html><style>@property --em { syntax: "<length>"; inherits: false; initial-value: 0px }
@property --ex { syntax: "<length>"; inherits: false; initial-value: 0px }
p { --em: 2em; --ex: 2ex; --o: 1px; --q: var(--em); font-size: var(--em, 42px) }</style><p>a`, nil)
		p := Of(doc.Root.Find(func(n *dom.Node) bool { return n.Tag == "p" }))
		if v, _ := p.Custom.Get("--em"); p.Font.Size != 16 || css.Serialize(v) != "0px" {
			t.Fatalf("font size %v, --em %s", p.Font.Size, css.Serialize(v))
		}
	}
}

// Names with capitals (XML's, SVG's) and attributes in any namespace.
func TestSelectorNames(t *testing.T) {
	doc, err := dom.ParseXMLText(strings.NewReader(`<x xmlns="urn:x" xmlns:n="urn:x"><testA id="1" at="a" n:at="b"/><testA id="2" at="b"/><testA id="3" n:at="a"/></x>`), "text/xml")
	if err != nil {
		t.Fatal(err)
	}
	for sel, want := range map[string]string{`testA`: "123", `[at]`: "12", `[*|at]`: "123", `[*|at="a"]`: "13", `testA:not([*|at="a"])`: "2", `[*|at="b"]`: "12"} {
		st := New(css.Env{Width: 800, Height: 600})
		st.AddSheet(st.ParseSheet(sel+" { margin-left: 5px }"), Author, nil, "")
		doc.Root.Walk(func(n *dom.Node) bool { n.Style = nil; return true })
		st.Compute(doc)
		got := ""
		doc.Root.Walk(func(n *dom.Node) bool {
			if c := Of(n); c != nil && c.Margin[3].Px == 5 {
				got += n.Attr("id")
			}
			return true
		})
		if got != want {
			t.Errorf("%s: %q, not %q", sel, got, want)
		}
	}
}

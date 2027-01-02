package style

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

const invPage = `<!doctype html><style>
.a .x { color: rgb(1, 0, 0) }
.b > .y { color: rgb(2, 0, 0) }
.c + .z { color: rgb(3, 0, 0) }
.d ~ .w { color: rgb(4, 0, 0) }
li:first-child { font-weight: 700 }
li:last-child { background-color: rgb(5, 0, 0) }
.p:has(.q) { color: rgb(6, 0, 0) }
.r:has(.q) .rr { color: rgb(16, 0, 0) }
.e:empty { display: none }
[data-on] span { color: rgb(7, 0, 0) }
.sub { color: rgb(8, 0, 0) }
:disabled { color: rgb(9, 0, 0) }
div:nth-child(2 of .k) { color: rgb(10, 0, 0) }
:is(.m .n) { color: rgb(11, 0, 0) }
.h:has(+ .hh) { color: rgb(12, 0, 0) }
</style><body id=body>
<div id=outer><span id=x1 class=x>x</span><p id=s1>s</p></div>
<div id=other><span id=x2 class=x>x</span></div>
<div id=bp><span id=y1 class=y>y</span><i id=yi><b id=y2 class=y>y</b></i></div>
<div id=sibs><b id=c1>c</b><b id=z1 class=z>z</b><b id=w1 class=w>w</b><b id=w2 class=w>w</b></div>
<ul id=list><li id=l1>1</li><li id=l2>2</li><li id=l3>3</li></ul>
<div id=p class=p><div id=r class=r><span id=deep>d</span><em id=rr class=rr>rr</em></div></div>
<div id=e class=e></div>
<div id=d><span id=d1>s</span><b id=d2><span id=d3>s</span></b></div>
<fieldset id=fs><input id=in1><input id=in2></fieldset>
<section id=ks><div id=k1 class=k>1</div><div id=k2>2</div><div id=k3 class=k>3</div></section>
<div id=m><b id=n class=n>n</b></div>
<div id=hs><b id=h1 class=h>h</b><b id=h2>2</b></div>
<div id=p2 class=p><span id=q0 class=q>q</span></div>
<p id=t>text</p>
<p id=far>far away</p>
</body>`

// TestReachIndex makes one change at a time to a styled page: what's
// restyled must be within what the change can reach (and the unrelated
// stays alone), and every element must end up as a fresh styling of the
// changed page has it.
func TestReachIndex(t *testing.T) {
	cases := []struct {
		name   string
		change func(d *dom.Document)
		// may are the ids that may be restyled (beyond the changed one's
		// ancestors, which the walk passes through but doesn't restyle);
		// must those that must be.
		may, must string
	}{
		{"class only its own rules read", func(d *dom.Document) { d.ByID("s1").SetAttr("class", "sub") }, "s1", "s1"},
		{"class nothing reads", func(d *dom.Document) { d.ByID("far").SetAttr("class", "nothing") }, "far", "far"},
		{"class a descendant rule reads", func(d *dom.Document) { d.ByID("other").SetAttr("class", "a") }, "other x2", "other x2"},
		{"class on a container restyles only what it styles", func(d *dom.Document) { d.ByID("outer").SetAttr("class", "a") }, "outer x1", "x1"},
		{"class on a container styling nothing in it", func(d *dom.Document) { d.ByID("bp").SetAttr("class", "a") }, "bp", "bp"},
		{"class a child rule reads", func(d *dom.Document) { d.ByID("bp").SetAttr("class", "b") }, "bp y1 yi y2", "y1"},
		{"class + reads", func(d *dom.Document) { d.ByID("c1").SetAttr("class", "c") }, "c1 z1 w1 w2", "c1 z1"},
		{"class ~ reads", func(d *dom.Document) { d.ByID("c1").SetAttr("class", "d") }, "c1 z1 w1 w2", "w1 w2"},
		{"attribute a descendant rule reads", func(d *dom.Document) { d.ByID("d").SetAttr("data-on", "") }, "d d1 d3", "d1 d3"},
		{"attribute nothing reads", func(d *dom.Document) { d.ByID("d").SetAttr("data-off", "") }, "d", "d"},
		{"disabled fieldset", func(d *dom.Document) { d.ByID("fs").SetAttr("disabled", "") }, "fs in1 in2", "in1 in2"},
		{"class in :has()", func(d *dom.Document) { d.ByID("deep").SetAttr("class", "q") }, "deep p r rr", "deep p rr"},
		{"class in :nth-child(of)", func(d *dom.Document) { d.ByID("k2").SetAttr("class", "k") }, "k1 k2 k3", "k2 k3"},
		{"class in :is() ancestor", func(d *dom.Document) { d.ByID("m").SetAttr("class", "m") }, "m n", "n"},
		{"append li", func(d *dom.Document) {
			li := d.NewElement("li")
			li.SetAttr("id", "l4")
			d.ByID("list").AppendChild(li)
		}, "list l3 l4", "list l3 l4"},
		{"prepend li", func(d *dom.Document) {
			li := d.NewElement("li")
			li.SetAttr("id", "l0")
			d.ByID("list").InsertBefore(li, d.ByID("l1"))
		}, "list l0 l1", "l0 l1"},
		{"remove li", func(d *dom.Document) { d.ByID("list").RemoveChild(d.ByID("l3")) }, "list l2", "l2"},
		{"insert under :has() anchor", func(d *dom.Document) {
			q := d.NewElement("i")
			q.SetAttr("class", "q")
			q.SetAttr("id", "newq")
			d.ByID("r").AppendChild(q)
		}, "r p rr deep newq", "p rr newq"},
		{"class in :has(+)", func(d *dom.Document) { d.ByID("h2").SetAttr("class", "hh") }, "h1 h2", "h1 h2"},
		{"remove from a :has() anchor", func(d *dom.Document) { d.ByID("p2").RemoveChild(d.ByID("q0")) }, "p2", "p2"},
		{"fill an :empty", func(d *dom.Document) { d.ByID("e").AppendChild(d.NewText("now")) }, "e", "e"},
		{"text", func(d *dom.Document) { d.ByID("t").FirstChild.SetData("new") }, "t", ""},
		{"insert among ~ siblings, matching no ~'s left", func(d *dom.Document) {
			c := d.NewElement("style")
			c.SetAttr("id", "ins")
			d.ByID("sibs").InsertBefore(c, d.ByID("w1"))
		}, "sibs ins", "ins"},
		{"insert between + siblings", func(d *dom.Document) {
			c := d.NewElement("b")
			c.SetAttr("id", "between")
			d.ByID("sibs").InsertBefore(c, d.ByID("z1"))
		}, "sibs between z1 w1 w2", "between z1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc, st := styled(t, invPage, testEnv)
			doc.Styles = st
			restyled := map[string]bool{}
			st.OnStyle = func(n *dom.Node, old, nw *Computed) {
				id := n.ID()
				if id == "" {
					id = "<" + n.Tag + ">"
				}
				restyled[id] = true
			}
			c.change(doc)
			st.Compute(doc)
			allowed := map[string]bool{}
			for _, id := range strings.Fields(c.may) {
				allowed[id] = true
			}
			var extra []string
			for id := range restyled {
				if !allowed[id] {
					extra = append(extra, id)
				}
			}
			sort.Strings(extra)
			if len(extra) > 0 {
				t.Errorf("restyled beyond what it reaches: %v", extra)
			}
			for _, id := range strings.Fields(c.must) {
				if !restyled[id] {
					t.Errorf("%s wasn't restyled", id)
				}
			}
			// The same as styling the changed page afresh.
			fresh, _ := styled(t, "<!doctype html>"+doc.DocumentElement().HTML(true), testEnv)
			doc.Root.Walk(func(n *dom.Node) bool {
				if !n.IsElement() || n.ID() == "" {
					return true
				}
				f := fresh.ByID(n.ID())
				a, b := Of(n), Of(f)
				if a == nil || b == nil {
					t.Errorf("#%s: styled %v, afresh %v", n.ID(), a != nil, b != nil)
					return true
				}
				for _, p := range []string{"display", "color", "background-color", "font-weight"} {
					if x, y := describe(a.Style, p), describe(b.Style, p); x != y {
						t.Errorf("#%s %s: %s, afresh %s", n.ID(), p, x, y)
					}
				}
				return true
			})
		})
	}
}

var placedSeeds = 120

// placedPage has rules that go by where an element is in its parent, by
// what the parent is: a few, picked by seed (of many, one covers for another).
func placedPage(seed uint64) string {
	rng := rand.New(rand.NewPCG(seed, 5))
	var b strings.Builder
	b.WriteString("<!doctype html><style>")
	sels := []string{".a > :first-child", ".b > .c:last-child", "div > p:nth-child(2)", "section > :not(:first-child)", ".a > :is(.b, .c):nth-child(odd)",
		".c > b + .a:last-child", ".a > .b ~ :nth-child(3)", ".b > span ~ p + :first-of-type", ":is(.a > .b, .c):only-child", ":where(.b > :last-child) .a", ".a:not(.b > :first-child)",
		".c > :nth-child(2 of .a)", ".a:has(> :first-child.b)", ".b > :has(.c:last-child)", ".a > .b:first-child > :last-child", "div.b > :nth-last-of-type(2)", ".a > :not(.b > :first-child):nth-child(2)",
		"body > :first-child .c", ".c > :empty:last-child", ".a > :not(:is(.b + :nth-child(2)))", "details > :first-of-type", ".a .b > :only-of-type",
		".a > .b :first-child", ".b > .a :nth-child(2)", ".c > :is(.a :last-child)", ".a > .b:not(.c :first-child)", ".c > :nth-child(2 of .b > .a)",
		".a > :is(.c:first-child .b)", ".b > :not(.a:last-child .c)", ".a > :is(div:first-child .b)", ".a > :nth-child(2 of :is(.b > :first-child, .b:first-child .c))", ".a > :nth-child(1 of div:first-child .b)", ".c > :nth-child(1 of .b:first-child)"}
	for i := range 3 {
		sel := sels[rng.IntN(len(sels))]
		fmt.Fprintf(&b, "%s{%s} ", sel, []string{"color:rgb(%d,0,0)", "margin:%dpx", "padding:%dpx", "width:%dpx"}[i%4])
	}
	p := b.String()
	for i := 1; strings.Contains(p, "%d"); i++ {
		p = strings.Replace(p, "%d", strconv.Itoa(i), 1)
	}
	return p + `</style><div class=a><p class=b>x</p><b class=c>y</b><p class=a></p><section class=b><span>1</span><p class=c>2</p><b>3</b></section></div>` +
		`<div class=b><span class=a><b class=b>1</b></span><p class=c><b></b><i class=a></i></p></div><details><summary>s</summary><p>t</p></details><section class="a c"><p class=b></p><p></p><p></p></section>` +
		`<ul><li class=c><div><p></p><div class=a><i class=b></i><i class=b><u></u></i></div></div><div class=a><b class=b></b></div></li><li><div class=b><div class=c><i class=c></i><i class=b></i></div></div></li></ul>`
}

// TestInvalidationRandom makes random changes to the corpus pages
// (classes, attributes, children added and removed, text) and checks
// that restyling what they reach gives what styling the page afresh
// does.
func TestInvalidationRandom(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/corpus/*.html")
	for i := range placedSeeds {
		files = append(files, "placed "+strconv.Itoa(i))
	}
	classRe := regexp.MustCompile(`\.([a-zA-Z_][\w-]*)`)
	attrs := []string{"hidden", "disabled", "open", "checked", "selected", "data-x", "lang", "dir", "title", "href", "required", "readonly", "placeholder", "type"}
	tags := []string{"div", "span", "li", "p", "b", "a", "input", "section", "em"}
	props := []string{"display", "color", "background-color", "font-size", "font-weight", "font-style",
		"text-decoration", "margin", "padding", "width", "white-space", "position", "float", "content"}
	for _, f := range files {
		if strings.Contains(f, "shadow") {
			continue // (serializing drops declarative shadow roots)
		}
		var src []byte
		var err error
		seed, rounds := uint64(1), 12
		if n, ok := strings.CutPrefix(f, "placed "); ok {
			rounds = 60
			seed, err = strconv.ParseUint(n, 10, 64)
			src = []byte(placedPage(seed))
		} else {
			src, err = os.ReadFile(f)
		}
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(f)
		t.Run(name, func(t *testing.T) {
			rng := rand.New(rand.NewPCG(seed, uint64(len(src))))
			var classes []string
			seen := map[string]bool{}
			for _, m := range classRe.FindAllStringSubmatch(string(src), -1) {
				if !seen[m[1]] {
					seen[m[1]] = true
					classes = append(classes, m[1])
				}
			}
			doc, st := styled(t, string(src), testEnv)
			doc.Styles = st
			elements := func() []*dom.Node {
				var out []*dom.Node
				if b := doc.Body(); b != nil {
					b.Walk(func(n *dom.Node) bool {
						if n.IsElement() {
							out = append(out, n)
						}
						return true
					})
				}
				return out
			}
			pick := func(ns []*dom.Node) *dom.Node { return ns[rng.IntN(len(ns))] }
			for round := 0; round < rounds; round++ {
				var did []string
				for range 4 {
					els := elements()
					if len(els) < 3 {
						break
					}
					e := pick(els)
					switch rng.IntN(6) {
					case 0, 1:
						var cs []string
						for range rng.IntN(3) {
							if len(classes) > 0 {
								cs = append(cs, classes[rng.IntN(len(classes))])
							}
						}
						e.SetAttr("class", strings.Join(cs, " "))
						did = append(did, "class "+strings.Join(cs, " "))
					case 2:
						a := attrs[rng.IntN(len(attrs))]
						if e.HasAttr(a) {
							e.RemoveAttr(a)
							did = append(did, "-"+a)
						} else {
							v := ""
							if a == "lang" {
								v = "fr"
							} else if a == "dir" {
								v = "rtl"
							} else if a == "type" {
								v = "checkbox"
							}
							e.SetAttr(a, v)
							did = append(did, "+"+a)
						}
					case 3:
						n := doc.NewElement(tags[rng.IntN(len(tags))])
						if len(classes) > 0 && rng.IntN(2) == 0 {
							n.SetAttr("class", classes[rng.IntN(len(classes))])
						}
						n.AppendChild(doc.NewText("new"))
						var ref *dom.Node
						if kids := e.FirstChild; kids != nil && rng.IntN(2) == 0 {
							ref = kids
						}
						e.InsertBefore(n, ref)
						did = append(did, "insert "+n.Tag)
					case 4:
						if e != doc.Body() && e.Parent != nil {
							e.Parent.RemoveChild(e)
							did = append(did, "remove "+e.Tag)
						}
					case 5:
						if c := e.FirstChild; c != nil && c.Type == dom.TextNode {
							if c.Data == "" {
								c.SetData("text")
							} else {
								c.SetData("")
							}
							did = append(did, "text")
						}
					}
				}
				st.Compute(doc)
				// What restyling gave, then a fresh styler's, on the same tree.
				var a []*dom.Node
				var got []*Computed
				doc.Root.Walk(func(n *dom.Node) bool {
					if n.IsElement() {
						a = append(a, n)
						got = append(got, Of(n))
					}
					return true
				})
				fresh := New(testEnv)
				fresh.LoadDocument(doc, nil, nil)
				fresh.Compute(doc)
				bad := 0
				for i := range a {
					x, y := got[i], Of(a[i])
					if x == nil || y == nil {
						if (x == nil) != (y == nil) {
							t.Errorf("round %d (%v): <%s> styled %v, afresh %v", round, did, a[i].Tag, x != nil, y != nil)
						}
						continue
					}
					for _, p := range props {
						if u, v := describe(x.Style, p), describe(y.Style, p); u != v && bad < 5 {
							bad++
							t.Errorf("round %d (%v): <%s class=%q> %s: %s, afresh %s", round, did, a[i].Tag, a[i].Attr("class"), p, u, v)
						}
					}
				}
				if bad > 0 {
					return
				}
			}
		})
	}
}

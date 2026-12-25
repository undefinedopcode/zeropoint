package style

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What a blocking script changes while what follows it is out of the tree
// (HoldAfter) restyles that too, once it's back: as styling everything
// does. And what it doesn't reach isn't restyled.
func TestHeldRestyled(t *testing.T) {
	seeds, from := 600, 0
	if s, err := strconv.Atoi(os.Getenv("ZP_HOLD_SEEDS")); err == nil {
		seeds = s
	}
	if s, err := strconv.Atoi(os.Getenv("ZP_HOLD_FROM")); err == nil {
		from = s
	}
	styledAll, holds := 0, 0
	for seed := from; seed < from+seeds; seed++ {
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		pick := func(s ...string) string { return s[r.IntN(len(s))] }
		class := func() string { return pick("a", "b", "c", "a b", "b c", "") }
		simple := func() string {
			return pick(".a", ".b", ".c", "div", "b", "p", "*", "[x]", ".a:first-child", ":last-child", ":nth-child(2n+1)", "p:nth-last-child(2)", ":only-child",
				"b:first-of-type", "div:last-of-type", ":empty", ":focus", ".b:not(.a)", "div:has(.c)", ":has(> .a)", ":has(+ .b)", ":focus-within",
				`[class~="a"]`, `[class~="b"]:not([x])`, `[x="1"]`, `[x^="1"]:first-child`, `[x|="1"]`, `[x="A" i]`, `[x=""]`, `:is([x="1"], .c)`, `:not([x="1"])`, `div:has([x="1"])`, `[class="a b"]`, `[class*=" "]`, `[X]`)
		}
		rules := func() string {
			var b strings.Builder
			for i := range 2 + r.IntN(5) {
				s := simple()
				for range r.IntN(3) {
					s += pick(" ", " > ", " + ", " ~ ") + simple()
				}
				fmt.Fprintf(&b, "%s { %s }\n", s, pick("color: rgb("+strconv.Itoa(i+1)+",0,0)", "margin-top: "+strconv.Itoa(i+1)+"px", "font-size: "+strconv.Itoa(i+10)+"px", "--v: "+strconv.Itoa(i)))
			}
			return b.String()
		}
		var body func(d int) string
		body = func(d int) string {
			var b strings.Builder
			for range r.IntN(4) {
				tag := pick("div", "div", "b", "p")
				fmt.Fprintf(&b, "<%s class='%s'%s>", tag, class(), pick("", "", " x"))
				if tag == "div" && d > 0 {
					if r.IntN(12) == 0 {
						b.WriteString("<template shadowrootmode=open><b class=a>" + "</b><slot></slot></template>")
					}
					b.WriteString(body(d - 1))
				}
				b.WriteString(pick("", "x") + "</" + tag + ">")
			}
			return b.String()
		}
		doc, st := styled(t, "<!doctype html><html><head><style>"+rules()+"</style></head><body>"+body(4)+"<div></div></body></html>", testEnv)
		doc.Styles = st
		pickNode := func() *dom.Node {
			var els []*dom.Node
			doc.Body().Walk(func(n *dom.Node) bool {
				if n.Type == dom.ElementNode {
					els = append(els, n)
				}
				return true
			})
			return els[r.IntN(len(els))]
		}
		var did []string
		// (what's focused loses it before it goes, as pages do)
		blur := func(in *dom.Node) {
			in.WalkShadow(func(x *dom.Node) bool {
				if x.State&dom.Focus != 0 {
					st.SetState(x, dom.Focus, false)
				}
				return true
			})
		}
		compute := func() {
			if doc.Root.Dirty&dom.ChildStyleDirty != 0 {
				st.Compute(doc)
			}
		}
		for step := range 5 {
			at := pickNode()
			blur(doc.Root)
			did = append(did, "hold after "+at.Tag+"."+at.Attr("class"))
			nested := func(func(*dom.Node)) {}
			back := at.HoldAfter()
			for range r.IntN(4) {
				n := pickNode()
				switch r.IntN(13) {
				case 10, 11:
					v := pick("1", "1-2", "a", "", "12", "-")
					did = append(did, n.Tag+"."+n.Attr("class")+" x="+v)
					if v == "-" {
						n.RemoveAttr("x")
					} else {
						n.SetAttr("x", v)
					}
				case 12:
					did = append(did, n.Tag+"."+n.Attr("class")+" spaced")
					n.SetAttr("class", " "+strings.ReplaceAll(n.Attr("class"), " ", "  "))
				case 0, 1, 2:
					c := class()
					did = append(did, n.Tag+"."+n.Attr("class")+" is "+c)
					n.SetAttr("class", c)
				case 3, 4:
					c := doc.NewElement(pick("div", "b", "p"))
					c.SetAttr("class", class())
					did = append(did, "put "+c.Tag+"."+c.Attr("class")+" in "+n.Tag)
					n.InsertBefore(c, []*dom.Node{nil, n.FirstChild}[r.IntN(2)])
				case 5:
					if n != doc.Body() {
						did = append(did, "took "+n.Tag+"."+n.Attr("class"))
						blur(n)
						n.Parent.RemoveChild(n)
					}
				case 6:
					did = append(did, "styled")
					compute()
				case 7:
					did = append(did, "focus "+n.Tag)
					st.SetState(n, dom.Focus, n.State&dom.Focus == 0)
				case 8:
					if r.IntN(3) == 0 {
						did = append(did, "a sheet")
						addStyle(doc, rules())
						st, _ = restyled(t, doc, st)
					} else if m := pickNode(); m != doc.Body() && !n.Contains(m) && !m.Contains(n) {
						did = append(did, "moved "+m.Tag)
						blur(m)
						n.AppendChild(m)
					}
				case 9:
					did = append(did, "held again")
					nested(nil)
					blur(doc.Root)
					nested = pickNode().HoldAfter()
				}
			}
			nested(nil)
			back(nil)
			was := st.Restyled
			compute()
			holds++
			if n := 0; true {
				doc.Root.Walk(func(k *dom.Node) bool { n++; return true })
				if st.Restyled-was > n/2 {
					styledAll++
				}
			}
			got := shadowLooks(doc)
			fresh := New(testEnv)
			fresh.LoadDocument(doc, nil, nil)
			saved := map[*dom.Node]any{}
			doc.Root.WalkShadow(func(n *dom.Node) bool { saved[n] = n.Style; n.Style = nil; return true })
			fresh.Compute(doc)
			want := shadowLooks(doc)
			for n, s := range saved {
				n.Style = s
			}
			if got != want {
				css := ""
				doc.Root.Walk(func(n *dom.Node) bool {
					if n.Tag == "style" {
						css += n.TextContent()
					}
					return true
				})
				t.Fatalf("seed %d, step %d: %s\n%s\n%s\n%s\nnot\n%s", seed, step, strings.Join(did, "; "), css, doc.Body().HTML(true), got, want)
			}
		}
	}
	t.Logf("%d holds, %d restyled most of the page", holds, styledAll)
}

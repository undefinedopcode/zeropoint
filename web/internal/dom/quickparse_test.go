package dom

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
)

// shape writes out all that parsing gives n's subtree.
func shape(b *strings.Builder, n *Node) {
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Parent != n || c.Next != nil && c.Next.Prev != c || c.Next == nil && n.LastChild != c {
			b.WriteString("BADLY LINKED ")
		}
		fmt.Fprintf(b, "(%d %v %s %q %q %d", c.Type, c.Atom, c.Tag, c.Data, c.Attrs, c.Dirty)
		shape(b, c)
		b.WriteString(")")
	}
}

// What quickFragment makes is what the parser does, of random markup that's
// mostly as it should be. ($ZP_QUICK_SEEDS: how many.)
func TestQuickFragment(t *testing.T) {
	seeds := 20000
	if n, err := strconv.Atoi(os.Getenv("ZP_QUICK_SEEDS")); err == nil {
		seeds = n
	}
	var tags []string
	for _, n := range strings.Fields("div div div span span p p b i a a ul ol li li li dl dt dd h1 h2 button label br img input hr section address details summary x-a em code font nav wbr center table table thead tbody tr tr tr td td td th svg svg path path g circle") {
		if _, ok := quickTags[n]; !ok && n != "x-a" && svgTags[n].name == "" {
			t.Fatal(n)
		}
		tags = append(tags, n)
	}
	odd := []string{"tfoot", "caption", "col", "foreignObject", "title", "desc", "animate", "linearGradient", "select", "option", "script", "form", "pre", "textarea", "template", "nobr", "DIV", "body", "html", "image", "title", "object", "marquee", "x-", "1"}
	attrs := []string{` class="a b"`, ` id=x`, ` id="y"`, ` id=x class=c`, ` data-x='1&amp;2'`, ` href="?a=1&b=2&copy=3"`, ` href="?a&copy"`, ` title="&notit; &not; &lt; &#39;&#x41;"`, ` title="a & b &"`, ` checked`, ` checked=""`,
		` value=a/b/`, ` a b  c=d `, "\n\thref='x'\n", ` is=x-a`, ` @click="f()"`, ` :k=v`, ` id=x id=y`, ` A=b`, ` x= y`, ` x ="y"`, ` x="y"z`, ` "`, ` x=<`, ` x=`, ` /`, `/`, ` xmlns="u"`, ` style="a:b;c:d"`, ` viewBox="0 0 1 1"`, ` viewbox=1`, ` xlink:href="#a"`, ` D=1 d=2`, ` xmlns="http://www.w3.org/2000/svg"`, ` xml:lang=x x=1`}
	texts := []string{"a", "x y", " ", "\n  ", "&amp;", "&lt;b&gt;", "&copy", "&copy=1", "&notit;", "&#0;&#128;", "&", "é€", "< b", "a<", "<1", "<!-- c -->", "<!x>", "<?pi x?>", "\x00", "\r\n", "&nbsp;", "]]>", "\xff"}
	ctxs := []string{"div", "div", "p", "li", "ul", "span", "button", "a", "b", "h1", "body", "x-a", "td", "table", "table", "tbody", "tbody", "tr", "tr", "thead", "svg", "th", "select", "pre", "title"}
	quick, cells, icons := 0, 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		pick := func(s []string) string { return s[r.IntN(len(s))] }
		mess := r.IntN(3) == 0 // (much that's odd, or hardly any)
		rare := func(n int) bool { return mess && r.IntN(n) == 0 }
		var b strings.Builder
		var open []string
		for range 1 + r.IntN(25) {
			switch k := r.IntN(10); {
			case k < 4:
				n := pick(tags)
				if len(open) > 0 && r.IntN(4) > 0 { // (mostly where it may be)
					switch open[len(open)-1] {
					case "table":
						n = pick([]string{"tr", "tr", "tbody", "thead", "tfoot"})
					case "tbody", "thead", "tfoot":
						n = "tr"
					case "tr":
						n = pick([]string{"td", "td", "th"})
					case "svg", "g":
						n = pick([]string{"path", "g", "circle", "svg", "use"})
					}
				}
				if rare(12) {
					n = pick(odd)
				}
				b.WriteString("<" + n)
				for range r.IntN(3) {
					if a := r.IntN(len(attrs)); a < 10 || rare(3) {
						b.WriteString(attrs[a])
					}
				}
				if svgTags[n].name != "" && r.IntN(3) > 0 {
					b.WriteString("/>")
					continue
				} else if !rare(40) {
					b.WriteString(">")
				}
				if q := quickTags[n]; q.kind != tagVoid && q.kind != tagRule {
					open = append(open, n)
				}
			case k < 7 && len(open) > 0:
				i := len(open) - 1
				if r.IntN(8) == 0 { // one left out
					i = r.IntN(len(open))
				}
				b.WriteString("</" + open[i] + ">")
				open = open[:i]
			case k == 7 && rare(3):
				b.WriteString("</" + pick(tags) + ">")
			default:
				if i := r.IntN(len(texts)); i < 6 || rare(2) {
					b.WriteString(texts[i])
				}
			}
		}
		ctx := ctxs[seed%len(ctxs)]
		if seed%2 == 1 { // as it's written
			b.Reset()
			nested(&b, r, ctx, 6)
		}
		s := b.String()
		make := func(quickly bool) (string, bool) {
			doctype := "<!doctype html>"
			if seed%7 == 3 {
				doctype = ""
			}
			d, err := ParseString(doctype + "<p id=y>")
			if err != nil {
				t.Fatal(err)
			}
			ctx := d.NewElement(ctx)
			if seed%50 == 49 {
				ctx = nil
			}
			var f *Node
			ok := true
			if quickly {
				if f, ok = d.quickFragment(ctx, s); !ok {
					if d.ids["x"] != nil {
						t.Errorf("seed %d: given up, but ids are noted", seed)
					}
					return "", false
				}
			} else {
				f = d.parseFragment(ctx, s, nil)
			}
			var b strings.Builder
			shape(&b, f)
			return b.String(), true
		}
		got, ok := make(true)
		if !ok {
			continue
		}
		quick++
		if strings.Count(got, " td ")+strings.Count(got, " th ") > 1 {
			cells++
		}
		if strings.Contains(got, " path ") || strings.Contains(got, " circle ") {
			icons++
		}
		if want, _ := make(false); got != want {
			t.Fatalf("seed %d: %q\n in %s is\n%s\nnot\n%s", seed, s, ctx, got, want)
		}
	}
	t.Logf("%d of %d read quickly, %d with cells, %d with icons", quick, seeds, cells, icons)
	if quick < seeds/5 || cells < seeds/40 || icons < seeds/200 {
		t.Error("too few to say")
	}
}

// Attributes stay in the order they're written in, whichever parser reads
// them (x/net's has those of a formatting element by name).
func TestAttributeOrder(t *testing.T) {
	const s = `<a id="x" class="c" b="1">1</a><b z="1" a="2">2</b>`
	d, err := ParseString("<!doctype html><body>" + s)
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Body().HTML(false); got != s {
		t.Errorf("a page's are %s", got)
	}
	for _, more := range []string{"", "<table></table>"} {
		if got := d.ParseFragment(d.NewElement("div"), s+more, nil).HTML(false); got != s+more {
			t.Errorf("a fragment's are %s", got)
		}
	}
	// (and the same ones, in any order, are the same to the parser: no more
	// than three are opened again)
	d, _ = ParseString("<!doctype html><body><p><b a=1 b=2><b b=2 a=1><b a=1 b=2><b b=2 a=1></p>x")
	if got := strings.Count(d.Body().HTML(false), "<b"); got != 4+3 {
		t.Errorf("%d opened", got)
	}
}

// nested writes what may be in an element called in: as it should be, but
// for an end tag left out here and there, or something where it mayn't be.
func nested(b *strings.Builder, r *rand.Rand, in string, depth int) {
	kids := map[string]string{
		"table": "tr tr tbody tbody thead tfoot", "tbody": "tr", "thead": "tr", "tfoot": "tr", "tr": "td td th",
		"ul": "li", "ol": "li", "dl": "dt dd", "svg": "path path g circle svg", "g": "path circle g", "path": "", "circle": "",
	}
	all := "table table table p p ul dl svg div div span p b a button li h2 input hr br i section"
	ks, strict := kids[in]
	if !strict || r.IntN(150) == 0 {
		ks = all
		if r.IntN(20) == 0 {
			ks = "td tr tbody p p"
		}
	}
	if depth == 0 {
		ks = ""
	}
	n := r.IntN(4)
	if strict {
		n = 1 + r.IntN(4)
	}
	for range n {
		names := strings.Fields(ks)
		if len(names) == 0 || r.IntN(4) == 0 {
			if t := []string{" ", "\n ", "x", "&amp;"}[r.IntN(4)]; !strict || t[0] <= ' ' || r.IntN(150) == 0 {
				b.WriteString(t)
			}
			continue
		}
		n := names[r.IntN(len(names))]
		b.WriteString("<" + n)
		if svgTags[n].name != "" {
			b.WriteString([]string{"", ` viewBox="0 0 1 1"`, " D=x viewbox=1", ` xmlns="http://www.w3.org/2000/svg"`}[r.IntN(4)])
		} else {
			b.WriteString([]string{"", "", " class=c", ` id="x" class="a b"`, " colspan=2"}[r.IntN(5)])
		}
		if svgTags[n].name != "" && r.IntN(2) == 0 {
			b.WriteString("/>")
			continue
		}
		b.WriteString(">")
		if k := quickTags[n].kind; k == tagVoid || k == tagRule {
			continue
		}
		nested(b, r, n, depth-1)
		out := 100
		switch n {
		case "li", "dt", "dd", "p", "td", "th", "tr", "tbody", "thead", "tfoot":
			out = 4
		}
		if r.IntN(out) > 0 {
			b.WriteString("</" + n + ">")
		}
	}
}

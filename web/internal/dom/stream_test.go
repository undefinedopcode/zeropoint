package dom

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf16"

	"golang.org/x/net/html"
)

// parseWhole is the parser before it was a stream: golang.org/x/net/html's,
// its tree made ours when it's all there.
func parseWhole(src string) (*Document, error) {
	if low := LowerASCII(src); strings.Contains(low, "<template") && (strings.Contains(low, "<svg") || strings.Contains(low, "<math")) {
		return ParseScripting(strings.NewReader(src), true) // (html's stops at a <template> in those)
	}
	root, err := html.ParseWithOptions(bytes.NewReader(markPIs([]byte(src))), html.ParseOptionEnableScripting(true))
	if err != nil {
		return nil, err
	}
	d := &Document{ids: map[string]*Node{}}
	d.Root = d.convert(root)
	if d.ceAttrs {
		d.Root.parsedRegistries()
		d.ceAttrs = false
	}
	d.declarative(d.Root, nil)
	// (the template of a shadow root was never between two texts)
	d.Root.WalkShadow(func(n *Node) bool {
		var join func(n *Node)
		join = func(n *Node) {
			for c := n.FirstChild; c != nil; c = c.Next {
				for x := c.Next; c.Type == TextNode && x != nil && x.Type == TextNode; x = c.Next {
					c.Data += x.Data
					n.unlink(x)
				}
				if c.content != nil && c.Type == ElementNode {
					c.content.WalkShadow(func(n *Node) bool { join(n); return true })
				}
			}
		}
		join(n)
		return true
	})
	d.Quirks = true
	for n := d.Root.FirstChild; n != nil; n = n.Next {
		if n.Type == DoctypeNode {
			d.Quirks = quirksDoctype(n)
			break
		}
	}
	return d, nil
}

// treeText is all there is to a parsed document.
func treeText(d *Document, marks Dirty) string {
	var sb strings.Builder
	fmt.Fprintln(&sb, "quirks", d.Quirks)
	var dump func(n, parent *Node, in string)
	kids := func(n *Node, in string) {
		var prev *Node
		for c := n.FirstChild; c != nil; c = c.Next {
			if c.Prev != prev || c.Parent != n {
				fmt.Fprintln(&sb, in, "BAD LINKS")
			}
			dump(c, n, in)
			prev = c
		}
		if n.LastChild != prev {
			fmt.Fprintln(&sb, in, "BAD LAST")
		}
	}
	dump = func(n, parent *Node, in string) {
		if n.Type == ProcessingInstructionNode {
			// (it missed some, taking what's after an SVG's <script/> or a
			// <noscript> for text)
			fmt.Fprintf(&sb, "%s%d %q %q %v %q %x\n", in, CommentNode, "", "", []Attr{}, "?"+n.Tag+" "+n.Data+"?", n.Dirty&marks)
			return
		}
		if n.Type == CommentNode && strings.HasPrefix(n.Data, "?") {
			fmt.Fprintf(&sb, "%s%d %q %q %v %q %x\n", in, CommentNode, "", "", []Attr{}, strings.TrimSuffix(n.Data, "?")+"?", n.Dirty&marks)
			return
		}
		if n.Type == CommentNode { // (as with those: markPIs didn't see all of them)
			fmt.Fprintf(&sb, "%s%d %q %x\n", in, n.Type, html.UnescapeString(n.Data), n.Dirty&marks)
			return
		}
		dirty := n.Dirty & marks
		if n.FirstChild == nil && n.shadow == nil {
			dirty &^= ChildStyleDirty | ChildLayoutDirty // (it may have had children)
		}
		fmt.Fprintf(&sb, "%s%d %q %q %v %q %x", in, n.Type, n.Tag, n.Namespace, n.Attrs, n.Data, dirty)
		if n.doc != parent.doc && n.host == nil {
			sb.WriteString(" BAD DOC")
		}
		if n.ce != nil && (n.ce.keep || n.ce.is != "") && n.Tag != "html" && n.Tag != "body" { // (those can get is= late: it means nothing)
			fmt.Fprintf(&sb, " ce %v %v", n.ce.keep, n.ce.is)
		}
		if id := n.Attr("id"); id != "" && n.doc != nil && n.attached() {
			fmt.Fprint(&sb, " first ", d.ByID(id) == n)
		}
		sb.WriteByte('\n')
		if n.shadow != nil {
			sr := *n.shadow.sr
			sr.ver, sr.slots = 0, nil // (found meanwhile)
			fmt.Fprintf(&sb, "%s shadow %+v %v\n", in, sr, n.shadow.KeepsNull())
			kids(n.shadow, in+"  # ")
		}
		if n.content != nil && n.Type == ElementNode {
			kids(n.content, in+"  * ")
		}
		kids(n, in+"  ")
	}
	kids(d.Root, "")
	return sb.String()
}

// badPos is a script whose text isn't where ScriptPos says, if any.
func badPos(d *Document, src string) string {
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(src), "\n")
	bad := ""
	for n, at := range d.ScriptPos {
		line := utf16.Encode([]rune(lines[at[0]-1]))
		rest := string(utf16.Decode(line[at[1]-1:]))
		text, _, _ := strings.Cut(strings.ReplaceAll(n.TextContent(), "\ufffd", "\x00"), "\n")
		if n.Namespace == "" && !strings.HasPrefix(rest, text) {
			bad = fmt.Sprintf("%q isn't at %v: %.40q", text, at, rest)
		}
	}
	return bad
}

// noStyles is styles that go by nothing.
type noStyles struct{ Invalidator }

func (noStyles) AttrChanged(n *Node, name, old, value string) {}
func (noStyles) ChildrenChanged(p, prev, next, c *Node)       {}

// parseLive parses r, all but its first parts put in as for a document
// that has scripts, or styles too.
func parseLive(r io.Reader, first int, styles bool) (*Document, error) {
	d, b := NewBuilder()
	var bad error
	parts := 0
	err := ParseStream(r, true, func(p *Parsed) {
		if parts == first {
			b.Live = true
			if styles {
				d.Styles = noStyles{}
			}
		}
		parts++
		b.Add(p)
	})
	seen := map[string]bool{}
	d.Root.Walk(func(n *Node) bool {
		if id := n.ID(); n.Type == ElementNode && id != "" && !seen[id] {
			seen[id] = true
			if got := d.ByID(id); got != n && bad == nil {
				bad = fmt.Errorf("the element with id %q is another", id)
			}
		}
		if n.Dirty&StyleDirty == 0 || n.Dirty&ChildStyleDirty == 0 && n.FirstElement() != nil {
			bad = fmt.Errorf("%s isn't marked for styling", n.Tag)
		}
		return true
	})
	if err == nil {
		err = bad
	}
	return d, err
}

func sameParse(t *testing.T, name, src string) (ok bool) {
	t.Helper()
	old, err := parseWhole(src)
	if err != nil {
		return true // (too deep for it)
	}
	all := StyleDirty | LayoutDirty | ChildStyleDirty | ChildLayoutDirty
	want := treeText(old, all)
	bare := treeText(old, 0)
	if strings.Contains(want, `\x01pi`) {
		return true // (its marks for instructions, left in text)
	}
	for after := 0; after < 4; after++ {
		d, over, err := parseFed(src, after)
		if err != nil {
			t.Errorf("%s: fed after %d: %v in %q", name, after, err, src)
			return false
		}
		if got := treeText(d, 0); got != bare {
			t.Errorf("%s: fed after %d scripts, in %q:\n got\n%s\nwant\n%s", name, after, src, got, bare)
			return false
		}
		if over {
			break
		}
	}
	for i, r := range []io.Reader{strings.NewReader(src), iotest.OneByteReader(strings.NewReader(src)), strings.NewReader(src), iotest.OneByteReader(strings.NewReader(src))} {
		var d *Document
		var err error
		if i < 2 {
			d, err = ParseScripting(r, true)
		} else {
			d, err = parseLive(r, len(src)%4, i == 2)
		}
		if err != nil {
			t.Errorf("%s: %v in %q", name, err, src)
			return false
		}
		if s := badPos(d, src); s != "" {
			t.Errorf("%s: %s", name, s)
			return false
		}
		want := want
		if i >= 2 { // (parseLive looks at the marks)
			want, all = bare, 0
		}
		if got := treeText(d, all); got != want {
			g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range g {
				if i >= len(w) || g[i] != w[i] {
					t.Errorf("%s: %.300q\nline %d: got  %.300s\n        want %.300s", name, src, i, g[i], w[min(i, len(w)-1)])
					break
				}
			}
			if len(g) < len(w) {
				t.Errorf("%s: shorter", name)
			}
			return false
		}
	}
	return true
}

// The stream makes the tree the parser it's from does. (ZP_PARSE_FILES are
// more files, or directories of them; .dat files are html5lib's.)
func TestStreamSame(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/corpus/*.html")
	for _, f := range filepath.SplitList(os.Getenv("ZP_PARSE_FILES")) {
		filepath.WalkDir(f, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && (strings.HasSuffix(p, ".html") || strings.HasSuffix(p, ".htm") || strings.HasSuffix(p, ".dat")) {
				files = append(files, p)
			}
			return nil
		})
	}
	sort.Strings(files)
	n, bad := 0, 0
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs := []string{string(data)}
		if strings.HasSuffix(f, ".dat") {
			srcs = nil
			for _, s := range strings.Split("\n"+string(data), "\n#data\n")[1:] {
				s, _, _ = strings.Cut("\n"+s, "\n#errors")
				srcs = append(srcs, strings.TrimPrefix(s, "\n"))
			}
		}
		for i, s := range srcs {
			if n++; !sameParse(t, fmt.Sprintf("%s %d", f, i), s) {
				if bad++; bad > 20 {
					t.FailNow()
				}
			}
		}
	}
	t.Log(n, "documents")
}

// The same of markup made up at random, much of it misnested.
// (ZP_PARSE_SEEDS, ZP_PARSE_FROM.)
func TestStreamRandom(t *testing.T) {
	seeds, from := 3000, 0
	if s, err := strconv.Atoi(os.Getenv("ZP_PARSE_SEEDS")); err == nil {
		seeds = s
	}
	if s, err := strconv.Atoi(os.Getenv("ZP_PARSE_FROM")); err == nil {
		from = s
	}
	tags := strings.Fields("a b i p div table tbody tr td th caption col colgroup select option ul li h1 form button nobr font svg math title foreignObject mi annotation-xml desc template template span body html head frameset br img input ruby rt pre textarea style script noscript")
	calm := strings.Fields("div table tbody tr td p select option ul li h1 form button svg math title foreignObject mi desc template span body html head br img input ruby rt pre textarea style script")
	bits := []string{"x", " ", "\n", "\r\n", "\r", "é", "𝒳", "&amp;", "&am", "\x00", "<!--c-->", "<?pi x?>", "<?xml?>", "<!doctype html>", "<![CDATA[x]]>", "</", "<", "<div shadowrootmode=open>",
		"<div><template shadowrootmode=open>", "<p><template shadowrootmode=closed id=s>", "<x-y customelementregistry id=q>", "<script>a</script>", "<script>\nb\r\n</script>", "<svg><script/>", "<svg><script>c</script>"}
	for seed := from; seed < from+seeds; seed++ {
		r := rand.New(rand.NewPCG(uint64(seed), 5))
		var sb strings.Builder
		tags := tags
		if seed%2 == 0 {
			// (with shadow roots, none that are moved about: it gave them
			// to what their templates ended up in)
			tags = calm
		}
		if r.IntN(2) == 0 {
			sb.WriteString("<!doctype html>")
		}
		for range 1 + r.IntN(40) {
			switch k := r.IntN(10); {
			case k < 5:
				fmt.Fprintf(&sb, "<%s", tags[r.IntN(len(tags))])
				if r.IntN(4) == 0 {
					fmt.Fprintf(&sb, " id=i%d is=x", r.IntN(4))
				}
				if r.IntN(12) == 0 {
					sb.WriteByte('/')
				}
				sb.WriteByte('>')
			case k < 8:
				fmt.Fprintf(&sb, "</%s>", tags[r.IntN(len(tags))])
			default:
				if s := bits[r.IntN(len(bits))]; seed%2 == 0 || !strings.Contains(s, "shadowroot") {
					sb.WriteString(s)
				}
			}
		}
		if !sameParse(t, fmt.Sprint("seed ", seed), sb.String()) && t.Failed() {
			return
		}
	}
}

// An element's registry is its parent's when the parser makes it.
func TestStreamRegistries(t *testing.T) {
	d, _ := ParseString(`<div customelementregistry id=a><p id=b><b id=c></b></p></div><p id=d>`)
	for id, want := range map[string]bool{"a": true, "b": true, "c": true, "d": false} {
		if n := d.ByID(id); (n.ce != nil && n.ce.own && n.ce.reg == nil) != want {
			t.Errorf("%s: %+v", id, n.ce)
		}
	}
}

// What's nested deeper than the engine goes is beside what's above it.
func TestStreamDeep(t *testing.T) {
	d, err := ParseString(strings.Repeat("<div>", 6000) + "x" + strings.Repeat("</div>", 6000) + "<p id=p>")
	if err != nil {
		t.Fatal(err)
	}
	deepest, n := 0, 0
	var walk func(x *Node, depth int)
	walk = func(x *Node, depth int) {
		if deepest = max(deepest, depth); x.Tag == "div" {
			n++
		}
		for c := x.FirstChild; c != nil; c = c.Next {
			walk(c, depth+1)
		}
	}
	walk(d.Root, 0)
	if n != 6000 || deepest < 500 || deepest > MaxDepth+2 || d.ByID("p") == nil {
		t.Errorf("%d divs, %d deep", n, deepest)
	}
}

// parseFed parses src as ParseStream does, and after so many scripts' ends
// has a Feeder go on, a byte at a time. over: it hasn't so many.
func parseFed(src string, after int) (d *Document, over bool, err error) {
	d, b := NewBuilder()
	if after > 0 {
		var ps []*Parsed
		if err := ParseStream(strings.NewReader(src), true, func(p *Parsed) { ps = append(ps, p) }); err != nil {
			return nil, false, err
		}
		n := 0
		for _, p := range ps {
			b.Add(p)
			if p.Script != nil {
				if n++; n == after {
					break
				}
			}
		}
		if n < after {
			return d, true, nil
		}
	}
	f := b.Feeder(true)
	if err := f.Skip(src[:b.End]); err != nil {
		return nil, false, err
	}
	rest := ""
	add := func(s string, last bool) bool {
		p, more, e := f.Write(s, false, last)
		err, rest = e, more
		if p != nil {
			b.Add(p)
		}
		return p != nil && p.Script != nil
	}
	for i := b.End; i < len(src) && err == nil; i++ {
		add(src[i:i+1], false)
		if rest != "" {
			return nil, false, fmt.Errorf("%q is left", rest)
		}
	}
	for err == nil && add(rest, true) {
	}
	return d, false, err
}

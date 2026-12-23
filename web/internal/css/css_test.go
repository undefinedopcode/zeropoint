package css

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

func TestTokenize(t *testing.T) {
	cases := []struct {
		in   string
		want string // kinds and values, space separated
	}{
		{"12px", "dim:12px"},
		{"-1.5em", "dim:-1.5em"},
		{"50%", "pct:50"},
		{"+.5", "num:0.5"},
		{"1e3", "num:1000"},
		{"#fff #1a", "hash:fff(id) ws hash:1a"},
		{"url(a b.png)", "badurl"},
		{"url( img/x.png )", "url:img/x.png"},
		{`url("x.png")`, "fn:url str:x.png )"},
		{`"a\"b" 'c'`, `str:a"b ws str:c`},
		{`\31 23`, "ident:123"},
		{"--my-var", "ident:--my-var"},
		{"-webkit-box", "ident:-webkit-box"},
		{"calc(", "fn:calc"},
		{"@media", "at:media"},
		{"a/* x */b", "ident:a ident:b"},
		{"<!-- -->", "cdo ws cdc"},
		{"U+26", "ident:U num:26"},
		{"a>b", "ident:a delim:> ident:b"},
		{"\"unterminated\nx", "badstr ws ident:x"},
	}
	for _, c := range cases {
		var got []string
		for _, tk := range Tokenize(c.in) {
			got = append(got, describe(tk))
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("Tokenize(%q) = %s, want %s", c.in, g, c.want)
		}
	}
}

func describe(t Token) string {
	switch t.Kind {
	case Ident:
		return "ident:" + t.Value
	case Function:
		return "fn:" + t.Value
	case AtKeyword:
		return "at:" + t.Value
	case Hash:
		s := "hash:" + t.Value
		if t.ID {
			s += "(id)"
		}
		return s
	case String:
		return "str:" + t.Value
	case BadString:
		return "badstr"
	case URL:
		return "url:" + t.Value
	case BadURL:
		return "badurl"
	case Delim:
		return "delim:" + t.Value
	case Number:
		return "num:" + fmtNum(t.Num)
	case Percentage:
		return "pct:" + fmtNum(t.Num)
	case Dimension:
		return "dim:" + fmtNum(t.Num) + t.Unit
	case Whitespace:
		return "ws"
	case CDO:
		return "cdo"
	case CDC:
		return "cdc"
	}
	return t.String()
}

func TestParseSheet(t *testing.T) {
	src := `
@charset "utf-8";
@import url("base.css") screen;
@import "layered.css" layer(base);
@layer reset, theme;
h1, h2 { color: red; margin: 0 !important }
p { color : blue ; ; bogus }
@media (min-width: 600px) {
  .wide { display: grid }
  @media (prefers-color-scheme: dark) { .wide { color: white } }
}
@supports (display: grid) and (not (display: nope)) { .s { color: green } }
@supports selector(:has(a)) { .h { color: green } }
@layer theme { a { color: purple } }
.card {
  padding: 4px;
  & > .title { font-weight: bold }
  .body & { color: gray }
  &:hover { color: red }
  @media (max-width: 400px) { padding: 0 }
}
@font-face { font-family: X; src: url(x.woff2) }
@keyframes spin { from { opacity: 0 } 50%, to { opacity: 1 } }
p:unknown-pseudo { color: red }
--not-a-rule: 1;
div { --Mixed-Case: { a } ; width: 10px }
`
	s := Parse(src, Options{Supports: func(p string, v []Token) bool { return Serialize(v) != "nope" }})
	if len(s.Imports) != 2 || s.Imports[0].URL != "base.css" || s.Imports[0].Media.String() != "screen" || s.Imports[1].Layer != "base" {
		t.Errorf("imports: %+v", s.Imports)
	}
	if strings.Join(s.Layers, ",") != "reset,theme" {
		t.Errorf("layers: %v", s.Layers)
	}
	var sels []string
	for _, r := range s.Rules {
		var parts []string
		for _, c := range r.Selectors {
			parts = append(parts, c.String())
		}
		desc := strings.Join(parts, ",")
		for _, m := range r.Media {
			desc += " @" + m.String()
		}
		if r.Layer >= 0 {
			desc += " layer=" + s.Layers[r.Layer]
		}
		sels = append(sels, desc)
	}
	want := []string{
		"h1,h2",
		"p",
		".wide @(min-width: 600px)",
		".wide @(min-width: 600px) @(prefers-color-scheme: dark)",
		".s",
		".h",
		"a layer=theme",
		".card",
		":is(.card) > .title",
		".body :is(.card)",
		":is(.card):hover",
		".card @(max-width: 400px)",
		"div",
	}
	if strings.Join(sels, "\n") != strings.Join(want, "\n") {
		t.Errorf("rules:\n%s\nwant:\n%s", strings.Join(sels, "\n"), strings.Join(want, "\n"))
	}
	h := s.Rules[0]
	if len(h.Decls) != 2 || h.Decls[1].Name != "margin" || !h.Decls[1].Important || Serialize(h.Decls[1].Value) != "0" {
		t.Errorf("h1 decls: %+v", h.Decls)
	}
	if p := s.Rules[1]; len(p.Decls) != 1 || Serialize(p.Decls[0].Value) != "blue" {
		t.Errorf("p decls: %+v", p.Decls)
	}
	if len(s.FontFaces) != 1 || len(s.FontFaces[0].Decls) != 2 {
		t.Errorf("font-face: %+v", s.FontFaces)
	}
	if len(s.Keyframes) != 1 || s.Keyframes[0].Name != "spin" || len(s.Keyframes[0].Frames) != 2 ||
		len(s.Keyframes[0].Frames[1].Offsets) != 2 || s.Keyframes[0].Frames[1].Offsets[0] != 0.5 {
		t.Errorf("keyframes: %+v", s.Keyframes)
	}
}

func TestParseDecls(t *testing.T) {
	d := ParseDecls("color: red; --X: 1px 2px ; background:url(a.png) no-repeat !IMPORTANT; :bad; nocolon")
	if len(d) != 3 {
		t.Fatalf("got %d decls: %+v", len(d), d)
	}
	if d[1].Name != "--X" || Serialize(d[1].Value) != "1px 2px" {
		t.Errorf("custom: %+v", d[1])
	}
	if d[2].Name != "background" || !d[2].Important || Serialize(d[2].Value) != "url(a.png) no-repeat" {
		t.Errorf("background: %q %+v", Serialize(d[2].Value), d[2])
	}
}

func TestSpecificity(t *testing.T) {
	cases := map[string]Specificity{
		"*":                        {0, 0, 0},
		"li":                       {0, 0, 1},
		"ul li":                    {0, 0, 2},
		"ul ol+li":                 {0, 0, 3},
		"h1 + *[rel=up]":           {0, 1, 1},
		"ul ol li.red":             {0, 1, 3},
		"li.red.level":             {0, 2, 1},
		"#x34y":                    {1, 0, 0},
		"#s12:not(FOO)":            {1, 0, 1},
		".foo :is(.bar, #baz)":     {1, 1, 0},
		":where(#a, .b) p":         {0, 0, 1},
		"a::before":                {0, 0, 2},
		"p:first-line":             {0, 0, 2},
		":nth-child(2n of .x, #y)": {1, 1, 0},
		"div:has(> img#hero)":      {1, 0, 2},
	}
	for sel, want := range cases {
		cs, err := ParseSelectorString(sel)
		if err != nil {
			t.Errorf("%s: %v", sel, err)
			continue
		}
		if cs[0].Spec != want {
			t.Errorf("%s: specificity %v, want %v", sel, cs[0].Spec, want)
		}
	}
	for _, bad := range []string{"", "a,", "a >", ".", "#", "a:unknown", ":not()", "[a=]", "a::before b", "[a=b c d]"} {
		if _, err := ParseSelectorString(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	// :is() forgives what it can't parse.
	if _, err := ParseSelectorString(":is(.a, :bogus)"); err != nil {
		t.Errorf(":is forgiving: %v", err)
	}
}

const matchDoc = `<!doctype html>
<html lang="en-GB"><body>
<div id="main" class="box wide">
  <h1 id="t">Title</h1>
  <p class="intro">One <a href="/x" id="link">link</a> <a name="anchor" id="anchor">anchor</a></p>
  <p id="p2" lang="fr">Deux</p>
  <ul id="list"><li id="l1">a</li><li id="l2" class="odd">b</li><li id="l3">c</li><li id="l4" class="odd">d</li><li id="l5">e</li></ul>
  <form id="f">
    <input id="i1" type="text" placeholder="name" required>
    <input id="i2" type="Checkbox" checked>
    <input id="i3" disabled>
    <fieldset disabled><input id="i4"></fieldset>
    <select id="s"><option id="o1">x</option><option id="o2" selected>y</option></select>
    <textarea id="ta" readonly></textarea>
  </form>
  <div id="empty"></div><div id="blank">  </div>
  <section id="sec"><img id="hero"></section>
  <details id="d" open><summary>s</summary></details>
  <span data-kind="Alpha-beta" id="data" dir="rtl"><b id="b">x</b></span>
</div>
</body></html>`

func TestMatching(t *testing.T) {
	doc, err := dom.ParseString(matchDoc)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		sel  string
		want string // ids that match, in document order
	}{
		{"#main > h1", "t"},
		{"div h1 + p", ""},
		{"h1 + p", ""}, // ids only: the p has none
		{"h1 + .intro a", "link anchor"},
		{"h1 ~ p", "p2"},
		{"a:link", "link"},
		{"a:any-link, a:visited", "link"},
		{"li:first-child", "l1"},
		{"li:last-child", "l5"},
		{"li:nth-child(odd)", "l1 l3 l5"},
		{"li:nth-child(2n)", "l2 l4"},
		{"li:nth-child(-n+2)", "l1 l2"},
		{"li:nth-last-child(2)", "l4"},
		{"li:nth-child(2 of .odd)", "l4"},
		{"li:not(.odd, :first-child)", "l3 l5"},
		{"li:is(#l2, #l3)", "l2 l3"},
		{"li:where(.odd)", "l2 l4"},
		{"ul :only-of-type", ""},
		{"section > :only-child", "hero"},
		{":empty", "i1 i2 i3 i4 ta empty hero"},
		{"div:blank", "empty blank"},
		{"input:required", "i1"},
		{"input:optional", "i2 i3 i4"},
		{"input:checked", "i2"},
		{"option:checked", "o2"},
		{"input:disabled", "i3 i4"},
		{"input:enabled", "i1 i2"},
		{"[type=checkbox]", "i2"},
		{"[type=checkbox s]", ""},
		{"[data-kind|=alpha i]", "data"},
		{"[data-kind^=Alpha]", "data"},
		{"[data-kind$=beta]", "data"},
		{"[data-kind*=a-b]", "data"},
		{"[class~=wide]", "main"},
		{":placeholder-shown", "i1"},
		{"textarea:read-only", "ta"},
		{"input:read-write", "i1"},
		{"div:has(> img)", ""},
		{"section:has(> img#hero)", "sec"},
		{"div:has(img)", "main"},
		{"h1:has(+ p)", "t"},
		{"h1:has(~ #p2)", "t"},
		{"p:lang(fr)", "p2"},
		{"h1:lang(en)", "t"},
		{"b:dir(rtl)", "b"},
		{"h1:dir(rtl)", ""},
		{"details:open", "d"},
		{":root", ""},
		{"#main:focus-within", ""},
	}
	for _, c := range cases {
		cs, err := ParseSelectorString(c.sel)
		if err != nil {
			t.Errorf("%s: %v", c.sel, err)
			continue
		}
		var got []string
		doc.Root.Walk(func(n *dom.Node) bool {
			if n.IsElement() && n.ID() != "" && MatchesAny(cs, n) {
				got = append(got, n.ID())
			}
			return true
		})
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s matched %q, want %q", c.sel, g, c.want)
		}
	}

	// State.
	html := doc.DocumentElement()
	root, _ := ParseSelectorString(":root")
	if !MatchesAny(root, html) {
		t.Error(":root didn't match <html>")
	}
	i1 := doc.ByID("i1")
	i1.SetState(dom.Focus, true)
	fw, _ := ParseSelectorString("#main:focus-within, input:focus")
	if !MatchesAny(fw, doc.ByID("main")) || !MatchesAny(fw, i1) {
		t.Error("focus state didn't match")
	}
	hv, _ := ParseSelectorString("a:hover")
	doc.ByID("link").SetState(dom.Hover, true)
	if !MatchesAny(hv, doc.ByID("link")) || !hv[0].UsesState() {
		t.Error(":hover")
	}
}

func TestMedia(t *testing.T) {
	env := Env{Width: 800, Height: 600, Scale: 2, Dark: true}
	cases := map[string]bool{
		"":                                   true,
		"all":                                true,
		"screen":                             true,
		"print":                              false,
		"not print":                          true,
		"only screen and (min-width: 600px)": true,
		"(min-width: 801px)":                 false,
		"(max-width: 50em)":                  true, // 800px
		"(width >= 800px)":                   true,
		"(width > 800px)":                    false,
		"(400px < width <= 800px)":           true,
		"(600px <= height)":                  true,
		"(prefers-color-scheme: dark)":       true,
		"(prefers-color-scheme: light)":      false,
		"(prefers-reduced-motion: reduce)":   false,
		"(prefers-reduced-motion: no-preference)":   true,
		"(orientation: landscape)":                  true,
		"(min-resolution: 2dppx)":                   true,
		"(-webkit-min-device-pixel-ratio: 1.5)":     true,
		"(min-aspect-ratio: 16/9)":                  false,
		"(aspect-ratio > 1)":                        true,
		"(hover: hover) and (pointer: fine)":        true,
		"(min-width: 900px), (dark)":                false,
		"(min-width: 900px), print, (color)":        true,
		"not (min-width: 900px)":                    true,
		"(not (min-width: 900px)) and (color)":      true,
		"(a) and (b) or (c)":                        false, // invalid
		"screen, garbage(":                          true,
		"tv":                                        false,
		"(min-width: 600px) and (max-width: 700px)": false,
		"(monochrome)":                              false,
	}
	for q, want := range cases {
		if got := ParseMediaList(Tokenize(q)).Matches(env); got != want {
			t.Errorf("%q = %v, want %v", q, got, want)
		}
	}
	if !ParseMediaList(Tokenize("(max-width: 600px)")).UsesViewport() || ParseMediaList(Tokenize("(prefers-color-scheme: dark)")).UsesViewport() {
		t.Error("UsesViewport")
	}
}

func TestNeverPanics(t *testing.T) {
	inputs := []string{
		"{", "}", "a{", "a{b", "@media", "@media{", "@media (", "@import", "@layer;", "@layer {",
		"a{&{&{&{}}}}", ":has(", ":nth-child(", "a[", "a[b", "url(", "\\", "\"", "/*", "@supports(", "@supports selector(",
		"@keyframes", "@keyframes x{from", strings.Repeat("(", 2000), strings.Repeat("{", 2000), strings.Repeat("a{", 500),
		"a:not(:not(:not(:has(:is(b)))))", "@container (min-width: 1px) { a { b: c } }", "\x00�\r\n\f",
	}
	for _, in := range inputs {
		Parse(in, Options{})
		ParseDecls(in)
		ParseSelectorString(in)
		ParseMediaList(Tokenize(in)).Matches(Env{Width: 100})
	}
}

// Declarations' values and media queries are their own tokens, not
// slices of the sheet's (which would keep all of it alive).
func TestParseKeepsOnlyValues(t *testing.T) {
	sh := Parse(`@media (min-width: 10px) { .a .b > c { color: red; margin: 1px 2px } }`, Options{})
	if len(sh.Rules) != 1 {
		t.Fatalf("rules: %d", len(sh.Rules))
	}
	r := sh.Rules[0]
	for _, d := range r.Decls {
		if cap(d.Value) != len(d.Value) {
			t.Errorf("%s's value has room for %d tokens, holds %d", d.Name, cap(d.Value), len(d.Value))
		}
	}
	for _, q := range r.Media[0].queries {
		if cap(q) != len(q) {
			t.Errorf("the query has room for %d tokens, holds %d", cap(q), len(q))
		}
	}
}

// An @import is only one before all other rules but @layer's statements,
// and those only before the first.
func TestImportPlace(t *testing.T) {
	for src, want := range map[string]int{
		`@import "a"; @import "b"; p { color: red }`: 2,
		`@layer a; @import "a";`:                     1,
		`@import "a"; @layer a; @import "b";`:        1,
		`p { color: red } @import "a";`:              0,
		`123 {} @unknown x; @import "a";`:            1,
		`@layer a {} @import "a";`:                   0,
		`@media print { @import "a"; }`:              0,
		`@namespace "x"; @import "a";`:               0,
	} {
		if got := len(Parse(src, Options{}).Imports); got != want {
			t.Errorf("%s: %d imports, want %d", src, got, want)
		}
	}
}

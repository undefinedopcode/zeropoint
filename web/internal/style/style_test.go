package style

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unique"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

var testEnv = css.Env{Width: 1024, Height: 768, Scale: 1}

// styled parses a document and computes its styles.
func styled(t *testing.T, src string, env css.Env) (*dom.Document, *Styler) {
	t.Helper()
	doc, err := dom.ParseString(src)
	if err != nil {
		t.Fatal(err)
	}
	st := New(env)
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	return doc, st
}

// sel finds the first element matching a selector.
func sel(t *testing.T, doc *dom.Document, s string) *Computed {
	t.Helper()
	cs, err := css.ParseSelectorString(s)
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	n := doc.Root.Find(func(n *dom.Node) bool { return css.MatchesAny(cs, n) })
	if n == nil {
		t.Fatalf("no element matches %s", s)
	}
	c := Of(n)
	if c == nil {
		t.Fatalf("%s has no style", s)
	}
	return c
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.02 }

// describe writes a property of a computed style as text, for tables.
func describe(s *Style, prop string) string {
	switch prop {
	case "display":
		return s.Display.String()
	case "color":
		return s.Color.String()
	case "background-color":
		return s.Background.Color.String()
	case "font-size":
		return fmtF(s.Font.Size) + "px"
	case "font-weight":
		return fmt.Sprint(s.Font.Weight)
	case "font-style":
		return s.Font.Style
	case "font-family":
		return strings.Join(s.Font.Families, ", ")
	case "line-height":
		return fmtF(s.LineHeightPx()) + "px"
	case "width":
		return s.Width.String()
	case "height":
		return s.Height.String()
	case "max-width":
		return s.MaxWidth.String()
	case "margin":
		return fmt.Sprintf("%s %s %s %s", s.Margin[0], s.Margin[1], s.Margin[2], s.Margin[3])
	case "padding":
		return fmt.Sprintf("%s %s %s %s", s.Padding[0], s.Padding[1], s.Padding[2], s.Padding[3])
	case "border-top":
		b := s.Border[0]
		return fmt.Sprintf("%spx %s %s", fmtF(b.Width), b.Style, b.Color)
	case "border-bottom":
		b := s.Border[2]
		return fmt.Sprintf("%spx %s %s", fmtF(b.Width), b.Style, b.Color)
	case "text-transform":
		return s.TextTransform
	case "letter-spacing":
		return fmtF(s.LetterSpacing) + "px"
	case "text-decoration":
		var parts []string
		if s.TextDecoration.Underline {
			parts = append(parts, "underline")
		}
		if s.TextDecoration.LineThrough {
			parts = append(parts, "line-through")
		}
		if len(parts) == 0 {
			return "none"
		}
		return strings.Join(parts, " ")
	case "white-space":
		return s.WhiteSpaceCollapse + " " + s.TextWrap
	case "list-style-type":
		return s.ListStyleType
	case "content":
		var parts []string
		for _, c := range s.Content {
			parts = append(parts, c.Kind+":"+c.Text)
		}
		return strings.Join(parts, " ")
	case "float":
		return s.Float
	case "position":
		return s.Position
	case "vertical-align":
		if s.VerticalAlign.Keyword != "" {
			return s.VerticalAlign.Keyword
		}
		return s.VerticalAlign.Length.String()
	case "text-align":
		return s.TextAlign
	case "flex":
		return fmt.Sprintf("%s %s %s", fmtF(s.FlexGrow), fmtF(s.FlexShrink), s.FlexBasis)
	case "border-spacing":
		return fmtF(s.BorderSpacing[0]) + "px"
	case "box-sizing":
		return s.BoxSizing
	}
	panic("describe: " + prop)
}

func TestLengths(t *testing.T) {
	u := &units{em: 20, rem: 16, vw: 10.24, vh: 7.68, ch: 10, ex: 9, lh: 28}
	cases := []struct {
		in   string
		o    lengthOpts
		want string
	}{
		{"10px", 0, "10px"},
		{"2em", 0, "40px"},
		{"1.5rem", 0, "24px"},
		{"50vw", 0, "512px"},
		{"10vmin", 0, "76.8px"},
		{"3ch", 0, "30px"},
		{"1lh", 0, "28px"},
		{"12pt", 0, "16px"},
		{"1in", 0, "96px"},
		{"2.54cm", 0, "96px"},
		{"50%", allowPct, "50%"},
		{"0", 0, "0px"},
		{"auto", allowAuto, "auto"},
		{"none", allowNone, "none"},
		{"max-content", allowContent, "max-content"},
		{"calc(100% - 80px)", allowPct, "calc(100% - 80px)"},
		{"calc(2em + 10px)", 0, "50px"},
		{"calc((1em + 2px) * 2)", 0, "44px"},
		{"calc(100px / 4)", 0, "25px"},
		{"calc(1px * 2 + 3px * 4)", 0, "14px"},
		{"min(10px, 2em)", 0, "10px"},
		{"max(10px, 2em)", 0, "40px"},
		{"clamp(1rem, 50vw, 300px)", 0, "300px"},
		{"clamp(10px, 1vw, 100px)", 0, "10.24px"},
		{"min(100%, 800px)", allowPct, "min(100%, 800px)"},
		{"calc(-10px)", 0, "0px"}, // clamped, not rejected
		{"calc(round(up, 13px, 5px))", 0, "15px"},
		{"calc(mod(17px, 5px))", 0, "2px"},
		{"calc(abs(-3px) * sign(-2))", allowNeg, "-3px"},
		{"calc(sqrt(16) * 1px)", 0, "4px"},
		{"calc(pow(2, 3) * 1px)", 0, "8px"},
		{"calc(10px * pi / pi)", 0, "10px"},
		{"-5px", allowNeg, "-5px"},
	}
	for _, c := range cases {
		l, ok := u.parseLength(css.Tokenize(c.in), c.o)
		if !ok {
			t.Errorf("%s: rejected", c.in)
			continue
		}
		if got := l.String(); got != c.want {
			t.Errorf("%s = %s, want %s", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"10", "-5px", "50%", "auto", "10qq", "calc(10px + 5)", "calc(10px+5px)", "calc(1px * 2px)",
		"calc(0)", "calc(", "red", "10px 20px"} {
		if l, ok := u.parseLength(css.Tokenize(bad), 0); ok {
			t.Errorf("%s accepted as %s", bad, l)
		}
	}
	// A deferred min() resolves with its base.
	l, _ := u.parseLength(css.Tokenize("min(100%, 800px)"), allowPct)
	if l.Resolve(1000) != 800 || l.Resolve(500) != 500 {
		t.Errorf("min(100%%, 800px) resolved to %v and %v", l.Resolve(1000), l.Resolve(500))
	}
	l, _ = u.parseLength(css.Tokenize("calc(50% + 10px)"), allowPct)
	if l.Resolve(200) != 110 {
		t.Errorf("calc(50%% + 10px) of 200 = %v", l.Resolve(200))
	}
	// So does a stepped function of a percentage (Google's widths).
	for in, want := range map[string][2]float32{
		"calc(round(nearest, 100% + .2px, 1px) + .02px)": {300.02, 333.02},
		"round(down, 50%, 10px)":                         {150, 160},
		"calc(mod(100%, 7px))":                           {6, 4},
	} {
		l, ok := u.parseLength(css.Tokenize(in), allowPct)
		if !ok {
			t.Errorf("%s: rejected", in)
			continue
		}
		if a, b := l.Resolve(300), l.Resolve(333); math.Abs(float64(a-want[0])) > 0.001 || math.Abs(float64(b-want[1])) > 0.001 {
			t.Errorf("%s of 300 and 333 = %v and %v, want %v", in, a, b, want)
		}
	}
}

func TestColors(t *testing.T) {
	cc := colorCtx{current: RGB8(1, 2, 3)}
	cases := map[string]string{
		"red":                               "rgb(255, 0, 0)",
		"#0f08":                             "rgba(0, 255, 0, 0.533)",
		"#3a7c":                             "rgba(51, 170, 119, 0.8)",
		"rgb(200 80 40)":                    "rgb(200, 80, 40)",
		"rgb(200, 80, 40, .5)":              "rgba(200, 80, 40, 0.5)",
		"rgb(100% 0% 50% / 25%)":            "rgba(255, 0, 128, 0.25)",
		"rgba(0,0,0,0)":                     "rgba(0, 0, 0, 0)",
		"hsl(210 60% 50%)":                  "rgb(51, 128, 204)",
		"hsl(120deg, 100%, 25%)":            "rgb(0, 128, 0)",
		"hsla(0.5turn 100% 50% / .3)":       "rgba(0, 255, 255, 0.3)",
		"hwb(0 0% 0%)":                      "rgb(255, 0, 0)",
		"hwb(0 50% 50%)":                    "rgb(128, 128, 128)",
		"rebeccapurple":                     "rgb(102, 51, 153)",
		"currentcolor":                      "rgb(1, 2, 3)",
		"transparent":                       "rgba(0, 0, 0, 0)",
		"color-mix(in srgb, red 50%, blue)": "rgb(128, 0, 128)",
		"color-mix(in srgb, red, blue 25%)": "rgb(191, 0, 64)",
		"oklch(62.8% 0.2577 29.23)":         "rgb(255, 0, 0)",
		"oklab(0.628 0.2249 0.1258)":        "rgb(255, 0, 0)",
		"lab(54.29 80.82 69.89)":            "rgb(255, 0, 0)",
		"lch(54.29 106.84 40.85)":           "rgb(255, 0, 0)",
		"color(srgb 1 0.5 0)":               "rgb(255, 128, 0)",
		"light-dark(white, black)":          "rgb(255, 255, 255)",
		"canvastext":                        "rgb(0, 0, 0)",
		"rgb(from red r g 255)":             "rgb(255, 0, 255)",
		"rgb(none 10 20)":                   "rgb(0, 10, 20)",
	}
	for in, want := range cases {
		c, ok := parseColor(css.Tokenize(in), cc)
		if !ok {
			t.Errorf("%s: rejected", in)
			continue
		}
		c.wide = unique.Handle[wide]{} // (as painted)
		if got := c.String(); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
	// What the page reads keeps its space, as Chrome 159 has it.
	for in, want := range map[string]string{
		"color-mix(red, blue)":                             "oklab(0.539974 0.0962087 -0.0928316)",
		"color-mix(in srgb, red 30%, blue)":                "color(srgb 0.3 0 0.7)",
		"color-mix(in hsl, white, red)":                    "color(srgb 0.875 0.625 0.625)",
		"color-mix(in srgb, red 25%, blue 25%)":            "color(srgb 0.5 0 0.5 / 0.5)",
		"rgb(none 2 3)":                                    "color(srgb none 0.00784314 0.0117647)",
		"rgb(from red r g 255)":                            "color(srgb 1 0 1)",
		"hsl(from gray h s l)":                             "hsl(none 0% 50.1961%)",
		"oklch(50% 50% -20)":                               "oklch(0.5 0.2 340)",
		"lab(from red l a b)":                              "lab(54.29 80.8198 69.8997)",
		"color(from red xyz x y z)":                        "color(xyz-d65 0.412426 0.212648 0.0193173)",
		"color(from color(srgb-linear .5 0 0) srgb r g b)": "color(srgb 0.735394 0 0)",
	} {
		if c, ok := parseColor(css.Tokenize(in), cc); !ok || c.String() != want {
			t.Errorf("%s reads %s, want %s", in, c, want)
		}
	}
	for _, bad := range []string{"bogus", "#12", "#12345", "rgb(1 2)", "rgb(1, 2 3, 4, 5)", "hsl(x 1% 1%)", "color-mix(red)", "color-mix(in srgb hue, red, blue)", "alpha(from red)", "lch(from red calc(l + 10%) c h)", "12px"} {
		if c, ok := parseColor(css.Tokenize(bad), cc); ok {
			t.Errorf("%s accepted as %s", bad, c)
		}
	}
	dark, _ := parseColor(css.Tokenize("light-dark(white, black)"), colorCtx{dark: true})
	if dark.String() != "rgb(0, 0, 0)" {
		t.Errorf("light-dark in dark: %s", dark)
	}
}

func TestUADefaults(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><body>
<h1>h</h1><h2>h</h2><p>p</p><a href="#">a</a><code>c</code><pre>pre</pre><ul><li>x<ul><li id="nested">y</li></ul></li></ul>
<ol type="a"><li id="oli">o</li></ol><b>b</b><b><b id="bb">bb</b></b><small>s</small><table><tr><th>h</th><td id="td">d</td></tr></table>
<input id="text"><button>b</button><span hidden id="hid">x</span><blockquote>q</blockquote><sup>s</sup><del>d</del>
<p><code>p <span id="incode">c</span></code></p><code style="font-family:monospace, monospace" id="mm">m</code>
</body></html>`, testEnv)
	rows := []struct{ sel, prop, want string }{
		{"html", "display", "block"},
		{"head", "display", "none"},
		{"body", "margin", "8px 8px 8px 8px"},
		{"body", "font-size", "16px"},
		{"body", "font-family", "serif"},
		{"body", "color", "rgb(0, 0, 0)"},
		{"html", "background-color", "rgba(0, 0, 0, 0)"}, // the viewport paints the canvas
		{"h1", "font-size", "32px"},
		{"h1", "margin", "21.44px 0px 21.44px 0px"},
		{"h1", "font-weight", "700"},
		{"h2", "font-size", "24px"},
		{"p", "margin", "16px 0px 16px 0px"},
		{"p", "display", "block"},
		{"a", "color", "rgb(0, 0, 238)"},
		{"a", "text-decoration", "underline"},
		{"code", "font-family", "monospace"},
		{"code", "font-size", "13px"},
		{"pre", "white-space", "preserve nowrap"},
		{"pre", "font-size", "13px"},
		{"#incode", "font-size", "13px"},
		{"#mm", "font-size", "16px"}, // "monospace, monospace" keeps 16px
		{"ul", "padding", "0px 0px 0px 40px"},
		{"ul", "list-style-type", "disc"},
		{"li", "display", "list-item"},
		{"#nested", "list-style-type", "circle"},
		{"#oli", "list-style-type", "lower-alpha"},
		{"b", "font-weight", "700"},
		{"#bb", "font-weight", "900"},
		{"small", "font-size", "13.333px"},
		{"table", "display", "table"},
		{"table", "border-spacing", "2px"},
		{"th", "font-weight", "700"},
		{"th", "text-align", "center"},
		{"#td", "padding", "1px 1px 1px 1px"},
		{"#td", "display", "table-cell"},
		{"#text", "display", "inline-block"},
		{"#text", "font-size", "13.333px"},
		{"button", "border-top", "2px outset rgb(118, 118, 118)"},
		{"#hid", "display", "none"},
		{"blockquote", "margin", "16px 40px 16px 40px"},
		{"sup", "vertical-align", "super"},
		{"del", "text-decoration", "line-through"},
	}
	for _, r := range rows {
		if got := describe(sel(t, doc, r.sel).Style, r.prop); got != r.want {
			t.Errorf("%s { %s }: %s, want %s", r.sel, r.prop, got, r.want)
		}
	}
	if m := sel(t, doc, "li").Marker; m == nil || m.Display.Kind != DisplayInline {
		t.Errorf("li has no marker style: %+v", m)
	}
}

func TestCascade(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
@layer base, theme;
@layer theme { #lay span { color: green } .imp { color: purple !important } }
@layer base { #lay span { color: red } .imp { color: orange !important } }
#lay { }
p { color: blue }
p.c { color: teal }
.c { color: red }
#x { color: red }
.important { color: navy !important }
#unl { color: black }
@layer theme { #unl { color: red } }
.ws { color: red; color: bogus }
.later { margin: 1px; margin-top: 5px }
.short { margin-top: 5px; margin: 1px }
.inh { border-top: inherit; padding: inherit }
.par { border: 3px dashed lime; padding: 7px }
.revert { display: revert }
.ini { color: initial; display: initial }
.attr::before { content: "[" attr(data-x) "]" }
.none::before { content: none }
td.hint { background-color: yellow }
</style></head><body>
<p class="c" id="spec">specificity</p>
<p id="x" class="important">important</p>
<p id="inline" style="color: maroon">inline</p>
<p id="inlimp" class="important" style="color: maroon !important">inline important</p>
<p id="lay"><span>layers</span></p>
<p id="limp" class="imp">layer important: earlier layer wins</p>
<p id="unl">unlayered beats layered</p>
<p class="ws">invalid dropped</p>
<p class="later">later longhand wins</p><p class="short">later shorthand wins</p>
<div class="par"><p class="inh">inherit a reset property</p></div>
<div class="revert" style="display: flex"><p class="revert" id="rev">revert to UA</p></div>
<p class="ini">initial</p>
<p class="attr" data-x="hi">x</p>
<p class="none">x</p>
<table bgcolor="red" width="50%"><tr><td class="hint" bgcolor="blue" id="hinted">x</td><td bgcolor="#0f0" id="hint2" nowrap>y</td></tr></table>
<font color="red" size="5" face="Arial, Helvetica"><span id="font">f</span></font>
<img src="x.png" width="100" height="50" align="right" id="img">
</body></html>`, testEnv)
	rows := []struct{ sel, prop, want string }{
		{"#spec", "color", "rgb(0, 128, 128)"},
		{"#x", "color", "rgb(0, 0, 128)"},
		{"#inline", "color", "rgb(128, 0, 0)"},
		{"#inlimp", "color", "rgb(128, 0, 0)"},
		{"#lay", "color", "rgb(0, 0, 255)"}, // unlayered p beats a layered #id
		{"#lay span", "color", "rgb(0, 128, 0)"},
		{"#limp", "color", "rgb(255, 165, 0)"},
		{"#unl", "color", "rgb(0, 0, 0)"},
		{".ws", "color", "rgb(255, 0, 0)"},
		{".later", "margin", "5px 1px 1px 1px"},
		{".short", "margin", "1px 1px 1px 1px"},
		{".inh", "border-top", "3px dashed rgb(0, 255, 0)"},
		{".inh", "padding", "7px 7px 7px 7px"},
		{"#rev", "display", "block"},
		{"div.revert", "display", "flex"},
		{".ini", "color", "rgb(0, 0, 0)"},
		{".ini", "display", "inline"},
		{"#hinted", "background-color", "rgb(255, 255, 0)"},
		{"#hint2", "background-color", "rgb(0, 255, 0)"},
		{"#hint2", "white-space", "collapse nowrap"},
		{"table", "width", "50%"},
		{"#font", "color", "rgb(255, 0, 0)"},
		{"#font", "font-size", "24px"},
		{"#font", "font-family", "Arial, Helvetica"},
		{"#img", "width", "100px"},
		{"#img", "float", "right"},
	}
	for _, r := range rows {
		if got := describe(sel(t, doc, r.sel).Style, r.prop); got != r.want {
			t.Errorf("%s { %s }: %s, want %s", r.sel, r.prop, got, r.want)
		}
	}
	if b := sel(t, doc, ".attr").Before; b == nil || describe(b, "content") != "text:[ text:hi text:]" {
		t.Errorf("attr() content: %+v", b)
	}
	if sel(t, doc, ".none").Before != nil || sel(t, doc, "#x").Before != nil {
		t.Error("::before without content made a box")
	}
}

func TestVars(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
:root { --a: 10px; --b: calc(var(--a) * 2); --color: green; --cyc1: var(--cyc2); --cyc2: var(--cyc1); --self: var(--self) }
.one { padding: var(--b); color: var(--color) }
.two { --color: blue; color: var(--color) }
.two span { color: var(--color) }
.fb { color: var(--nope, var(--nope2, rgb(1 2 3))) }
.cyc { color: red; color: var(--cyc1) }
.cycfb { color: var(--self, purple) }
.bad { color: red; padding: 3px; padding: var(--color) }
.empty { --e: ; margin: 1px var(--e) 2px }
.sh { --m: 4px 8px; margin: var(--m) }
.ini { --color: initial; color: var(--color, orange) }
.env { padding-top: env(safe-area-inset-top, 9px) }
.case { --Case: 3px; --case: 5px; padding: var(--Case) }
</style></head><body>
<p class="one">one</p><p class="two">two <span>span</span></p><p class="fb">fb</p><p class="cyc">cyc</p>
<p class="cycfb">cycfb</p><p class="bad">bad</p><p class="empty">empty</p><p class="sh">sh</p><p class="ini">ini</p>
<p class="env">env</p><p class="case">case</p>
</body></html>`, testEnv)
	rows := []struct{ sel, prop, want string }{
		{".one", "padding", "20px 20px 20px 20px"},
		{".one", "color", "rgb(0, 128, 0)"},
		{".two", "color", "rgb(0, 0, 255)"},
		{".two span", "color", "rgb(0, 0, 255)"},
		{".fb", "color", "rgb(1, 2, 3)"},
		// A cycle makes the value invalid at computed time: unset, which
		// for color is inherited (black), not the earlier red.
		{".cyc", "color", "rgb(0, 0, 0)"},
		{".cycfb", "color", "rgb(128, 0, 128)"},
		{".bad", "padding", "0px 0px 0px 0px"},
		{".empty", "margin", "1px 2px 1px 2px"},
		{".sh", "margin", "4px 8px 4px 8px"},
		{".ini", "color", "rgb(255, 165, 0)"},
		{".env", "padding", "0px 0px 0px 0px"},
		{".case", "padding", "3px 3px 3px 3px"},
	}
	for _, r := range rows {
		if got := describe(sel(t, doc, r.sel).Style, r.prop); got != r.want {
			t.Errorf("%s { %s }: %s, want %s", r.sel, r.prop, got, r.want)
		}
	}
}

func TestShorthands(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
.b { border: 2px solid red; border-bottom: thick dotted }
.bg { background: url(a.png) no-repeat right 10px top / 50% auto, linear-gradient(red, blue) #abc }
.f { font: italic bold 12px/1.5 "Helvetica Neue", Arial, sans-serif }
.f2 { font: 20px monospace }
.fl { flex: 2 }
.fl2 { flex: 1 1 100px }
.fl3 { flex: none }
.fl4 { flex: 30% }
.fl5 { flex: 2 1 0 }
.rtl { direction: rtl; margin-inline-start: 5px; padding-inline: 1px 2px }
.ltr { margin-inline-start: 5px; padding-block: 3px }
.ins { inset: 1px 2px }
.ov { overflow: hidden visible }
.ws { white-space: pre-wrap }
.td { text-decoration: underline wavy red }
.ls { list-style: square inside }
.ls2 { list-style: none }
.br { border-radius: 10px 20px / 5px }
.ga { grid-area: a }
.gc { grid-column: 1 / span 2 }
.place { place-items: center start }
.gap { gap: 10px 2em }
.wk { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3 }
</style></head><body>
<p class="b">b</p><p class="bg">bg</p><p class="f">f</p><p class="f2">f2</p><p class="fl">fl</p><p class="fl2">fl2</p>
<p class="fl3">fl3</p><p class="fl4">fl4</p><p class="fl5">fl5</p><p class="rtl">rtl</p><p class="ltr">ltr</p><p class="ins">ins</p><p class="ov">ov</p>
<p class="ws">ws</p><p class="td">td</p><ul><li class="ls">ls</li><li class="ls2">ls2</li></ul><p class="br">br</p>
<p class="ga">ga</p><p class="gc">gc</p><p class="place">pl</p><p class="gap">gap</p><p class="wk">wk</p>
</body></html>`, testEnv)
	b := sel(t, doc, ".b").Style
	if describe(b, "border-top") != "2px solid rgb(255, 0, 0)" || describe(b, "border-bottom") != "5px dotted rgb(0, 0, 0)" {
		t.Errorf("border: %s / %s", describe(b, "border-top"), describe(b, "border-bottom"))
	}
	bg := sel(t, doc, ".bg").Style.Background
	if bg.Color.String() != "rgb(170, 187, 204)" || len(bg.Layers) != 2 {
		t.Fatalf("background: %+v", bg)
	}
	l0 := bg.Layers[0]
	if l0.Image.URL != "a.png" || l0.RepeatX != "no-repeat" || l0.PosX.String() != "calc(100% - 10px)" || l0.PosY.String() != "0%" ||
		l0.SizeW.String() != "50%" || !l0.SizeH.IsAuto() {
		t.Errorf("layer 0: %+v (pos %s %s)", l0, l0.PosX, l0.PosY)
	}
	if bg.Layers[1].Image.Gradient == nil || bg.Layers[1].RepeatX != "repeat" {
		t.Errorf("layer 1: %+v", bg.Layers[1])
	}
	f := sel(t, doc, ".f").Style
	if f.Font.Style != "italic" || f.Font.Weight != 700 || f.Font.Size != 12 || f.LineHeightPx() != 18 ||
		strings.Join(f.Font.Families, "|") != "Helvetica Neue|Arial|sans-serif" {
		t.Errorf("font: %+v lh %v", f.Font, f.LineHeightPx())
	}
	if f2 := sel(t, doc, ".f2").Style; f2.Font.Size != 20 || f2.Font.Weight != 400 || f2.LineHeight.Kind != LineNormal {
		t.Errorf("font 2: %+v", f2.Font)
	}
	for s, want := range map[string]string{".fl": "2 1 0%", ".fl2": "1 1 100px", ".fl3": "0 0 auto", ".fl4": "1 1 30%", ".fl5": "2 1 0px"} {
		if got := describe(sel(t, doc, s).Style, "flex"); got != want {
			t.Errorf("%s flex: %s, want %s", s, got, want)
		}
	}
	rtl := sel(t, doc, ".rtl").Style
	if rtl.Margin[1].Px != 5 || rtl.Margin[3].Px != 0 || rtl.Padding[1].Px != 1 || rtl.Padding[3].Px != 2 {
		t.Errorf("rtl logical: margin %v padding %v", rtl.Margin, rtl.Padding)
	}
	ltr := sel(t, doc, ".ltr").Style
	if ltr.Margin[3].Px != 5 || ltr.Padding[0].Px != 3 || ltr.Padding[2].Px != 3 {
		t.Errorf("ltr logical: margin %v padding %v", ltr.Margin, ltr.Padding)
	}
	if ins := sel(t, doc, ".ins").Style; ins.Inset[0].Px != 1 || ins.Inset[1].Px != 2 || ins.Inset[3].Px != 2 {
		t.Errorf("inset: %v", ins.Inset)
	}
	if ov := sel(t, doc, ".ov").Style; ov.OverflowX != "hidden" || ov.OverflowY != "auto" {
		t.Errorf("overflow: %s %s", ov.OverflowX, ov.OverflowY)
	}
	if ws := sel(t, doc, ".ws").Style; describe(ws, "white-space") != "preserve wrap" {
		t.Errorf("white-space: %s", describe(ws, "white-space"))
	}
	if td := sel(t, doc, ".td").Style.TextDecoration; !td.Underline || td.Style != "wavy" || td.Color.String() != "rgb(255, 0, 0)" {
		t.Errorf("text-decoration: %+v", td)
	}
	if ls := sel(t, doc, ".ls").Style; ls.ListStyleType != "square" || ls.ListStylePosition != "inside" {
		t.Errorf("list-style: %s %s", ls.ListStyleType, ls.ListStylePosition)
	}
	if ls := sel(t, doc, ".ls2").Style; ls.ListStyleType != "none" || ls.ListStyleImage != nil {
		t.Errorf("list-style none: %s", ls.ListStyleType)
	}
	if br := sel(t, doc, ".br").Style.Radius; br[0][0].Px != 10 || br[1][0].Px != 20 || br[0][1].Px != 5 || br[2][0].Px != 10 {
		t.Errorf("border-radius: %v", br)
	}
	if ga := sel(t, doc, ".ga").Style; css.Serialize(ga.GridRowStart) != "a" || css.Serialize(ga.GridColumnEnd) != "a" {
		t.Errorf("grid-area: %q %q", css.Serialize(ga.GridRowStart), css.Serialize(ga.GridColumnEnd))
	}
	if gc := sel(t, doc, ".gc").Style; css.Serialize(gc.GridColumnStart) != "1" || css.Serialize(gc.GridColumnEnd) != "span 2" {
		t.Errorf("grid-column: %q %q", css.Serialize(gc.GridColumnStart), css.Serialize(gc.GridColumnEnd))
	}
	if pl := sel(t, doc, ".place").Style; pl.AlignItems != "center" || pl.JustifyItems != "start" {
		t.Errorf("place-items: %s %s", pl.AlignItems, pl.JustifyItems)
	}
	if g := sel(t, doc, ".gap").Style; g.RowGap.Px != 10 || g.ColumnGap.Px != 32 {
		t.Errorf("gap: %s %s", g.RowGap, g.ColumnGap)
	}
	// (a vertical one with a clamp is a block whose lines are clamped, as
	// Blink lays it out; scripts still see -webkit-box)
	if wk := sel(t, doc, ".wk").Style; wk.Display.Kind != DisplayFlowRoot || wk.Display.String() != "-webkit-box" || !wk.Clamped() || wk.FlexDirection != "column" || wk.LineClamp != 3 {
		t.Errorf("-webkit-box: %s %s %d", wk.Display, wk.FlexDirection, wk.LineClamp)
	}
}

func TestBlockify(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><body>
<span id="fl" style="float:left">f</span><span id="abs" style="position:absolute; float:right">a</span>
<div style="display:flex"><span id="item">i</span><span id="ib" style="display:inline-block">ib</span></div>
<span id="cell" style="display:table-cell; float:left">c</span>
<div id="ov" style="overflow-x: scroll">o</div>
<p id="bnone" style="border-width: 5px">no style, no width</p>
</body></html>`, testEnv)
	rows := []struct{ sel, prop, want string }{
		{"#fl", "display", "block"},
		{"#abs", "display", "block"},
		{"#abs", "float", "none"},
		{"#item", "display", "block"},
		{"#ib", "display", "block"},
		{"#cell", "display", "block"},
		{"#bnone", "border-top", "0px none rgb(0, 0, 0)"},
	}
	for _, r := range rows {
		if got := describe(sel(t, doc, r.sel).Style, r.prop); got != r.want {
			t.Errorf("%s { %s }: %s, want %s", r.sel, r.prop, got, r.want)
		}
	}
	if ov := sel(t, doc, "#ov").Style; ov.OverflowX != "scroll" || ov.OverflowY != "auto" {
		t.Errorf("overflow pair: %s %s", ov.OverflowX, ov.OverflowY)
	}
}

// TestCorpusValues checks the computed styles of the corpus's values
// page against what Chrome computes for it at 1024x768.
func TestCorpusValues(t *testing.T) {
	src, err := os.ReadFile("../../testdata/corpus/11-values.html")
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := styled(t, string(src), testEnv)
	rows := []struct{ sel, prop, want string }{
		{"body", "font-family", "sans-serif"},
		{"body", "margin", "24px 24px 24px 24px"},
		{"body", "line-height", "22.4px"},
		{"body", "color", "rgb(34, 34, 34)"},
		{"h1", "font-size", "22px"},
		{"h1", "margin", "0px 0px 12px 0px"},
		{".v", "color", "rgb(204, 51, 51)"},
		{".v", "border-top", "2px solid rgb(204, 51, 51)"},
		{".v", "padding", "6px 6px 6px 6px"},
		{".v", "margin", "0px 0px 12px 0px"},
		{".fallback", "color", "rgb(51, 153, 51)"},
		{".calc", "width", "calc(100% - 80px)"},
		{".calc", "background-color", "rgb(221, 238, 255)"},
		{".em", "font-size", "20px"},
		{".em span", "font-size", "15px"},
		{".em span", "padding", "0px 15px 0px 15px"},
		{".em span", "line-height", "21px"}, // 1.4 inherited as a number
		{".rem", "font-size", "20px"},
		{".vw", "width", "307.2px"},
		{".ch", "font-size", "13px"},
		{".ch", "width", "156px"},
		{".pct", "width", "50%"},
		{".media-wide", "background-color", "rgb(153, 238, 153)"},
		{".media-narrow", "background-color", "rgba(0, 0, 0, 0)"},
		{"#idsel", "color", "rgb(0, 0, 255)"},
		{"p.spec", "color", "rgb(170, 0, 170)"},
		{".inh span", "border-bottom", "1px solid rgb(153, 102, 0)"},
		{".colors span", "display", "inline-block"},
		{".colors span", "width", "60px"},
	}
	for _, r := range rows {
		if got := describe(sel(t, doc, r.sel).Style, r.prop); got != r.want {
			t.Errorf("%s { %s }: %s, want %s", r.sel, r.prop, got, r.want)
		}
	}
	p := sel(t, doc, ".before")
	if p.Before == nil || describe(p.Before, "content") != "text:→ " || p.Before.Color.String() != "rgb(204, 51, 51)" {
		t.Errorf("::before: %+v", p.Before)
	}
	if p.After == nil || describe(p.After, "content") != "text: ←" {
		t.Errorf("::after: %+v", p.After)
	}
	if sc := sel(t, doc, ".scheme"); sc.After == nil || describe(sc.After, "content") != "text: (light)" {
		t.Errorf("light scheme ::after: %+v", sc.After)
	}
	var swatches []string
	doc.Root.Walk(func(n *dom.Node) bool {
		if n.Tag == "span" && n.Parent != nil && n.Parent.HasClass("colors") {
			swatches = append(swatches, Of(n).Background.Color.String())
		}
		return true
	})
	want := "rgb(200, 80, 40)|rgb(51, 128, 204)|rgba(51, 170, 119, 0.8)|rgb(102, 51, 153)|color(srgb 0.5 0 0.5)"
	if strings.Join(swatches, "|") != want {
		t.Errorf("swatches:\n%s\nwant\n%s", strings.Join(swatches, "|"), want)
	}

	// Narrow and dark: the media queries flip.
	doc, _ = styled(t, string(src), css.Env{Width: 600, Height: 800, Dark: true})
	if got := describe(sel(t, doc, ".media-narrow").Style, "background-color"); got != "rgb(238, 153, 153)" {
		t.Errorf("narrow: %s", got)
	}
	if got := describe(sel(t, doc, ".media-wide").Style, "background-color"); got != "rgba(0, 0, 0, 0)" {
		t.Errorf("narrow wide: %s", got)
	}
	if sc := sel(t, doc, ".scheme"); sc.After == nil || describe(sc.After, "content") != "text: (dark)" {
		t.Errorf("dark scheme ::after: %+v", sc.After)
	}
	if got := describe(sel(t, doc, ".vw").Style, "width"); got != "180px" {
		t.Errorf("30vw at 600: %s", got)
	}
}

// TestCorpusPages computes every corpus page's styles, checking a few
// values from each.
func TestCorpusPages(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/corpus/*.html")
	if len(files) < 12 {
		t.Fatalf("found %d corpus pages", len(files))
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		doc, _ := styled(t, string(src), testEnv)
		n := 0
		doc.Root.Walk(func(x *dom.Node) bool {
			if x.IsElement() {
				if Of(x) == nil && !(x.Parent != nil && x.Parent.Shadow() != nil && dom.AssignedSlot(x) == nil) {
					// (A host's child no slot takes isn't styled.)
					t.Errorf("%s: <%s> has no style", filepath.Base(f), x.Tag)
				}
				n++
			}
			return true
		})
		if n < 10 {
			t.Errorf("%s: only %d elements", filepath.Base(f), n)
		}
	}
}

func TestInvalidation(t *testing.T) {
	doc, st := styled(t, `<!doctype html><html><head><style>
.on { color: red } .on + p { color: green } a:hover { color: orange } div:has(> .on) { color: blue }
</style></head><body><div id="d"><p id="a">a</p><p id="b">b</p></div><section>`+strings.Repeat("<p>x</p>", 50)+`</section></body></html>`, testEnv)
	a, b, d := doc.ByID("a"), doc.ByID("b"), doc.ByID("d")
	st.Restyled = 0
	st.Compute(doc)
	if st.Restyled != 0 {
		t.Errorf("clean recompute restyled %d", st.Restyled)
	}
	a.SetAttr("class", "on")
	st.Compute(doc)
	if Of(a).Color.String() != "rgb(255, 0, 0)" || Of(b).Color.String() != "rgb(0, 128, 0)" {
		t.Errorf("after class change: a %s, b %s", Of(a).Color, Of(b).Color)
	}
	if st.Restyled > 10 {
		t.Errorf("a class change restyled %d elements", st.Restyled)
	}
	_ = d
	// Inherited changes reach the children.
	st.Restyled = 0
	doc.Body().SetAttr("style", "color: purple")
	st.Compute(doc)
	if Of(doc.Body().FirstElement()).Color.String() != "rgb(128, 0, 128)" && Of(a).Color.String() != "rgb(255, 0, 0)" {
		t.Error("inherited colour didn't reach a child")
	}
	// A resize restyles (media queries, viewport units).
	st.Restyled = 0
	st.SetEnv(css.Env{Width: 500, Height: 500})
	st.Compute(doc)
	if st.Restyled < 50 {
		t.Errorf("resize restyled only %d", st.Restyled)
	}
	// Removing a node.
	b.Parent.RemoveChild(b)
	st.Compute(doc)
	if Of(a).Color.String() != "rgb(255, 0, 0)" {
		t.Error("restyle after removal")
	}
	// :has() changes with its subject's children (dom marks the parent).
	if got := Of(doc.ByID("d")).Color.String(); got != "rgb(0, 0, 255)" {
		t.Errorf(":has(> .on): %s", got)
	}
}

func TestLoadDocument(t *testing.T) {
	files := map[string]string{
		"https://ex.com/css/main.css":    `@import "parts/a.css"; @import url(print.css) print; @import "layered.css" layer(lib); p { color: blue } .bg { background: url(img/bg.png) }`,
		"https://ex.com/css/parts/a.css": `@import "../main.css"; .a { color: red } .rel { background-image: url(../x.png) }`,
		"https://ex.com/css/print.css":   `.p { color: red }`,
		"https://ex.com/css/layered.css": `.l { color: red !important } .l2 { color: red }`,
		"https://ex.com/narrow.css":      `.n { color: red }`,
	}
	fetch := func(u string) (string, error) {
		if s, ok := files[u]; ok {
			return s, nil
		}
		return "", errors.New("404")
	}
	doc, err := dom.ParseString(`<!doctype html><html><head><base href="https://ex.com/">
<link rel="stylesheet" href="css/main.css"><link rel="stylesheet" media="(max-width: 300px)" href="narrow.css">
<link rel="alternate stylesheet" href="narrow.css"><link rel="stylesheet" href="missing.css">
<style media="print">.s { color: red }</style><style>.l { color: green !important } .l2 { color: green }</style>
</head><body><p class="a" id="a">a</p><p class="p" id="p">p</p><p class="n" id="n">n</p><p class="s" id="s">s</p>
<p class="l" id="l">l</p><p class="l2" id="l2">l2</p><p class="bg" id="bg">bg</p><p class="rel" id="rel">rel</p></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	st := New(testEnv)
	docURL, _ := url.Parse("https://other.org/page.html")
	st.LoadDocument(doc, docURL, fetch)
	st.Compute(doc)
	color := func(id string) string { return Of(doc.ByID(id)).Color.String() }
	// main.css's p rule comes after a.css's .a: equal specificity? no,
	// .a beats p.
	if got := color("a"); got != "rgb(255, 0, 0)" {
		t.Errorf("imported .a: %s", got)
	}
	if got := color("p"); got != "rgb(0, 0, 255)" {
		t.Errorf("print import applied: %s", got)
	}
	if got := color("n"); got != "rgb(0, 0, 255)" {
		t.Errorf("media link applied: %s", got)
	}
	if got := color("s"); got != "rgb(0, 0, 255)" {
		t.Errorf("print style applied: %s", got)
	}
	// Layered important beats unlayered important; unlayered normal
	// beats layered normal.
	if got := color("l"); got != "rgb(255, 0, 0)" {
		t.Errorf("layered !important: %s", got)
	}
	if got := color("l2"); got != "rgb(0, 128, 0)" {
		t.Errorf("unlayered over layered: %s", got)
	}
	for id, want := range map[string]string{"bg": "https://ex.com/css/img/bg.png", "rel": "https://ex.com/css/x.png"} {
		bg := Of(doc.ByID(id)).Background.Layers
		if len(bg) != 1 || bg[0].Image.URL != want {
			t.Errorf("%s: url() resolves against its sheet: %+v", id, bg)
		}
	}
}

func TestPropTable(t *testing.T) {
	for name, p := range props {
		if !p.inherited && p.copy == nil {
			t.Errorf("%s: a reset property without a copy (for inherit)", name)
		}
		c := New(testEnv).scratch()
		if !p.apply(c, p.initial) {
			t.Errorf("%s: initial value %q rejected", name, css.Serialize(p.initial))
		}
	}
	for name, sh := range shorthands {
		for _, l := range sh.longhands("ltr") {
			if props[l] == nil {
				t.Errorf("shorthand %s sets unknown %s", name, l)
			}
		}
	}
}

func TestNeverPanics(t *testing.T) {
	junk := []string{
		"color: var(--a", "margin: calc(", "font: /", "background: url(", "border: 1px 2px 3px 4px 5px solid",
		"flex: 1 2 3 4", "grid-area: / / / / /", "content: counter(", "display: inline list-item block",
		"--x: {}; color: var(--x)", "transition: all 1s", "font-size: -1px", "line-height: -2",
		"color: rgb(" + strings.Repeat("calc(", 100), "padding: calc(" + strings.Repeat("(", 500) + "1px",
		"all: inherit", "all: bogus", "background-position: left 10px top 10px center", "box-shadow: inset",
		"text-shadow: 1px 1px 1px 1px red", "margin-inline: 1px 2px 3px", "border-radius: / 1px", "font-family: ,",
	}
	var sb strings.Builder
	sb.WriteString("<!doctype html><html><body>")
	for i, j := range junk {
		fmt.Fprintf(&sb, "<p style=%q class=\"c%d\">x</p>", j, i)
	}
	sb.WriteString("<style>" + strings.Join(junk, "}{") + "</style></body></html>")
	doc, _ := styled(t, sb.String(), testEnv)
	if Of(doc.Body()) == nil {
		t.Fatal("no body style")
	}
	// Deep nesting.
	deep := "<!doctype html>" + strings.Repeat("<div style='padding:1px; font-size:1.1em'>", 400) + "x"
	doc, _ = styled(t, deep, testEnv)
	if doc.Body() == nil {
		t.Fatal("no body")
	}
}

func TestMask(t *testing.T) {
	doc, _ := styled(t, `<style>
	#a { -webkit-mask: url(a.svg) no-repeat center / 20px; }
	#b { mask-image: url(b.svg); mask-size: contain; mask-repeat: no-repeat; -webkit-mask-position: right 2px top; }
	#c { background: url(c.png); }
	</style><div id=a></div><div id=b></div><div id=c></div>`, css.Env{Width: 800, Height: 600})
	a := sel(t, doc, "#a").Style
	if len(a.Mask) != 1 || !strings.HasSuffix(a.Mask[0].Image.URL, "a.svg") || a.Mask[0].RepeatX != "no-repeat" ||
		a.Mask[0].SizeW != Px(20) || a.Mask[0].PosX != Pct(50) || a.Mask[0].Origin != "border-box" {
		t.Errorf("-webkit-mask: %+v", a.Mask)
	}
	b := sel(t, doc, "#b").Style
	if len(b.Mask) != 1 || b.Mask[0].SizeKw != "contain" || b.Mask[0].RepeatY != "no-repeat" || b.Mask[0].PosY.Resolve(100) != 0 || b.Mask[0].PosX.Resolve(100) != 98 {
		t.Errorf("mask-*: %+v", b.Mask)
	}
	if c := sel(t, doc, "#c").Style; len(c.Mask) != 0 || len(c.Background.Layers) != 1 {
		t.Errorf("background made a mask: %+v %+v", c.Mask, c.Background.Layers)
	}
}

// clip: rect() clips an absolutely positioned box, as an inset of its
// border box (right and bottom from its left and top): skip links are
// hidden with rect(1px,1px,1px,1px) until focused. A box in flow isn't
// clipped.
func TestClipRect(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
#a { position: absolute; clip: rect(1px,1px,1px,1px) }
#b { position: absolute; clip: rect(2px 30px auto 4px) }
#c { clip: rect(1px,1px,1px,1px) }
#d { position: fixed; clip: rect(0, 10px, 5px, 0); clip-path: inset(3px) }
</style></head><body><p id=a>a<p id=b>b<p id=c>c<p id=d>d`, testEnv)
	inset := func(id string) string {
		ci := sel(t, doc, id).ClipInset
		if ci == nil {
			return "none"
		}
		// The insets of a box 100x50.
		return fmt.Sprintf("%g %g %g %g", ci.Inset[0].Resolve(50), ci.Inset[1].Resolve(100), ci.Inset[2].Resolve(50), ci.Inset[3].Resolve(100))
	}
	for id, want := range map[string]string{"#a": "1 99 49 1", "#b": "2 70 0 4", "#c": "none", "#d": "3 3 3 3"} {
		if got := inset(id); got != want {
			t.Errorf("%s: inset %s, want %s", id, got, want)
		}
	}
}

// Custom properties are layered: an element setting a few shares the
// rest with its parent rather than copying them, and its own hide the
// parent's (initial, or invalid where computed: a cycle).
func TestCustomsShared(t *testing.T) {
	var root strings.Builder
	for i := range 500 {
		fmt.Fprintf(&root, "--v%d: %dpx; ", i, i)
	}
	doc, _ := styled(t, `<style>:root { `+root.String()+` --c: red }
#a { --mine: var(--v7); }
#b { --v1: initial; --x: var(--y); --y: var(--x); --c: inherit }
#d { --mine: 3px; }</style><div id=a><p id=b>x</p><p id=d>y</p></div>`, testEnv)
	html, a, b, d := sel(t, doc, "html"), sel(t, doc, "#a"), sel(t, doc, "#b"), sel(t, doc, "#d")
	if a.Custom.parent != html.Custom || len(a.Custom.own) != 1 {
		t.Fatalf("#a's layer: %d own, over the root's: %v", len(a.Custom.own), a.Custom.parent == html.Custom)
	}
	get := func(c *Computed, k string) string {
		v, ok := c.Custom.Get(k)
		if !ok {
			return "-"
		}
		return css.Serialize(v)
	}
	for _, c := range []struct {
		c    *Computed
		k, w string
	}{
		{a, "--mine", "7px"}, {a, "--v499", "499px"}, {b, "--v1", "-"}, {b, "--v2", "2px"},
		{b, "--x", "-"}, {b, "--c", "red"}, {b, "--mine", "7px"}, {d, "--mine", "3px"}, {html, "--mine", "-"},
	} {
		if got := get(c.c, c.k); got != c.w {
			t.Errorf("%s = %q, want %q", c.k, got, c.w)
		}
	}
	if n := b.Custom.Len(); n != 500+1+1-1 {
		t.Errorf("#b has %d", n)
	}
	if !customsSame(a.Custom, a.Custom.flat()) || customsSame(a.Custom, d.Custom) {
		t.Error("customsSame")
	}
}

// customsDiff goes by layers: a value changed on the root differs below
// it, but not where a layer sets that name itself; one taken away
// (gone) is a difference too, and the answers match flattening's.
func TestCustomsDiffLayers(t *testing.T) {
	v := css.Tokenize
	layer := func(p *Customs, own map[string]string, gone ...string) *Customs {
		c := &Customs{parent: p, own: map[string][]css.Token{}}
		for k, s := range own {
			c.own[k] = v(s)
		}
		for _, k := range gone {
			if c.gone == nil {
				c.gone = map[string]bool{}
			}
			c.gone[k] = true
		}
		return c
	}
	rootA := layer(nil, map[string]string{"--x": "1", "--y": "2", "--w": "4"})
	rootB := layer(nil, map[string]string{"--x": "1", "--y": "9", "--w": "4"})
	keys := func(d map[string]bool) string { return strings.Join(slices.Sorted(maps.Keys(d)), ",") }
	memo := customDiffs{}
	for _, c := range []struct {
		name string
		a, b *Customs
		want string
	}{
		{"root", rootA, rootB, "--y"},
		{"child under", layer(rootA, map[string]string{"--z": "3"}), layer(rootB, map[string]string{"--z": "3"}), "--y"},
		{"child sets it", layer(rootA, map[string]string{"--y": "5"}), layer(rootB, map[string]string{"--y": "5"}), ""},
		{"child takes it away", layer(rootA, nil, "--y"), layer(rootB, nil, "--y"), ""},
		{"grandchild", layer(layer(rootA, map[string]string{"--z": "3"}), map[string]string{"--q": "1"}),
			layer(layer(rootB, map[string]string{"--z": "3"}), map[string]string{"--q": "1"}), "--y"},
		{"one parent", layer(rootA, map[string]string{"--z": "3"}), layer(rootA, map[string]string{"--z": "4", "--w": "4"}), "--z"},
		{"one parent, gone", layer(rootA, nil, "--x"), layer(rootA, map[string]string{"--k": "1"}), "--k,--x"},
		{"layers differ", layer(rootA, map[string]string{"--z": "3"}), layer(rootB, map[string]string{"--z": "4"}), "--y,--z"},
		{"nil", nil, rootA, "--w,--x,--y"},
	} {
		got := keys(customsDiff(c.a, c.b, memo))
		flat := keys(customsDiff(c.a.flat(), c.b.flat(), nil))
		if got != c.want || flat != c.want {
			t.Errorf("%s: differ in %q (flattened %q), want %q", c.name, got, flat, c.want)
		}
	}
}

// Shadow trees that use the same sheets share their rules (a page's
// components are many instances of a few), and each tree's sheets still
// cascade in its own order.
func TestSharedShadowSheets(t *testing.T) {
	src := `<div id=a><template shadowrootmode=open><p>x</p></template></div>` +
		`<div id=b><template shadowrootmode=open><p>x</p></template></div>` +
		`<div id=c><template shadowrootmode=open><style>p { font-style: italic }</style><p>x</p></template></div>` +
		`<div id=d><template shadowrootmode=open><style>p { font-style: italic }</style><p>x</p></template></div>`
	doc, err := dom.ParseString(src)
	if err != nil {
		t.Fatal(err)
	}
	host := func(id string) *dom.Node { return doc.Root.Find(func(n *dom.Node) bool { return n.ID() == id }) }
	red, blue := `p { color: rgb(255, 0, 0) }`, `p { color: rgb(0, 0, 255) }`
	host("a").Shadow().ShadowInfo().Adopted = []string{red, blue}
	host("b").Shadow().ShadowInfo().Adopted = []string{blue, red}
	st := New(testEnv)
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	p := func(id string) *Computed {
		return Of(host(id).Shadow().Find(func(n *dom.Node) bool { return n.Tag == "p" }))
	}
	if got := p("a").Color; got != RGB8(0, 0, 255) {
		t.Errorf("a: color %v, want blue (its last sheet)", got)
	}
	if got := p("b").Color; got != RGB8(255, 0, 0) {
		t.Errorf("b: color %v, want red (its last sheet)", got)
	}
	for _, id := range []string{"c", "d"} {
		if p(id).Font.Style != "italic" {
			t.Errorf("%s: not italic", id)
		}
	}
	author := 0
	for _, r := range st.rules {
		if r.origin == Author {
			author++
		}
	}
	if author != 3 {
		t.Errorf("%d author rules, want 3 (each sheet's once)", author)
	}
}

// clip-path's polygon(), circle() and ellipse() are parsed into a shape
// (calc() points too: cricket.com.au's cut corners); one malformed is
// none.
func TestClipShape(t *testing.T) {
	doc, _ := styled(t, `<!doctype html><html><head><style>
#a { clip-path: polygon(0 0,100% 0,100% calc(100% - .8rem),calc(100% - .8rem) 100%,0 100%) }
#b { clip-path: polygon(evenodd, 0 0, 10px 0, 0 10px) }
#c { clip-path: circle(20px at 30px 25%) }
#d { clip-path: ellipse(50% 25%) }
#e { clip-path: circle() }
#f { clip-path: polygon(0 0, 10px) }
</style></head><body><p id=a><p id=b><p id=c><p id=d><p id=e><p id=f>`, testEnv)
	shape := func(id string) string {
		cs := sel(t, doc, id).ClipShape
		if cs == nil {
			return "none"
		}
		// In a box 100x50.
		s := cs.Kind
		if cs.EvenOdd {
			s += " evenodd"
		}
		for _, p := range cs.Points {
			s += fmt.Sprintf(" %g,%g", p[0].Resolve(100), p[1].Resolve(50))
		}
		if cs.Kind != "polygon" {
			s += fmt.Sprintf(" at %g,%g r %g/%s %g/%s", cs.At[0].Resolve(100), cs.At[1].Resolve(50), cs.Radius[0].Resolve(100), cs.Side[0], cs.Radius[1].Resolve(50), cs.Side[1])
		}
		return s
	}
	for id, want := range map[string]string{
		"#a": "polygon 0,0 100,0 100,37.2 87.2,50 0,50", // (.8rem: 12.8px)
		"#b": "polygon evenodd 0,0 10,0 0,10",
		"#c": "circle at 30,12.5 r 20/ 20/",
		"#d": "ellipse at 50,25 r 50/ 12.5/",
		"#e": "circle at 50,25 r 0/closest-side 0/closest-side",
		"#f": "none",
	} {
		if got := shape(id); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
}

// Command webstyle prints the computed styles zeropoint's web engine
// gives a page's elements, or compares them with Chrome's.
//
//	webstyle page.html                       print a table
//	webstyle -inject page.html > probe.html  the page with a script that
//	                                         records Chrome's computed styles
//	webstyle -against dump.html page.html    compare with Chrome's
//	                                         (chrome --dump-dom probe.html)
//
// Only properties whose getComputedStyle value is the computed value are
// compared: widths, and margins that are auto or percentages, are used
// values in Chrome, known only after layout.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"time"

	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"

	"github.com/undefinedopcode/zeropoint/web"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// compared are the properties compared, in Chrome's names.
var compared = []string{
	"display", "position", "float", "visibility", "box-sizing", "color", "background-color",
	"font-family", "font-size", "font-weight", "font-style", "line-height", "letter-spacing",
	"text-align", "text-transform", "text-decoration-line", "white-space-collapse", "text-wrap-mode",
	"vertical-align", "list-style-type", "list-style-position", "overflow-x", "overflow-y", "opacity",
	"border-top-width", "border-right-width", "border-bottom-width", "border-left-width",
	"border-top-style", "border-left-style", "border-top-color", "border-left-color",
	"margin-top", "margin-right", "margin-bottom", "margin-left",
	"padding-top", "padding-right", "padding-bottom", "padding-left",
	"flex-direction", "flex-grow", "flex-shrink", "flex-basis", "justify-content", "align-items",
	"border-collapse", "border-spacing", "z-index", "cursor",
}

const probe = `<script id="__webstyle">
addEventListener('load', () => {
  const props = %s;
  const out = [];
  for (const el of document.querySelectorAll('*')) {
    if (el.id === '__webstyle') continue;
    const cs = getComputedStyle(el);
    const row = {"data-ws": el.getAttribute('data-ws') || ''};
    for (const p of props) row[p] = cs.getPropertyValue(p);
    const r = el.getBoundingClientRect();
    row["box"] = [r.x + scrollX, r.y + scrollY, r.width, r.height].join(",");
    out.push(row);
  }
  document.documentElement.setAttribute('data-webstyle', JSON.stringify(out));
  document.documentElement.setAttribute('data-webstyle-env', JSON.stringify({
    w: innerWidth, h: innerHeight, dark: matchMedia('(prefers-color-scheme: dark)').matches}));
});
</script>`

func main() {
	inject := flag.Bool("inject", false, "print the page with a probe script for Chrome")
	against := flag.String("against", "", "Chrome's --dump-dom of the probe page, to compare with")
	w := flag.Float64("w", 1024, "viewport width")
	h := flag.Float64("h", 768, "viewport height")
	dark := flag.Bool("dark", false, "prefers-color-scheme: dark")
	quiet := flag.Bool("q", false, "print only the summary line")
	flag.Float64Var(&tol, "tol", 1, "print boxes further than this from Chrome's")
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	raw, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	// Both sides see the page without its scripts (which would change it
	// in Chrome) and with each element numbered, to pair them up.
	src, err := prepare(raw)
	if err != nil {
		fail(err)
	}
	if *inject {
		// The probe may be written elsewhere: relative URLs resolve
		// against the original.
		if u, err := web.ParseLocation(flag.Arg(0)); err == nil && !strings.Contains(strings.ToLower(src), "<base ") {
			if i := strings.Index(strings.ToLower(src), "<head"); i >= 0 {
				if j := strings.IndexByte(src[i:], '>'); j >= 0 {
					i += j + 1
					src = src[:i] + `<base href="` + html.EscapeString(u.String()) + `">` + src[i:]
				}
			}
		}
		js, _ := json.Marshal(compared)
		script := fmt.Sprintf(probe, js)
		if i := strings.LastIndex(strings.ToLower(src), "</body>"); i >= 0 {
			src = src[:i] + script + src[i:]
		} else {
			src += script
		}
		fmt.Print(src)
		return
	}
	var theirs map[string]map[string]string
	if *against != "" {
		var env chromeEnv
		theirs, env, err = chromeRows(*against)
		if err != nil {
			fail(err)
		}
		*w, *h, *dark = env.W, env.H, env.Dark
	}
	doc, err := dom.ParseString(src)
	if err != nil {
		fail(err)
	}
	st := style.New(css.Env{Width: *w, Height: *h, Scale: 1, Dark: *dark})
	docURL, err := web.ParseLocation(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	f := &web.NetFetcher{}
	st.LoadDocument(doc, docURL, func(u string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pu, err := url.Parse(u)
		if err != nil {
			return "", err
		}
		r, err := f.Fetch(ctx, &web.Request{URL: pu})
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		if r.Status >= 400 {
			return "", fmt.Errorf("%s: %d", u, r.Status)
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, web.MaxBody))
		return string(b), err
	})
	tc := time.Now()
	st.Compute(doc)
	if timing {
		fmt.Fprintf(os.Stderr, "style %v\n", time.Since(tc))
	}
	var els []*dom.Node
	doc.Root.Walk(func(n *dom.Node) bool {
		if n.IsElement() {
			els = append(els, n)
		}
		return true
	})
	if *against == "" {
		for _, n := range els {
			c := style.Of(n)
			fmt.Printf("%s\n", path(n))
			for _, p := range compared {
				if v, ok := ours(c.Style, p); ok {
					fmt.Printf("  %s: %s\n", p, v)
				}
			}
		}
		return
	}
	total, bad, unpaired := 0, 0, 0
	byProp := map[string]int{}
	for i := range els {
		row, ok := theirs[els[i].Attr("data-ws")]
		if !ok {
			unpaired++
			continue
		}
		c := style.Of(els[i])
		for _, p := range compared {
			v, ok := ours(c.Style, p)
			if !ok {
				continue
			}
			want := row[p]
			total++
			if !same(p, v, want) {
				bad++
				byProp[p]++
				if !*quiet {
					fmt.Printf("%-40s %-22s ours %-28q chrome %q\n", path(els[i]), p, v, want)
				}
			}
		}
	}
	var props []string
	for p := range byProp {
		props = append(props, p)
	}
	sort.Slice(props, func(i, j int) bool { return byProp[props[i]] > byProp[props[j]] })
	var parts []string
	for _, p := range props {
		parts = append(parts, fmt.Sprintf("%s %d", p, byProp[p]))
	}
	note := ""
	if unpaired > 0 {
		note = fmt.Sprintf(" [%d elements not in Chrome's DOM]", unpaired)
	}
	fmt.Printf("%s: %d of %d values match (%.1f%%)%s %s\n", flag.Arg(0), total-bad, total,
		100*float64(total-bad)/math.Max(1, float64(total)), note, strings.Join(parts, ", "))
	compareLayout(doc, docURL, els, theirs, float32(*w), float32(*h), *quiet)
}

var tol float64
var timing = os.Getenv("WEBSTYLE_TIME") != ""

// compareLayout lays the page out and compares each element's border box
// with Chrome's getBoundingClientRect.
func compareLayout(doc *dom.Document, docURL *url.URL, els []*dom.Node, theirs map[string]map[string]string, w, h float32, quiet bool) {
	t0 := time.Now()
	base := style.DocumentBase(doc, docURL)
	// Chrome's boxes come from the page with scripting on, where
	// noscript shows nothing: ours too, to compare like with like.
	var noscript []*dom.Node
	doc.Root.Walk(func(n *dom.Node) bool {
		if n.IsElement() && n.Tag == "noscript" {
			noscript = append(noscript, n)
			return false
		}
		return true
	})
	for _, n := range noscript {
		n.Parent.RemoveChild(n)
	}
	root := layout.Build(doc, func(s string) string {
		if base == nil {
			return s
		}
		if u, err := base.Parse(s); err == nil {
			return u.String()
		}
		return s
	})
	imgs := imageSizes(root)
	l := &layout.Layout{Text: text.New(1024, nil), Quirks: doc.Quirks, Images: func(u string) (int, int, bool) {
		sz, ok := imgs[u]
		return sz[0], sz[1], ok && sz[0] >= 0
	}}
	if p := os.Getenv("WEBSTYLE_PROF"); p != "" {
		// A CPU profile of laying it out (a few times, for samples).
		f, err := os.Create(p)
		if err == nil {
			pprof.StartCPUProfile(f)
			for range 3 {
				l.Run(root, w, h)
			}
			pprof.StopCPUProfile()
			f.Close()
		}
	}
	t1 := time.Now()
	page := l.Run(root, w, h)
	t2 := time.Now()
	page = l.Run(root, w, h)
	if timing {
		fmt.Fprintf(os.Stderr, "build %v, layout %v, again %v\n", t1.Sub(t0), t2.Sub(t1), time.Since(t2))
	}
	rects := page.Rects()
	total, near, close1 := 0, 0, 0
	var worst []string
	for _, n := range els {
		row, ok := theirs[n.Attr("data-ws")]
		if !ok || n.Tag == "br" || n.Tag == "wbr" {
			continue
		}
		var c [4]float64
		parts := strings.Split(row["box"], ",")
		if len(parts) != 4 {
			continue
		}
		for i, p := range parts {
			c[i], _ = strconv.ParseFloat(p, 64)
		}
		o, mine := rects[n]
		if !mine && c[2] == 0 && c[3] == 0 {
			continue // neither has a box
		}
		total++
		d := 0.0
		for i := range 4 {
			d = math.Max(d, math.Abs(float64(o[i])-c[i]))
		}
		if !mine {
			d = math.Max(c[2], c[3]) + 1000
		}
		switch {
		case d <= 1:
			close1++
			near++
		case d <= 4:
			near++
		}
		if d > tol && !quiet {
			worst = append(worst, fmt.Sprintf("box %-40s ours %6.1f %6.1f %6.1f %6.1f  chrome %6.1f %6.1f %6.1f %6.1f",
				path(n), o[0], o[1], o[2], o[3], c[0], c[1], c[2], c[3]))
		}
	}
	for _, s := range worst {
		fmt.Println(s)
	}
	fmt.Printf("%s: layout: %d of %d boxes within 1px (%.1f%%), %d within 4px (%.1f%%)\n", flag.Arg(0), close1, total,
		100*float64(close1)/math.Max(1, float64(total)), near, 100*float64(near)/math.Max(1, float64(total)))
}

// imageSizes reads the natural sizes of the images a page shows from
// their files (http ones aren't fetched).
func imageSizes(root *layout.Box) map[string][2]int {
	out := map[string][2]int{}
	var walk func(b *layout.Box)
	walk = func(b *layout.Box) {
		if b == nil {
			return
		}
		if r := b.Replaced; r != nil && r.URL != "" {
			if _, ok := out[r.URL]; !ok {
				if u, err := url.Parse(r.URL); err == nil && u.Scheme == "file" {
					out[r.URL] = [2]int{-1, 0} // couldn't be loaded, unless…
					if data, err := os.ReadFile(u.Path); err == nil {
						if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
							out[r.URL] = [2]int{cfg.Width, cfg.Height}
						} else if d, err := svg.Parse(data); err == nil {
							w, h, ok := d.Size()
							if !ok {
								w, h = 300, 150
								if r := d.Ratio(); r > 0 {
									h = w / r
								}
							}
							out[r.URL] = [2]int{int(w + 0.5), int(h + 0.5)}
						}
					}
				}
			}
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	return out
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "webstyle:", err)
	os.Exit(1)
}

func path(n *dom.Node) string {
	var parts []string
	for x := n; x != nil && x.IsElement(); x = x.ParentElement() {
		p := x.Tag
		if id := x.ID(); id != "" {
			p += "#" + id
		} else if c := x.Classes(); len(c) > 0 {
			p += "." + c[0]
		}
		parts = append([]string{p}, parts...)
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, ">")
}

// chromeEnv is the viewport and colour scheme Chrome had.
type chromeEnv struct {
	W, H float64
	Dark bool
}

// chromeRows reads Chrome's computed styles from its dump of the probe
// page, by element number.
func chromeRows(file string) (map[string]map[string]string, chromeEnv, error) {
	var env chromeEnv
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, env, err
	}
	doc, err := dom.ParseString(string(b))
	if err != nil {
		return nil, env, err
	}
	data := doc.DocumentElement().Attr("data-webstyle")
	if data == "" {
		return nil, env, fmt.Errorf("%s: no data-webstyle (did the probe run?)", file)
	}
	var rows []map[string]string
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		return nil, env, err
	}
	if err := json.Unmarshal([]byte(doc.DocumentElement().Attr("data-webstyle-env")), &env); err != nil {
		return nil, env, err
	}
	out := map[string]map[string]string{}
	for _, r := range rows {
		if k := r["data-ws"]; k != "" {
			out[k] = r
		}
	}
	return out, env, nil
}

// prepare is the page without scripts, its elements numbered (data-ws).
func prepare(src []byte) (string, error) {
	root, err := html.Parse(bytes.NewReader(src))
	if err != nil {
		return "", err
	}
	n := 0
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; {
			next := c.NextSibling
			if c.Type == html.ElementNode && c.DataAtom == atom.Script {
				x.RemoveChild(c)
			} else {
				if c.Type == html.ElementNode {
					c.Attr = append(c.Attr, html.Attribute{Key: "data-ws", Val: strconv.Itoa(n)})
					n++
				}
				walk(c)
			}
			c = next
		}
	}
	walk(root)
	var sb strings.Builder
	if err := html.Render(&sb, root); err != nil {
		return "", err
	}
	return sb.String(), nil
}

func px(f float32) string { return strconv.FormatFloat(float64(f), 'f', -1, 32) + "px" }

// ours is our value for a property in Chrome's form; false to skip it.
func ours(s *style.Style, p string) (string, bool) {
	side := func(name string) int {
		for i, n := range []string{"top", "right", "bottom", "left"} {
			if strings.Contains(name, n) {
				return i
			}
		}
		return 0
	}
	fixed := func(l style.Length) (string, bool) {
		if l.Kind != style.Fixed || l.HasPct() {
			return "", false
		}
		return px(l.Px), true
	}
	switch p {
	case "display":
		return s.Display.String(), true
	case "position":
		return s.Position, true
	case "float":
		return s.Float, true
	case "visibility":
		return s.Visibility, true
	case "box-sizing":
		return s.BoxSizing, true
	case "color":
		return s.Color.String(), true
	case "background-color":
		return s.Background.Color.String(), true
	case "font-family":
		return strings.Join(s.Font.Families, ", "), true
	case "font-size":
		return px(s.Font.Size), true
	case "font-weight":
		return strconv.Itoa(s.Font.Weight), true
	case "font-style":
		return s.Font.Style, true
	case "line-height":
		if s.LineHeight.Kind == style.LineNormal {
			return "normal", true
		}
		return px(s.LineHeightPx()), true
	case "letter-spacing":
		if s.LetterSpacing == 0 {
			return "normal", true
		}
		return px(s.LetterSpacing), true
	case "text-align":
		return s.TextAlign, true
	case "text-transform":
		return s.TextTransform, true
	case "text-decoration-line":
		var parts []string
		td := s.TextDecoration
		if td.Underline {
			parts = append(parts, "underline")
		}
		if td.Overline {
			parts = append(parts, "overline")
		}
		if td.LineThrough {
			parts = append(parts, "line-through")
		}
		if parts == nil {
			return "none", true
		}
		return strings.Join(parts, " "), true
	case "white-space-collapse":
		return s.WhiteSpaceCollapse, true
	case "text-wrap-mode":
		if s.TextWrap == "nowrap" {
			return "nowrap", true
		}
		return "wrap", true
	case "vertical-align":
		if s.VerticalAlign.Keyword != "" {
			return s.VerticalAlign.Keyword, true
		}
		return fixed(s.VerticalAlign.Length)
	case "list-style-type":
		if s.ListStyleString {
			return strconv.Quote(s.ListStyleType), true
		}
		return s.ListStyleType, true
	case "list-style-position":
		return s.ListStylePosition, true
	case "overflow-x":
		return s.OverflowX, true
	case "overflow-y":
		return s.OverflowY, true
	case "opacity":
		return strconv.FormatFloat(float64(s.Opacity), 'f', -1, 32), true
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		return px(s.Border[side(p)].Width), true
	case "border-top-style", "border-left-style":
		return s.Border[side(p)].Style, true
	case "border-top-color", "border-left-color":
		return s.Border[side(p)].Color.String(), true
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		return fixed(s.Margin[side(p)])
	case "padding-top", "padding-right", "padding-bottom", "padding-left":
		return fixed(s.Padding[side(p)])
	case "flex-direction":
		return s.FlexDirection, true
	case "flex-grow":
		return strconv.FormatFloat(float64(s.FlexGrow), 'f', -1, 32), true
	case "flex-shrink":
		return strconv.FormatFloat(float64(s.FlexShrink), 'f', -1, 32), true
	case "flex-basis":
		return s.FlexBasis.String(), true
	case "justify-content":
		return s.JustifyContent, true
	case "align-items":
		return s.AlignItems, true
	case "border-collapse":
		if s.BorderCollapse {
			return "collapse", true
		}
		return "separate", true
	case "border-spacing":
		if s.BorderSpacing[0] == s.BorderSpacing[1] {
			return px(s.BorderSpacing[0]), true
		}
		return px(s.BorderSpacing[0]) + " " + px(s.BorderSpacing[1]), true
	case "z-index":
		if s.ZAuto {
			return "auto", true
		}
		return strconv.Itoa(s.ZIndex), true
	case "cursor":
		return s.Cursor, true
	}
	return "", false
}

// same compares values loosely: numbers within rounding, colours within
// a step, font families without quotes.
func same(p, a, b string) bool {
	if a == b {
		return true
	}
	// Chrome names the default font it resolved serif to.
	if p == "font-family" && (a == "serif" && b == `"Times New Roman"` || a == "system-ui" && b == "Arial") {
		return true
	}
	if p == "text-align" && strings.TrimPrefix(a, "-webkit-") == strings.TrimPrefix(b, "-webkit-") {
		return true
	}
	if p == "font-family" {
		norm := func(s string) string {
			s = strings.ReplaceAll(strings.ToLower(s), `"`, "")
			return strings.ReplaceAll(s, ", ", ",")
		}
		return norm(a) == norm(b)
	}
	if p == "text-align" && a == "center" && (b == "-internal-center" || b == "-webkit-center") {
		return true
	}

	if strings.Contains(p, "color") {
		ca, ok1 := style.ParseColor(a)
		cb, ok2 := style.ParseColor(b)
		if ok1 && ok2 {
			d := func(x, y float32) bool { return math.Abs(float64(x-y)) > 1.01/255 }
			return !(d(ca.R, cb.R) || d(ca.G, cb.G) || d(ca.B, cb.B) || math.Abs(float64(ca.A-cb.A)) > 0.01)
		}
	}
	na, oka := nums(a)
	nb, okb := nums(b)
	if !oka || !okb || len(na) != len(nb) {
		return false
	}
	tol := 0.05
	if strings.HasPrefix(a, "rgb") {
		tol = 1.01
	}
	for i := range na {
		t := tol
		if strings.HasPrefix(a, "rgba") && i == 3 {
			t = 0.01
		}
		if math.Abs(na[i]-nb[i]) > t {
			return false
		}
	}
	// The words around the numbers must match too.
	strip := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' || r == '.' || r == '-' {
				return -1
			}
			return r
		}, s)
	}
	sa, sb := strip(a), strip(b)
	return sa == sb || strings.ReplaceAll(sa, "rgba", "rgb") == strings.ReplaceAll(sb, "rgba", "rgb")
}

func nums(s string) ([]float64, bool) {
	var out []float64
	f := strings.FieldsFunc(s, func(r rune) bool { return !(r >= '0' && r <= '9' || r == '.' || r == '-') })
	for _, x := range f {
		v, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return nil, false
		}
		out = append(out, v)
	}
	return out, len(out) > 0
}

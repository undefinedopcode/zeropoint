package style

import (
	"bytes"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	zcss "github.com/undefinedopcode/zeropoint/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// hints are the declarations HTML's presentational attributes make
// (bgcolor, width, align…): author-level, below every author rule.
func hints(n *dom.Node, env css.Env) []css.Decl {
	if n.Namespace == "svg" {
		out := svgPaintHints(n)
		if n.Tag == "svg" {
			out = append(out, svgHints(n)...)
		}
		return out
	}
	if n.Namespace == "math" {
		return mathHints(n)
	}
	// (A cell takes its table's cellpadding and border with no
	// attributes of its own.)
	if n.Namespace != "" {
		return nil
	}
	if len(n.Attrs) == 0 {
		switch n.Atom {
		case atom.Td, atom.Th, atom.Thead, atom.Tbody, atom.Tfoot, atom.Colgroup, atom.Bdi:
		case atom.Img:
			if n.Parent == nil || !n.Parent.Is(atom.Picture) {
				return nil
			}
		case atom.Body:
			if n.Doc().FrameEl == nil {
				return nil
			}
		default:
			return nil
		}
	}
	var out []css.Decl
	add := func(name, value string) {
		v := css.TrimWS(css.Tokenize(value))
		if len(v) > 0 {
			out = append(out, css.Decl{Name: name, Value: v})
		}
	}
	addLength := func(name, v string, zeroOK bool) {
		if l := htmlLength(v, zeroOK); l != "" {
			add(name, l)
		}
	}
	addPixels := func(name, v string) {
		if n, ok := htmlInt(v); ok {
			add(name, strconv.Itoa(n)+"px")
		}
	}
	addColor := func(name, v string) {
		if c := htmlColor(v); c != "" {
			add(name, c)
		}
	}
	a := n.Atom
	attrs := n.Attrs
	if a == atom.Img && n.Parent != nil && n.Parent.Is(atom.Picture) && PictureSource != nil {
		// (a size said on the <source> it shows is its own)
		if src := PictureSource(n, env); src != nil && (src.HasAttr("width") || src.HasAttr("height")) {
			attrs = slices.DeleteFunc(slices.Clone(attrs), func(at dom.Attr) bool { return at.Name == "width" || at.Name == "height" })
			for _, name := range []string{"width", "height"} {
				if src.HasAttr(name) {
					attrs = append(attrs, dom.Attr{Name: name, Value: src.Attr(name)})
				}
			}
		}
	}
	for _, at := range attrs {
		v := at.Value
		switch at.Name {
		case "bgcolor":
			switch a {
			case atom.Body, atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th, atom.Marquee:
				addColor("background-color", v)
			}
		case "clear":
			if a == atom.Br {
				switch k := strings.ToLower(v); k {
				case "left", "right", "both", "none":
					add("clear", k)
				case "all":
					add("clear", "both")
				}
			}
		case "background":
			switch a {
			case atom.Body, atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th:
				if v = strings.TrimSpace(v); v != "" {
					if d := n.Doc(); d != nil && d.Charset != "" && d.Charset != "utf-8" {
						v = wurl.LookupEncoding(d.Charset).InQuery(v)
					}
					add("background-image", "url("+strconv.Quote(v)+")")
				}
			}
		case "text":
			if a == atom.Body {
				addColor("color", v)
			}
		case "color":
			switch a {
			case atom.Font, atom.Basefont:
				addColor("color", v)
			case atom.Hr:
				add("border-style", "solid")
				addColor("border-color", v)
				addColor("background-color", v)
			}
		case "face":
			if a == atom.Font {
				add("font-family", v) // (a list as CSS has it)
			}
		case "size":
			switch a {
			case atom.Font:
				if s := fontSizeAttr(v); s != "" {
					add("font-size", s)
				}
			case atom.Hr:
				if n, _ := HTMLInteger(v); n <= 1 {
					add("border-bottom-width", "0")
				} else {
					add("height", strconv.Itoa(n-2)+"px")
				}
			}
		case "align":
			k := strings.ToLower(strings.TrimSpace(v))
			switch a {
			case atom.Img, atom.Object, atom.Embed, atom.Iframe, atom.Input:
				switch k {
				case "left", "right":
					add("float", k)
				case "top", "middle", "bottom", "baseline", "texttop", "absmiddle", "absbottom":
					m := map[string]string{"top": "top", "middle": "middle", "bottom": "baseline", "baseline": "baseline",
						"texttop": "text-top", "absmiddle": "middle", "absbottom": "bottom"}
					add("vertical-align", m[k])
				}
			case atom.Table:
				switch k {
				case "left", "right":
					add("float", k)
				case "center":
					add("margin-inline", "auto")
				}
			case atom.Hr:
				switch k {
				case "left":
					add("margin-left", "0")
					add("margin-right", "auto")
				case "right":
					add("margin-left", "auto")
					add("margin-right", "0")
				}
			case atom.Caption:
				if k == "bottom" {
					add("caption-side", "bottom")
				} else if k != "" {
					add("text-align", k)
				}
			case atom.Div, atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Legend,
				atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th:
				switch k {
				case "left", "right", "center", "justify":
					if k != "justify" && a != atom.P && a != atom.Legend && !strings.HasPrefix(a.String(), "h") {
						k = "-webkit-" + k
					}
					add("text-align", k)
					if a == atom.Legend && k != "justify" {
						add("justify-self", k)
					}
				case "middle", "absmiddle":
					add("text-align", "-webkit-center")
				}
			}
		case "valign":
			switch a {
			case atom.Col, atom.Colgroup, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th:
				switch k := strings.ToLower(strings.TrimSpace(v)); k {
				case "top", "middle", "bottom", "baseline":
					add("vertical-align", k)
				}
			}
		case "width":
			switch a {
			case atom.Img, atom.Video, atom.Iframe, atom.Embed, atom.Object, atom.Table, atom.Td, atom.Th,
				atom.Col, atom.Colgroup, atom.Hr, atom.Pre, atom.Marquee:
				addLength("width", v, a != atom.Td && a != atom.Th && a != atom.Table)
			case atom.Input:
				if strings.EqualFold(n.Attr("type"), "image") {
					addLength("width", v, true)
				}
			}
		case "height":
			switch a {
			case atom.Img, atom.Video, atom.Iframe, atom.Embed, atom.Object, atom.Table, atom.Td, atom.Th, atom.Tr,
				atom.Thead, atom.Tbody, atom.Tfoot, atom.Marquee:
				addLength("height", v, a != atom.Td && a != atom.Th)
			case atom.Input:
				if strings.EqualFold(n.Attr("type"), "image") {
					addLength("height", v, true)
				}
			}
		case "hspace":
			if a == atom.Input && !strings.EqualFold(n.Attr("type"), "image") {
				continue
			}
			switch a {
			case atom.Input, atom.Marquee:
				addLength("margin-left", v, true)
				addLength("margin-right", v, true)
			case atom.Img, atom.Object, atom.Embed, atom.Iframe:
				addLength("margin-left", v, true)
				addLength("margin-right", v, true)
			}
		case "vspace":
			if a == atom.Input && !strings.EqualFold(n.Attr("type"), "image") {
				continue
			}
			switch a {
			case atom.Input, atom.Marquee:
				addLength("margin-top", v, true)
				addLength("margin-bottom", v, true)
			case atom.Img, atom.Object, atom.Embed, atom.Iframe:
				addLength("margin-top", v, true)
				addLength("margin-bottom", v, true)
			}
		case "border":
			switch a {
			case atom.Input, atom.Img, atom.Object:
				if a == atom.Input && !strings.EqualFold(n.Attr("type"), "image") {
					break
				}
				if w, ok := htmlInt(v); ok {
					add("border-width", strconv.Itoa(w)+"px")
					add("border-style", "solid")
				}
			case atom.Table:
				if w := tableBorder(n); w > 0 && !tableFrames(n) {
					add("border-width", strconv.Itoa(w)+"px")
					if n.Attr("bordercolor") != "" {
						add("border-style", "solid")
					} else {
						add("border-style", "outset")
					}
				}
			}
		case "bordercolor":
			switch a {
			case atom.Table, atom.Thead, atom.Tbody, atom.Tfoot, atom.Tr, atom.Td, atom.Th, atom.Frameset:
				addColor("border-color", v)
			}
		case "frame":
			if a == atom.Table && tableFrames(n) {
				var side [4]string
				for i := range side {
					side[i] = "hidden"
				}
				for _, i := range frameSides[strings.ToLower(v)] {
					side[i] = "solid"
				}
				add("border-width", "1px")
				add("border-style", strings.Join(side[:], " "))
			}
		case "rules":
			if a == atom.Table && tableRules(n) != "" {
				add("border-collapse", "collapse")
				if tableBorder(n) == 0 && !tableFrames(n) {
					add("border-style", "hidden") // (wins over the cells')
				}
			}
		case "cellspacing":
			if a == atom.Table {
				addLength("border-spacing", v, true)
			}
		case "nowrap":
			if a == atom.Td || a == atom.Th {
				add("white-space", "nowrap")
			}
		case "noshade":
			if a == atom.Hr {
				add("border-style", "solid")
				if !n.HasAttr("color") {
					add("background-color", "gray")
				}
			}
		case "start":
			if a == atom.Ol {
				if n, ok := HTMLInteger(v); ok {
					add("counter-reset", "list-item "+strconv.Itoa(n-1))
				}
			}
		case "frameborder":
			if n.Is(atom.Iframe) {
				if on, _ := HTMLInteger(v); on == 0 { // (a word too)
					add("border-width", "0")
				}
			}
		case "marginwidth", "leftmargin", "rightmargin":
			if a == atom.Body {
				addPixels("margin-left", v)
				addPixels("margin-right", v)
			}
		case "marginheight", "topmargin", "bottommargin":
			if a == atom.Body {
				addPixels("margin-top", v)
				addPixels("margin-bottom", v)
			}
		}
	}
	if f := n.Doc().FrameEl; f != nil && n.Atom == atom.Body {
		// (the iframe's margins, where the body doesn't say its own)
		if v := f.Attr("marginwidth"); v != "" && !n.HasAttr("marginwidth") {
			addPixels("margin-left", v)
			addPixels("margin-right", v)
		}
		if v := f.Attr("marginheight"); v != "" && !n.HasAttr("marginheight") {
			addPixels("margin-top", v)
			addPixels("margin-bottom", v)
		}
	}
	if n.HasAttr("dir") || n.Is(atom.Bdi) || n.Is(atom.Input) {
		if d := css.OwnDir(n); d != "" {
			add("direction", d)
		}
	}
	// What the table says of its parts: their padding and borders.
	switch a {
	case atom.Td, atom.Th:
		t := tableOf(n)
		if t == nil {
			break
		}
		if p := t.Attr("cellpadding"); p != "" {
			addPixels("padding", p)
		}
		sides, line := "", "1px solid"
		switch tableRules(t) {
		case "none", "groups":
		case "rows":
			sides = "border-block"
		case "cols":
			sides = "border-inline"
		case "all":
			sides = "border"
		default:
			if tableBorder(t) == 0 {
				break
			}
			sides = "border"
			if t.Attr("bordercolor") == "" {
				line = "1px inset"
			}
		}
		if sides != "" {
			add(sides, line)
			if c := t.Attr("bordercolor"); c != "" && !n.HasAttr("bordercolor") {
				addColor("border-color", c)
			}
		}
	case atom.Thead, atom.Tbody, atom.Tfoot:
		if t := tableOf(n); t != nil && tableRules(t) == "groups" {
			add("border-block-width", "1px")
			add("border-block-style", "solid")
		}
	case atom.Colgroup:
		if t := tableOf(n); t != nil && tableRules(t) == "groups" {
			add("border-inline", "1px solid")
		}
	}
	return out
}

// tableAttrs are the attributes of a table that style its parts.
var tableAttrs = map[string]bool{"cellpadding": true, "border": true, "bordercolor": true, "rules": true}

// tableBorder is the width a table's border attribute gives it: 1 if it
// doesn't say one, and 0 with no attribute.
func tableBorder(t *dom.Node) int {
	if !t.HasAttr("border") {
		return 0
	}
	if n, ok := HTMLInteger(t.Attr("border")); ok && n >= 0 {
		return n
	}
	return 1
}

// frameSides are the sides a table's frame attribute draws (top, right,
// bottom, left).
var frameSides = map[string][]int{"void": nil, "above": {0}, "below": {2}, "hsides": {0, 2}, "lhs": {3}, "rhs": {1}, "vsides": {1, 3},
	"box": {0, 1, 2, 3}, "border": {0, 1, 2, 3}}

func tableFrames(t *dom.Node) bool {
	_, ok := frameSides[strings.ToLower(t.Attr("frame"))]
	return ok
}

// tableRules is a table's rules attribute, "" if it isn't one of them.
func tableRules(t *dom.Node) string {
	switch r := strings.ToLower(t.Attr("rules")); r {
	case "none", "groups", "rows", "cols", "all":
		return r
	}
	return ""
}

func tableOf(cell *dom.Node) *dom.Node {
	for p := cell.ParentElement(); p != nil; p = p.ParentElement() {
		if p.Is(atom.Table) {
			return p
		}
	}
	return nil
}

// htmlLength reads an HTML dimension attribute (digits, maybe a
// percentage) as CSS, or "".
func htmlLength(v string, zeroOK bool) string {
	v = strings.TrimSpace(v)
	digit := func(i int) bool { return i < len(v) && v[i] >= '0' && v[i] <= '9' }
	if !digit(0) {
		return ""
	}
	i := 0
	for digit(i) {
		i++
	}
	if i < len(v) && v[i] == '.' {
		for i++; digit(i); i++ {
		}
	}
	f, err := strconv.ParseFloat(v[:i], 64)
	if err != nil || f == 0 && !zeroOK {
		return ""
	}
	num := strconv.FormatFloat(f, 'f', -1, 64)
	if i < len(v) && v[i] == '%' {
		return num + "%"
	}
	return num + "px"
}

// PictureSource is the <source> of its <picture> an <img> shows, or nil
// (layout's, which chooses it).
var PictureSource func(img *dom.Node, env css.Env) *dom.Node

// HTMLInteger reads an attribute's whole number (HTML's rules: what's
// after it doesn't count).
func HTMLInteger(v string) (int, bool) {
	v = strings.TrimLeft(v, " \t\n\f\r")
	neg := strings.HasPrefix(v, "-")
	if neg {
		v = v[1:]
		if strings.HasPrefix(v, "+") {
			return 0, false
		}
	}
	n, ok := htmlInt(v)
	if neg {
		n = -n
	}
	return n, ok
}

// htmlInt reads an attribute's whole number, not negative (HTML's rules:
// what's after it doesn't count).
func htmlInt(v string) (int, bool) {
	v = strings.TrimPrefix(strings.TrimLeft(v, " \t\n\f\r"), "+")
	i := 0
	for i < len(v) && v[i] >= '0' && v[i] <= '9' {
		i++
	}
	n, err := strconv.Atoi(v[:i])
	return n, err == nil
}

// HTMLColor is the colour a legacy colour attribute says.
func HTMLColor(v string) (Color, bool) {
	if v = htmlColor(v); v == "" {
		return Color{}, false
	}
	return ParseColor(v)
}

// htmlColor reads a legacy colour attribute as CSS, or "".
func htmlColor(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "transparent") {
		return ""
	}
	if kw := strings.ToLower(v); len(kw) == len(v) && strings.Trim(kw, "abcdefghijklmnopqrstuvwxyz") == "" && kw != "currentcolor" {
		_, system := systemColors[kw]
		if _, ok := zcss.ParseColor(kw); ok && !system {
			return kw
		}
	}
	hex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	if len(v) == 4 && v[0] == '#' && hex(v[1]) && hex(v[2]) && hex(v[3]) {
		return v
	}
	// Anything is a colour: what isn't a hex digit is a 0, and a third of
	// it all is for each of red, green and blue.
	var d []byte
	for i, r := range v {
		if len(d) >= 128 {
			break
		}
		switch {
		case r > 0xffff:
			d = append(d, '0', '0')
		case i == 0 && r == '#':
			d = append(d, '#')
		case r < 128 && hex(byte(r)):
			d = append(d, byte(r))
		default:
			d = append(d, '0')
		}
	}
	d = bytes.TrimPrefix(d[:min(len(d), 128)], []byte("#"))
	for len(d) == 0 || len(d)%3 != 0 {
		d = append(d, '0')
	}
	n := len(d) / 3
	parts := [3][]byte{d[:n], d[n : 2*n], d[2*n:]}
	for i := range parts {
		parts[i] = parts[i][max(0, n-8):]
	}
	for len(parts[0]) > 2 && parts[0][0] == '0' && parts[1][0] == '0' && parts[2][0] == '0' {
		for i := range parts {
			parts[i] = parts[i][1:]
		}
	}
	out := "#"
	for _, p := range parts {
		if len(p) == 1 {
			out += "0"
		}
		out += string(p[:min(2, len(p))])
	}
	return out
}

// fontSizeAttr maps <font size> (1 to 7, or ±n) to a size keyword.
func fontSizeAttr(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	rel := v[0] == '+' || v[0] == '-'
	n, err := strconv.Atoi(strings.TrimPrefix(v, "+"))
	if err != nil {
		return ""
	}
	if rel {
		n += 3
	}
	n = max(1, min(7, n))
	return [...]string{"", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large"}[n]
}

// svgHints are an <svg>'s width and height attributes, which are
// presentation attributes: CSS widths and heights (a bare number is in
// pixels).
func svgHints(n *dom.Node) []css.Decl {
	var out []css.Decl
	if p := n.Parent; p != nil && p.Namespace == "svg" && p.Tag != "foreignObject" {
		return nil // (one in another has only attributes)
	}
	if t := svgTransformCSS(n.AttrNow("transform")); t != "" {
		out = append(out, css.Decl{Name: "transform", Value: css.Tokenize(t)})
	}
	for _, name := range []string{"width", "height"} {
		v := strings.TrimSpace(n.AttrNow(name))
		if v == "" || strings.EqualFold(v, "auto") {
			continue
		}
		ts := css.TrimWS(css.Tokenize(v))
		if len(ts) != 1 {
			continue
		}
		switch t := ts[0]; t.Kind {
		case css.Number:
			if t.Num < 0 {
				continue
			}
			ts = css.Tokenize(strconv.FormatFloat(t.Num, 'f', -1, 64) + "px")
		case css.Percentage, css.Dimension:
			if t.Num < 0 {
				continue
			}
		default:
			continue
		}
		out = append(out, css.Decl{Name: name, Value: ts})
	}
	return out
}

// svgAttrs are CSS's own properties that are presentation attributes in
// SVG too, and svgLengthAttrs those that are lengths.
var svgAttrs = map[string]bool{"color": true, "cursor": true, "direction": true, "display": true, "font-stretch": true,
	"font-variant": true, "image-rendering": true, "opacity": true, "overflow": true, "pointer-events": true,
	"clip-path": true, "filter": true, "stop-color": true, "stop-opacity": true, "flood-color": true, "flood-opacity": true,
	"lighting-color": true, "mask-type": true, "alignment-baseline": true, "baseline-shift": true, "transform-origin": true,
	"text-decoration": true, "text-overflow": true, "text-rendering": true, "unicode-bidi": true,
	"vector-effect": true, "visibility": true, "writing-mode": true}

var svgLengthAttrs = map[string]bool{"letter-spacing": true, "word-spacing": true}

// svgPaintHints are an SVG element's presentation attributes for its
// paint and font properties (fill="none", font-size="12"…): author-level,
// below every rule.
func svgPaintHints(n *dom.Node) []css.Decl {
	var out []css.Decl
	for _, at := range n.AttrsNow() {
		switch at.Name {
		case "fill":
			switch n.Tag {
			case "animate", "animateMotion", "animateTransform", "set":
				continue // (theirs is another)
			}
		case "font-family", "font-weight", "font-style":
		case "font-size":
			// (A bare number is in user units: px.)
			v := strings.TrimSpace(at.Value)
			if _, err := strconv.ParseFloat(v, 64); err == nil {
				out = append(out, css.Decl{Name: at.Name, Value: css.Tokenize(v + "px")})
				continue
			}
		default:
			if svgLengthAttrs[at.Name] {
				// (user units too)
				v := strings.TrimSpace(at.Value)
				if _, err := strconv.ParseFloat(v, 64); err == nil {
					out = append(out, css.Decl{Name: at.Name, Value: css.Tokenize(v + "px")})
					continue
				}
			} else if svgInherited[at.Name] == nil && !svgAttrs[at.Name] {
				continue
			}
		}
		if v := css.TrimWS(css.Tokenize(at.Value)); len(v) > 0 {
			if at.Name == "transform-origin" {
				for i, t := range v {
					if t.Kind == css.Number { // (user units)
						v[i] = css.Token{Kind: css.Dimension, Num: t.Num, Unit: "px"}
					}
				}
			}
			out = append(out, css.Decl{Name: at.Name, Value: v})
		}
	}
	return out
}

// mathHints are a MathML element's attributes for its style (MathML
// Core): mathcolor, mathbackground, mathsize, dir; an <mspace>'s width,
// height and depth (its box: height+depth tall, depth below the
// baseline); a one-letter <mi>'s italic.
func mathHints(n *dom.Node) []css.Decl {
	var out []css.Decl
	add := func(name, value string) {
		if v := css.TrimWS(css.Tokenize(value)); len(v) > 0 {
			out = append(out, css.Decl{Name: name, Value: v})
		}
	}
	// length is a non-negative CSS length (or percentage), or "".
	length := func(v string) string {
		ts := css.TrimWS(css.Tokenize(strings.TrimSpace(v)))
		if len(ts) != 1 {
			return ""
		}
		switch t := ts[0]; t.Kind {
		case css.Number:
			if t.Num == 0 {
				return "0px"
			}
		case css.Dimension, css.Percentage:
			if t.Num >= 0 {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	for _, at := range n.Attrs {
		v := strings.TrimSpace(at.Value)
		switch at.Name {
		case "mathcolor":
			if c := htmlColor(v); c != "" {
				add("color", c)
			}
		case "mathbackground":
			if c := htmlColor(v); c != "" {
				add("background-color", c)
			}
		case "mathsize":
			if l := length(v); l != "" {
				add("font-size", l)
			}
		case "dir":
			if strings.EqualFold(v, "ltr") || strings.EqualFold(v, "rtl") {
				add("direction", strings.ToLower(v))
			}
		}
	}
	switch n.Tag {
	case "mspace":
		if w := length(n.Attr("width")); w != "" {
			add("width", w)
		}
		h, d := length(n.Attr("height")), length(n.Attr("depth"))
		switch {
		case h != "" && d != "":
			add("height", "calc("+h+" + "+d+")")
		case h != "":
			add("height", h)
		case d != "":
			add("height", d)
		}
		if d != "" {
			add("vertical-align", "calc(-1 * "+d+")")
		}
	case "mo":
		// (the operator dictionary's spacing, for the common operators)
		sp := ""
		switch strings.Map(func(r rune) rune {
			if r >= 0x300 && r <= 0x36f || r >= 0x20d0 && r <= 0x20ff {
				return -1 // (combining marks: ≠ written =\u0338)
			}
			return r
		}, strings.TrimSpace(n.TextContent())) {
		case "+", "-", "\u2212", "\u00b1", "\u2213", "\u00d7", "\u00f7", "\u22c5", "\u2217", "\u2218", "\u2229", "\u222a":
			sp = "0.2222em"
		case "=", "<", ">", "\u2264", "\u2265", "\u2260", "\u2248", "\u2261", "\u221d", "\u2192", "\u2190", "\u2194", "\u21d2", "\u21d4", "\u2208", "\u2209", "\u2282", "\u2286":
			sp = "0.2777em"
		}
		l, r := sp, sp
		if v := length(n.Attr("lspace")); v != "" {
			l = v
		}
		if v := length(n.Attr("rspace")); v != "" {
			r = v
		}
		if l != "" {
			add("padding-left", l)
		}
		if r != "" {
			add("padding-right", r)
		}
	case "mi":
		if t := []rune(strings.TrimSpace(n.TextContent())); len(t) == 1 && n.Attr("mathvariant") == "" {
			add("font-style", "italic")
		}
	}
	return out
}

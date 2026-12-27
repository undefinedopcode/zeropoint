package style

import (
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// hints are the declarations HTML's presentational attributes make
// (bgcolor, width, align…): author-level, below every author rule.
func hints(n *dom.Node) []css.Decl {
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
	if n.Namespace != "" || len(n.Attrs) == 0 && n.Atom != atom.Td && n.Atom != atom.Th && n.Atom != atom.Bdi {
		return nil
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
	addColor := func(name, v string) {
		if c := htmlColor(v); c != "" {
			add(name, c)
		}
	}
	a := n.Atom
	for _, at := range n.Attrs {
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
				addColor("border-color", v)
				addColor("background-color", v)
			}
		case "face":
			if a == atom.Font && strings.TrimSpace(v) != "" {
				var parts []string
				for _, f := range strings.Split(v, ",") {
					if f = strings.TrimSpace(f); f != "" {
						parts = append(parts, strconv.Quote(f))
					}
				}
				add("font-family", strings.Join(parts, ", "))
			}
		case "size":
			switch a {
			case atom.Font:
				if s := fontSizeAttr(v); s != "" {
					add("font-size", s)
				}
			case atom.Hr:
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
					if n == 1 {
						add("border-bottom-width", "0")
					} else {
						add("height", strconv.Itoa(n-2)+"px")
					}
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
			case atom.Img, atom.Video, atom.Iframe, atom.Embed, atom.Object, atom.Table, atom.Td, atom.Th, atom.Tr, atom.Marquee:
				addLength("height", v, a != atom.Td && a != atom.Th && a != atom.Tr && a != atom.Table)
			case atom.Input:
				if strings.EqualFold(n.Attr("type"), "image") {
					addLength("height", v, true)
				}
			}
		case "hspace":
			switch a {
			case atom.Img, atom.Object, atom.Embed, atom.Iframe:
				addLength("margin-left", v, true)
				addLength("margin-right", v, true)
			}
		case "vspace":
			switch a {
			case atom.Img, atom.Object, atom.Embed, atom.Iframe:
				addLength("margin-top", v, true)
				addLength("margin-bottom", v, true)
			}
		case "border":
			switch a {
			case atom.Img, atom.Object:
				if l := htmlLength(v, true); l != "" && !strings.HasSuffix(l, "%") {
					add("border-width", l)
					add("border-style", "solid")
				}
			case atom.Table:
				w := strings.TrimSpace(v)
				if w == "" {
					w = "1"
				}
				if n, err := strconv.Atoi(w); err == nil && n > 0 {
					add("border-width", strconv.Itoa(n)+"px")
					add("border-style", "outset")
					add("border-color", "gray")
				} else if err == nil {
					add("border-width", "0")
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
				add("background-color", "gray")
			}
		case "start":
			if a == atom.Ol {
				if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
					add("counter-reset", "list-item "+strconv.Itoa(n-1))
				}
			}
		case "marginwidth", "leftmargin", "rightmargin":
			if a == atom.Body {
				addLength("margin-left", v, true)
				addLength("margin-right", v, true)
			}
		case "marginheight", "topmargin", "bottommargin":
			if a == atom.Body {
				addLength("margin-top", v, true)
				addLength("margin-bottom", v, true)
			}
		}
	}
	if n.HasAttr("dir") || n.Is(atom.Bdi) || n.Is(atom.Input) {
		if d := css.OwnDir(n); d != "" {
			add("direction", d)
		}
	}
	// cellpadding on the table pads its cells.
	if a == atom.Td || a == atom.Th {
		if t := tableOf(n); t != nil {
			if p := t.Attr("cellpadding"); p != "" {
				addLength("padding", p, true)
			}
			if t.HasAttr("border") && t.Attr("border") != "0" {
				add("border", "1px inset gray")
			}
		}
	}
	return out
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
	i := 0
	for i < len(v) && (v[i] >= '0' && v[i] <= '9' || v[i] == '.') {
		i++
	}
	if i == 0 {
		return ""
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

// htmlColor reads a legacy colour attribute as CSS, or "".
func htmlColor(v string) string {
	v = strings.TrimSpace(v)
	if v == "" || strings.EqualFold(v, "transparent") {
		return ""
	}
	if _, ok := parseColor(css.Tokenize(v), colorCtx{}); ok {
		return v
	}
	// Bare hex without the #.
	h := strings.TrimPrefix(v, "#")
	if len(h) == 3 || len(h) == 6 {
		if _, err := strconv.ParseUint(h, 16, 32); err == nil {
			return "#" + h
		}
	}
	return ""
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

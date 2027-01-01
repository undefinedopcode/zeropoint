package layout

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// ImageSource is the image an <img> shows: the one that's come (n.Shown),
// or else what ChooseSource picks.
func ImageSource(n *dom.Node, env css.Env) (src string, density float64) {
	if n.Shown != nil {
		return n.Shown.URL, n.Shown.Density
	}
	return ChooseSource(n, env)
}

// ChooseSource is the image an <img> asks for, as HTML's source selection
// picks it in env: from its <picture>'s <source>s (the first whose media
// matches and whose type can be shown), else its own srcset and src, the
// candidate whose density is the least at or above the device's. density
// is the chosen image's pixels per CSS pixel, which its natural size is
// divided by. With no viewport in env, it's src (or srcset's first).
func ChooseSource(n *dom.Node, env css.Env) (src string, density float64) {
	src = strings.TrimSpace(n.Attr("src"))
	if env.Width <= 0 {
		if src == "" {
			if cs := parseSrcset(n.Attr("srcset")); len(cs) > 0 {
				src = cs[0].url
			}
		}
		return src, 1
	}
	if c, cs := pictureSource(n, env); c != nil {
		return pick(cs, env)
	}
	if !n.HasAttr("srcset") {
		return src, 1
	}
	cs := candidates(parseSrcset(n.Attr("srcset")), n.Attr("sizes"), src, autoSize(n), env)
	if len(cs) == 0 {
		return src, 1
	}
	return pick(cs, env)
}

// pictureSource is the <source> of its <picture> n shows, and its
// candidates; nil if it shows its own.
func pictureSource(n *dom.Node, env css.Env) (*dom.Node, []srcCandidate) {
	p := n.Parent
	if p == nil || !p.Is(atom.Picture) {
		return nil, nil
	}
	for c := p.FirstChild; c != nil && c != n; c = c.Next {
		if c.Type != dom.ElementNode || !c.Is(atom.Source) || !c.HasAttr("srcset") {
			continue
		}
		if m := strings.TrimSpace(c.Attr("media")); m != "" && !css.ParseMediaList(css.Tokenize(m)).Matches(env) {
			continue
		}
		if t := strings.TrimSpace(c.Attr("type")); t != "" && !ImageTypeShown(t) {
			continue
		}
		if cs := candidates(parseSrcset(c.Attr("srcset")), sourceSizes(c, n), "", autoSize(n), env); len(cs) > 0 {
			return c, cs
		}
	}
	return nil, nil
}

func init() {
	style.PictureSource = func(n *dom.Node, env css.Env) *dom.Node {
		c, _ := pictureSource(n, env)
		return c
	}
}

// PreloadSource is the image an <img> with those attributes would show in
// env.
func PreloadSource(srcset, sizes, src string, env css.Env) string {
	cs := candidates(parseSrcset(srcset), sizes, src, -1, env)
	if len(cs) == 0 {
		return src
	}
	u, _ := pick(cs, env)
	return u
}

// PreloadWidth is how wide such an image is to be, in CSS px, as its
// sizes, or else its width attribute, say; 0 if nothing does.
func PreloadWidth(srcset, sizes, width string, env css.Env) float64 {
	return widthSaid(srcset, sizes, width, -1, env)
}

func widthSaid(srcset, sizes, width string, auto float64, env css.Env) float64 {
	wide := strings.TrimSpace(sizes) != ""
	for _, c := range parseSrcset(srcset) {
		wide = wide || c.w > 0
	}
	if wide && env.Width <= 0 {
		return 0 // (not known yet)
	} else if wide {
		return sourceSize(sizes, auto, env)
	}
	w, _ := strconv.Atoi(strings.TrimSpace(width))
	return float64(max(w, 0))
}

// SourceWidth is how wide the image an <img> asks for is to be (as
// PreloadWidth).
func SourceWidth(n *dom.Node, env css.Env) float64 {
	if c, _ := pictureSource(n, env); c != nil {
		return widthSaid(c.Attr("srcset"), sourceSizes(c, n), "", autoSize(n), env)
	}
	return widthSaid(n.Attr("srcset"), n.Attr("sizes"), n.Attr("width"), autoSize(n), env)
}

// ImageTypeShown says whether a <source>'s type is one images are
// decoded from here.
func ImageTypeShown(t string) bool {
	t, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(t)), ";")
	switch strings.TrimSpace(t) {
	case "image/jpeg", "image/jpg", "image/pjpeg", "image/png", "image/apng", "image/gif",
		"image/webp", "image/avif", "image/jxl", "image/heic", "image/heif", "image/bmp", "image/svg+xml",
		"image/x-icon", "image/vnd.microsoft.icon":
		return true
	}
	return false
}

type srcCandidate struct {
	url     string
	w       float64 // width descriptor, or 0
	density float64 // density descriptor (x: it has one), or 0
	x       bool
}

// parseSrcset parses a srcset as HTML does: URLs (which may hold
// commas) each with descriptors; candidates with bad descriptors are
// dropped.
func parseSrcset(s string) []srcCandidate {
	var out []srcCandidate
	isSpace := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
	i := 0
	for i < len(s) {
		for i < len(s) && (isSpace(s[i]) || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		for i < len(s) && !isSpace(s[i]) {
			i++
		}
		u := s[start:i]
		var descs []string
		if strings.HasSuffix(u, ",") {
			u = strings.TrimRight(u, ",")
		} else {
			// Descriptors, to a comma outside parentheses.
			var cur strings.Builder
			paren := false
			for ; i < len(s); i++ {
				c := s[i]
				if paren {
					cur.WriteByte(c)
					if c == ')' {
						paren = false
					}
					continue
				}
				if c == ',' {
					i++
					break
				}
				if isSpace(c) {
					if cur.Len() > 0 {
						descs = append(descs, cur.String())
						cur.Reset()
					}
					continue
				}
				if c == '(' {
					paren = true
				}
				cur.WriteByte(c)
			}
			if cur.Len() > 0 {
				descs = append(descs, cur.String())
			}
		}
		if u == "" {
			continue
		}
		c := srcCandidate{url: u}
		ok, h := true, false
		for _, d := range descs {
			num, unit := d[:len(d)-1], d[len(d)-1]
			switch unit {
			case 'w':
				v, err := strconv.ParseFloat(num, 64)
				if c.w != 0 || c.x || !validInt(num) || err != nil || v <= 0 {
					ok = false
				}
				c.w = v
			case 'x':
				v, err := strconv.ParseFloat(num, 64)
				if c.w != 0 || c.x || h || !validFloat(num) || err != nil || v < 0 {
					ok = false
				}
				c.density, c.x = v, true
			case 'h': // (a future height descriptor: ignored, with a width)
				if h || c.x || !validInt(num) || strings.Trim(num, "0") == "" {
					ok = false
				}
				h = true
			default:
				ok = false
			}
		}
		if ok && (!h || c.w > 0) {
			out = append(out, c)
		}
	}
	return out
}

// validInt and validFloat are HTML's: digits, with neither a plus nor a
// point without digits after it.
func validInt(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func validFloat(s string) bool {
	s = strings.TrimPrefix(s, "-")
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		if e := s[i+1:]; e == "" || !validInt(strings.TrimPrefix(strings.TrimPrefix(e, "+"), "-")) {
			return false
		}
		s = s[:i]
	}
	if a, b, ok := strings.Cut(s, "."); ok {
		return (a == "" || validInt(a)) && validInt(b)
	}
	return validInt(s)
}

// sourceSizes is <source> c's sizes for n: the image's own auto counts
// for one without any.
func sourceSizes(c, n *dom.Node) string {
	if s := c.Attr("sizes"); s != "" || !AutoSized(n) {
		return s
	}
	return "auto"
}

// candidates gives each candidate its density (a width descriptor's is
// over the source size sizes picks), adding src as 1x if nothing else
// is and no candidate has a width.
func candidates(cs []srcCandidate, sizes, src string, auto float64, env css.Env) []srcCandidate {
	hasW, has1x := false, false
	for _, c := range cs {
		hasW = hasW || c.w > 0
		has1x = has1x || c.w == 0 && (!c.x || c.density == 1)
	}
	var size float64
	if hasW {
		size = sourceSize(sizes, auto, env)
	}
	out := cs[:0:0]
	for _, c := range cs {
		switch {
		case c.w > 0:
			c.density = c.w / size
		case !c.x:
			c.density = 1
		}
		out = append(out, c)
	}
	if src != "" && !has1x && !hasW {
		out = append(out, srcCandidate{url: src, density: 1})
	}
	return out
}

// sourceSize is the width sizes gives the image: the first of its
// sizes whose media condition matches (100vw if none does). auto is what
// "auto" is: the image's width as it's laid out (< 0: it means nothing).
func sourceSize(sizes string, auto float64, env css.Env) float64 {
	for _, part := range css.SplitTop(css.Tokenize(sizes), css.Comma) {
		// The size is the last value; what's before it is the condition.
		ws := style.Words(part)
		if len(ws) == 0 {
			continue
		}
		v := ws[len(ws)-1]
		if len(ws) == 1 && auto >= 0 && len(v) == 1 && v[0].IsIdent("auto") {
			return auto
		}
		px, ok := style.SourceSize(v, env)
		if !ok {
			continue
		}
		if len(ws) > 1 {
			cond := css.TrimWS(part)
			cond = css.TrimWS(cond[:len(cond)-len(v)])
			if !css.MediaCondition(cond, env) {
				continue
			}
		}
		return px
	}
	return env.Width
}

// autoSize is what sizes=auto is for the image n: its width, if it's
// lazy and has been laid out (else -1).
func autoSize(n *dom.Node) float64 {
	if !n.AutoLaid || !AutoSized(n) {
		return -1
	}
	return float64(n.AutoW)
}

// AutoSized says whether n's sizes ask for its width in the layout.
func AutoSized(n *dom.Node) bool {
	if !Lazy(n) {
		return false
	}
	first, _, _ := strings.Cut(n.Attr("sizes"), ",")
	return strings.EqualFold(strings.Trim(first, " \t\r\n\f"), "auto")
}

// pick is the candidate a device of env's scale shows: the least
// density at or above its own, else the greatest.
func pick(cs []srcCandidate, env css.Env) (string, float64) {
	want := max(env.Scale, 1)
	best := -1
	for i, c := range cs {
		if c.density >= want && (best < 0 || cs[best].density < want || c.density < cs[best].density) {
			best = i
		} else if best < 0 || cs[best].density < want && c.density > cs[best].density {
			best = i
		}
	}
	return cs[best].url, cs[best].density
}

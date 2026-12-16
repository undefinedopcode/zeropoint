package layout

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// ImageSource is the image an <img> shows, as HTML's source selection
// picks it in env: from its <picture>'s <source>s (the first whose media
// matches and whose type can be shown), else its own srcset and src, the
// candidate whose density is the least at or above the device's. density
// is the chosen image's pixels per CSS pixel, which its natural size is
// divided by. With no viewport in env, it's src (or srcset's first).
func ImageSource(n *dom.Node, env css.Env) (src string, density float64) {
	src = strings.TrimSpace(n.Attr("src"))
	if env.Width <= 0 {
		if src == "" {
			if cs := parseSrcset(n.Attr("srcset")); len(cs) > 0 {
				src = cs[0].url
			}
		}
		return src, 1
	}
	if p := n.Parent; p != nil && p.Is(atom.Picture) {
		for c := p.FirstChild; c != nil && c != n; c = c.Next {
			if c.Type != dom.ElementNode || !c.Is(atom.Source) || !c.HasAttr("srcset") {
				continue
			}
			if m := strings.TrimSpace(c.Attr("media")); m != "" && !css.ParseMediaList(css.Tokenize(m)).Matches(env) {
				continue
			}
			if t := c.Attr("type"); t != "" && !imageTypeShown(t) {
				continue
			}
			cs := candidates(parseSrcset(c.Attr("srcset")), c.Attr("sizes"), "", env)
			if len(cs) > 0 {
				return pick(cs, env)
			}
		}
	}
	if !n.HasAttr("srcset") {
		return src, 1
	}
	cs := candidates(parseSrcset(n.Attr("srcset")), n.Attr("sizes"), src, env)
	if len(cs) == 0 {
		return src, 1
	}
	return pick(cs, env)
}

// imageTypeShown says whether a <source>'s type is one images are
// decoded from here.
func imageTypeShown(t string) bool {
	t, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(t)), ";")
	switch strings.TrimSpace(t) {
	case "image/jpeg", "image/jpg", "image/pjpeg", "image/png", "image/apng", "image/gif",
		"image/webp", "image/avif", "image/jxl", "image/heic", "image/heif", "image/bmp", "image/svg+xml":
		return true
	}
	return false
}

type srcCandidate struct {
	url     string
	w       float64 // width descriptor, or 0
	density float64 // density descriptor, or 0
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
		ok := true
		for _, d := range descs {
			if len(d) < 2 {
				ok = false
				break
			}
			num, unit := d[:len(d)-1], d[len(d)-1]
			switch unit {
			case 'w':
				v, err := strconv.Atoi(num)
				if c.w != 0 || c.density != 0 || err != nil || v <= 0 {
					ok = false
				}
				c.w = float64(v)
			case 'x':
				v, err := strconv.ParseFloat(num, 64)
				if c.w != 0 || c.density != 0 || err != nil || v <= 0 {
					ok = false
				}
				c.density = v
			case 'h': // (a future height descriptor: ignored)
			default:
				ok = false
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

// candidates gives each candidate its density (a width descriptor's is
// over the source size sizes picks), adding src as 1x if nothing else
// is and no candidate has a width.
func candidates(cs []srcCandidate, sizes, src string, env css.Env) []srcCandidate {
	hasW, has1x := false, false
	for _, c := range cs {
		hasW = hasW || c.w > 0
		has1x = has1x || c.w == 0 && (c.density == 0 || c.density == 1)
	}
	var size float64
	if hasW {
		size = sourceSize(sizes, env)
	}
	out := cs[:0:0]
	for _, c := range cs {
		switch {
		case c.w > 0:
			if size <= 0 {
				continue
			}
			c.density = c.w / size
		case c.density == 0:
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
// sizes whose media condition matches (100vw if none does).
func sourceSize(sizes string, env css.Env) float64 {
	for _, part := range css.SplitTop(css.Tokenize(sizes), css.Comma) {
		part = css.TrimWS(part)
		if len(part) == 0 {
			continue
		}
		// The size is the last value; what's before it is the condition.
		last := len(part) - 1
		if part[last].Kind == css.RParen && last > 0 {
			// a function (calc(…)): back to its start
			depth := 0
			for last >= 0 {
				switch part[last].Kind {
				case css.RParen:
					depth++
				case css.LParen, css.Function:
					depth--
				}
				if depth == 0 {
					break
				}
				last--
			}
			if last < 0 {
				continue
			}
		}
		cond := css.TrimWS(part[:last])
		if len(cond) > 0 && !css.ParseMediaList(cond).Matches(env) {
			continue
		}
		v := part[last:]
		if len(v) == 1 && v[0].Kind == css.Ident && strings.EqualFold(v[0].Value, "auto") {
			continue // (auto, for lazy images, needs their layout: the next, or 100vw)
		}
		if px, ok := css.SourceSize(v, env); ok {
			return px
		}
	}
	return env.Width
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

package style

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// zoom: an element and what's in it drawn larger (lengths in absolute
// units, font sizes and images' natural sizes multiplied by its
// effective zoom), as Chrome's zoom does.

func init() {
	ownOr1 := func(z float32) float32 {
		if z <= 0 {
			return 1
		}
		return z
	}
	reg("zoom", false, "normal", func(c *computer, v []css.Token) bool {
		v = css.TrimWS(v)
		own := float32(0)
		switch {
		case kw(v) == "normal":
		case len(v) == 1 && v[0].Kind == css.Number && v[0].Num >= 0:
			own = float32(v[0].Num)
		case len(v) == 1 && v[0].Kind == css.Percentage && v[0].Num >= 0:
			own = float32(v[0].Num / 100)
		case len(v) > 0 && v[0].Kind == css.Function:
			n, ok := c.u.parseNumber(v)
			if p, isPct := component(v, nil, &c.u); !ok && isPct && p.unit == '%' {
				n, ok = p.n/100, true
			}
			if !ok {
				return false
			}
			own = float32(max(n, 0))
		default:
			return false
		}
		c.s.ZoomOwn = own
		c.s.Zoom = c.parent.EffectiveZoom() * ownOr1(own)
		return true
	}, func(dst, src *Style) {
		dst.ZoomOwn = src.ZoomOwn
		dst.Zoom = src.EffectiveZoom() * ownOr1(src.ZoomOwn)
	})
}

// unzoomed are the properties whose values aren't zoomed (kept as
// tokens): their computed values are as given.
var unzoomed = func() map[string]bool {
	m := map[string]bool{"zoom": true}
	for _, p := range []string{"grid-template-columns", "grid-template-rows", "grid-template-areas", "grid-auto-columns",
		"grid-auto-rows", "grid-column-start", "grid-column-end", "grid-row-start", "grid-row-end", "grid-template",
		"grid", "grid-area", "grid-column", "grid-row", "translate", "rotate", "scale", "filter", "backdrop-filter",
		"-webkit-backdrop-filter", "clip-path", "-webkit-clip-path", "clip", "background-image", "mask-image",
		"-webkit-mask-image", "list-style-image", "border-image-source"} {
		m[p] = true
	}
	for p := range svgInitial {
		m[p] = true
	}
	return m
}()

// zoomInitial are the reset properties whose initial values are lengths
// (zoomed for an element under a zoom).
var zoomInitial = []string{"border-top-width", "border-right-width", "border-bottom-width", "border-left-width", "outline-width"}

// zoomInherited are the inherited properties that can be lengths: an
// element whose zoom isn't its parent's has them zoomed again.
var zoomInherited = []string{"letter-spacing", "word-spacing", "text-indent", "text-shadow", "border-spacing",
	"-webkit-text-stroke-width", "text-underline-offset", "tab-size"}

// rezoom sets property name as inherited from parent, its lengths zoomed
// as this element's are (by applying the parent's unzoomed value), when
// the zooms differ; it reports whether it did.
func (c *computer) rezoom(name string, parent *Style) bool {
	if c.u.zoom == float64(parent.EffectiveZoom()) || unzoomed[name] || name == "font-size" || props[name] == nil {
		return false
	}
	v, ok := ValueIn(parent, name, 0, 0, false)
	if !ok || !strings.Contains(v, "px") {
		return false
	}
	return props[name].apply(c, css.Tokenize(v))
}

// inheritLayers takes one of the background's or mask's lists from the
// parent, and no more: the others are for this element's own images. false:
// it's no such list.
func (c *computer) inheritLayers(name string, parent *Style) bool {
	switch name {
	case "background-image":
		c.s.Background.Layers, c.s.Background.Images = onlyImages(parent.Background.Layers, "padding-box"), parent.Background.Images
		return true
	case "mask-image":
		c.s.Mask = onlyImages(parent.Mask, "border-box")
		return true
	}
	if !bgSaid[name] {
		return false
	}
	v, ok := ValueIn(parent, name, 0, 0, false)
	return ok && props[name].apply(c, css.Tokenize(v))
}

// onlyImages are ls' images, placed as they'd be if nothing said how.
func onlyImages(ls []BgLayer, origin string) []BgLayer {
	if len(ls) == 0 {
		return nil
	}
	out := (*Background)(nil).layers(len(ls))
	for i := range out {
		out[i].Image, out[i].Origin = ls[i].Image, origin
	}
	return out
}

// zoomValue is zoom's computed value.
func zoomValue(s *Style) string {
	if s.ZoomOwn <= 0 {
		return "1"
	}
	return Num(float64(s.ZoomOwn))
}

// Unzoom is computed value v, its px lengths those before zoom z.
func Unzoom(v string, z float32) string { return unzoom(v, z) }

// unzoom divides the px lengths in a computed value by zoom z.
func unzoom(v string, z float32) string {
	if !strings.Contains(v, "px") {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		j := strings.Index(v[i:], "px")
		if j < 0 {
			b.WriteString(v[i:])
			break
		}
		j += i
		// the number before it
		k := j
		for k > i && (v[k-1] >= '0' && v[k-1] <= '9' || v[k-1] == '.' || v[k-1] == 'e' || v[k-1] == '-' || v[k-1] == '+') {
			k--
		}
		n, err := strconv.ParseFloat(v[k:j], 64)
		if k == j || err != nil || k > 0 && isNameChar(v[k-1]) {
			b.WriteString(v[i : j+2])
			i = j + 2
			continue
		}
		b.WriteString(v[i:k])
		b.WriteString(Num(n / float64(z)))
		b.WriteString("px")
		i = j + 2
	}
	return b.String()
}

func isNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func init() {
	// zoom blends as a number; what's zoomed by it (the element's px
	// lengths, its font size) is zoomed again at each step. (What's in it
	// is restyled with it: its effective zoom is inherited.)
	blenders["zoom"] = blender{func(s *Style) any { return s.ZoomOwn }, func(dst, a, b *Style, t float64) bool {
		ownOr1 := func(z float32) float32 {
			if z <= 0 {
				return 1
			}
			return z
		}
		own := max(0.01, lerp32(ownOr1(a.ZoomOwn), ownOr1(b.ZoomOwn), t))
		rezoomStyle(dst, own)
		return true
	}}
}

// rezoomStyle sets s's own zoom, its lengths zoomed again for its new
// effective zoom.
func rezoomStyle(s *Style, own float32) {
	old := s.EffectiveZoom()
	cur := s.ZoomOwn
	if cur <= 0 {
		cur = 1
	}
	nz := old / cur * own
	if nz == old {
		s.ZoomOwn = own
		return
	}
	k := nz / old
	// Each px length, as given (unzoomed), applied again at the new zoom.
	type redo struct {
		name string
		v    []css.Token
	}
	var redos []redo
	for name, p := range props {
		if unzoomed[name] || name == "font-size" || name == "line-height" || p.apply == nil {
			continue
		}
		v, ok := ValueIn(s, name, 0, 0, false)
		if !ok || !strings.Contains(v, "px") {
			continue
		}
		redos = append(redos, redo{name, css.Tokenize(v)})
	}
	s.ZoomOwn, s.Zoom = own, nz
	s.Font.Size *= k
	if s.LineHeight.Kind == LinePx {
		s.LineHeight.V *= k
	}
	parent := *s
	c := &computer{s: s, parent: &parent}
	c.u = units{em: float64(s.Font.Size), rem: float64(s.Font.Size), ch: float64(s.Font.Size) / 2, ex: float64(s.Font.Size) / 2,
		lh: float64(s.Font.Size) * 1.2, rlh: float64(s.Font.Size) * 1.2, zoom: float64(nz)}
	c.cc = colorCtx{current: s.Color, u: &c.u}
	for _, r := range redos {
		props[r.name].apply(c, r.v)
	}
}

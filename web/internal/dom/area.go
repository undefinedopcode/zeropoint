package dom

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"
)

// Image maps, as Chrome has them.

// ImageMap is the <map> image n says it uses, or nil.
func (n *Node) ImageMap() *Node {
	if !n.Is(atom.Img) {
		return nil
	}
	_, name, ok := strings.Cut(n.Attr("usemap"), "#")
	if !ok || name == "" {
		return nil
	}
	var m *Node
	n.RootOf().Walk(func(x *Node) bool {
		if m == nil && x.Is(atom.Map) && (x.Attr("id") == name || x.Attr("name") == name) {
			m = x
		}
		return m == nil
	})
	return m
}

// AreaAt is the <area> of image n's map at (x, y), from its border box's
// top left in CSS px, or nil.
func (n *Node) AreaAt(x, y float64) *Node {
	m := n.ImageMap()
	if m == nil {
		return nil
	}
	var at, rest *Node
	m.Walk(func(a *Node) bool {
		if at != nil || !a.Is(atom.Area) {
			return at == nil
		}
		kind, _ := a.AreaShape()
		switch {
		case kind == "default" && rest == nil:
			rest = a // (for where there's no other)
		case a.areaHas(x, y):
			at = a
		}
		return true
	})
	if at == nil {
		return rest
	}
	return at
}

// AreaShape is area n's shape (default, rect, circle or poly) and its
// coordinates, as many as it goes by: none if it's no shape.
func (n *Node) AreaShape() (kind string, at []float64) {
	c := floatList(n.Attr("coords"))
	kind = strings.Map(func(r rune) rune { // (ASCII's letters only)
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}, n.Attr("shape"))
	switch kind {
	case "default":
		return "default", nil
	case "circ", "circle":
		if len(c) < 3 || c[2] <= 0 {
			return "circle", nil
		}
		return "circle", c[:3]
	case "poly", "polygon":
		if len(c) < 6 {
			return "poly", nil
		}
		return "poly", c[:len(c)&^1]
	}
	if len(c) < 4 {
		return "rect", nil
	}
	return "rect", []float64{min(c[0], c[2]), min(c[1], c[3]), max(c[0], c[2]), max(c[1], c[3])}
}

func (n *Node) areaHas(x, y float64) bool {
	kind, c := n.AreaShape()
	switch {
	case kind == "default":
		return true
	case c == nil:
		return false
	case kind == "circle":
		return math.Hypot(x-c[0], y-c[1]) <= c[2]
	case kind == "rect":
		return x >= c[0] && x <= c[2] && y >= c[1] && y <= c[3]
	}
	in := false
	for i, j := 0, len(c)-2; i < len(c); i, j = i+2, i {
		dx, dy := c[j]-c[i], c[j+1]-c[i+1]
		if px, py := x-c[i], y-c[i+1]; math.Abs(dx*py-dy*px) < 1e-6 && px*dx+py*dy >= 0 && px*dx+py*dy <= dx*dx+dy*dy {
			return true // (on its edge)
		}
		if (c[i+1] > y) != (c[j+1] > y) && x < (c[j]-c[i])*(y-c[i+1])/(c[j+1]-c[i+1])+c[i] {
			in = !in
		}
	}
	return in
}

// AreaImage is the first image that uses the map area n is in, or nil.
func (n *Node) AreaImage() *Node {
	m := n.Parent
	for m != nil && !m.Is(atom.Map) {
		m = m.Parent
	}
	if m == nil {
		return nil
	}
	var img *Node
	n.RootOf().Walk(func(x *Node) bool {
		if img == nil && x.Is(atom.Img) && x.HasAttr("usemap") && x.ImageMap() == m {
			img = x
		}
		return img == nil
	})
	return img
}

// floatList is HTML's list of floating-point numbers.
func floatList(s string) (out []float64) {
	sep := func(c rune) bool { return strings.ContainsRune(" \t\n\f\r,;", c) }
	for _, w := range strings.FieldsFunc(s, sep) {
		i := strings.IndexAny(w, "0123456789.-")
		if i < 0 {
			continue
		}
		w = w[i:]
		j := 0
		for j < len(w) && strings.IndexByte("0123456789.-+eE", w[j]) >= 0 {
			j++
		}
		f := 0.0
		for ; j > 0; j-- {
			if v, err := strconv.ParseFloat(w[:j], 64); err == nil && !math.IsInf(v, 0) {
				f = v
				break
			}
		}
		out = append(out, f)
	}
	return out
}

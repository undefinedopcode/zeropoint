package icon

import (
	"encoding/xml"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Cap is how open stroked lines end.
type Cap uint8

const (
	CapRound Cap = iota
	CapButt
	CapSquare
)

// Shape is one filled and/or stroked path.
type Shape struct {
	Path   []Seg
	Fill   bool
	Stroke float64 // width (0: not stroked)
	Cap    Cap
	// EvenOdd fills with the even-odd rule instead of nonzero.
	EvenOdd bool
}

// Icon is a monochrome vector icon: shapes in a view box, drawn in one
// colour.
type Icon struct {
	ViewBox [4]float64 // min x, min y, width, height
	Shapes  []Shape
}

// Paths makes an icon from path data in a size×size view box. With a
// stroke width it strokes the paths (round caps and joins, as line icon
// sets draw); with 0 it fills them.
func Paths(size, stroke float64, d ...string) (*Icon, error) {
	ic := &Icon{ViewBox: [4]float64{0, 0, size, size}}
	for _, s := range d {
		segs, err := ParsePath(s)
		if err != nil {
			return nil, err
		}
		ic.Shapes = append(ic.Shapes, Shape{Path: segs, Fill: stroke == 0, Stroke: stroke})
	}
	return ic, nil
}

// paint is the inherited presentation state while walking an SVG.
type paint struct {
	fill, stroke bool
	width        float64
	cap          Cap
	evenOdd      bool
}

// ParseSVG reads a monochrome SVG icon: path, circle, ellipse, rect,
// line, polyline and polygon elements (in groups), with fill, stroke,
// stroke-width, stroke-linecap and fill-rule as attributes. Colours are
// ignored (the icon takes its colour where it's drawn), and so are
// transforms.
func ParseSVG(src string) (*Icon, error) {
	dec := xml.NewDecoder(strings.NewReader(src))
	ic := &Icon{}
	stack := []paint{{fill: true, width: 1, cap: CapButt}} // SVG's defaults
	seenRoot := false
	for {
		tok, err := dec.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			attr := map[string]string{}
			for _, a := range t.Attr {
				attr[a.Name.Local] = a.Value
			}
			// style="fill:none;stroke-width:2" overrides attributes.
			for _, decl := range strings.Split(attr["style"], ";") {
				if k, v, ok := strings.Cut(decl, ":"); ok {
					attr[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
			pt := stack[len(stack)-1]
			if v, ok := attr["fill"]; ok {
				pt.fill = v != "none"
			}
			if v, ok := attr["stroke"]; ok {
				pt.stroke = v != "none"
			}
			if v, ok := attr["stroke-width"]; ok {
				pt.width = num(strings.TrimSuffix(v, "px"))
			}
			switch attr["stroke-linecap"] {
			case "round":
				pt.cap = CapRound
			case "butt":
				pt.cap = CapButt
			case "square":
				pt.cap = CapSquare
			}
			if v, ok := attr["fill-rule"]; ok {
				pt.evenOdd = v == "evenodd"
			}
			stack = append(stack, pt)
			if t.Name.Local == "svg" && !seenRoot {
				seenRoot = true
				if vb := fields(attr["viewBox"]); len(vb) == 4 {
					copy(ic.ViewBox[:], vb)
				} else {
					ic.ViewBox = [4]float64{0, 0, num(attr["width"]), num(attr["height"])}
				}
				continue
			}
			segs, err := shapeOf(t.Name.Local, attr)
			if err != nil {
				return nil, err
			}
			if segs == nil {
				continue
			}
			sh := Shape{Path: segs, Fill: pt.fill, Cap: pt.cap, EvenOdd: pt.evenOdd}
			if t.Name.Local == "line" || t.Name.Local == "polyline" {
				sh.Fill = false // open shapes don't fill (well, polyline does in SVG, but icons never mean it)
			}
			if pt.stroke && pt.width > 0 {
				sh.Stroke = pt.width
			}
			if sh.Fill || sh.Stroke > 0 {
				ic.Shapes = append(ic.Shapes, sh)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if !seenRoot || ic.ViewBox[2] <= 0 || ic.ViewBox[3] <= 0 {
		return nil, fmt.Errorf("icon: no <svg> with a view box")
	}
	return ic, nil
}

func num(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func fields(s string) []float64 {
	var out []float64
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' }) {
		out = append(out, num(f))
	}
	return out
}

// ellipsePath is a closed ellipse as four cubics.
func ellipsePath(cx, cy, rx, ry float64) []Seg {
	const k = 0.5522847498
	pts := func(a, b float64) Point { return Point{cx + a, cy + b} }
	return []Seg{
		{Op: MoveTo, P: [3]Point{pts(rx, 0)}},
		{Op: CubeTo, P: [3]Point{pts(rx, k*ry), pts(k*rx, ry), pts(0, ry)}},
		{Op: CubeTo, P: [3]Point{pts(-k*rx, ry), pts(-rx, k*ry), pts(-rx, 0)}},
		{Op: CubeTo, P: [3]Point{pts(-rx, -k*ry), pts(-k*rx, -ry), pts(0, -ry)}},
		{Op: CubeTo, P: [3]Point{pts(k*rx, -ry), pts(rx, -k*ry), pts(rx, 0)}},
		{Op: Close},
	}
}

func shapeOf(name string, a map[string]string) ([]Seg, error) {
	switch name {
	case "path":
		return ParsePath(a["d"])
	case "circle":
		r := num(a["r"])
		return ellipsePath(num(a["cx"]), num(a["cy"]), r, r), nil
	case "ellipse":
		return ellipsePath(num(a["cx"]), num(a["cy"]), num(a["rx"]), num(a["ry"])), nil
	case "line":
		return []Seg{
			{Op: MoveTo, P: [3]Point{{num(a["x1"]), num(a["y1"])}}},
			{Op: LineTo, P: [3]Point{{num(a["x2"]), num(a["y2"])}}},
		}, nil
	case "polyline", "polygon":
		v := fields(a["points"])
		var out []Seg
		for i := 0; i+1 < len(v); i += 2 {
			op := LineTo
			if i == 0 {
				op = MoveTo
			}
			out = append(out, Seg{Op: op, P: [3]Point{{v[i], v[i+1]}}})
		}
		if name == "polygon" && out != nil {
			out = append(out, Seg{Op: Close})
		}
		return out, nil
	case "rect":
		x, y, w, h := num(a["x"]), num(a["y"]), num(a["width"]), num(a["height"])
		rx, okx := a["rx"]
		ry, oky := a["ry"]
		if !okx {
			rx = ry
		}
		if !oky {
			ry = rx
		}
		r := Point{math.Min(num(rx), w/2), math.Min(num(ry), h/2)}
		if r.X <= 0 || r.Y <= 0 {
			return []Seg{
				{Op: MoveTo, P: [3]Point{{x, y}}}, {Op: LineTo, P: [3]Point{{x + w, y}}},
				{Op: LineTo, P: [3]Point{{x + w, y + h}}}, {Op: LineTo, P: [3]Point{{x, y + h}}}, {Op: Close},
			}, nil
		}
		d := fmt.Sprintf("M%g %gH%gA%g %g 0 0 1 %g %gV%gA%g %g 0 0 1 %g %gH%gA%g %g 0 0 1 %g %gV%gA%g %g 0 0 1 %g %gZ",
			x+r.X, y, x+w-r.X, r.X, r.Y, x+w, y+r.Y, y+h-r.Y, r.X, r.Y, x+w-r.X, y+h,
			x+r.X, r.X, r.Y, x, y+h-r.Y, y+r.Y, r.X, r.Y, x+r.X, y)
		return ParsePath(d)
	}
	return nil, nil // not drawn (defs, title, …)
}

// EllipsePath is a closed ellipse.
func EllipsePath(cx, cy, rx, ry float64) []Seg { return ellipsePath(cx, cy, rx, ry) }

// RectPath is a closed rectangle with elliptical corners of radii rx, ry
// (clamped to half its sides).
func RectPath(x, y, w, h, rx, ry float64) []Seg {
	segs, _ := shapeOf("rect", map[string]string{
		"x": ftoa(x), "y": ftoa(y), "width": ftoa(w), "height": ftoa(h), "rx": ftoa(rx), "ry": ftoa(ry),
	})
	return segs
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'g', -1, 64) }

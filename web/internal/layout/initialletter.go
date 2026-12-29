package layout

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// initial-letter (CSS Inline 3 §7), as Chrome has it: a block's first
// letter, so big that its capitals reach from the first line's down to the
// baseline of one further on. Its box is round its ink, and it's placed as
// a float is, with the lines it sinks by beside it.

// initial is what a first letter's initial-letter says.
type initial struct {
	size    float32 // how many lines tall it is
	sink    float32 // and how many it goes down
	floated bool    // it's a float of its own: only sized so
	// base is where its baseline is, from its border box's top, once laid
	// out; down where that goes, from the first line's top; and push how far
	// down the letter puts that line.
	base, down, push float32
	line             float32 // its block's line height
}

// initialOf is s's initial-letter, nil if it's normal.
func initialOf(s *style.Style) *initial {
	size, rest, _ := strings.Cut(s.SaidValue("initial-letter"), " ")
	n, err := strconv.ParseFloat(size, 32)
	if err != nil {
		return nil
	}
	in := &initial{size: float32(n), sink: float32(math.Floor(n)), floated: s.Float != "none"}
	switch rest {
	case "", "drop":
	case "raise":
		in.sink = 1
	default:
		if k, err := strconv.Atoi(rest); err == nil {
			in.sink = float32(k)
		}
	}
	return in
}

// setInitial makes l, the box of a first letter in a block that goes in
// direction dir, one with an initial letter's place, if s, its style, asks.
func (l *Box) setInitial(s *style.Style, dir string) {
	if l.initial = initialOf(s); l.initial == nil {
		return
	}
	c := *s
	c.TextIndent, c.TextAlign, c.Direction = style.Length{}, "left", "ltr" // (that's for what it's in)
	if !l.initial.floated {
		c.Float, c.Clear = "left", "none"
		if dir == "rtl" {
			c.Float = "right"
		}
	}
	l.Kind, l.Style = Block, &c
}

// blockRound is the block container b's in.
func blockRound(b *Box) *Box {
	p := b.Parent
	for p != nil && p.Kind == Inline && p.Parent != nil {
		p = p.Parent
	}
	return p
}

// layInitial lays out b, an initial letter: sized by its block's lines,
// its content box round its ink.
func (l *Layout) layInitial(b *Box, cbW float32) {
	in, t := b.initial, b.Children[0]

	ps := blockRound(b).Style
	pm, own := l.metrics(ps), l.metrics(t.Style)
	in.line = pm.lineHeight(ps)
	if capital := own.tm.CapHeight / t.Style.Font.Size; capital > 0 {
		size := ((in.size-1)*in.line + pm.tm.CapHeight) / capital
		if size > 0 && abs(size-t.Style.Font.Size) > 0.001 {
			bs, ts := *b.Style, *t.Style
			bs.Font.Size, ts.Font.Size = size, size
			bs.LineHeight, ts.LineHeight = style.LineHeight{}, style.LineHeight{}
			b.Style, t.Style, b.ifc = &bs, &ts, nil
		}
	}
	forget(b)
	b.unlay()
	edges(b, cbW)
	b.Lines, b.Baseline, b.LastBaseline = nil, -1, -1
	lines := l.lines(l.ifcOf(b, false), 1e6, -1, nil, 0, 0)
	var x0, y0, x1, y1, off float32
	if len(lines) > 0 {
		some := false
		ln := lines[0]
		for _, f := range ln.Frags {
			for _, g := range f.Glyphs {
				if gx0, gy0, gx1, gy1, ok := l.Text.InkBox(g); ok {
					gx0, gx1 = gx0+f.X+g.X, gx1+f.X+g.X
					if !some {
						x0, y0, x1, y1, some = gx0, gy0, gx1, gy1, true
						off = g.Y // (on its side, its baseline's off the line's)
					}
					x0, y0, x1, y1 = min(x0, gx0), min(y0, gy0), max(x1, gx1), max(y1, gy1)
				}
			}
		}
		x0 = max(0, x0) // (what's before its start sticks out)
		b.Lines = lines[:1]
		ln.X = b.B[3] + b.P[3] - x0
		ln.Y = b.B[0] + b.P[0] - y0 - ln.Baseline - off
	}
	b.W = b.B[3] + b.P[3] + x1 - x0 + b.P[1] + b.B[1]
	b.H = b.B[0] + b.P[0] + y1 - y0 + b.P[2] + b.B[2]
	in.base = b.B[0] + b.P[0] - y0
	in.down, in.push = 0, 0
	if !in.floated {
		up, _ := leaded(pm.a, pm.d, in.line) // (the first line's baseline)
		in.down = up + round((in.size-1)*in.line)
		in.push = max(0, (in.size-in.sink)*in.line)
	}
}

// pastInitial is y, or below the initial letters on that side that would
// be beside a float there.
func (fs *floats) pastInitial(right bool, y float32) float32 {
	for _, f := range fs.list {
		if f.initial && f.right == right {
			y = max(y, f.y1)
		}
	}
	return y
}

// lastInitial is the last initial letter placed.
func (fs *floats) lastInitial() *flt {
	for i := len(fs.list) - 1; ; i-- {
		if fs.list[i].initial {
			return &fs.list[i]
		}
	}
}

// placeInitial places f, an initial letter, laid out, at a line that starts
// at y: l.float's way. indent is that line's.
func (l *Layout) placeInitial(f *Box, fc *floats, y, cl, cr, ox, oy, indent float32) {
	in := f.initial
	rtl := f.Style.Float == "right"
	// (past any before it: they're not beside each other)
	for _, o := range fc.list {
		if o.initial {
			y = max(y, o.y1)
		}
	}
	// (as Chrome does, it's indented twice)
	fw := f.W + f.M[1] + f.M[3] + 2*indent
	top := in.down - in.base + f.M[0]
	h := max(top+f.H+f.M[2], in.sink*in.line)
	x := cl
	for {
		bl, br := fc.band(y, h, cl, cr)
		if x = bl; rtl {
			x = br - fw
		}
		n := fc.next(y)
		if br-bl >= fw-eps || bl <= cl+eps && br >= cr-eps || n <= y {
			break
		}
		y = n
	}
	fc.list = append(fc.list, flt{right: rtl, initial: true, x0: x, y0: y, x1: x + fw, y1: y + h})
	if !rtl {
		x += 2 * indent
	}
	f.X, f.Y = x-ox+f.M[3], y-oy+top
}

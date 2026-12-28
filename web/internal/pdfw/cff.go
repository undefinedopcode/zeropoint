package pdfw

import (
	"bytes"
	"encoding/binary"
	"math"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
)

// A compact font (CFF, CID-keyed) of the glyphs a document shows, made
// from their outlines: whatever kind of font they're from, and as a
// variable one is set, that's what's kept of it.

// cffGlyph is a glyph's outline, 1000 units to the em, and how wide it is.
type cffGlyph struct {
	width float64
	segs  []font.Segment
	k     float64 // its units to those
}

func cffIndex(items ...[]byte) []byte {
	if len(items) == 0 {
		return []byte{0, 0}
	}
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint16(len(items)))
	b.WriteByte(4)
	at := uint32(1)
	binary.Write(&b, binary.BigEndian, at)
	for _, it := range items {
		at += uint32(len(it))
		binary.Write(&b, binary.BigEndian, at)
	}
	for _, it := range items {
		b.Write(it)
	}
	return b.Bytes()
}

// cffInt is a DICT's number, always as long.
func cffInt(v int) []byte { return binary.BigEndian.AppendUint32([]byte{29}, uint32(int32(v))) }

// csNum adds a charstring's number.
func csNum(b []byte, v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return append(b, byte(v+139))
	case v >= 108 && v <= 1131:
		v -= 108
		return append(b, byte(v>>8+247), byte(v))
	case v >= -1131 && v <= -108:
		v = -v - 108
		return append(b, byte(v>>8+251), byte(v))
	}
	v = max(-32768, min(32767, v))
	return append(b, 28, byte(v>>8), byte(v))
}

// charstring is g's, and the box round it is taken into bb.
func (g *cffGlyph) charstring(bb *[4]int) []byte {
	b := csNum(nil, int(math.Round(g.width)))
	x, y := 0, 0
	to := func(p font.SegmentPoint) (int, int) {
		return int(math.Round(float64(p.X) * g.k)), int(math.Round(float64(p.Y) * g.k))
	}
	num := func(nx, ny int) {
		b = csNum(csNum(b, nx-x), ny-y)
		x, y = nx, ny
		bb[0], bb[1], bb[2], bb[3] = min(bb[0], x), min(bb[1], y), max(bb[2], x), max(bb[3], y)
	}
	var cur font.SegmentPoint
	for _, s := range g.segs {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			num(to(s.Args[0]))
			b = append(b, 21)
			cur = s.Args[0]
		case ot.SegmentOpLineTo:
			num(to(s.Args[0]))
			b = append(b, 5)
			cur = s.Args[0]
		case ot.SegmentOpQuadTo:
			c, e := s.Args[0], s.Args[1]
			num(to(font.SegmentPoint{X: cur.X + (c.X-cur.X)*2/3, Y: cur.Y + (c.Y-cur.Y)*2/3}))
			num(to(font.SegmentPoint{X: e.X + (c.X-e.X)*2/3, Y: e.Y + (c.Y-e.Y)*2/3}))
			num(to(e))
			b = append(b, 8)
			cur = e
		case ot.SegmentOpCubeTo:
			num(to(s.Args[0]))
			num(to(s.Args[1]))
			num(to(s.Args[2]))
			b = append(b, 8)
			cur = s.Args[2]
		}
	}
	return append(b, 14)
}

// cffFont is the font of gs, gs[0] being .notdef, and the box round them.
func cffFont(name string, gs []*cffGlyph) ([]byte, [4]int) {
	var bb [4]int
	cs := make([][]byte, len(gs))
	for i, g := range gs {
		cs[i] = g.charstring(&bb)
	}
	n := len(gs)
	head := append([]byte{1, 0, 4, 4}, cffIndex([]byte(name))...)
	strs := append(cffIndex([]byte("Adobe"), []byte("Identity")), 0, 0) // (and no global subroutines)
	charset := []byte{0}
	if n > 1 {
		charset = []byte{2, 0, 1, byte((n - 2) >> 8), byte(n - 2)}
	}
	fdsel := []byte{3, 0, 1, 0, 0, 0, byte(n >> 8), byte(n)}
	chars := cffIndex(cs...)
	private := []byte{139, 20, 139, 21} // widths as they're said
	top := func(at [4]int) []byte {
		var d []byte
		put := func(op []byte, vs ...int) {
			for _, v := range vs {
				d = append(d, cffInt(v)...)
			}
			d = append(d, op...)
		}
		put([]byte{12, 30}, 391, 392, 0)
		put([]byte{5}, bb[:]...)
		put([]byte{12, 34}, n)
		put([]byte{15}, at[0])
		put([]byte{12, 37}, at[1])
		put([]byte{17}, at[2])
		put([]byte{12, 36}, at[3])
		return cffIndex(d)
	}
	base := len(head) + len(top([4]int{})) + len(strs)
	at := [4]int{base, base + len(charset), base + len(charset) + len(fdsel)}
	priv := at[2] + len(chars)
	at[3] = priv + len(private)
	fd := append(append(cffInt(len(private)), cffInt(priv)...), 18)
	return bytes.Join([][]byte{head, top(at), strs, charset, fdsel, chars, private, cffIndex(fd)}, nil), bb
}

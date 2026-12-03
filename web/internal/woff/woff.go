// Package woff turns WOFF and WOFF2 web fonts back into the TrueType or
// OpenType (sfnt) files they were made from, and reads a font's variation
// axes. WOFF2's transformed glyf, loca and hmtx tables are rebuilt as the
// W3C's spec describes (long loca offsets, glyphs' points stored plainly);
// font collections aren't supported.
package woff

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/andybalholm/brotli"
)

// maxSize is the largest font this will make (fonts are rarely past a few
// megabytes; this keeps a hostile one from asking for gigabytes).
const maxSize = 64 << 20

var (
	errShort = errors.New("woff: truncated")
	errBig   = errors.New("woff: too large")
)

// Decode is the sfnt in a WOFF or WOFF2 file; an sfnt is returned as it
// is.
func Decode(data []byte) ([]byte, error) {
	if len(data) < 4 {
		return nil, errShort
	}
	switch string(data[:4]) {
	case "wOFF":
		return decode1(data)
	case "wOF2":
		return decode2(data)
	case "\x00\x01\x00\x00", "OTTO", "true", "typ1":
		return data, nil
	}
	return nil, errors.New("woff: not a font")
}

type table struct {
	tag  string
	data []byte
}

// build writes an sfnt of tables.
func build(flavor uint32, tables []table) []byte {
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	n := len(tables)
	es := 0
	for 1<<(es+1) <= n {
		es++
	}
	size := 12 + 16*n
	for _, t := range tables {
		size += (len(t.data) + 3) &^ 3
	}
	out := make([]byte, 12+16*n, size)
	be := binary.BigEndian
	be.PutUint32(out[0:], flavor)
	be.PutUint16(out[4:], uint16(n))
	be.PutUint16(out[6:], uint16(16<<es))
	be.PutUint16(out[8:], uint16(es))
	be.PutUint16(out[10:], uint16(16*n-16<<es))
	for i, t := range tables {
		rec := out[12+16*i:]
		copy(rec[0:4], t.tag)
		be.PutUint32(rec[4:], checksum(t.data))
		be.PutUint32(rec[8:], uint32(len(out)))
		be.PutUint32(rec[12:], uint32(len(t.data)))
		out = append(out, t.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	return out
}

func checksum(b []byte) uint32 {
	var s uint32
	for i := 0; i < len(b); i += 4 {
		var w [4]byte
		copy(w[:], b[i:])
		s += binary.BigEndian.Uint32(w[:])
	}
	return s
}

// ---------------------------------------------------------------- WOFF --

func decode1(data []byte) ([]byte, error) {
	if len(data) < 44 {
		return nil, errShort
	}
	be := binary.BigEndian
	flavor := be.Uint32(data[4:])
	n := int(be.Uint16(data[12:]))
	if 44+20*n > len(data) {
		return nil, errShort
	}
	total := 0
	var tables []table
	for i := 0; i < n; i++ {
		e := data[44+20*i:]
		off, comp, orig := be.Uint32(e[4:]), be.Uint32(e[8:]), be.Uint32(e[12:])
		if uint64(off)+uint64(comp) > uint64(len(data)) || comp > orig {
			return nil, errShort
		}
		if total += int(orig); total > maxSize {
			return nil, errBig
		}
		raw := data[off : off+comp]
		if comp < orig {
			r, err := zlib.NewReader(bytes.NewReader(raw))
			if err != nil {
				return nil, fmt.Errorf("woff: %v", err)
			}
			b := make([]byte, orig)
			if _, err := io.ReadFull(r, b); err != nil {
				return nil, fmt.Errorf("woff: %v", err)
			}
			raw = b
		}
		tables = append(tables, table{string(e[0:4]), raw})
	}
	return build(flavor, tables), nil
}

// --------------------------------------------------------------- WOFF2 --

var knownTags = [...]string{"cmap", "head", "hhea", "hmtx", "maxp", "name", "OS/2", "post", "cvt ",
	"fpgm", "glyf", "loca", "prep", "CFF ", "VORG", "EBDT", "EBLC", "gasp", "hdmx", "kern", "LTSH",
	"PCLT", "VDMX", "vhea", "vmtx", "BASE", "GDEF", "GPOS", "GSUB", "EBSC", "JSTF", "MATH", "CBDT",
	"CBLC", "COLR", "CPAL", "SVG ", "sbix", "acnt", "avar", "bdat", "bloc", "bsln", "cvar", "fdsc",
	"feat", "fmtx", "fvar", "gvar", "hsty", "just", "lcar", "mort", "morx", "opbd", "prop", "trak",
	"Zapf", "Silf", "Glat", "Gloc", "Feat", "Sill"}

var zeros [8]byte // what a short read gives (callers check bad)

// reader reads big-endian values, remembering a short read.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.bad = true
		r.b = nil
		return zeros[:min(max(n, 0), len(zeros))]
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) u8() uint8   { return r.take(1)[0] }
func (r *reader) u16() uint16 { return binary.BigEndian.Uint16(r.take(2)) }
func (r *reader) u32() uint32 { return binary.BigEndian.Uint32(r.take(4)) }

// base128 is a UIntBase128.
func (r *reader) base128() uint32 {
	var v uint32
	for i := 0; i < 5; i++ {
		b := r.u8()
		if i == 0 && b == 0x80 || v&0xfe000000 != 0 {
			r.bad = true
			return 0
		}
		v = v<<7 | uint32(b&0x7f)
		if b&0x80 == 0 {
			return v
		}
	}
	r.bad = true
	return 0
}

// u255 is a 255UInt16.
func (r *reader) u255() uint16 {
	switch c := r.u8(); c {
	case 253:
		return r.u16()
	case 254:
		return uint16(r.u8()) + 506
	case 255:
		return uint16(r.u8()) + 253
	default:
		return uint16(c)
	}
}

type entry2 struct {
	tag         string
	transformed bool
	orig, size  uint32 // size: in the decompressed stream
}

func decode2(data []byte) ([]byte, error) {
	r := &reader{b: data}
	r.take(4)
	flavor := r.u32()
	r.u32() // length
	n := int(r.u16())
	r.u16()
	r.u32() // totalSfntSize
	compLen := r.u32()
	r.take(24) // versions, metadata, private
	if r.bad {
		return nil, errShort
	}
	if flavor == 0x74746366 { // ttcf
		return nil, errors.New("woff2: font collections aren't supported")
	}
	entries := make([]entry2, n)
	total := uint64(0)
	for i := range entries {
		fl := r.u8()
		tag := ""
		if fl&0x3f == 0x3f {
			tag = string(r.take(4))
		} else if int(fl&0x3f) < len(knownTags) {
			tag = knownTags[fl&0x3f]
		} else {
			return nil, errors.New("woff2: bad table tag")
		}
		ver := fl >> 6
		e := entry2{tag: tag, orig: r.base128()}
		if tag == "glyf" || tag == "loca" {
			e.transformed = ver == 0
		} else {
			e.transformed = ver != 0
		}
		e.size = e.orig
		if e.transformed {
			e.size = r.base128()
		}
		if r.bad {
			return nil, errShort
		}
		if total += uint64(e.size) + uint64(e.orig); total > maxSize {
			return nil, errBig
		}
		entries[i] = e
	}
	comp := r.take(int(compLen))
	if r.bad {
		return nil, errShort
	}
	stream, err := io.ReadAll(io.LimitReader(brotli.NewReader(bytes.NewReader(comp)), maxSize+1))
	if err != nil {
		return nil, fmt.Errorf("woff2: %v", err)
	}
	if len(stream) > maxSize {
		return nil, errBig
	}
	raw := map[string][]byte{}
	var order []string
	off := uint64(0)
	for _, e := range entries {
		if off+uint64(e.size) > uint64(len(stream)) {
			return nil, errShort
		}
		raw[e.tag] = stream[off : off+uint64(e.size)]
		off += uint64(e.size)
		order = append(order, e.tag)
	}
	tr := map[string]bool{}
	for _, e := range entries {
		tr[e.tag] = e.transformed
	}
	out := map[string][]byte{}
	for _, t := range order {
		out[t] = raw[t]
	}
	if tr["glyf"] {
		head := append([]byte(nil), raw["head"]...)
		if len(head) < 54 {
			return nil, errors.New("woff2: no head table")
		}
		glyf, loca, xmins, err := rebuildGlyf(raw["glyf"])
		if err != nil {
			return nil, err
		}
		binary.BigEndian.PutUint16(head[50:], 1) // long loca offsets
		out["glyf"], out["loca"], out["head"] = glyf, loca, head
		if tr["hmtx"] {
			h, err := rebuildHmtx(raw["hmtx"], raw["hhea"], xmins)
			if err != nil {
				return nil, err
			}
			out["hmtx"] = h
		}
	} else if tr["hmtx"] || tr["loca"] {
		return nil, errors.New("woff2: a transform without glyf's")
	}
	if h := out["head"]; len(h) >= 12 {
		h = append([]byte(nil), h...)
		binary.BigEndian.PutUint32(h[8:], 0) // checkSumAdjustment: unchecked
		out["head"] = h
	}
	var tables []table
	for t, b := range out {
		tables = append(tables, table{t, b})
	}
	return build(flavor, tables), nil
}

// rebuildGlyf undoes the glyf transform: the glyf and (long) loca tables,
// and each glyph's xMin (for hmtx).
func rebuildGlyf(b []byte) (glyf, loca []byte, xmins []int16, err error) {
	r := &reader{b: b}
	r.u16()
	opts := r.u16()
	numGlyphs := int(r.u16())
	r.u16() // indexFormat: ours is long
	var sizes [7]uint32
	for i := range sizes {
		sizes[i] = r.u32()
	}
	if r.bad {
		return nil, nil, nil, errShort
	}
	streams := make([]*reader, 7)
	for i, s := range sizes {
		streams[i] = &reader{b: r.take(int(s))}
	}
	var overlap []byte
	if opts&1 != 0 {
		overlap = r.take((numGlyphs + 7) / 8)
	}
	if r.bad {
		return nil, nil, nil, errShort
	}
	nContour, nPoints, flags, glyphs, composite, bboxS, instrs := streams[0], streams[1], streams[2], streams[3], streams[4], streams[5], streams[6]
	bitmap := bboxS.take(((numGlyphs + 31) >> 5) << 2)
	if bboxS.bad {
		return nil, nil, nil, errShort
	}
	loca = make([]byte, 4*(numGlyphs+1))
	xmins = make([]int16, numGlyphs)
	var out []byte
	be := binary.BigEndian
	put16 := func(v int) { out = append(out, byte(v>>8), byte(v)) }
	for g := 0; g < numGlyphs; g++ {
		be.PutUint32(loca[4*g:], uint32(len(out)))
		nc := int16(nContour.u16())
		hasBox := bitmap[g>>3]&(0x80>>(g&7)) != 0
		switch {
		case nc == 0:
			if hasBox {
				return nil, nil, nil, errors.New("woff2: an empty glyph with a box")
			}
		case nc > 0:
			ends := make([]int, nc)
			total := 0
			for c := range ends {
				if nPoints.bad {
					return nil, nil, nil, errShort
				}
				total += int(nPoints.u255())
				ends[c] = total - 1
			}
			if total > 0xffff*4 {
				return nil, nil, nil, errBig
			}
			xs, ys := make([]int, total), make([]int, total)
			on := make([]bool, total)
			x, y := 0, 0
			for p := 0; p < total; p++ {
				fl := flags.u8()
				on[p] = fl&0x80 == 0
				if flags.bad || glyphs.bad {
					return nil, nil, nil, errShort
				}
				dx, dy := triplet(fl&0x7f, glyphs)
				x, y = x+dx, y+dy
				xs[p], ys[p] = x, y
			}
			ilen := int(glyphs.u255())
			ins := instrs.take(ilen)
			var box [4]int
			if hasBox {
				for i := range box {
					box[i] = int(int16(bboxS.u16()))
				}
			} else if total > 0 {
				box = [4]int{xs[0], ys[0], xs[0], ys[0]}
				for p := range xs {
					box[0], box[1] = min(box[0], xs[p]), min(box[1], ys[p])
					box[2], box[3] = max(box[2], xs[p]), max(box[3], ys[p])
				}
			}
			put16(int(nc))
			for _, v := range box {
				put16(v)
			}
			for _, e := range ends {
				put16(e)
			}
			put16(ilen)
			out = append(out, ins...)
			ov := overlap != nil && overlap[g>>3]&(0x80>>(g&7)) != 0
			for p := range on {
				f := byte(0)
				if on[p] {
					f = 1
				}
				if p == 0 && ov {
					f |= 0x40
				}
				out = append(out, f)
			}
			px := 0
			for _, v := range xs {
				put16(v - px)
				px = v
			}
			py := 0
			for _, v := range ys {
				put16(v - py)
				py = v
			}
			xmins[g] = int16(box[0])
		default: // composite
			if !hasBox {
				return nil, nil, nil, errors.New("woff2: a composite glyph without a box")
			}
			var box [4]int
			for i := range box {
				box[i] = int(int16(bboxS.u16()))
			}
			start := composite.b
			used := 0
			instr := false
			for {
				fl := composite.u16()
				composite.u16() // glyph
				n := 2          // the arguments: bytes, or words
				if fl&1 != 0 {
					n = 4
				}
				switch {
				case fl&0x08 != 0:
					n += 2
				case fl&0x40 != 0:
					n += 4
				case fl&0x80 != 0:
					n += 8
				}
				composite.take(n)
				used += 4 + n
				if fl&0x100 != 0 {
					instr = true
				}
				if fl&0x20 == 0 || composite.bad {
					break
				}
			}
			if composite.bad {
				return nil, nil, nil, errShort
			}
			put16(-1)
			for _, v := range box {
				put16(v)
			}
			out = append(out, start[:used]...)
			if instr {
				ilen := int(glyphs.u255())
				put16(ilen)
				out = append(out, instrs.take(ilen)...)
			}
			xmins[g] = int16(box[0])
		}
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		if len(out) > maxSize {
			return nil, nil, nil, errBig
		}
		for _, s := range streams {
			if s.bad {
				return nil, nil, nil, errShort
			}
		}
		if bboxS.bad {
			return nil, nil, nil, errShort
		}
	}
	be.PutUint32(loca[4*numGlyphs:], uint32(len(out)))
	return out, loca, xmins, nil
}

// triplet decodes a point's move from its flag (without the on-curve
// bit) and the glyph stream.
func triplet(flag uint8, r *reader) (dx, dy int) {
	sign := func(f uint8, v int) int {
		if f&1 != 0 {
			return v
		}
		return -v
	}
	f := int(flag)
	switch {
	case f < 10:
		return 0, sign(flag, (f&14)<<7+int(r.u8()))
	case f < 20:
		return sign(flag, ((f-10)&14)<<7+int(r.u8())), 0
	case f < 84:
		b0, b1 := f-20, int(r.u8())
		return sign(flag, 1+(b0&0x30)+b1>>4), sign(flag>>1, 1+(b0&0x0c)<<2+b1&0x0f)
	case f < 120:
		b0 := f - 84
		b1, b2 := int(r.u8()), int(r.u8())
		return sign(flag, 1+(b0/12)<<8+b1), sign(flag>>1, 1+((b0%12)>>2)<<8+b2)
	case f < 124:
		b1, b2, b3 := int(r.u8()), int(r.u8()), int(r.u8())
		return sign(flag, b1<<4+b2>>4), sign(flag>>1, (b2&0x0f)<<8+b3)
	default:
		b := r.take(4)
		return sign(flag, int(b[0])<<8+int(b[1])), sign(flag>>1, int(b[2])<<8+int(b[3]))
	}
}

// rebuildHmtx undoes the hmtx transform: left side bearings left out are
// the glyphs' xMins.
func rebuildHmtx(b, hhea []byte, xmins []int16) ([]byte, error) {
	if len(hhea) < 36 {
		return nil, errors.New("woff2: no hhea table")
	}
	numH := int(binary.BigEndian.Uint16(hhea[34:]))
	numGlyphs := len(xmins)
	if numH == 0 || numH > numGlyphs {
		return nil, errors.New("woff2: bad hhea")
	}
	r := &reader{b: b}
	fl := r.u8()
	adv := make([]uint16, numH)
	for i := range adv {
		adv[i] = r.u16()
	}
	lsb := make([]int16, numGlyphs)
	for i := 0; i < numH; i++ {
		if fl&1 == 0 {
			lsb[i] = int16(r.u16())
		} else {
			lsb[i] = xmins[i]
		}
	}
	for i := numH; i < numGlyphs; i++ {
		if fl&2 == 0 {
			lsb[i] = int16(r.u16())
		} else {
			lsb[i] = xmins[i]
		}
	}
	if r.bad {
		return nil, errShort
	}
	out := make([]byte, 0, 4*numH+2*(numGlyphs-numH))
	for i := 0; i < numGlyphs; i++ {
		if i < numH {
			out = append(out, byte(adv[i]>>8), byte(adv[i]))
		}
		out = append(out, byte(uint16(lsb[i])>>8), byte(lsb[i]))
	}
	return out, nil
}

// ---------------------------------------------------------------- axes --

// Axis is a variable font's axis.
type Axis struct {
	Tag               string
	Min, Default, Max float32
}

// Axes are an sfnt's variation axes (none: not variable).
func Axes(sfnt []byte) []Axis {
	fvar := tableOf(sfnt, "fvar")
	if len(fvar) < 16 {
		return nil
	}
	be := binary.BigEndian
	off, count, size := int(be.Uint16(fvar[4:])), int(be.Uint16(fvar[8:])), int(be.Uint16(fvar[10:]))
	if size < 20 || off+count*size > len(fvar) {
		return nil
	}
	fixed := func(b []byte) float32 { return float32(int32(be.Uint32(b))) / 65536 }
	axes := make([]Axis, count)
	for i := range axes {
		a := fvar[off+i*size:]
		axes[i] = Axis{string(a[0:4]), fixed(a[4:]), fixed(a[8:]), fixed(a[12:])}
	}
	return axes
}

// tableOf is an sfnt's table.
func tableOf(sfnt []byte, tag string) []byte {
	if len(sfnt) < 12 {
		return nil
	}
	be := binary.BigEndian
	n := int(be.Uint16(sfnt[4:]))
	for i := 0; i < n && 12+16*i+16 <= len(sfnt); i++ {
		rec := sfnt[12+16*i:]
		if string(rec[0:4]) == tag {
			off, l := be.Uint32(rec[8:]), be.Uint32(rec[12:])
			if uint64(off)+uint64(l) <= uint64(len(sfnt)) {
				return sfnt[off : off+l]
			}
		}
	}
	return nil
}

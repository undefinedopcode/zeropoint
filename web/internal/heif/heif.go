// Package heif reads the image items of a HEIF file (ISO/IEC 23008-12;
// AVIF and HEIC are HEIF): the primary item, each item's type, data
// and properties, and the references between items (an image's alpha,
// a grid's tiles).
package heif

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// ErrFormat is a file that isn't HEIF, or is broken.
var ErrFormat = errors.New("heif: not a valid file")

// File is a HEIF file's items.
type File struct {
	Brands  []string // the major brand, then the compatible ones
	Primary uint32
	Items   map[uint32]*Item
	data    []byte
	idat    []byte
	// refs: a reference's type, its from item, its to items in order
	refs []Ref
}

// Ref is a reference from an item to others (iref).
type Ref struct {
	Type string
	From uint32
	To   []uint32
}

// Item is one item: an image (av01, hvc1, grid…) or metadata.
type Item struct {
	ID    uint32
	Type  string
	Props []Prop // its properties, in order
	ext   []extent
	idat  bool // its extents are in the idat box
}

// Prop is an item property: its box type and payload (after the box
// header; a full box's version and flags included).
type Prop struct {
	Type string
	Data []byte
}

type extent struct{ off, n uint64 }

// box is one box of b: its type, payload, and the rest of b.
func box(b []byte) (typ string, body, rest []byte, err error) {
	if len(b) < 8 {
		return "", nil, nil, ErrFormat
	}
	size := uint64(binary.BigEndian.Uint32(b))
	typ = string(b[4:8])
	hdr := uint64(8)
	switch size {
	case 1:
		if len(b) < 16 {
			return "", nil, nil, ErrFormat
		}
		size, hdr = binary.BigEndian.Uint64(b[8:]), 16
	case 0:
		size = uint64(len(b))
	}
	if size < hdr || size > uint64(len(b)) {
		return "", nil, nil, ErrFormat
	}
	return typ, b[hdr:size], b[size:], nil
}

// boxes calls f with each box in b.
func boxes(b []byte, f func(typ string, body []byte) error) error {
	for len(b) > 0 {
		typ, body, rest, err := box(b)
		if err != nil {
			return err
		}
		if err := f(typ, body); err != nil {
			return err
		}
		b = rest
	}
	return nil
}

// reader reads big-endian fields, failing once past the end.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) n(size int) uint64 {
	if size == 0 {
		return 0
	}
	if len(r.b) < size {
		r.bad, r.b = true, nil
		return 0
	}
	var v uint64
	for _, c := range r.b[:size] {
		v = v<<8 | uint64(c)
	}
	r.b = r.b[size:]
	return v
}

func (r *reader) u8() uint8   { return uint8(r.n(1)) }
func (r *reader) u16() uint16 { return uint16(r.n(2)) }
func (r *reader) u32() uint32 { return uint32(r.n(4)) }

// Parse reads a HEIF file's items.
func Parse(data []byte) (*File, error) {
	f := &File{Items: map[uint32]*Item{}, data: data}
	var meta []byte
	err := boxes(data, func(typ string, body []byte) error {
		switch typ {
		case "ftyp":
			if len(body) < 8 {
				return ErrFormat
			}
			f.Brands = append(f.Brands, string(body[:4]))
			for b := body[8:]; len(b) >= 4; b = b[4:] {
				f.Brands = append(f.Brands, string(b[:4]))
			}
		case "meta":
			meta = body
		}
		return nil
	})
	if err != nil || meta == nil || len(meta) < 4 || len(f.Brands) == 0 {
		return nil, ErrFormat
	}
	var props []Prop
	var assoc []func()
	err = boxes(meta[4:], func(typ string, body []byte) error {
		switch typ {
		case "pitm":
			r := &reader{b: body}
			if r.u8() == 0 {
				r.n(3)
				f.Primary = uint32(r.u16())
			} else {
				r.n(3)
				f.Primary = r.u32()
			}
			if r.bad {
				return ErrFormat
			}
		case "iinf":
			return f.iinf(body)
		case "iloc":
			return f.iloc(body)
		case "iref":
			return f.iref(body)
		case "idat":
			f.idat = body
		case "iprp":
			return boxes(body, func(typ string, body []byte) error {
				switch typ {
				case "ipco":
					return boxes(body, func(typ string, body []byte) error {
						props = append(props, Prop{typ, body})
						return nil
					})
				case "ipma":
					b := body
					assoc = append(assoc, func() { f.ipma(b, props) })
				}
				return nil
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, a := range assoc {
		a()
	}
	if f.Items[f.Primary] == nil {
		return nil, ErrFormat
	}
	return f, nil
}

func (f *File) item(id uint32) *Item {
	it := f.Items[id]
	if it == nil {
		it = &Item{ID: id}
		f.Items[id] = it
	}
	return it
}

func (f *File) iinf(body []byte) error {
	if len(body) < 4 {
		return ErrFormat
	}
	r := &reader{b: body}
	v := r.u8()
	r.n(3)
	if v == 0 {
		r.u16()
	} else {
		r.u32()
	}
	if r.bad {
		return ErrFormat
	}
	return boxes(r.b, func(typ string, body []byte) error {
		if typ != "infe" {
			return nil
		}
		r := &reader{b: body}
		v := r.u8()
		r.n(3)
		if v < 2 {
			return nil // (no item types before version 2)
		}
		var id uint32
		if v == 2 {
			id = uint32(r.u16())
		} else {
			id = r.u32()
		}
		r.u16() // protection index
		t := r.n(4)
		if r.bad {
			return ErrFormat
		}
		f.item(id).Type = string([]byte{byte(t >> 24), byte(t >> 16), byte(t >> 8), byte(t)})
		return nil
	})
}

func (f *File) iloc(body []byte) error {
	r := &reader{b: body}
	v := r.u8()
	r.n(3)
	a := r.u8()
	offSize, lenSize := int(a>>4), int(a&15)
	a = r.u8()
	baseSize, idxSize := int(a>>4), int(a&15)
	if v == 0 {
		idxSize = 0
	}
	var count uint32
	if v < 2 {
		count = uint32(r.u16())
	} else {
		count = r.u32()
	}
	for range count {
		if r.bad {
			return ErrFormat
		}
		var id uint32
		if v < 2 {
			id = uint32(r.u16())
		} else {
			id = r.u32()
		}
		method := 0
		if v == 1 || v == 2 {
			method = int(r.u16() & 15)
		}
		r.u16() // data reference index
		base := r.n(baseSize)
		it := f.item(id)
		it.idat = method == 1
		if method > 1 {
			it.ext = nil // (by item offset: not supported)
		}
		n := r.u16()
		for range n {
			r.n(idxSize)
			off, l := r.n(offSize), r.n(lenSize)
			if method <= 1 {
				it.ext = append(it.ext, extent{base + off, l})
			}
		}
	}
	if r.bad {
		return ErrFormat
	}
	return nil
}

func (f *File) iref(body []byte) error {
	if len(body) < 4 {
		return ErrFormat
	}
	v := body[0]
	return boxes(body[4:], func(typ string, body []byte) error {
		r := &reader{b: body}
		id := func() uint32 {
			if v == 0 {
				return uint32(r.u16())
			}
			return r.u32()
		}
		ref := Ref{Type: typ, From: id()}
		n := r.u16()
		for range n {
			ref.To = append(ref.To, id())
		}
		if r.bad {
			return ErrFormat
		}
		f.refs = append(f.refs, ref)
		return nil
	})
}

func (f *File) ipma(body []byte, props []Prop) {
	r := &reader{b: body}
	v := r.u8()
	flags := r.n(3)
	count := r.u32()
	for range count {
		if r.bad {
			return
		}
		var id uint32
		if v < 1 {
			id = uint32(r.u16())
		} else {
			id = r.u32()
		}
		it := f.item(id)
		n := r.u8()
		for range n {
			var idx int
			if flags&1 != 0 {
				idx = int(r.u16() & 0x7fff)
			} else {
				idx = int(r.u8() & 0x7f)
			}
			if idx > 0 && idx <= len(props) {
				it.Props = append(it.Props, props[idx-1])
			}
		}
	}
}

// Data is the item's data, its extents put together.
func (f *File) Data(it *Item) ([]byte, error) {
	src := f.data
	if it.idat {
		src = f.idat
	}
	if len(it.ext) == 1 {
		e := it.ext[0]
		if e.n == 0 { // (to the end)
			if e.off > uint64(len(src)) {
				return nil, ErrFormat
			}
			return src[e.off:], nil
		}
		if e.off+e.n > uint64(len(src)) || e.off+e.n < e.off {
			return nil, ErrFormat
		}
		return src[e.off : e.off+e.n], nil
	}
	var out []byte
	for _, e := range it.ext {
		if e.off+e.n > uint64(len(src)) || e.off+e.n < e.off {
			return nil, ErrFormat
		}
		out = append(out, src[e.off:e.off+e.n]...)
	}
	if len(out) == 0 {
		return nil, ErrFormat
	}
	return out, nil
}

// Prop is the item's first property of type typ (nil: none).
func (it *Item) Prop(typ string) []byte {
	for _, p := range it.Props {
		if p.Type == typ {
			return p.Data
		}
	}
	return nil
}

// Refs are the items it references by type typ, in order.
func (f *File) Refs(from uint32, typ string) []uint32 {
	var out []uint32
	for _, r := range f.refs {
		if r.From == from && r.Type == typ {
			out = append(out, r.To...)
		}
	}
	return out
}

// RefsTo are the items that reference to by type typ.
func (f *File) RefsTo(to uint32, typ string) []uint32 {
	var out []uint32
	for _, r := range f.refs {
		if r.Type != typ {
			continue
		}
		for _, t := range r.To {
			if t == to {
				out = append(out, r.From)
				break
			}
		}
	}
	return out
}

// Size is the item's ispe (its image's width and height).
func (it *Item) Size() (w, h int, ok bool) {
	p := it.Prop("ispe")
	if len(p) < 12 {
		return 0, 0, false
	}
	return int(binary.BigEndian.Uint32(p[4:])), int(binary.BigEndian.Uint32(p[8:])), true
}

// Clap is the part of a w×h picture its clean aperture (clap) keeps:
// ok is false with none (or one that isn't within the picture).
func (it *Item) Clap(w, h int) (x0, y0, cw, ch int, ok bool) {
	p := it.Prop("clap")
	if len(p) < 32 {
		return 0, 0, w, h, false
	}
	frac := func(i int, signed bool) (float64, bool) {
		n, d := binary.BigEndian.Uint32(p[i:]), binary.BigEndian.Uint32(p[i+4:])
		if d == 0 {
			return 0, false
		}
		if signed {
			return float64(int32(n)) / float64(int32(d)), int32(d) != 0
		}
		return float64(n) / float64(d), true
	}
	fw, ok1 := frac(0, false)
	fh, ok2 := frac(8, false)
	ho, ok3 := frac(16, true)
	vo, ok4 := frac(24, true)
	if !ok1 || !ok2 || !ok3 || !ok4 || fw < 1 || fh < 1 {
		return 0, 0, w, h, false
	}
	// (its centre is the picture's, moved by the offsets)
	left := ho + float64(w-1)/2 - (fw-1)/2
	top := vo + float64(h-1)/2 - (fh-1)/2
	x0, y0, cw, ch = int(math.Round(left)), int(math.Round(top)), int(math.Round(fw)), int(math.Round(fh))
	if x0 < 0 || y0 < 0 || cw <= 0 || ch <= 0 || x0+cw > w || y0+ch > h {
		return 0, 0, w, h, false
	}
	return x0, y0, cw, ch, true
}

// Grid is a grid item's layout: its rows and columns of tiles, and the
// picture's size.
type Grid struct{ Rows, Cols, W, H int }

// ParseGrid reads a grid item's data.
func ParseGrid(b []byte) (Grid, error) {
	r := &reader{b: b}
	r.u8()
	flags := r.u8()
	g := Grid{Rows: int(r.u8()) + 1, Cols: int(r.u8()) + 1}
	size := 2
	if flags&1 != 0 {
		size = 4
	}
	g.W, g.H = int(r.n(size)), int(r.n(size))
	if r.bad {
		return g, ErrFormat
	}
	return g, nil
}

// AuxType is an auxC property's type (an alpha plane's
// urn:mpeg:mpegB:cicp:systems:auxiliary:alpha).
func (it *Item) AuxType() string {
	p := it.Prop("auxC")
	if len(p) < 5 {
		return ""
	}
	s := p[4:]
	for i, c := range s {
		if c == 0 {
			return string(s[:i])
		}
	}
	return string(s)
}

// IsAlpha says whether an auxiliary item is an alpha plane.
func (it *Item) IsAlpha() bool {
	t := it.AuxType()
	return t == "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha" || t == "urn:mpeg:hevc:2015:auxid:1"
}

// Transform is the item's rotation (counter-clockwise quarter turns,
// irot) and mirroring (imir: 0 a vertical axis, 1 horizontal; -1 none),
// in the order they apply.
func (it *Item) Transform() (rot, mirror int, order []string) {
	mirror = -1
	for _, p := range it.Props {
		switch {
		case p.Type == "irot" && len(p.Data) >= 1:
			rot = int(p.Data[0] & 3)
			order = append(order, "irot")
		case p.Type == "imir" && len(p.Data) >= 1:
			mirror = int(p.Data[0] & 1)
			order = append(order, "imir")
		}
	}
	return
}

// Colr is an nclx colr property's matrix_coefficients and full-range
// flag (ok false: none).
func (it *Item) Colr() (matrix int, full, ok bool) {
	p := it.Prop("colr")
	if len(p) < 11 || string(p[:4]) != "nclx" {
		return 0, false, false
	}
	return int(binary.BigEndian.Uint16(p[8:])), p[10]&0x80 != 0, true
}

func (it *Item) String() string { return fmt.Sprintf("item %d (%s)", it.ID, it.Type) }

package layout

import (
	"fmt"
	"hash/maphash"
	"math"
	"os"
	"reflect"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A Memo keeps what laying a document out measured (flex and grid items'
// heights at a width, boxes' preferred widths), for its next layouts: a
// page whose scripts change a little lays out again in full each time,
// and measuring is most of it (each box laid out ten times over in
// nested flex and grid containers).
//
// What's kept is by the box's signature: a hash of what laying it out
// reads (its kind, element, style, text, replaced content and the
// attributes layout looks at), and its children's. A box whose subtree
// changed in any of these has another signature, and is measured again.
// What the signatures can't see (the fonts) is the engine's to say:
// Reset.
//
// Entries are kept for a layout after the one that last used them; the
// trees of those layouts are kept too, so the styles and nodes the
// signatures hash the addresses of aren't freed and their addresses
// reused.
type Memo struct {
	heights, oldHeights map[memoKey]float32
	widths, oldWidths   map[uint64][2]float32
	styles, oldStyles   map[*style.Style]uint64 // styles' hashes
	lines, oldLines     map[lineKey]*keptLines  // (keeplines.go)
	lineHits            int
	tree, oldTree       *Box
	vh                  float32 // the height of the viewport they were measured in
	turned              bool    // with vertical text
	resizing            resizing
	hits                int // measures found (for tests)
	// Check measures again whatever it finds, and says where that
	// differs (ZEROPOINT_LAYOUT_CHECK=1 sets it).
	Check bool

	// The boxes kept (keep.go): those of era, as of the round'th Lay;
	// watched are the replaced ones that can change unmarked, olds those
	// it did without.
	era           *era
	round, reused int
	watched, olds []*Box
	held          int   // the boxes in those reused
	over          *Memo // a helper's: what it reads besides (ahead.go)
	letters       bool  // there's been a ::first-letter or a ::first-line
}

type memoKey struct {
	sig         uint64
	w, cbW, cbH float32
	hang        uint64 // (hangKey)
}

// NewMemo is an empty Memo.
func NewMemo() *Memo { return &Memo{Check: os.Getenv("ZEROPOINT_LAYOUT_CHECK") != ""} }

// Reset forgets everything: the fonts changed.
func (m *Memo) Reset() {
	if m != nil {
		m.heights, m.oldHeights, m.widths, m.oldWidths, m.tree, m.oldTree = nil, nil, nil, nil, nil, nil
		m.styles, m.oldStyles = nil, nil
		m.lines, m.oldLines = nil, nil
		m.era, m.watched = nil, nil
		m.resizing.drop()
	}
}

// resizing is what's kept between layouts while the viewport's width
// changes from one to the next (a window being dragged): the inline content
// of blocks (ifc), its text shaped and where it can break found, neither of
// which goes by the width. It's a lot to keep, so it goes once the width
// stays. So it is while a page changes how wide part of it is (a panel
// sliding out): one layout after another has much of the same text again.
type resizing struct {
	runs  int // layouts one after another with much of the same text
	vw    float32
	moves int // the layouts it changed at, and those since that it didn't
	still int
	text  []*Box // those with their ifc
	runes int    // in them
}

const (
	resizeRuns  = 3
	resizeMoves = 2       // changes that are a drag, not a window maximized
	resizeStill = 8       // (a page with containers is laid out some times over)
	resizeRunes = 400_000 // the most text kept: some 100 bytes each
)

// resizeAgain is how many blocks' text is much (fewer, in tests).
var resizeAgain = 64

// lay is told of a layout in a viewport vw wide.
func (r *resizing) lay(vw float32) {
	if vw != r.vw {
		r.vw, r.still = vw, 0
		r.moves++
	} else if r.still++; r.still >= resizeStill {
		r.moves = 0
		r.drop()
	}
}

// had is told how many blocks a layout had the text of that have been laid
// out before, as they are.
func (r *resizing) had(n int) {
	if n < resizeAgain {
		r.runs = 0
	} else if r.runs++; r.runs >= resizeRuns {
		r.still = 0
	}
}

func (r *resizing) drop() {
	for _, b := range r.text {
		b.ifc = nil
	}
	r.text, r.runes = nil, 0
}

// keepsText says whether bs, the boxes a layout made inline content of,
// have it for the next, too.
func (m *Memo) keepsText(bs []*Box) bool {
	if m == nil || m.resizing.moves < resizeMoves && m.resizing.runs < resizeRuns {
		return false
	}
	r := &m.resizing
	if r.runes > resizeRunes {
		r.drop() // (boxes since gone among them)
	}
	for _, b := range bs {
		if b.ifc == nil {
			continue
		}
		if r.runes += len(b.ifc.runes); r.runes > resizeRunes {
			b.ifc = nil
			continue
		}
		r.text = append(r.text, b)
	}
	return true
}

// turn starts a layout of tree in a viewport vh tall: what the last didn't
// use goes, and all of it if the tree's turned (vertical text goes by the
// viewport's height) and that changed. (Other lengths of the viewport's
// are in the styles.)
func (m *Memo) turn(tree *Box, vh float32, turned bool) {
	if vh != m.vh && (turned || m.turned) {
		m.Reset()
	}
	m.vh, m.turned = vh, turned
	m.oldHeights, m.heights = m.heights, map[memoKey]float32{}
	m.oldWidths, m.widths = m.widths, map[uint64][2]float32{}
	m.oldLines, m.lines = m.lines, map[lineKey]*keptLines{}
	m.oldTree, m.tree = m.tree, tree
	m.oldStyles, m.styles = m.styles, map[*style.Style]uint64{}
}

// styleHash is a hash of s's values, but for its custom properties
// (layout reads none: what's made of them is in the others). A
// restyle of the whole page (a custom property set on the root) gives
// each element a new style, mostly the same as the last.
func (m *Memo) styleHash(s *style.Style) uint64 {
	if s == nil {
		return 0
	}
	if h, ok := m.styles[s]; ok {
		return h
	}
	h, ok := m.oldStyles[s]
	if o := m.over; !ok && o != nil {
		if h, ok = o.styles[s]; !ok {
			h, ok = o.oldStyles[s]
		}
	}
	if !ok {
		h = hashStyle(s)
	}
	m.styles[s] = h
	return h
}

var customsType, counterType = reflect.TypeFor[*style.Customs](), reflect.TypeFor[*style.CounterStyle]()

// hashValue mixes v's value into h: what it points to, not where.
func hashValue(h uint64, v reflect.Value) uint64 {
	switch v.Kind() {
	case reflect.Bool:
		return mixB(h, v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return mix(h, uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return mix(h, v.Uint())
	case reflect.Float32, reflect.Float64:
		return mix(h, math.Float64bits(v.Float()))
	case reflect.String:
		return mixStr(h, v.String())
	case reflect.Struct:
		for i := range v.NumField() {
			h = hashValue(h, v.Field(i))
		}
		return h
	case reflect.Array:
		for i := range v.Len() {
			h = hashValue(h, v.Index(i))
		}
		return h
	case reflect.Slice:
		h = mix(h, uint64(v.Len())+1)
		for i := range v.Len() {
			h = hashValue(h, v.Index(i))
		}
		return h
	case reflect.Map:
		// In no order: the entries' hashes summed.
		var sum uint64
		it := v.MapRange()
		for it.Next() {
			sum += hashValue(hashValue(1, it.Key()), it.Value())
		}
		return mix(mix(h, uint64(v.Len())+2), sum)
	case reflect.Pointer:
		if v.Type() == customsType {
			return h
		}
		if v.IsNil() {
			return mix(h, 3)
		}
		if v.Type() == counterType {
			return mix(h, v.Elem().FieldByName("ID").Uint())
		}
		return hashValue(mix(h, 4), v.Elem())
	case reflect.Interface:
		if v.IsNil() {
			return mix(h, 5)
		}
		return hashValue(mixStr(h, v.Elem().Type().String()), v.Elem())
	}
	// Funcs and channels: by where they are.
	if v.IsNil() {
		return mix(h, 6)
	}
	return mix(h, uint64(v.Pointer()))
}

func (m *Memo) height(k memoKey) (float32, bool) {
	if h, ok := m.heights[k]; ok {
		m.hits++
		return h, true
	}
	if h, ok := m.oldHeights[k]; ok {
		m.heights[k] = h
		m.hits++
		return h, true
	}
	if o := m.over; o != nil {
		h, ok := o.heights[k]
		if !ok {
			h, ok = o.oldHeights[k]
		}
		if ok {
			m.heights[k] = h
			m.hits++
			return h, true
		}
	}
	return 0, false
}

func (m *Memo) width(sig uint64) ([2]float32, bool) {
	if v, ok := m.widths[sig]; ok {
		return v, true
	}
	if v, ok := m.oldWidths[sig]; ok {
		m.widths[sig] = v
		return v, true
	}
	if o := m.over; o != nil {
		v, ok := o.widths[sig]
		if !ok {
			v, ok = o.oldWidths[sig]
		}
		if ok {
			m.widths[sig] = v
			return v, true
		}
	}
	return [2]float32{}, false
}

// mismatch reports a remembered measure that measuring again gave
// otherwise (Check).
func mismatch(what string, b *Box, kept, now any) {
	name := "anonymous"
	if b.Node != nil {
		name = b.Node.Data
		if id := b.Node.Attr("id"); id != "" {
			name += "#" + id
		}
		if c := b.Node.Attr("class"); c != "" {
			name += "." + c
		}
	}
	fmt.Fprintf(os.Stderr, "layout memo: %s of %s %s: kept %v, measured %v\n", what, name, b.Pseudo, kept, now)
}

var memoSeed = maphash.MakeSeed()

func mix(h, x uint64) uint64 {
	h ^= x + 0x9e3779b97f4a7c15 + h<<6 + h>>2
	h ^= h >> 31
	h *= 0xbf58476d1ce4e5b9
	return h ^ h>>29
}

func mixPtr[T any](h uint64, p *T) uint64 { return mix(h, uint64(uintptr(unsafe.Pointer(p)))) }

func mixStr(h uint64, s string) uint64 { return mix(h, maphash.String(memoSeed, s)) }

func mixF(h uint64, f float32) uint64 { return mix(h, uint64(*(*uint32)(unsafe.Pointer(&f)))) }

func mixB(h uint64, b bool) uint64 {
	if b {
		return mix(h, 1)
	}
	return mix(h, 2)
}

// layoutAttrs are the attributes layout reads from elements (the rest it
// takes from styles, or the tree took when it was built).
var layoutAttrs = map[string]bool{"alt": true, "cols": true, "rows": true, "size": true, "multiple": true,
	"colspan": true, "rowspan": true, "span": true, "type": true, "contenteditable": true,
	"border": true, "frameborder": true}

// sign gives b and what's in it their signatures. styleID is b's
// parent's style's: an anonymous wrapper's style is made afresh each
// time the tree is, from its parent's.
func (l *Layout) sign(b *Box, parentStyle uint64) uint64 {
	if l.laying && b.sig != 0 && !l.turned {
		return b.sig // (kept)
	}
	var st uint64
	if b.Anonymous && b.Pseudo == "" && b.Kind != Text && b.Style != nil {
		st = mix(mix(parentStyle, 0xa), uint64(b.Style.Display.Kind)+1)
		st = mixB(mixB(st, skips(b)), b.Style.Display.Math)
	} else {
		st = l.Memo.styleHash(b.Style)
	}
	h := mix(uint64(b.Kind)+1, st)
	h = mixPtr(h, b.Node)
	h = mixStr(h, b.Pseudo)
	h = mixStr(h, b.Text)
	if b.Kind == Text && b.Style != nil && b.Style.TextTransform != "none" {
		h = mixStr(h, langOf(b)) // (capitals go by it)
	}
	if b.line != nil {
		h = mix(h, l.Memo.styleHash(b.line.Line))
	}
	if b.Style.Outside != nil {
		h = mix(h, uint64(l.shapeReady(b)))
	}
	if b.at != 0 {
		h = mix(h, uint64(b.at))
	}
	h = mixB(mixB(mixB(h, b.Anonymous), b.NoStart), b.NoEnd || b.goesOn || b.legend)
	if r := b.Replaced; r != nil {
		h = mixStr(h, r.URL)
		h = mixF(mixF(mixF(mixF(mixF(h, r.W), r.H), r.DefaultW), r.DefaultH), r.Ratio)
		h = mixB(mixB(mixB(mixB(h, r.Loaded), r.Placeholder), r.Failed), r.Held)
		h = mixStr(mixStr(h, r.Control), r.Label)
		h = mixB(mixB(mixStr(h, r.Symbol), r.Inside), r.Rtl)
		if r.URL != "" && !r.Held && l.Images != nil && !IsCanvasURL(r.URL) {
			iw, ih, ok := l.Images(r.URL)
			h = mixB(mix(mix(h, uint64(int64(iw))), uint64(int64(ih))), ok)
		}
		if vw, vh, ok := l.videoSize(b); ok {
			h = mix(mix(h, uint64(int64(vw))), uint64(int64(vh)))
		}
	}
	if n := b.Node; n != nil && n.Type == dom.ElementNode {
		if n.Was != nil && b.Style != nil && b.Style.ContentVisibility == "hidden" {
			h = mix(mix(h, uint64(math.Float32bits(n.Was[0]))), uint64(math.Float32bits(n.Was[1])))
		}
		for _, a := range n.Attrs {
			if layoutAttrs[a.Name] || n.Namespace == "math" {
				h = mixStr(mixStr(h, a.Name), a.Value)
			}
		}
	}
	if b.Marker != nil {
		h = mix(h, l.sign(b.Marker, st))
	}
	l.signAhead(b, st)
	for _, c := range b.Children {
		h = mix(h, l.sign(c, st))
	}
	h = mix(h, uint64(len(b.Children)))
	b.about()
	if b.made != nil && b.Replaced != nil {
		b.made.images = l.imageSizes(b)
	}
	b.sig = h
	return h
}

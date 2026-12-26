// Package wasm runs WebAssembly for pages (WebAssembly's JS API), on
// wazero: it reads what a module imports and exports, makes the small
// modules the JS API needs (memories, globals and tables made by
// scripts, and the glue that gives a module a mix of a script's
// functions and memories under one import name), and compiles and
// instantiates modules in a Store, one per script realm.
package wasm

import (
	"fmt"
	"math"
	"unicode/utf8"
)

// ValType is a value type.
type ValType byte

const (
	I32       ValType = 0x7f
	I64       ValType = 0x7e
	F32       ValType = 0x7d
	F64       ValType = 0x7c
	V128      ValType = 0x7b
	FuncRef   ValType = 0x70
	ExternRef ValType = 0x6f
	ExnRef    ValType = 0x69
)

// Kind is what an import or export is.
type Kind byte

const (
	KindFunc   Kind = 0
	KindTable  Kind = 1
	KindMemory Kind = 2
	KindGlobal Kind = 3
	KindTag    Kind = 4
)

// String is the kind as the JS API names it.
func (k Kind) String() string {
	switch k {
	case KindFunc:
		return "function"
	case KindTable:
		return "table"
	case KindMemory:
		return "memory"
	case KindGlobal:
		return "global"
	case KindTag:
		return "tag"
	}
	return "unknown"
}

// FuncType is a function's signature.
type FuncType struct {
	Params, Results []ValType
}

func (t FuncType) equal(u FuncType) bool {
	if len(t.Params) != len(u.Params) || len(t.Results) != len(u.Results) {
		return false
	}
	for i := range t.Params {
		if t.Params[i] != u.Params[i] {
			return false
		}
	}
	for i := range t.Results {
		if t.Results[i] != u.Results[i] {
			return false
		}
	}
	return true
}

// Limits are a memory's or table's sizes (in pages or elements).
type Limits struct {
	Min    uint64
	Max    uint64
	HasMax bool
	Shared bool
	Is64   bool
}

// Import is one of a module's imports, with its type.
type Import struct {
	Module, Name string
	Kind         Kind
	Func         FuncType // KindFunc, KindTag
	Elem         ValType  // KindTable: the element type
	Limits       Limits   // KindTable, KindMemory
	Global       ValType  // KindGlobal
	Mutable      bool     // KindGlobal
}

// Export is one of a module's exports.
type Export struct {
	Name  string
	Kind  Kind
	Index uint32
}

// Custom is a custom section.
type Custom struct {
	Name string
	Data []byte
}

// Info is what a module says about itself.
type Info struct {
	Types   []FuncType
	Imports []Import
	Exports []Export
	Customs []Custom
	// Funcs is each function's type, imported ones first.
	Funcs []FuncType
	// Globals is each global's type and mutability, imported first.
	Globals []GlobalType
	// Tags is each tag's type, imported first.
	Tags []FuncType
	// Memories and Tables are the module's own (not imported).
	Memories []Limits
	Tables   []TableType
}

// GlobalType is a global's type.
type GlobalType struct {
	Type    ValType
	Mutable bool
}

// TableType is a table's type.
type TableType struct {
	Elem   ValType
	Limits Limits
}

type reader struct {
	b    []byte
	pos  int
	base int // where b starts in the module
	err  error
}

func (r *reader) fail(format string, args ...any) {
	if r.err == nil {
		r.err = fmt.Errorf(format+" @+%d", append(args, r.base+r.pos)...)
	}
	r.pos = len(r.b)
}

func (r *reader) byte() byte {
	if r.pos >= len(r.b) {
		r.fail("reached end")
		return 0
	}
	c := r.b[r.pos]
	r.pos++
	return c
}

func (r *reader) bytes(n int) []byte {
	if n < 0 || r.pos+n > len(r.b) {
		r.fail("reached end")
		return nil
	}
	s := r.b[r.pos : r.pos+n]
	r.pos += n
	return s
}

func (r *reader) u32() uint32 {
	var v uint64
	for shift := uint(0); ; shift += 7 {
		c := r.byte()
		if r.err != nil {
			return 0
		}
		if shift == 28 && c&0x70 != 0 {
			r.fail("integer too large")
			return 0
		}
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			break
		}
		if shift >= 28 {
			r.fail("integer representation too long")
			return 0
		}
	}
	return uint32(v)
}

func (r *reader) u64() uint64 {
	var v uint64
	for shift := uint(0); ; shift += 7 {
		c := r.byte()
		if r.err != nil {
			return 0
		}
		v |= uint64(c&0x7f) << shift
		if c&0x80 == 0 {
			break
		}
		if shift >= 63 {
			r.fail("integer representation too long")
			return 0
		}
	}
	return v
}

// sleb skips a signed LEB128.
func (r *reader) sleb() {
	for i := 0; ; i++ {
		c := r.byte()
		if r.err != nil || c&0x80 == 0 {
			return
		}
		if i > 10 {
			r.fail("integer representation too long")
			return
		}
	}
}

func (r *reader) name() string {
	n := r.u32()
	b := r.bytes(int(n))
	if r.err == nil && !utf8.Valid(b) {
		r.fail("malformed UTF-8 encoding")
	}
	return string(b)
}

func (r *reader) valType() ValType {
	c := r.byte()
	switch ValType(c) {
	case I32, I64, F32, F64, V128, FuncRef, ExternRef, ExnRef:
		return ValType(c)
	case 0x63, 0x64: // (ref null ht), (ref ht): typed references
		r.sleb()
		return FuncRef
	}
	if r.err == nil {
		r.fail("invalid value type 0x%x", c)
	}
	return 0
}

func (r *reader) limits() Limits {
	flags := r.byte()
	var l Limits
	if flags > 7 {
		r.fail("invalid limits flags 0x%x", flags)
		return l
	}
	l.Is64 = flags&4 != 0
	l.Shared = flags&2 != 0
	if l.Is64 {
		l.Min = r.u64()
	} else {
		l.Min = uint64(r.u32())
	}
	if flags&1 != 0 {
		l.HasMax = true
		if l.Is64 {
			l.Max = r.u64()
		} else {
			l.Max = uint64(r.u32())
		}
	}
	return l
}

func (r *reader) tableType() TableType {
	e := r.valType()
	return TableType{Elem: e, Limits: r.limits()}
}

// constExpr skips a constant expression, through its end.
func (r *reader) constExpr() {
	for r.err == nil {
		op := r.byte()
		switch op {
		case 0x0b:
			return
		case 0x41, 0x42: // i32.const, i64.const
			r.sleb()
		case 0x43:
			r.bytes(4)
		case 0x44:
			r.bytes(8)
		case 0x23, 0xd2: // global.get, ref.func
			r.u32()
		case 0xd0: // ref.null
			r.sleb()
		case 0x6a, 0x6b, 0x6c, 0x7c, 0x7d, 0x7e: // extended-const arithmetic
		case 0xfd:
			if r.u32() == 12 { // v128.const
				r.bytes(16)
			}
		case 0xfb: // GC's constant instructions: their immediates
			sub := r.u32()
			switch sub {
			case 0, 1, 6, 7, 8, 9: // struct.new(_default), array.new(...)
				r.u32()
				if sub == 8 || sub == 9 {
					r.u32()
				}
			case 26, 27, 28: // any.convert_extern, extern.convert_any, ref.i31
			default:
				r.fail("unsupported constant instruction 0xfb %d", sub)
			}
		default:
			r.fail("unsupported constant instruction 0x%x", op)
		}
	}
}

// Parse reads what a module imports and exports (it doesn't validate the
// rest: compiling does).
func Parse(b []byte) (*Info, error) {
	if len(b) < 4 || string(b[:4]) != "\x00asm" {
		return nil, fmt.Errorf("expected magic word 00 61 73 6d, found % x @+0", b[:min(4, len(b))])
	}
	if len(b) < 8 || string(b[4:8]) != "\x01\x00\x00\x00" {
		return nil, fmt.Errorf("expected version 01 00 00 00, found % x @+4", b[4:min(8, len(b))])
	}
	in := &Info{}
	r := &reader{b: b, pos: 8}
	var funcTypes []uint32
	for r.pos < len(b) && r.err == nil {
		id := r.byte()
		size := r.u32()
		start := r.pos
		body := r.bytes(int(size))
		if r.err != nil {
			break
		}
		s := &reader{b: body, base: start}
		switch id {
		case 0:
			name := s.name()
			in.Customs = append(in.Customs, Custom{Name: name, Data: body[s.pos:]})
			s.pos = len(body)
		case 1:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				form := s.byte()
				if form == 0x4e { // rec group: one level, of plain function types
					m := s.u32()
					for ; m > 0 && s.err == nil; m-- {
						in.Types = append(in.Types, s.funcType(s.byte()))
					}
					continue
				}
				in.Types = append(in.Types, s.funcType(form))
			}
		case 2:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				im := Import{Module: s.name(), Name: s.name(), Kind: Kind(s.byte())}
				switch im.Kind {
				case KindFunc:
					ti := s.u32()
					if int(ti) >= len(in.Types) {
						s.fail("unknown type %d", ti)
						break
					}
					im.Func = in.Types[ti]
					in.Funcs = append(in.Funcs, im.Func)
				case KindTable:
					t := s.tableType()
					im.Elem, im.Limits = t.Elem, t.Limits
				case KindMemory:
					im.Limits = s.limits()
				case KindGlobal:
					im.Global = s.valType()
					im.Mutable = s.byte() == 1
					in.Globals = append(in.Globals, GlobalType{im.Global, im.Mutable})
				case KindTag:
					s.byte()
					ti := s.u32()
					if int(ti) >= len(in.Types) {
						s.fail("unknown type %d", ti)
						break
					}
					im.Func = in.Types[ti]
					in.Tags = append(in.Tags, im.Func)
				default:
					s.fail("invalid import kind %d", im.Kind)
				}
				in.Imports = append(in.Imports, im)
			}
		case 3:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				funcTypes = append(funcTypes, s.u32())
			}
		case 4:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				if s.pos < len(body) && body[s.pos] == 0x40 { // a table with an initializer
					s.pos++
					s.byte()
					t := s.tableType()
					s.constExpr()
					in.Tables = append(in.Tables, t)
					continue
				}
				in.Tables = append(in.Tables, s.tableType())
			}
		case 5:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				in.Memories = append(in.Memories, s.limits())
			}
		case 6:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				t := s.valType()
				mut := s.byte() == 1
				s.constExpr()
				in.Globals = append(in.Globals, GlobalType{t, mut})
			}
		case 7:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				in.Exports = append(in.Exports, Export{Name: s.name(), Kind: Kind(s.byte()), Index: s.u32()})
			}
		case 13:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				s.byte()
				ti := s.u32()
				if int(ti) >= len(in.Types) {
					s.fail("unknown type %d", ti)
					break
				}
				in.Tags = append(in.Tags, in.Types[ti])
			}
		default:
			s.pos = len(body) // (the rest: compiling checks them)
		}
		if s.err != nil {
			return nil, s.err
		}
		if s.pos != len(body) {
			return nil, fmt.Errorf("section was shorter than expected size (%d bytes expected, %d decoded) @+%d", len(body), s.pos, start+s.pos)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	for _, ti := range funcTypes {
		if int(ti) >= len(in.Types) {
			return nil, fmt.Errorf("signature index %d out of bounds (%d signatures)", ti, len(in.Types))
		}
		in.Funcs = append(in.Funcs, in.Types[ti])
	}
	return in, nil
}

func (r *reader) funcType(form byte) FuncType {
	if form == 0x50 || form == 0x4f { // sub (final) T: its supertypes, then T
		for n := r.u32(); n > 0 && r.err == nil; n-- {
			r.u32()
		}
		form = r.byte()
	}
	if form != 0x60 {
		r.fail("unsupported type form 0x%x", form)
		return FuncType{}
	}
	var t FuncType
	for n := r.u32(); n > 0 && r.err == nil; n-- {
		t.Params = append(t.Params, r.valType())
	}
	for n := r.u32(); n > 0 && r.err == nil; n-- {
		t.Results = append(t.Results, r.valType())
	}
	return t
}

// ------------------------------------------------------------ encoding --

// enc builds a module.
type enc struct{ b []byte }

func (e *enc) u32(v uint32) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		e.b = append(e.b, c)
		if v == 0 {
			return
		}
	}
}

func (e *enc) u64(v uint64) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		e.b = append(e.b, c)
		if v == 0 {
			return
		}
	}
}

func (e *enc) s64(v int64) {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		done := v == 0 && c&0x40 == 0 || v == -1 && c&0x40 != 0
		if !done {
			c |= 0x80
		}
		e.b = append(e.b, c)
		if done {
			return
		}
	}
}

func (e *enc) name(s string) {
	e.u32(uint32(len(s)))
	e.b = append(e.b, s...)
}

func (e *enc) limits(l Limits) {
	var f byte
	if l.HasMax {
		f |= 1
	}
	if l.Shared {
		f |= 2
	}
	if l.Is64 {
		f |= 4
	}
	e.b = append(e.b, f)
	e.u64(l.Min)
	if l.HasMax {
		e.u64(l.Max)
	}
}

func (e *enc) funcType(t FuncType) {
	e.b = append(e.b, 0x60)
	e.u32(uint32(len(t.Params)))
	for _, p := range t.Params {
		e.b = append(e.b, byte(p))
	}
	e.u32(uint32(len(t.Results)))
	for _, p := range t.Results {
		e.b = append(e.b, byte(p))
	}
}

// module is a module under construction: its sections, in order.
type module struct {
	types   []FuncType
	imports []Import
	funcs   []uint32 // own functions' type indices
	tables  []TableType
	mems    []Limits
	tags    []FuncType
	globals []globalDef
	exports []Export
	code    [][]byte // own functions' bodies (locals and instructions)
	declare []uint32 // functions declared for ref.func (a declarative segment)
}

type globalDef struct {
	t    GlobalType
	init []byte // the initializer, through its end
}

func (m *module) typeIndex(t FuncType) uint32 {
	for i, u := range m.types {
		if u.equal(t) {
			return uint32(i)
		}
	}
	m.types = append(m.types, t)
	return uint32(len(m.types) - 1)
}

func (m *module) bytes() []byte {
	for _, im := range m.imports { // (their types first: the type section's written first)
		if im.Kind == KindFunc || im.Kind == KindTag {
			m.typeIndex(im.Func)
		}
	}
	for _, t := range m.tags {
		m.typeIndex(t)
	}
	out := &enc{b: []byte("\x00asm\x01\x00\x00\x00")}
	section := func(id byte, n int, f func(e *enc)) {
		if n == 0 {
			return
		}
		s := &enc{}
		s.u32(uint32(n))
		f(s)
		out.b = append(out.b, id)
		out.u32(uint32(len(s.b)))
		out.b = append(out.b, s.b...)
	}
	section(1, len(m.types), func(e *enc) {
		for _, t := range m.types {
			e.funcType(t)
		}
	})
	section(2, len(m.imports), func(e *enc) {
		for _, im := range m.imports {
			e.name(im.Module)
			e.name(im.Name)
			e.b = append(e.b, byte(im.Kind))
			switch im.Kind {
			case KindFunc:
				e.u32(m.typeIndex(im.Func))
			case KindTag:
				e.b = append(e.b, 0)
				e.u32(m.typeIndex(im.Func))
			case KindTable:
				e.b = append(e.b, byte(im.Elem))
				e.limits(im.Limits)
			case KindMemory:
				e.limits(im.Limits)
			case KindGlobal:
				e.b = append(e.b, byte(im.Global))
				if im.Mutable {
					e.b = append(e.b, 1)
				} else {
					e.b = append(e.b, 0)
				}
			}
		}
	})
	section(3, len(m.funcs), func(e *enc) {
		for _, f := range m.funcs {
			e.u32(f)
		}
	})
	section(4, len(m.tables), func(e *enc) {
		for _, t := range m.tables {
			e.b = append(e.b, byte(t.Elem))
			e.limits(t.Limits)
		}
	})
	section(5, len(m.mems), func(e *enc) {
		for _, l := range m.mems {
			e.limits(l)
		}
	})
	section(13, len(m.tags), func(e *enc) {
		for _, t := range m.tags {
			e.b = append(e.b, 0)
			e.u32(m.typeIndex(t))
		}
	})
	section(6, len(m.globals), func(e *enc) {
		for _, g := range m.globals {
			e.b = append(e.b, byte(g.t.Type))
			if g.t.Mutable {
				e.b = append(e.b, 1)
			} else {
				e.b = append(e.b, 0)
			}
			e.b = append(e.b, g.init...)
		}
	})
	section(7, len(m.exports), func(e *enc) {
		for _, x := range m.exports {
			e.name(x.Name)
			e.b = append(e.b, byte(x.Kind))
			e.u32(x.Index)
		}
	})
	if len(m.declare) > 0 {
		section(9, 1, func(e *enc) {
			e.b = append(e.b, 3, 0) // declarative, of funcref (elemkind 0)
			e.u32(uint32(len(m.declare)))
			for _, f := range m.declare {
				e.u32(f)
			}
		})
	}
	section(10, len(m.code), func(e *enc) {
		for _, c := range m.code {
			e.u32(uint32(len(c)))
			e.b = append(e.b, c...)
		}
	})
	return out.b
}

// constInit is the initializer of a t global holding bits (a value as
// wazero keeps it: an f32's bits in the low half).
func constInit(t ValType, bits uint64) []byte {
	e := &enc{}
	switch t {
	case I32:
		e.b = append(e.b, 0x41)
		e.s64(int64(int32(uint32(bits))))
	case I64:
		e.b = append(e.b, 0x42)
		e.s64(int64(bits))
	case F32:
		e.b = append(e.b, 0x43)
		v := uint32(bits)
		e.b = append(e.b, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
	case F64:
		e.b = append(e.b, 0x44)
		for i := 0; i < 8; i++ {
			e.b = append(e.b, byte(bits>>(8*i)))
		}
	case FuncRef, ExternRef:
		e.b = append(e.b, 0xd0, byte(t))
	default:
		e.b = append(e.b, 0x41, 0) // (v128 globals can't be made from scripts)
	}
	return append(e.b, 0x0b)
}

// F32Bits and F64Bits are how a float is kept in a global or passed.
func F32Bits(f float64) uint64 { return uint64(math.Float32bits(float32(f))) }
func F64Bits(f float64) uint64 { return math.Float64bits(f) }

// emptyModule is what an import from the module named "" is, to wazero
// (which wants names).
const emptyModule = "\x00zp-empty"

// forWazero is b as wazero takes it: without its custom sections, which
// can't make a module invalid but which wazero reads strictly (what it
// reads of them, "name", only names functions in its stack traces), and
// with emptyModule for an import's module named "".
func forWazero(b []byte) []byte {
	out := append([]byte(nil), b[:8]...)
	r := &reader{b: b, pos: 8}
	for r.pos < len(b) && r.err == nil {
		at := r.pos
		id := r.byte()
		size := r.u32()
		body := r.bytes(int(size))
		if r.err != nil {
			return b
		}
		switch id {
		case 0:
			continue
		case 2:
			if nb, ok := renameEmpty(body); ok {
				e := enc{b: []byte{2}}
				e.u32(uint32(len(nb)))
				out = append(append(out, e.b...), nb...)
				continue
			}
		}
		out = append(out, b[at:r.pos]...)
	}
	return out
}

// renameEmpty is an import section's body with emptyModule for the
// module "" (false: it has none).
func renameEmpty(body []byte) ([]byte, bool) {
	r := &reader{b: body}
	var out enc
	any := false
	n := r.u32()
	out.u32(n)
	for ; n > 0 && r.err == nil; n-- {
		mod := r.name()
		if mod == "" {
			mod, any = emptyModule, true
		}
		out.name(mod)
		start := r.pos
		r.name()
		switch r.byte() {
		case 0:
			r.u32()
		case 1:
			r.valType()
			r.limits()
		case 2:
			r.limits()
		case 3:
			r.valType()
			r.byte()
		case 4:
			r.byte()
			r.u32()
		default:
			return nil, false
		}
		out.b = append(out.b, body[start:r.pos]...)
	}
	if r.err != nil || !any {
		return nil, false
	}
	return out.b, true
}

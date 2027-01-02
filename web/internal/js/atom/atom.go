package atom

import (
	"math"
	"strconv"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Atom is an interned property key: a string, a symbol, or an array
// index. Indexes below 2^31-1 are tagged in the atom itself, so they
// are never interned; larger indexes (to 2^32-2) are interned strings
// that the table remembers are indexes. 0 is no atom.
type Atom uint32

const (
	indexTag = 1 << 31
	maxTag   = indexTag - 2 // the largest index held in a tag
)

// Index is the atom of array index i, when i is small enough to be
// tagged (see Table.Index for any index).
func Index(i uint32) (Atom, bool) {
	if i > maxTag {
		return 0, false
	}
	return Atom(i | indexTag), true
}

// TaggedIndex is a tagged index atom's index.
func (a Atom) TaggedIndex() (uint32, bool) {
	if a&indexTag != 0 {
		return uint32(a &^ indexTag), true
	}
	return 0, false
}

// Symbol is a symbol value: unique, with an optional description.
type Symbol struct {
	value.Header
	atom        Atom
	Description *String // nil: none
	// Private says it's an embedder's private symbol: never among an
	// object's own keys (Reflect.ownKeys, getOwnPropertySymbols...).
	Private bool
	// Owner is, for a class's private name, what it names: "" a field,
	// "m" a method or accessor, "s" a static one; then ":" and the
	// class's name.
	Owner string
}

// Value is the symbol as a value.
func (s *Symbol) Value() value.Value { return value.FromHeap(unsafe.Pointer(s)) }

// Atom is the symbol's atom.
func (s *Symbol) Atom() Atom { return s.atom }

// SymbolOf is v's symbol, or nil when v isn't one.
func SymbolOf(v value.Value) *Symbol {
	if v.HeapKind() == value.KindSymbol {
		return (*Symbol)(v.Pointer())
	}
	return nil
}

type entry struct {
	str   *String // a string atom's string
	sym   *Symbol // a symbol atom's symbol
	index uint32  // an interned array index's value
	isIdx bool
}

// Table interns keys for one runtime. It is not safe for concurrent
// use (a runtime belongs to one goroutine at a time).
type Table struct {
	entries []entry // by atom; [0] unused
	narrow  map[string]Atom
	wide    map[string]Atom // keyed by the code units' bytes
	base    *Table          // NewTableOver's: its atoms are t's first
}

// NewTable makes an empty table.
func NewTable() *Table {
	return &Table{entries: make([]entry, 1, 256), narrow: map[string]Atom{}, wide: map[string]Atom{}}
}

// NewTableOver makes a table that starts with base's atoms, each the
// same atom in it. Any number of tables may be over one base, on any
// goroutines: nothing may be interned in base any more.
func NewTableOver(base *Table) *Table {
	t := NewTable()
	t.entries = append(make([]entry, 0, len(base.entries)+1024), base.entries...)
	t.base = base
	return t
}

// lookup is the atom of a string's characters, if t has it.
func (t *Table) lookup(wide bool, key string) (a Atom, ok bool) {
	if wide {
		if a, ok = t.wide[key]; !ok && t.base != nil {
			a, ok = t.base.wide[key]
		}
		return a, ok
	}
	if a, ok = t.narrow[key]; !ok && t.base != nil {
		a, ok = t.base.narrow[key]
	}
	return a, ok
}

// Settle works out all a string works out of itself when asked (its
// atom, its hash), interning it in t: tables over t, on any goroutines,
// may then share it.
func (t *Table) Settle(s *String) {
	t.Intern(s)
	s.Hash()
}

// SettleAll is Settle for all that's in t: names scripts come by as
// strings (Object.keys) are its own.
func (t *Table) SettleAll() {
	for _, e := range t.entries {
		if e.str != nil {
			e.str.Hash()
		}
	}
}

func (t *Table) add(e entry) Atom {
	if len(t.entries) >= indexTag {
		panic("atom: table full")
	}
	t.entries = append(t.entries, e)
	return Atom(len(t.entries) - 1)
}

// Intern is s's atom: its index atom when s is a canonical array index
// ("0", "17", not "017" or "4294967295").
func (t *Table) Intern(s *String) Atom {
	if s.tab == t || s.tab != nil && s.tab == t.base {
		return s.atom
	}
	s = s.flat()
	if i, ok := canonicalIndex(s); ok {
		if a, ok := Index(i); ok {
			return a
		}
	}
	var a Atom
	var ok bool
	if !s.wide {
		if a, ok = t.lookup(false, s.latin()); !ok {
			a = t.add(t.indexEntry(s))
			t.narrow[s.latin()] = a
		}
	} else {
		key := unsafe.String((*byte)(s.at), 2*len(s.u16()))
		if a, ok = t.lookup(true, key); !ok {
			a = t.add(entry{str: s})
			t.wide[string([]byte(key))] = a
		}
	}
	if s.tab == nil {
		s.tab, s.atom = t, a
	}
	return a
}

// InternBytes is the atom of the Latin-1 characters b: false if they may
// be an array index (what starts with a digit).
func (t *Table) InternBytes(b []byte) (Atom, bool) {
	if len(b) > 0 && b[0] >= '0' && b[0] <= '9' {
		return 0, false
	}
	if a, ok := t.narrow[string(b)]; ok {
		return a, true
	}
	return t.Intern(FromBytes(b)), true
}

func (t *Table) indexEntry(s *String) entry {
	if i, ok := canonicalIndex(s); ok {
		return entry{str: s, index: i, isIdx: true}
	}
	return entry{str: s}
}

// InternString is the atom of Go string s.
func (t *Table) InternString(s string) Atom {
	if isASCII(s) { // (as its characters are kept: no String to make, for one t has)
		if a, ok := t.lookup(false, s); ok {
			return a
		}
	}
	return t.Intern(New(s))
}

// IndexAtom is the atom of array index i (any index up to 2^32-2).
func (t *Table) IndexAtom(i uint32) Atom {
	if a, ok := Index(i); ok {
		return a
	}
	return t.Intern(FromLatin1(strconv.FormatUint(uint64(i), 10)))
}

// NewSymbol makes a symbol and its atom.
func (t *Table) NewSymbol(desc *String) *Symbol {
	s := &Symbol{Header: value.Header{Kind: value.KindSymbol}, Description: desc}
	s.atom = t.add(entry{sym: s})
	return s
}

// ArrayIndex is a's array index, if it is one.
func (t *Table) ArrayIndex(a Atom) (uint32, bool) {
	if i, ok := a.TaggedIndex(); ok {
		return i, true
	}
	if int(a) < len(t.entries) && t.entries[a].isIdx {
		return t.entries[a].index, true
	}
	return 0, false
}

// IsSymbol reports whether a is a symbol's atom.
func (t *Table) IsSymbol(a Atom) bool {
	return a&indexTag == 0 && int(a) < len(t.entries) && t.entries[a].sym != nil
}

// Symbol is a symbol atom's symbol (nil for other atoms).
func (t *Table) Symbol(a Atom) *Symbol {
	if a&indexTag != 0 || int(a) >= len(t.entries) {
		return nil
	}
	return t.entries[a].sym
}

// Name is a string or index atom's string (nil for symbols).
func (t *Table) Name(a Atom) *String {
	if i, ok := a.TaggedIndex(); ok {
		return FromLatin1(strconv.FormatUint(uint64(i), 10))
	}
	return t.entries[a].str
}

// Key is a's value as a property key: a string or a symbol.
func (t *Table) Key(a Atom) value.Value {
	if s := t.Symbol(a); s != nil {
		return s.Value()
	}
	return t.Name(a).Value()
}

// Len is the number of atoms interned.
func (t *Table) Len() int { return len(t.entries) - 1 }

// canonicalIndex reports whether s is an array index written as
// ToString(index) writes it.
func canonicalIndex(s *String) (uint32, bool) {
	if s.wide || s.n == 0 || s.n > 10 {
		return 0, false
	}
	l := s.latin()
	if l[0] == '0' {
		return 0, len(l) == 1
	}
	var n uint64
	for i := 0; i < len(l); i++ {
		c := l[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + uint64(c-'0')
	}
	if n >= math.MaxUint32 {
		return 0, false
	}
	return uint32(n), true
}

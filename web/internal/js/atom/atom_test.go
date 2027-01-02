package atom

import (
	"math"
	"strings"
	"testing"
)

func TestStringKinds(t *testing.T) {
	a := New("café")
	if !a.IsLatin1() || a.Len() != 4 || a.At(3) != 0xe9 || a.String() != "café" {
		t.Errorf("latin-1 string: %v %d %q", a.IsLatin1(), a.Len(), a.String())
	}
	b := New("a€b\U0001F600")
	if b.IsLatin1() || b.Len() != 5 || b.At(1) != 0x20ac || b.At(3) != 0xd83d || b.String() != "a€b\U0001F600" {
		t.Errorf("wide string: %v %d %q", b.IsLatin1(), b.Len(), b.String())
	}
	if c := FromUTF16([]uint16{'h', 0xff}); !c.IsLatin1() {
		t.Error("UTF-16 of Latin-1 characters stays wide")
	}
	if lone := FromUTF16([]uint16{'x', 0xd800}); lone.String() != "x�" || lone.Len() != 2 {
		t.Errorf("lone surrogate: %q", lone.String())
	}
}

func TestRopes(t *testing.T) {
	s := Empty
	var want strings.Builder
	for i := 0; i < 2000; i++ {
		piece := New(strings.Repeat("ab", i%5+1))
		s = Concat(s, piece)
		want.WriteString(strings.Repeat("ab", i%5+1))
	}
	if s.right == nil {
		t.Fatal("a long concatenation isn't a rope")
	}
	if s.Len() != want.Len() || s.At(want.Len()-1) != 'b' || s.right != nil {
		t.Fatalf("rope: length %d, want %d; flattened %v", s.Len(), want.Len(), s.right == nil)
	}
	if s.String() != want.String() {
		t.Error("rope's characters")
	}
	w := Concat(Concat(New(strings.Repeat("x", 40)), New("€")), New(strings.Repeat("y", 40)))
	if w.IsLatin1() || w.Len() != 81 || w.At(40) != 0x20ac || w.At(80) != 'y' {
		t.Error("wide rope")
	}
	if Concat(New("ab"), New("cd")).right != nil {
		t.Error("a short concatenation made a rope")
	}
}

func TestCompare(t *testing.T) {
	r := Concat(New(strings.Repeat("a", 40)), New("b"))
	if !Equal(r, New(strings.Repeat("a", 40)+"b")) || Equal(New("ab"), New("ac")) {
		t.Error("Equal")
	}
	for _, c := range []struct {
		a, b string
		want int
	}{{"a", "b", -1}, {"b", "a", 1}, {"ab", "a", 1}, {"", "", 0}, {"€", "z", 1}, {"\U0001F600", "￿", -1}} {
		if got := Compare(New(c.a), New(c.b)); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if !StrictEquals(New("x").Value(), New("x").Value()) || StrictEquals(New("1").Value(), New("2").Value()) {
		t.Error("StrictEquals on strings")
	}
}

func TestToNumber(t *testing.T) {
	for _, c := range []struct {
		s    string
		want float64
	}{{"42", 42}, {"007", 7}, {" 1.5 ", 1.5}, {"", 0}, {"x", math.NaN()}, {"　-3", -3}} {
		got := New(c.s).ToNumber().Float64()
		if got != c.want && !(math.IsNaN(got) && math.IsNaN(c.want)) {
			t.Errorf("%q → %v, want %v", c.s, got, c.want)
		}
	}
}

func TestInterning(t *testing.T) {
	tab := NewTable()
	a, b := tab.InternString("length"), tab.Intern(Concat(New("len"), New("gth")))
	if a != b || a == 0 {
		t.Errorf("same key, atoms %d and %d", a, b)
	}
	if tab.InternString("Length") == a {
		t.Error("different keys, same atom")
	}
	w := tab.InternString("€")
	if w == a || tab.InternString("€") != w || tab.Name(w).String() != "€" {
		t.Error("wide keys")
	}
	n := tab.Len()
	for _, s := range []string{"0", "17", "2147483646"} {
		at := tab.InternString(s)
		if i, ok := tab.ArrayIndex(at); !ok || tab.Name(at).String() != s {
			t.Errorf("%q: index %d %v", s, i, ok)
		}
	}
	if tab.Len() != n {
		t.Error("small indexes were interned")
	}
	big := tab.InternString("4294967294")
	if i, ok := tab.ArrayIndex(big); !ok || i != 4294967294 || tab.IndexAtom(4294967294) != big {
		t.Error("the largest index")
	}
	for _, s := range []string{"4294967295", "01", "-1", "1.0", ""} {
		if _, ok := tab.ArrayIndex(tab.InternString(s)); ok {
			t.Errorf("%q counted as an index", s)
		}
	}
	s1, s2 := tab.NewSymbol(New("x")), tab.NewSymbol(New("x"))
	if s1.Atom() == s2.Atom() || !tab.IsSymbol(s1.Atom()) || tab.IsSymbol(a) || tab.Symbol(s2.Atom()) != s2 {
		t.Error("symbols")
	}
	if SymbolOf(tab.Key(s1.Atom())) != s1 || StringOf(tab.Key(a)) == nil {
		t.Error("Key")
	}
}

func TestStringOps(t *testing.T) {
	s := New("héllo w€rld")
	if got := s.Slice(6, 9).String(); got != "w€r" {
		t.Errorf("Slice: %q", got)
	}
	if !s.Slice(0, 5).IsLatin1() || s.Slice(3, 3) != Empty || s.Slice(0, s.Len()) != s {
		t.Error("Slice kinds")
	}
	if u := New("ab").UTF16(); len(u) != 2 || u[1] != 'b' || New("x€").UTF16()[1] != 0x20ac {
		t.Error("UTF16")
	}
	if New("é").Latin1() != "\xe9" {
		t.Error("Latin1")
	}
	if c := Concat(New("€"), New("x")); c.IsLatin1() || c.String() != "€x" || c.right != nil {
		t.Error("a short wide concatenation")
	}
	a, b := New(strings.Repeat("q", 50)), Concat(New(strings.Repeat("q", 25)), New(strings.Repeat("q", 25)))
	if a.Hash() != b.Hash() || a.Hash() == New("r").Hash() || !Equal(a, b) {
		t.Error("Hash")
	}
	if Equal(New("€"), New("₭")) || !Equal(New("€"), New("€")) {
		t.Error("wide Equal")
	}
	tab := NewTable()
	x1, x2 := New("same"), New("same")
	tab.Intern(x1)
	tab.Intern(x2)
	if !Equal(x1, x2) || Equal(x1, New("diff")) {
		t.Error("interned Equal")
	}
	if !SameValue(New("a").Value(), New("a").Value()) || StrictEquals(New("1").Value(), New("1").Value()) == false {
		t.Error("SameValue on strings")
	}
}

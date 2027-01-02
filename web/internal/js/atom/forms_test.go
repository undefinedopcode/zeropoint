package atom

import (
	"slices"
	"strings"
	"testing"
	"unsafe"
)

var sink *String

func BenchmarkConcatShort(b *testing.B) {
	x, y := New("name"), New("17")
	b.ReportAllocs()
	for b.Loop() {
		sink = Concat(x, y)
	}
}

func BenchmarkSlice(b *testing.B) {
	x := New(strings.Repeat("lorem ipsum ", 10))
	b.ReportAllocs()
	for b.Loop() {
		sink = x.Slice(12, 17)
	}
}

// Strings of all lengths, made every way, come out the same.
func TestStringForms(t *testing.T) {
	var full, over strings.Builder
	for i := range 90 {
		full.WriteByte(byte('a' + i%26))
		over.WriteRune(rune('a' + i%26))
	}
	for _, src := range []string{full.String(), over.String()[:40] + "€" + over.String()[40:], "é" + full.String()} {
		all := New(src)
		u := all.UTF16()
		for i := range u {
			for _, j := range []int{i + 1, i + 7, i + 8, i + 9, i + 24, i + 25, i + 40, i + 41, len(u)} {
				if j > len(u) {
					continue
				}
				want := FromUTF16(slices.Clone(u[i:j]))
				part := all.Slice(i, j)
				k := (i + j + 1) / 2
				both := Concat(all.Slice(i, k), all.Slice(k, j))
				for _, s := range []*String{part, both, Concat(both, Empty), New(part.String())} {
					if s.Len() != j-i || !Equal(s, want) || Compare(s, want) != 0 || s.Hash() != want.Hash() || s.String() != want.String() ||
						!slices.Equal(s.UTF16(), u[i:j]) || s.At(j-i-1) != u[j-1] || s.IsLatin1() != want.IsLatin1() {
						t.Fatalf("%q, %d to %d: %q, want %q", src, i, j, s.String(), want.String())
					}
				}
			}
		}
	}
	if n := unsafe.Sizeof(String{}); n != 40 {
		t.Errorf("a string's %d bytes", n)
	}
}

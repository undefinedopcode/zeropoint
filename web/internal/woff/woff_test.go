package woff

import (
	"bytes"
	"os"
	"testing"

	"github.com/go-text/typesetting/font"
)

func face(t *testing.T, name string) (*font.Face, []byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	sfnt, err := Decode(b)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	f, err := font.ParseTTF(bytes.NewReader(sfnt))
	if err != nil {
		t.Fatalf("%s: parsing what came of it: %v", name, err)
	}
	return f, sfnt
}

func TestDecode(t *testing.T) {
	w1, _ := face(t, "roboto.woff")
	w2, _ := face(t, "roboto.woff2")
	for _, r := range "Hello World" {
		g1, ok1 := w1.NominalGlyph(r)
		g2, ok2 := w2.NominalGlyph(r)
		if !ok1 || !ok2 {
			t.Fatalf("%q: no glyph (%v %v)", r, ok1, ok2)
		}
		if a1, a2 := w1.HorizontalAdvance(g1), w2.HorizontalAdvance(g2); a1 != a2 {
			t.Errorf("%q: advance %v and %v", r, a1, a2)
		}
		e1, _ := w1.GlyphExtents(g1)
		e2, _ := w2.GlyphExtents(g2)
		if e1 != e2 {
			t.Errorf("%q: extents %+v and %+v", r, e1, e2)
		}
		o1, o2 := w1.GlyphData(g1).(font.GlyphOutline), w2.GlyphData(g2).(font.GlyphOutline)
		if len(o1.Segments) != len(o2.Segments) || len(o1.Segments) == 0 && r != ' ' {
			t.Errorf("%q: %d and %d segments", r, len(o1.Segments), len(o2.Segments))
			continue
		}
		for i := range o1.Segments {
			if o1.Segments[i] != o2.Segments[i] {
				t.Errorf("%q: segment %d: %+v and %+v", r, i, o1.Segments[i], o2.Segments[i])
				break
			}
		}
	}
}

func TestAxes(t *testing.T) {
	_, sfnt := face(t, "inter-vf.woff2")
	axes := Axes(sfnt)
	found := false
	for _, a := range axes {
		if a.Tag == "wght" && a.Min == 100 && a.Max == 900 {
			found = true
		}
	}
	if !found {
		t.Errorf("axes %+v", axes)
	}
	_, static := face(t, "roboto.woff2")
	if a := Axes(static); len(a) != 0 {
		t.Errorf("static font axes %+v", a)
	}
}

func TestBad(t *testing.T) {
	b, _ := os.ReadFile("testdata/roboto.woff2")
	for i := 0; i < len(b); i += 7 {
		Decode(b[:i]) // truncated: errors, never panics
		c := append([]byte(nil), b...)
		c[i] ^= 0xff
		Decode(c)
	}
}

func FuzzDecode(f *testing.F) {
	for _, n := range []string{"roboto.woff", "roboto.woff2", "inter-vf.woff2"} {
		b, _ := os.ReadFile("testdata/" + n)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if s, err := Decode(b); err == nil {
			Axes(s)
		}
	})
}

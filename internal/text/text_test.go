package text

import (
	"testing"

	"github.com/undefinedopcode/gopu/internal/render"
)

func TestShapeAndRasterize(t *testing.T) {
	s := New(512, nil)
	b := s.Shape("Hello, gopu ✓\nsecond line", Style{Size: 16})
	if len(b.Lines) != 2 || b.Width <= 0 || b.LineHeight <= 0 {
		t.Fatalf("bad block: %d lines, width %v, line height %v", len(b.Lines), b.Width, b.LineHeight)
	}
	if len(b.Lines[0].Glyphs) < 12 {
		t.Fatalf("expected glyphs for the first line, got %d", len(b.Lines[0].Glyphs))
	}
	mono := s.Shape("iiii", Style{Family: "monospace", Size: 16})
	wide := s.Shape("MMMM", Style{Family: "monospace", Size: 16})
	if mono.Width != wide.Width {
		t.Errorf("monospace widths differ: %v vs %v", mono.Width, wide.Width)
	}
	g := b.Lines[0].Glyphs[0]
	slot, ok := s.glyph(glyphKey{g.Face, g.ID, b.Lines[0].size, 0})
	if !ok || slot.w == 0 || slot.h == 0 {
		t.Fatalf("H did not rasterize: %+v", slot)
	}
	// An H has ink in every row of its bitmap (both stems run top to
	// bottom), which catches bitmaps written with the wrong stride.
	for y := slot.y; y < slot.y+slot.h; y++ {
		var ink int
		for x := slot.x; x < slot.x+slot.w; x++ {
			ink += int(s.Atlas.Pix[(y*s.Atlas.W+x)*4+3])
		}
		if ink == 0 {
			t.Fatalf("H bitmap row %d of %d is blank", y-slot.y, slot.h)
		}
	}
}

func TestCarets(t *testing.T) {
	s := New(256, nil)
	l := s.Shape("héllo ✓ ffi", Style{Size: 16}).Lines[0]
	if l.Runes != 11 {
		t.Fatalf("runes = %d", l.Runes)
	}
	prev := float32(-1)
	for i := 0; i <= l.Runes; i++ {
		x := l.CaretX(i)
		if x < prev {
			t.Fatalf("caret %d at %v goes backwards from %v", i, x, prev)
		}
		prev = x
	}
	if l.CaretX(l.Runes) != l.Width || l.CaretX(0) != 0 {
		t.Fatalf("ends: %v, %v (width %v)", l.CaretX(0), l.CaretX(l.Runes), l.Width)
	}
	if got := l.RuneAt(l.CaretX(3) + 0.4); got != 3 {
		t.Fatalf("RuneAt near caret 3 = %d", got)
	}
	empty := s.Shape("", Style{Size: 16}).Lines[0]
	if empty.Runes != 0 || empty.CaretX(0) != 0 || empty.RuneAt(50) != 0 {
		t.Fatal("empty line carets")
	}
}

func TestMonospaceAdvancesAreWholePixels(t *testing.T) {
	s := New(256, nil)
	l := s.Shape("does something", Style{Family: "monospace", Size: 13}).Lines[0]
	for i, g := range l.Glyphs {
		if g.X != float32(int(g.X)) {
			t.Fatalf("glyph %d at x=%v, not a whole pixel", i, g.X)
		}
	}
	// Proportional text keeps fractional advances.
	p := s.Shape("does something", Style{Size: 13}).Lines[0]
	frac := false
	for _, g := range p.Glyphs {
		frac = frac || g.X != float32(int(g.X))
	}
	if !frac {
		t.Fatal("proportional text was snapped too")
	}
}

func lineText(l *Line, src []rune, start int) string { return string(src[start : start+l.Runes]) }

func TestWrap(t *testing.T) {
	s := New(1024, nil)
	st := Style{Size: 14}
	str := "the quick brown fox jumps over the lazy dog"
	full := s.Shape(str, st)
	if len(full.Lines) != 1 {
		t.Fatalf("unwrapped: %d lines", len(full.Lines))
	}
	w := full.Width / 3
	b := s.ShapeWrap(str, st, Wrap{MaxWidth: w})
	if len(b.Lines) < 3 {
		t.Fatalf("wrapped to %v: %d lines", w, len(b.Lines))
	}
	src, at, total := []rune(str), 0, 0
	for _, l := range b.Lines {
		if l.Width > w+0.5 {
			t.Fatalf("line %q is %v wide, limit %v", lineText(l, src, at), l.Width, w)
		}
		// Lines break between words: each starts with a letter.
		if txt := lineText(l, src, at); txt[0] == ' ' {
			t.Fatalf("line starts with a space: %q", txt)
		}
		at += l.Runes
		total += l.Runes
	}
	if total != len(src) {
		t.Fatalf("lines cover %d of %d runes", total, len(src))
	}
	// A long word with no break opportunity still breaks (when necessary).
	long := s.ShapeWrap("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", st, Wrap{MaxWidth: 50})
	if len(long.Lines) < 2 {
		t.Fatal("an overlong word didn't break")
	}
}

func TestEllipsis(t *testing.T) {
	s := New(1024, nil)
	st := Style{Size: 14}
	str := "a fairly long label that will not fit"
	full := s.Shape(str, st)
	b := s.ShapeWrap(str, st, Wrap{MaxWidth: full.Width / 2, NoWrap: true, Ellipsis: true})
	l := b.Lines[0]
	if len(b.Lines) != 1 || !l.Truncated || l.Width > full.Width/2+0.5 || l.Runes >= len([]rune(str)) {
		t.Fatalf("ellipsis: %d lines, truncated %v, width %v (limit %v), %d runes",
			len(b.Lines), l.Truncated, l.Width, full.Width/2, l.Runes)
	}
	// Text that fits is left alone.
	if fit := s.ShapeWrap(str, st, Wrap{MaxWidth: full.Width + 10, NoWrap: true, Ellipsis: true}); fit.Lines[0].Truncated {
		t.Fatal("truncated text that fits")
	}
	// MaxLines clamps wrapped text, ending the last line with "…".
	c := s.ShapeWrap(str+" "+str+" "+str, st, Wrap{MaxWidth: full.Width / 2, MaxLines: 2, Ellipsis: true})
	if len(c.Lines) != 2 || !c.Lines[1].Truncated || c.Lines[0].Truncated {
		t.Fatalf("max lines: %d lines, truncated %v %v", len(c.Lines), c.Lines[0].Truncated, c.Lines[len(c.Lines)-1].Truncated)
	}
	// Across paragraphs too.
	p := s.ShapeWrap("one\ntwo\nthree", st, Wrap{MaxLines: 2, Ellipsis: true})
	if len(p.Lines) != 2 || !p.Lines[1].Truncated {
		t.Fatalf("paragraphs: %d lines, last truncated %v", len(p.Lines), p.Lines[len(p.Lines)-1].Truncated)
	}
}

func TestTrailingSpaceKept(t *testing.T) {
	s := New(1024, nil)
	a, b := s.Shape("ab", Style{Size: 14}), s.Shape("ab  ", Style{Size: 14})
	if b.Width <= a.Width || b.Lines[0].CaretX(4) <= b.Lines[0].CaretX(2) {
		t.Fatalf("trailing spaces have no width: %v vs %v", b.Width, a.Width)
	}
}

func TestBidiOrder(t *testing.T) {
	s := New(1024, nil)
	// Latin, then Hebrew: the Hebrew run is drawn right to left, so its
	// first letter (shin, U+05E9) comes last visually.
	b := s.Shape("ab שלום", Style{Size: 14})
	g := b.Lines[0].Glyphs
	if len(g) < 6 {
		t.Skipf("no Hebrew font: %d glyphs", len(g))
	}
	last := g[len(g)-1]
	if last.Cluster != 3 {
		t.Fatalf("rightmost glyph is rune %d, want 3 (the first Hebrew letter)", last.Cluster)
	}
	for i := 1; i < len(g); i++ {
		if g[i].X < g[i-1].X {
			t.Fatalf("glyphs not in visual order at %d", i)
		}
	}
}

func TestEmojiFaces(t *testing.T) {
	s := New(1024, nil)
	if s.emojiMap() == nil {
		t.Skip("no font map")
	}
	isEmojiFont := func(g Glyph) bool {
		_, ok := g.Face.GlyphDataBitmap(g.ID)
		return ok
	}
	b := s.Shape("a😀 ♥ ❤️ ©", Style{Size: 20})
	byCluster := map[int]Glyph{}
	for _, g := range b.Lines[0].Glyphs {
		if _, seen := byCluster[g.Cluster]; !seen {
			byCluster[g.Cluster] = g
		}
	}
	if !isEmojiFont(byCluster[1]) {
		t.Skip("no colour emoji font for 😀")
	}
	if isEmojiFont(byCluster[0]) || isEmojiFont(byCluster[3]) || isEmojiFont(byCluster[8]) {
		t.Fatal("text characters (a, ♥, ©) came from the emoji font")
	}
	if !isEmojiFont(byCluster[5]) {
		t.Fatal("❤ with VS16 didn't come from the emoji font")
	}
	// A skin-toned emoji is one glyph.
	tone := s.Shape("👍🏽", Style{Size: 20}).Lines[0].Glyphs
	if len(tone) != 1 {
		t.Fatalf("👍🏽 is %d glyphs", len(tone))
	}
	if !emojiPresentation('😀') || emojiPresentation('©') || emojiPresentation('a') || !emojiPresentation(0x1F1F3) {
		t.Fatal("emojiPresentation table")
	}
}

func TestColorGlyph(t *testing.T) {
	s := New(1024, nil)
	g := s.Shape("😀", Style{Size: 24}).Lines[0].Glyphs[0]
	bm, ok := colorGlyph(g.Face, g.ID, 24)
	if !ok {
		t.Skip("no bitmap colour emoji font")
	}
	if !bm.Color || bm.W < 18 || bm.W > 32 || bm.H < 18 || bm.H > 32 || bm.Top < 15 {
		t.Fatalf("emoji bitmap %dx%d at (%d, %d), color %v", bm.W, bm.H, bm.Left, bm.Top, bm.Color)
	}
	colors := map[[3]uint8]bool{}
	for i := 0; i < len(bm.Pix); i += 4 {
		r, gg, b, a := bm.Pix[i], bm.Pix[i+1], bm.Pix[i+2], bm.Pix[i+3]
		if r > a || gg > a || b > a {
			t.Fatalf("pixel %d isn't premultiplied: %d %d %d %d", i/4, r, gg, b, a)
		}
		if a == 255 {
			colors[[3]uint8{r >> 5, gg >> 5, b >> 5}] = true
		}
	}
	if len(colors) < 3 {
		t.Fatalf("emoji has %d colours", len(colors))
	}
	// Drawn untinted, from a colour slot.
	var l render.List
	s.Draw(&l, s.Shape("😀", Style{Size: 24}), 0, 0, render.Color{R: 1, A: 1}, 1)
	if len(l.Glyphs) != 1 || !l.Glyphs[0].Colored || l.Glyphs[0].Color.G != 1 {
		t.Fatalf("drawn glyph %+v", l.Glyphs)
	}
}

func TestEmojiSpacing(t *testing.T) {
	s := New(1024, nil)
	st := Style{Size: 14}
	// The space after an emoji is the text font's space.
	with := s.Shape("😀 a", st).Lines[0]
	alone := s.Shape("😀", st).Lines[0]
	plain := s.Shape(" a", st).Lines[0]
	if d := with.Width - alone.Width - plain.Width; d > 0.5 || d < -0.5 {
		t.Fatalf("emoji + \" a\" is %v wide; emoji %v + \" a\" %v", with.Width, alone.Width, plain.Width)
	}
}

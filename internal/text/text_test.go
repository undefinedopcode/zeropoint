package text

import (
	"math"
	"strings"
	"testing"

	"github.com/go-text/typesetting/font"
	"golang.org/x/image/math/fixed"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

func TestShapeAndRasterize(t *testing.T) {
	s := New(512, nil)
	b := s.Shape("Hello, zeropoint ✓\nsecond line", Style{Size: 16})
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
	slot, ok := s.glyph(glyphKey{face: g.Face, id: g.ID, size: b.Lines[0].size})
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

func TestBidiCarets(t *testing.T) {
	s := New(1024, nil)
	// a b ␠ ש ל ו ם ␠ c d: the Hebrew is drawn reversed between "ab " and " cd".
	l := s.Shape("ab שלום cd", Style{Size: 16}).Lines[0]
	if !l.RTL(3) || l.RTL(2) || l.RTL(8) {
		t.Skip("no right-to-left run (no Hebrew font?)")
	}
	x := func(i int) float32 { return l.CaretX(i) }
	if !(x(3) > x(4) && x(4) > x(5) && x(5) > x(6)) {
		t.Fatalf("carets don't run right to left in the Hebrew: %v %v %v %v", x(3), x(4), x(5), x(6))
	}
	if d := x(3) - x(7); d > 0.01 || d < -0.01 {
		t.Fatalf("the Hebrew's start (%v) and the position after it (%v) should both be its right edge", x(3), x(7))
	}
	if x(6) <= x(2) || x(10) != l.CaretX(10) || x(10) < x(9) {
		t.Fatalf("edges: before ם %v, before space %v, end %v", x(6), x(2), x(10))
	}
	// "b ש" crosses into the Hebrew: b and the space on the left, ש at
	// the Hebrew run's right end.
	sp := l.Spans(1, 4)
	if len(sp) != 2 || sp[0][0] != x(1) || sp[1][1] != x(3) {
		t.Fatalf("spans %v (carets 1=%v 3=%v)", sp, x(1), x(3))
	}
	// One-direction ranges are one span.
	if sp := l.Spans(3, 7); len(sp) != 1 {
		t.Fatalf("the whole Hebrew word is %d spans", len(sp))
	}
	// Clicking the right half of ש puts the caret before it (logically).
	mid := (x(3) + x(4)) / 2
	if got := l.RuneAt(mid + 1); got != 3 && got != 7 {
		t.Fatalf("RuneAt right half of ש = %d", got)
	}
}

func TestBidiNumbers(t *testing.T) {
	s := New(1024, nil)
	// Numbers after Arabic join its right-to-left run: "— مرحبا 123"
	// shows as "— 123 مرحبا".
	l := s.Shape("— مرحبا 123", Style{Size: 16}).Lines[0]
	if !l.RTL(2) {
		t.Skip("no right-to-left run (no Arabic font?)")
	}
	pos := map[int]float32{}
	for _, g := range l.Glyphs {
		if _, ok := pos[g.Cluster]; !ok {
			pos[g.Cluster] = g.X
		}
	}
	// "1" (rune 8) is left of the Arabic's first letter (rune 2), and
	// "123" still reads left to right.
	if !(pos[8] < pos[2] && pos[8] < pos[9] && pos[9] < pos[10]) {
		t.Fatalf("positions: 1=%v 2=%v 3=%v, م=%v", pos[8], pos[9], pos[10], pos[2])
	}
	// Numbers after Latin text stay put.
	l = s.Shape("ab 123", Style{Size: 16}).Lines[0]
	if l.Glyphs[3].Cluster != 3 {
		t.Fatalf("plain number reordered: %+v", l.Glyphs[3])
	}
}

func TestItalic(t *testing.T) {
	s := New(512, nil)
	face := func(family string, italic bool) *font.Face {
		b := s.Shape("a", Style{Family: family, Size: 16, Italic: italic})
		return b.Lines[0].Glyphs[0].Face
	}
	desc := func(f *font.Face) font.Description { return f.Font.Describe() }
	up, it := face("JetBrains Mono", false), face("JetBrains Mono", true)
	if !strings.Contains(strings.ToLower(desc(up).Family), "jetbrains") {
		t.Skip("JetBrains Mono isn't installed")
	}
	if up == it || desc(it).Aspect.Style != font.StyleItalic {
		t.Fatalf("italic face %+v", desc(it))
	}
	// A family without italic keeps its upright face, not another family.
	if desc(face("Agave Nerd Font Mono", false)).Family == "Agave Nerd Font Mono" &&
		desc(face("Agave Nerd Font Mono", true)).Family != "Agave Nerd Font Mono" {
		t.Fatalf("italic Agave fell back to %q", desc(face("Agave Nerd Font Mono", true)).Family)
	}
}

func TestTabStops(t *testing.T) {
	s := New(512, nil)
	st := Style{Family: "monospace", Size: 16, Tab: 4}
	sp := s.Shape(" ", st).Lines[0].Width
	for _, c := range []struct {
		str  string
		col  int // the caret after the last rune, in columns
		want int
	}{
		{"\tx", 1, 4}, {"ab\tx", 3, 4}, {"abcd\tx", 5, 8}, {"\t\t", 2, 8}, {"abc\t", 4, 4},
	} {
		l := s.Shape(c.str, st).Lines[0]
		if got := l.CaretX(c.col); math.Abs(float64(got-float32(c.want)*sp)) > 0.01 {
			t.Errorf("%q: caret %d at %v, want column %d (%v)", c.str, c.col, got, c.want, float32(c.want)*sp)
		}
	}
	// Without Tab a tab is a space, and never a glyph of its own.
	l := s.Shape("a\tb", Style{Family: "monospace", Size: 16}).Lines[0]
	if math.Abs(float64(l.CaretX(2)-2*sp)) > 0.01 {
		t.Errorf("a plain tab is %v wide", l.CaretX(2)-sp)
	}
}

func TestDrawLineColors(t *testing.T) {
	s := New(512, nil)
	l := s.Shape("ab", Style{Size: 16}).Lines[0]
	red, blue := render.Color{R: 1, A: 1}, render.Color{B: 1, A: 1}
	var list render.List
	list.Reset()
	s.DrawLine(&list, l, 0, 0, func(c int) render.Color {
		if c == 0 {
			return red
		}
		return blue
	}, render.Color{}, 1)
	if len(list.Glyphs) != 2 || list.Glyphs[0].Color != red || list.Glyphs[1].Color != blue {
		t.Fatalf("glyphs %+v", list.Glyphs)
	}
}

func TestShapeRich(t *testing.T) {
	s := New(512, nil)
	plain := Style{Size: 14}
	bold := Style{Size: 14, Weight: font.WeightBold}
	code := Style{Size: 12, Family: "monospace"}
	str := "a bold word and code here"
	// "a " plain, "bold" bold, " word and " plain, "code" code, " here" plain
	runs := []Run{{2, plain}, {6, bold}, {16, plain}, {20, code}, {25, plain}}
	b := s.ShapeRich(str, runs, Wrap{})
	if len(b.Lines) != 1 {
		t.Fatalf("%d lines, want 1", len(b.Lines))
	}
	all := s.ShapeWrap(str, plain, Wrap{})
	if b.Lines[0].Runes != all.Lines[0].Runes {
		t.Fatalf("%d runes, want %d", b.Lines[0].Runes, all.Lines[0].Runes)
	}
	var sizes = map[int]fixed.Int26_6{}
	for _, g := range b.Lines[0].Glyphs {
		sizes[g.Cluster] = g.size
	}
	if sizes[16] != 12*64 || sizes[0] != 14*64 {
		t.Errorf("glyph sizes %v at 'code', %v at 'a'; want each its run's", sizes[16], sizes[0])
	}
	plainBold := s.ShapeWrap("bold", plain, Wrap{}).Width
	if bw := s.ShapeWrap("bold", bold, Wrap{}).Width; bw <= plainBold {
		t.Skipf("no bold face here (%v vs %v)", bw, plainBold)
	}

	// Wrapped narrow, every rune lands on a line once, in order.
	w := s.ShapeRich(str, runs, Wrap{MaxWidth: 60})
	if len(w.Lines) < 3 {
		t.Fatalf("%d lines at 60px; want it wrapped", len(w.Lines))
	}
	total := 0
	for _, l := range w.Lines {
		total += l.Runes
	}
	if total != len([]rune(str)) {
		t.Errorf("lines hold %d runes; want %d", total, len([]rune(str)))
	}

	// A newline starts a paragraph, runs carrying across it.
	p := s.ShapeRich("one\ntwo", []Run{{5, bold}, {7, plain}}, Wrap{})
	if len(p.Lines) != 2 || p.Lines[1].Runes != 3 {
		t.Fatalf("two paragraphs: %d lines", len(p.Lines))
	}
}

// Monospaced text fits the width it measures: its whole-pixel advances
// are what the wrapper measures too (it once broke "Ctrl+Shift+Y" at its
// own width, as a table cell sized to it).
func TestMonospaceFitsItsWidth(t *testing.T) {
	s := New(512, nil)
	for _, size := range []float32{11.44, 12.32, 13, 14} {
		st := Style{Size: size, Family: "monospace"}
		full := s.ShapeWrap("Ctrl+Shift+Y", st, Wrap{})
		if b := s.ShapeWrap("Ctrl+Shift+Y", st, Wrap{MaxWidth: full.Width}); len(b.Lines) != 1 {
			t.Errorf("size %v: %d lines at its own width %v", size, len(b.Lines), full.Width)
		}
		runs := []Run{{End: 5, Style: st}, {End: 12, Style: Style{Size: size}}}
		full = s.ShapeRich("Ctrl+Shift+Y", runs, Wrap{})
		if b := s.ShapeRich("Ctrl+Shift+Y", runs, Wrap{MaxWidth: full.Width}); len(b.Lines) != 1 {
			t.Errorf("size %v rich: %d lines at its own width %v", size, len(b.Lines), full.Width)
		}
	}
}

// Paragraphs in one script after another shape as they do on their own:
// a font map whose script is set again to what it was keeps the fonts it
// found for it, and one set to another finds that script's.
func TestScriptsInTurn(t *testing.T) {
	paras := []string{"plain latin", "ab שלום cd", "مرحبا بالعالم", "Ελληνικά and latin", "नमस्ते दुनिया", "Кириллица", "สวัสดีชาวโลก", "漢字とかな", "한국어 텍스트", "latin again", "שלום", "more latin"}
	shared := New(1024, nil)
	for i, p := range paras {
		got := shared.Shape(p, Style{Size: 14}).Lines[0].Glyphs
		want := New(1024, nil).Shape(p, Style{Size: 14}).Lines[0].Glyphs
		if len(got) != len(want) {
			t.Fatalf("paragraph %d: %d glyphs, alone %d", i, len(got), len(want))
		}
		for j := range got {
			if got[j].ID != want[j].ID || got[j].X != want[j].X {
				t.Fatalf("paragraph %d glyph %d: %v at %v, alone %v at %v", i, j, got[j].ID, got[j].X, want[j].ID, want[j].X)
			}
		}
	}
}

// A family's weights and styles share a font map (each map has its own
// copy of the system's font index and of the fonts it loads), and each
// still gets its own face, asked for in any order.
func TestFontMapPerFamily(t *testing.T) {
	s := New(256, nil)
	face := func(w font.Weight, italic bool) *font.Face {
		fm, err := s.fontMap("sans-serif", w, italic)
		if err != nil {
			t.Fatal(err)
		}
		return fm.ResolveFace('a')
	}
	regular, bold, italic := face(font.WeightNormal, false), face(font.WeightBold, false), face(font.WeightNormal, true)
	if len(s.maps) != 1 {
		t.Errorf("%d font maps for one family, want 1", len(s.maps))
	}
	if again := face(font.WeightNormal, false); again != regular {
		t.Error("regular resolved differently after bold and italic")
	}
	if face(font.WeightBold, false) != bold || face(font.WeightNormal, true) != italic {
		t.Error("bold or italic resolved differently the second time")
	}
	if bold == regular && italic == regular {
		t.Skip("no bold or italic face here")
	}
}

package web

import (
	"os"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("internal/woff/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// width is how wide an element is laid out.
func fontStyleFor(z *Zero, fam string) text.Style {
	return text.Style{Family: z.cur.fonts.webFont(fam) + ",sans-serif", Size: 40, Weight: 400}
}

func width(t *testing.T, z *Zero, id string) float32 {
	t.Helper()
	p, ok := z.page.Places()[z.cur.dom.ByID(id)]
	if !ok {
		t.Fatalf("%s isn't laid out", id)
	}
	return p.W
}

func TestWebFonts(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style>
@font-face { font-family: "Page Sans"; src: local("Nope"), url(/f/roboto.woff2) format("woff2"), url(/f/roboto.woff) format("woff"); }
@font-face { font-family: "Page Sans"; src: url(/f/cyrillic.woff2) format("woff2"); unicode-range: U+0400-045F; }
@font-face { font-family: "Unused"; src: url(/f/unused.woff2); }
@font-face { font-family: Var; src: url(/f/inter.woff2) format("woff2-variations"); font-weight: 100 900; }
@font-face { font-family: One; src: url(/f/one.woff2); font-weight: 400; }
@font-face { font-family: One; src: url(/f/one.woff2); font-weight: 800; }
span { display: inline-block; font-size: 40px }
#a { font-family: "Page Sans", sans-serif }
#v1 { font-family: Var; font-weight: 300 } #v2 { font-family: Var; font-weight: 800 }
#o1 { font-family: One } #o2 { font-family: One; font-weight: 800 }
</style><span id=a>Hello World</span><br><span id=v1>Hello</span> <span id=v2>Hello</span> <span id=o1>Hello</span> <span id=o2>Hello</span>`,
		"https://e.com/f/roboto.woff2": fixture(t, "roboto.woff2"),
		"https://e.com/f/roboto.woff":  fixture(t, "roboto.woff"),
		"https://e.com/f/inter.woff2":  fixture(t, "inter-vf.woff2"),
		"https://e.com/f/one.woff2":    fixture(t, "inter-vf.woff2"),
	}}
	z := NewZero(ZeroOptions{Fetcher: s})
	z.Load("https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.relayout()
	before := width(t, z, "a")
	deadline := time.Now().Add(3 * time.Second)
	for z.cur.fonts.webFont("Page Sans") == "" || z.cur.fonts.webFont("Var") == "" || z.cur.fonts.webFont("One") == "" {
		if time.Now().After(deadline) {
			t.Fatal("the fonts weren't added")
		}
		time.Sleep(10 * time.Millisecond)
		z.relayout()
	}
	z.relayout()
	after := width(t, z, "a")
	if before == after {
		t.Errorf("the text wasn't laid out again in the font: %v", after)
	}
	// Variable weights are instances: bolder is wider.
	if w1, w2 := width(t, z, "v1"), width(t, z, "v2"); w2 <= w1 {
		t.Errorf("weights 300 and 800: %v %v", w1, w2)
	}
	// So are those a rule of one weight each gives (Google Fonts').
	if w1, w2, v2 := width(t, z, "o1"), width(t, z, "o2"), width(t, z, "v2"); w2 <= w1 || w2 != v2 {
		t.Errorf("rules for 400 and 800 of one file: %v %v, want %v", w1, w2, v2)
	}
	// Only what the page needs was fetched: not the unused family, not the
	// range its text hasn't.
	s.mu.Lock()
	ones := 0
	for _, r := range s.asked {
		if strings.HasSuffix(r.URL.Path, "/one.woff2") {
			if ones++; ones > 1 {
				t.Error("a file fetched for each face")
			}
		}
		if strings.Contains(r.URL.Path, "unused") || strings.Contains(r.URL.Path, "cyrillic") || strings.HasSuffix(r.URL.Path, ".woff") {
			t.Errorf("fetched %s", r.URL)
		}
	}
	s.mu.Unlock()
	// The document's fonts go with it.
	z.dropFonts(z.cur, testText)
	if z.cur.fonts.webFont("Page Sans") != "" {
		t.Error("not dropped")
	}
	z.relayout() // and come back when it's shown
	if z.cur.fonts.webFont("Page Sans") == "" {
		t.Error("not added again")
	}
}

// A family split by unicode-range: whichever part comes first, the text
// takes the part that has its characters.
func TestWebFontRanges(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style>
@font-face { font-family: P; src: url(/f/greek.woff2); unicode-range: U+0370-03FF; }
@font-face { font-family: P; src: url(/f/latin.woff2); unicode-range: U+0000-00FF; }
span { display: inline-block; font: 40px P, sans-serif }
</style><span id=a>Hello World</span><span>Ω</span>`,
		// The "greek" part is really Inter: added first, it mustn't be what
		// Latin text gets.
		"https://e.com/f/greek.woff2": fixture(t, "inter-vf.woff2"),
		"https://e.com/f/latin.woff2": fixture(t, "roboto.woff2"),
	}}
	z := NewZero(ZeroOptions{Fetcher: s})
	z.Load("https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.relayout()
	deadline := time.Now().Add(3 * time.Second)
	for strings.Count(z.cur.fonts.webFont("P"), ",") < 1 {
		if time.Now().After(deadline) {
			t.Fatalf("the fonts weren't added: %q", z.cur.fonts.webFont("P"))
		}
		time.Sleep(10 * time.Millisecond)
		z.relayout()
	}
	z.relayout()
	b := testText.Shape("Hello World", fontStyleFor(z, "P"))
	if d := b.Lines[0].Glyphs[0].Face.Describe(); d.Family != "Roboto" {
		t.Errorf("Latin text in %v", d)
	}
}

// A font that only sizes are measured in is fetched all the same, and they
// go by it when it comes.
func TestWebFontMeasured(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style>@font-face { font-family: M; src: url(/f/inter.woff2) }
div { font: 100px M, serif; height: 1px; width: 10ch }</style><div id=d></div>`,
		"https://e.com/f/inter.woff2": fixture(t, "inter-vf.woff2"),
	}}
	z := NewZero(ZeroOptions{Fetcher: s})
	z.Load("https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	var w float32
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		z.relayout()
		if w = z.page.BoxOf(z.cur.dom.ByID("d")).W; w > 505 { // (serif's 0 is half an em)
			return
		}
	}
	t.Errorf("10ch is %g px wide", w)
}

func TestFontFaceRules(t *testing.T) {
	sh := css.Parse(`@font-face { font-family: 'A B'; src: url("a.eot"), url(a.svg#x) format("svg"), local(A), url(a.woff2) format(woff2) tech(color-COLRv1), url(a.ttf); font-weight: bold; font-style: italic; font-stretch: condensed; font-display: swap; unicode-range: U+0-7F, U+4??; }`, css.Options{})
	f := parseFontFace(style.FontFaceRule{FontFace: sh.FontFaces[0], Base: mustURL("https://e.com/css/")})
	if f == nil {
		t.Fatal("no face")
	}
	if f.family != "ab" || len(f.srcs) != 2 || f.srcs[0].local != "A" || f.srcs[1].url != "https://e.com/css/a.ttf" || f.weight != [2]float32{700, 700} ||
		!f.italic || f.stretch != 75 || f.display != "swap" || len(f.ranges) != 2 || f.ranges[1] != [2]rune{0x400, 0x4ff} {
		t.Errorf("%+v", f)
	}
}

// font-variant-*, font-feature-settings and font-variation-settings
// reach the shaper: tabular figures and a heavier axis setting each make
// text wider (font-kerning's tested with the text package's).
func TestFontFeatures(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style>
@font-face { font-family: Var; src: url(/f/inter.woff2) format("woff2-variations"); font-weight: 100 900; }
span { display: inline-block; font: 40px Var }
#n2 { font-variant-numeric: tabular-nums } #n3 { font-feature-settings: "tnum" } #n4 { font-variant: tabular-nums }
#w2 { font-variation-settings: "wght" 800 }
</style><span id=n1>1111</span><span id=n2>1111</span><span id=n3>1111</span><span id=n4>1111</span>
<span id=w1>Hello</span><span id=w2>Hello</span>`,
		"https://e.com/f/inter.woff2": fixture(t, "inter-vf.woff2"),
	}}
	z := NewZero(ZeroOptions{Fetcher: s})
	z.Load("https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	deadline := time.Now().Add(3 * time.Second)
	for z.relayout(); z.cur.fonts.webFont("Var") == ""; z.relayout() {
		if time.Now().After(deadline) {
			t.Fatal("the font wasn't added")
		}
		time.Sleep(10 * time.Millisecond)
	}
	z.relayout()
	n1, n2, n3, n4 := width(t, z, "n1"), width(t, z, "n2"), width(t, z, "n3"), width(t, z, "n4")
	if n2 <= n1 || n3 != n2 || n4 != n2 {
		t.Errorf("figures: proportional %v, tabular %v %v %v", n1, n2, n3, n4)
	}
	if w1, w2 := width(t, z, "w1"), width(t, z, "w2"); w2 <= w1 {
		t.Errorf("wght: default %v, 800 %v", w1, w2)
	}
}

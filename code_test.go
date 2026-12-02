package zeropoint

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// wordSyntax highlights "func" as a keyword and digits as numbers, and
// counts the lines it's asked for.
type wordSyntax struct{ asked *int }

type wordDoc struct {
	lines []string
	asked *int
}

func (s wordSyntax) Highlight(prev SyntaxDoc, lines []string) SyntaxDoc {
	return &wordDoc{lines, s.asked}
}

func (d *wordDoc) Line(i int) []SyntaxSpan {
	*d.asked++
	var out []SyntaxSpan
	line := d.lines[i]
	for j := 0; j < len(line); j++ {
		switch {
		case strings.HasPrefix(line[j:], "func"):
			out = append(out, SyntaxSpan{Start: j, End: j + 4, Kind: SyntaxKeyword})
			j += 3
		case line[j] >= '0' && line[j] <= '9':
			out = append(out, SyntaxSpan{Start: j, End: j + 1, Kind: SyntaxNumber})
		}
	}
	return out
}

func glyphColors(h *harness) map[Color]int {
	out := map[Color]int{}
	for _, g := range h.w.list.Glyphs {
		out[Color(g.Color)]++
	}
	return out
}

func TestCodeEditor(t *testing.T) {
	asked := 0
	src := "func a() {\n\treturn 1\n}"
	view := func() *El {
		return Col(
			CodeEditor(&DarkTheme, "src", src).Syntax(wordSyntax{&asked}),
			Button(&DarkTheme, "next", "Next"),
		).Padding(20)
	}
	h := newHarness(t, view())
	n := h.node("src")
	cols := glyphColors(h)
	if cols[DarkSyntax[SyntaxKeyword]] != 4 || cols[DarkSyntax[SyntaxNumber]] != 1 {
		t.Fatalf("keyword %d glyphs, number %d", cols[DarkSyntax[SyntaxKeyword]], cols[DarkSyntax[SyntaxNumber]])
	}
	// Line numbers in a gutter left of the text.
	if n.textX < n.abs.X+20 {
		t.Fatalf("no gutter: text at %v, element at %v", n.textX, n.abs.X)
	}
	numbers := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.X < n.textX && g.Rect.Y >= n.abs.Y && g.Rect.Y < n.abs.Y+n.abs.H {
			numbers++
		}
	}
	if numbers != 3 {
		t.Fatalf("%d line number glyphs, want 3", numbers)
	}

	// Tab indents and keeps the focus; Ctrl+Tab moves it on.
	h.click(n)
	h.key(KeyHome, "", ModCtrl)
	h.key(KeyTab, "\t", 0)
	if !strings.HasPrefix(string(n.edit.text), "\tfunc") || h.w.focus != n {
		t.Fatalf("tab: %q, focus %v", string(n.edit.text), h.w.focus == n)
	}
	if ev := only[TextChanged](h.events()); len(ev) != 1 || ev[0].Text != string(n.edit.text) {
		t.Fatalf("events %+v", ev)
	}
	h.key(KeyTab, "", ModCtrl)
	if h.w.focus == nil || h.w.focus.el.id != "next" {
		t.Fatal("ctrl+tab didn't move the focus")
	}
}

func TestCodeEditorPaintsOnlyWhatShows(t *testing.T) {
	asked := 0
	var b strings.Builder
	for i := range 2000 {
		b.WriteString("x := ")
		b.WriteString(strings.Repeat("1", i%7+1))
		b.WriteString("\n")
	}
	h := newHarness(t, Col(CodeEditor(&DarkTheme, "src", b.String()).Syntax(wordSyntax{&asked}).H(Px(200))).Padding(20))
	if len(h.w.list.Glyphs) > 400 || asked > 40 {
		t.Fatalf("%d glyphs, %d lines highlighted for a 200px view", len(h.w.list.Glyphs), asked)
	}
	// The end: those lines, not the ones before.
	n := h.node("src")
	h.click(n)
	asked = 0
	h.key(KeyEnd, "", ModCtrl)
	if asked > 40 || n.edit.scrollY == 0 {
		t.Fatalf("at the end: %d lines highlighted, scrolled %v", asked, n.edit.scrollY)
	}
}

func TestCodeEditorScrollsSideways(t *testing.T) {
	long := strings.Repeat("word ", 200)
	h := newHarness(t, Col(CodeEditor(&DarkTheme, "src", long+"\nshort").H(Px(120))).Padding(20))
	n := h.node("src")
	ed := n.edit
	ed.moveTo(0, false)
	h.frame()
	h.over(n)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollX: 300})
	h.frame()
	if ed.scrollX <= 0 {
		t.Fatal("didn't scroll sideways")
	}
	x := ed.scrollX
	h.frame()
	if ed.scrollX != x {
		t.Fatal("the view went back to the caret")
	}
	// Typing brings the caret back into view.
	h.click(n)
	h.key(KeyHome, "", ModCtrl)
	h.typeText("a")
	if ed.scrollX > x/2 {
		t.Fatalf("caret out of view: scrolled %v", ed.scrollX)
	}
}

func TestCodeView(t *testing.T) {
	h := newHarness(t, Col(CodeView(&DarkTheme, "src", "abc"), Button(&DarkTheme, "next", "Next")).Padding(20))
	n := h.node("src")
	h.click(n)
	h.typeText("x")
	h.key(KeyBackspace, "", 0)
	h.sys.clipboard = "pasted"
	h.key('v', "\x16", ModCtrl)
	if string(n.edit.text) != "abc" || len(only[TextChanged](h.events())) != 0 {
		t.Fatalf("edited: %q", string(n.edit.text))
	}
	h.key(KeyEnd, "", 0)
	h.key(KeyLeft, "", ModShift)
	h.key('c', "\x03", ModCtrl)
	if h.sys.clipboard != "c" {
		t.Fatalf("copied %q", h.sys.clipboard)
	}
	h.key(KeyTab, "\t", 0)
	if h.w.focus == nil || h.w.focus.el.id != "next" {
		t.Fatal("tab didn't move on from a view")
	}
}

func TestCodeEditorScheme(t *testing.T) {
	cs := ColorScheme{Foreground: Hex("#dddddd"), Background: Hex("#111111")}
	cs.Palette[5] = Hex("#ff00ff")
	asked := 0
	h := newHarness(t, Col(CodeEditor(&DarkTheme, "src", "func").Syntax(wordSyntax{&asked}).Scheme(cs)).Padding(20))
	if glyphColors(h)[cs.Palette[5]] != 4 {
		t.Fatal("keyword not in the scheme's magenta")
	}
	// Explicit colours win.
	var sc SyntaxColors
	sc[SyntaxKeyword] = Hex("#00ff00")
	h.show(Col(CodeEditor(&DarkTheme, "src", "func").Syntax(wordSyntax{&asked}).Scheme(cs).SyntaxColors(sc)).Padding(20))
	if glyphColors(h)[sc[SyntaxKeyword]] != 4 {
		t.Fatal("keyword not in its own colour")
	}
}

// slowSyntax lexes a line in about a millisecond, from the top, saying
// how far it's got.
type slowSyntax struct{}

type slowDoc struct {
	lines []string
	done  int
}

func (slowSyntax) Highlight(prev SyntaxDoc, lines []string) SyntaxDoc { return &slowDoc{lines: lines} }

func (d *slowDoc) Lexed() int { return d.done }

func (d *slowDoc) Line(i int) []SyntaxSpan {
	for ; d.done <= i; d.done++ {
		for t := time.Now(); time.Since(t) < time.Millisecond; {
		}
	}
	return []SyntaxSpan{{Start: 0, End: len(d.lines[i]), Kind: SyntaxKeyword}}
}

// Far into a long file the editor highlights a little a frame, plain
// until then, rather than stall.
func TestCodeEditorLexesInSteps(t *testing.T) {
	src := strings.Repeat("word\n", 800)
	h := newHarness(t, Col(CodeEditor(&DarkTheme, "src", src).Syntax(slowSyntax{}).H(Px(200))).Padding(20))
	n := h.node("src")
	if glyphColors(h)[DarkSyntax[SyntaxKeyword]] == 0 {
		t.Fatal("the top isn't highlighted")
	}
	h.click(n)
	start := time.Now()
	n.edit.moveTo(len(n.edit.text), false)
	h.paint()
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("a frame took %v", d)
	}
	if glyphColors(h)[DarkSyntax[SyntaxKeyword]] != 0 {
		t.Fatal("highlighted lines it can't have reached")
	}
	if !h.w.animating {
		t.Fatal("no frame asked for to go on")
	}
	for i := 0; i < 1000 && h.w.animating; i++ {
		h.paint()
	}
	if glyphColors(h)[DarkSyntax[SyntaxKeyword]] == 0 {
		t.Fatal("never got there")
	}
}

func TestCodeViewGoTo(t *testing.T) {
	var b strings.Builder
	for i := range 300 {
		fmt.Fprintf(&b, "line %d\n", i+1)
	}
	src := b.String()
	h := newHarness(t, Col(CodeView(&DarkTheme, "src", src).GoTo(150).H(Px(200))).Padding(20))
	n := h.node("src")
	ed := n.edit
	if k, _ := ed.lineOf(ed.caret); k != 149 || ed.scrollY <= 0 {
		t.Fatalf("caret on line %d, scrolled %v", k+1, ed.scrollY)
	}
	lh := n.block.LineHeight
	if top := ed.scrollY / lh; top > 149 || top < 149-int32ish(ed.viewH/lh) {
		t.Fatalf("line 150 not in view: top line %v", top)
	}
	// Another file, the same line: gone to again.
	h.show(Col(CodeView(&DarkTheme, "src", "a\n"+src).GoTo(150).H(Px(200))).Padding(20))
	if k, _ := ed.lineOf(ed.caret); k != 149 {
		t.Fatalf("new text: caret on line %d", k+1)
	}
	// The user scrolling away stays away.
	h.over(n)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: -10000})
	h.frame()
	if ed.scrollY != 0 {
		t.Fatalf("scrolled back: %v", ed.scrollY)
	}
}

func int32ish(v float32) float32 { return float32(int(v)) }

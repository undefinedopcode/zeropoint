package zeropoint

import (
	"strings"
	"testing"
	"time"
)

// bigSource is about n lines of Go-like code.
func bigSource(n int) string {
	var b strings.Builder
	for i := 0; b.Len() < n*30; i++ {
		b.WriteString("// Sum adds up xs, which may be empty.\nfunc Sum(xs []int) (total int) {\n\tfor _, x := range xs {\n\t\ttotal += x * 2\n\t}\n\treturn total\n}\n\n")
	}
	return b.String()
}

// TestCodeEditorBigFile types into a 30,000-line file: each keystroke's
// frame must stay quick (it was a reshape of the whole text).
func TestCodeEditorBigFile(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	asked := 0
	src := bigSource(30000)
	h := newHarness(t, Col(CodeEditor(&DarkTheme, "src", src).Syntax(wordSyntax{&asked}).H(Px(400))).Padding(20))
	n := h.node("src")
	h.click(n)
	h.key(KeyEnd, "", ModCtrl)
	h.key(KeyUp, "", 0)
	// The fastest of five batches: a busy machine slows some, a slow
	// editor all of them.
	const batches, keys = 5, 10
	per := time.Hour
	for range batches {
		start := time.Now()
		for range keys {
			h.typeText("x")
		}
		per = min(per, time.Since(start)/keys)
	}
	t.Logf("%d lines: %v a keystroke", n.edit.lineCount(), per)
	if per > 30*time.Millisecond {
		t.Fatalf("%v a keystroke", per)
	}
	h.key('z', "z", ModCtrl)
	if !strings.HasPrefix(string(n.edit.text), "// Sum") || len(n.edit.text) != len([]rune(src)) {
		t.Fatal("undo didn't restore the file")
	}
}

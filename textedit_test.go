package zeropoint

import (
	"fmt"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

func typed(e *textEdit, s string) {
	for _, r := range s {
		e.key(Key(r), string(r), 0)
	}
}

func TestTextEditTyping(t *testing.T) {
	e := &textEdit{}
	typed(e, "hello world")
	if string(e.text) != "hello world" || e.caret != 11 {
		t.Fatalf("got %q caret %d", string(e.text), e.caret)
	}
	e.key(KeyLeft, "", ModCtrl) // to the start of "world"
	if e.caret != 6 {
		t.Fatalf("ctrl+left: caret %d", e.caret)
	}
	e.key(KeyRight, "", ModCtrl|ModShift)
	if e.selected() != "world" {
		t.Fatalf("selection %q", e.selected())
	}
	typed(e, "zeropoint")
	if string(e.text) != "hello zeropoint" {
		t.Fatalf("replace selection: %q", string(e.text))
	}
	e.key(KeyBackspace, "", ModCtrl)
	if string(e.text) != "hello " {
		t.Fatalf("ctrl+backspace: %q", string(e.text))
	}
	e.key(KeyHome, "", 0)
	e.key(KeyDelete, "", 0)
	if string(e.text) != "ello " || e.caret != 0 {
		t.Fatalf("delete: %q caret %d", string(e.text), e.caret)
	}
	if r := e.key('a', "\x01", ModCtrl); r != keyHandled || e.selected() != "ello " {
		t.Fatalf("ctrl+a: %v %q", r, e.selected())
	}
	if r := e.key('c', "\x03", ModCtrl); r != keyCopy {
		t.Fatalf("ctrl+c: %v", r)
	}
	if r := e.key(KeyEnter, "\r", 0); r != keySubmit {
		t.Fatalf("enter: %v", r)
	}
	if r := e.key(KeyEscape, "\x1b", 0); r != keyIgnored {
		t.Fatalf("escape should pass through: %v", r)
	}
	if r := e.key('s', "s", ModCtrl); r != keyIgnored {
		t.Fatalf("ctrl+s should pass through: %v", r)
	}
}

func TestTextEditInsertSanitizes(t *testing.T) {
	e := &textEdit{}
	e.insert("a\nb\tc\x07d")
	if string(e.text) != "a b cd" {
		t.Fatalf("%q", string(e.text))
	}
}

func TestTextEditSelectWord(t *testing.T) {
	e := &textEdit{}
	e.set("foo bar_baz, qux")
	e.selectWord(6)
	if e.selected() != "bar_baz" {
		t.Fatalf("%q", e.selected())
	}
	e.selectWord(11)
	if e.selected() != ", " {
		t.Fatalf("%q", e.selected())
	}
}

func TestTextEditAdoptIgnoresLateEchoes(t *testing.T) {
	e := &textEdit{}
	e.adopt("")
	typed(e, "a")
	e.changed()
	typed(e, "b")
	e.changed()
	// The app's re-render for "a" arrives after "ab" was typed.
	e.adopt("a")
	if string(e.text) != "ab" {
		t.Fatalf("late echo clobbered typing: %q", string(e.text))
	}
	e.adopt("ab")
	if string(e.text) != "ab" {
		t.Fatalf("%q", string(e.text))
	}
	// The app replacing the value (e.g. clearing after submit) wins.
	e.adopt("")
	if string(e.text) != "" || e.caret != 0 {
		t.Fatalf("app reset ignored: %q", string(e.text))
	}
}

// A value with a new edition is the app's, though it's what was there
// before the typing; what may be put in is limited.
func TestTextEditEdition(t *testing.T) {
	e := &textEdit{}
	e.adoptEdition("12", 1)
	typed(e, "a")
	e.changed()
	if e.was != "12" {
		t.Fatalf("was %q", e.was)
	}
	e.adoptEdition("12", 1)
	if string(e.text) != "12a" {
		t.Fatalf("%q", string(e.text))
	}
	e.adoptEdition("12", 2)
	if string(e.text) != "12" {
		t.Fatalf("refused, yet there: %q", string(e.text))
	}
	e.limit = func(before, put, after string) string { return put[:min(len(put), 4-len(before)-len(after))] }
	e.insert("xyz")
	e.insert("w")
	if string(e.text) != "12xy" {
		t.Fatalf("limited: %q", string(e.text))
	}
}

func TestGraphemeMovement(t *testing.T) {
	var e textEdit
	// "e" + combining acute, a flag (two regional indicators), "x".
	e.set("é\U0001F1EB\U0001F1F7x")
	e.moveTo(0, false)
	var stops []int
	for range 4 {
		e.key(KeyRight, "", 0)
		stops = append(stops, e.caret)
	}
	if fmt.Sprint(stops) != "[2 4 5 5]" {
		t.Fatalf("right stops %v", stops)
	}
	e.key(KeyLeft, "", 0)
	e.key(KeyBackspace, "", 0) // deletes the whole flag
	if string(e.text) != "éx" || e.caret != 2 {
		t.Fatalf("after backspace %q caret %d", string(e.text), e.caret)
	}
	e.moveTo(1, false) // inside the cluster: snaps back
	if e.caret != 0 {
		t.Fatalf("snap %d", e.caret)
	}
}

func TestUndo(t *testing.T) {
	var e textEdit
	typ := func(s string) {
		for _, r := range s {
			e.key(Key(r), string(r), 0)
		}
	}
	typ("hello world")
	e.key(KeyBackspace, "", 0)
	e.key(KeyBackspace, "", 0)
	if string(e.text) != "hello wor" {
		t.Fatalf("%q", string(e.text))
	}
	steps := []string{}
	for e.key('z', "z", ModCtrl) == keyEdited {
		steps = append(steps, string(e.text))
	}
	// The backspaces undo together, then words come back as typed: the
	// space starts its own step.
	want := []string{"hello world", "hello ", "hello", ""}
	if fmt.Sprint(steps) != fmt.Sprint(want) {
		t.Fatalf("undo steps %q, want %q", steps, want)
	}
	e.key('z', "Z", ModCtrl|ModShift)
	e.key('y', "y", ModCtrl)
	if string(e.text) != "hello " {
		t.Fatalf("redo %q", string(e.text))
	}
	typ("x") // a new edit drops the redo history
	if e.key('y', "y", ModCtrl) != keyHandled || string(e.text) != "hello x" {
		t.Fatalf("redo after edit %q", string(e.text))
	}
	// An app-side reset can be undone.
	e.set("")
	e.key('z', "z", ModCtrl)
	if string(e.text) != "hello x" {
		t.Fatalf("undo reset %q", string(e.text))
	}
}

func codeEdit(text string) *textEdit {
	e := &textEdit{multiline: true, code: true, tabWidth: 4}
	e.set(text)
	return e
}

func TestCodeEditIndent(t *testing.T) {
	// Tab at the caret: a tab, kept as one.
	e := codeEdit("x")
	e.moveTo(0, false)
	e.key(KeyTab, "\t", 0)
	if string(e.text) != "\tx" || e.caret != 1 {
		t.Fatalf("tab: %q caret %d", string(e.text), e.caret)
	}
	e.insert("a\tb")
	if string(e.text) != "\ta\tbx" {
		t.Fatalf("tabs not kept: %q", string(e.text))
	}

	// A text indented with spaces indents with them, to the next stop.
	e = codeEdit("if x:\n  y\nz")
	if u := e.indentUnit(); u != "  " {
		t.Fatalf("unit %q", u)
	}
	e.moveTo(len([]rune("if x:\n  y\n"))+1, false) // after the z
	e.key(KeyTab, "\t", 0)
	if string(e.text) != "if x:\n  y\nz " {
		t.Fatalf("to the stop: %q", string(e.text))
	}

	// Lines: indented together, empty ones left; the selection keeps them.
	e = codeEdit("a\n\nb\nc")
	e.anchor, e.caret = 0, len([]rune("a\n\nb")) // a to the end of b
	e.key(KeyTab, "\t", 0)
	if string(e.text) != "\ta\n\n\tb\nc" || e.selected() != "\ta\n\n\tb" {
		t.Fatalf("indent lines: %q, selected %q", string(e.text), e.selected())
	}
	e.key(keyLeftTab, "", ModShift)
	if string(e.text) != "a\n\nb\nc" || e.selected() != "a\n\nb" {
		t.Fatalf("outdent lines: %q, selected %q", string(e.text), e.selected())
	}
	// A selection ending at a line's start leaves that line.
	e.anchor, e.caret = 0, len([]rune("a\n\n"))
	e.key(KeyTab, "\t", 0)
	if string(e.text) != "\ta\n\nb\nc" {
		t.Fatalf("to a line start: %q", string(e.text))
	}
	e.key('z', "z", ModCtrl)
	if string(e.text) != "a\n\nb\nc" {
		t.Fatalf("undo: %q", string(e.text))
	}
	// Shift+Tab with no selection outdents the line, spaces too.
	e = codeEdit("    x")
	e.moveTo(5, false)
	e.key(KeyTab, "", ModShift)
	if string(e.text) != "x" || e.caret != 1 {
		t.Fatalf("outdent spaces: %q caret %d", string(e.text), e.caret)
	}
}

func TestCodeEditNewline(t *testing.T) {
	e := codeEdit("\tif x {")
	e.moveTo(len(e.text), false)
	e.key(KeyEnter, "\r", 0)
	if string(e.text) != "\tif x {\n\t\t" {
		t.Fatalf("after a bracket: %q", string(e.text))
	}
	// Between brackets the closer goes below, the caret in between.
	e = codeEdit("f(){}")
	e.moveTo(4, false)
	e.key(KeyEnter, "\r", 0)
	if string(e.text) != "f(){\n\t\n}" || e.caret != 6 {
		t.Fatalf("between: %q caret %d", string(e.text), e.caret)
	}
	// Plain lines keep the indent; Ctrl+Enter submits.
	e = codeEdit("  a")
	e.moveTo(3, false)
	e.key(KeyEnter, "\r", 0)
	if string(e.text) != "  a\n  " {
		t.Fatalf("keep indent: %q", string(e.text))
	}
	if r := e.key(KeyEnter, "\r", ModCtrl); r != keySubmit {
		t.Fatalf("ctrl+enter: %v", r)
	}
	// Backspace in space indent goes back a level.
	e.key(KeyBackspace, "", 0)
	if string(e.text) != "  a\n" {
		t.Fatalf("backspace a level: %q", string(e.text))
	}
}

func TestCodeEditHomeAndPages(t *testing.T) {
	e := codeEdit("\t\tcode")
	e.moveTo(len(e.text), false)
	e.key(KeyHome, "", 0)
	if e.caret != 2 {
		t.Fatalf("home to the code: %d", e.caret)
	}
	e.key(KeyHome, "", 0)
	if e.caret != 0 {
		t.Fatalf("home again: %d", e.caret)
	}
	e = codeEdit("1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12")
	ts := text.New(256, nil)
	e.shape = func(s string) *text.Block { return ts.Shape(s, text.Style{Family: "monospace", Size: 14}) }
	e.moveTo(0, false)
	e.key(KeyPageDown, "", 0) // no view yet: ten lines
	if l, _ := e.lineOf(e.caret); l != 10 {
		t.Fatalf("page down to line %d", l)
	}
}

func TestReadOnlyEdit(t *testing.T) {
	e := &textEdit{multiline: true, readOnly: true}
	e.set("abc")
	for _, k := range []struct {
		k    Key
		text string
		mods Mods
	}{{'x', "x", 0}, {KeyBackspace, "", 0}, {KeyDelete, "", 0}, {KeyEnter, "\r", 0}, {'v', "", ModCtrl}, {'x', "", ModCtrl}, {'z', "", ModCtrl}} {
		if r := e.key(k.k, k.text, k.mods); r != keyIgnored {
			t.Errorf("%v %q: %v", k.k, k.text, r)
		}
	}
	if string(e.text) != "abc" {
		t.Fatalf("edited: %q", string(e.text))
	}
	if e.key(KeyLeft, "", ModShift) != keyHandled || e.selected() != "c" || e.key('c', "", ModCtrl) != keyCopy {
		t.Fatal("can't select and copy")
	}
}

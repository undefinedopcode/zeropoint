package zeropoint

import (
	"fmt"
	"testing"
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

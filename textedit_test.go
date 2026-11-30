package gopu

import "testing"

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
	typed(e, "gopu")
	if string(e.text) != "hello gopu" {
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

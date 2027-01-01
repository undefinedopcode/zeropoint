package zeropoint

import (
	"strings"
	"testing"
)

// Tab selects all in a field of one line, and leaves its start in sight; one
// of many lines keeps its caret.
func TestTabIntoFields(t *testing.T) {
	th := &DarkTheme
	long := strings.Repeat("words and ", 30)
	h := newHarness(t, Col(Button(th, "a", "A"), TextInput(th, "one", long).W(Px(120)), TextArea(th, "many", long).W(Px(120)).H(Px(60))))
	h.key(KeyTab, "\t", 0)
	h.key(KeyTab, "\t", 0)
	h.frame()
	e := h.w.focus.edit
	if h.w.focus.el.id != "one" || e.anchor != 0 || e.caret != len(e.text) || e.scrollX != 0 {
		t.Errorf("one line: %s %d-%d, scrolled %v", h.w.focus.el.id, e.anchor, e.caret, e.scrollX)
	}
	h.key(KeyEnd, "", 0)
	h.frame()
	if e.scrollX == 0 {
		t.Error("End didn't scroll to the end")
	}
	h.key(KeyTab, "\t", 0)
	h.frame()
	if e := h.w.focus.edit; h.w.focus.el.id != "many" || e.anchor != e.caret {
		t.Errorf("many lines: %s %d-%d", h.w.focus.el.id, e.anchor, e.caret)
	}
}

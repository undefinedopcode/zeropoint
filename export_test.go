package zeropoint

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// Harness is the test window, for tests outside the package (a web page
// in a WebView, typed into as a person would).
type Harness struct{ h *harness }

func NewHarness(t *testing.T, root *El) *Harness { return &Harness{newHarness(t, root)} }

// Frame paints, as a frame would.
func (x *Harness) Frame() { x.h.frame() }

// Key presses and lets go of a key, with a frame after each.
func (x *Harness) Key(k Key, text string) {
	x.h.key(k, text, 0)
	x.h.w.handle(platform.KeyEvent{Keysym: uint32(k)})
	x.h.frame()
}

// Focused is the ID of the element with the focus.
func (x *Harness) Focused() string {
	if f := x.h.w.focus; f != nil {
		return f.el.id
	}
	return ""
}

// Text is the text in the text field id.
func (x *Harness) Text(id string) string {
	n := x.h.node(id)
	if n.edit == nil {
		return ""
	}
	return string(n.edit.text)
}

// Has says whether the tree has an element id.
func (x *Harness) Has(id string) bool { return x.h.has(id) }

// Click clicks the element id.
func (x *Harness) Click(id string) { x.h.click(x.h.node(id)) }

// Events drains the window's events.
func (x *Harness) Events() []Event { return x.h.events() }

// Kids are the IDs of the element id's children (or of what's first in
// those without one).
func (x *Harness) Kids(id string) []string {
	var out []string
	for _, k := range x.h.node(id).kids {
		for k.el.id == "" && len(k.kids) > 0 {
			k = k.kids[0] // (a control in a row of its own)
		}
		out = append(out, k.el.id)
	}
	return out
}

// Caret is where the caret and the other end of the selection are in
// the text field id (runes).
func (x *Harness) Caret(id string) (anchor, caret int) {
	n := x.h.node(id)
	if n.edit == nil {
		return -1, -1
	}
	return n.edit.anchor, n.edit.caret
}

// KeyMods presses and lets go of a key with modifiers held.
func (x *Harness) KeyMods(k Key, text string, mods Mods) {
	x.h.key(k, text, mods)
	x.h.w.handle(platform.KeyEvent{Keysym: uint32(k)})
	x.h.frame()
}

// Show puts root in the window in place of what it showed (an app's
// view, built again from its state), and paints.
func (x *Harness) Show(root *El) { x.h.show(root) }

// TypeText types s, a key at a time.
func (x *Harness) TypeText(s string) { x.h.typeText(s) }

// SelectFrom drags from the start of the RichText holding text a to the
// end of the one holding b.
func (x *Harness) SelectFrom(a, b string) {
	x.h.t.Helper()
	find := func(s string) (n *node) {
		x.h.w.tree.walk(func(m *node) bool {
			if n == nil && m.el.rich != nil && strings.Contains(m.el.text, s) {
				n = m
			}
			return n == nil
		})
		if n == nil {
			x.h.t.Fatalf("no RichText has %q", s)
		}
		return n
	}
	sc := x.h.w.scale
	from, to := find(a).abs, find(b).abs
	x.h.at((from.X+0.5)/sc, (from.Y+2)/sc)
	x.h.press()
	x.h.at((to.X+to.W-0.5)/sc, (to.Y+to.H-2)/sc)
	x.h.release()
}

// Copied is what Ctrl+C puts on the clipboard.
func (x *Harness) Copied() string {
	x.h.w.app.sys.SetClipboard("", false)
	x.h.key(Key('c'), "", ModCtrl)
	s, _ := x.h.w.app.sys.Clipboard(false)
	return s
}

// RightClick clicks the element id with the right button.
func (x *Harness) RightClick(id string) {
	x.h.over(x.h.node(id))
	x.h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonRight})
	x.h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonRight})
	x.h.frame()
}

// MenuOpen says whether the element id's context menu is open.
func (x *Harness) MenuOpen(id string) bool { return x.h.node(id).ctxOpen }

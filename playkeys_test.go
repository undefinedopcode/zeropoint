package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// TestPlayKeys: a focused PlayKeys element has its keys and their
// releases; Ctrl's chords and Tab aren't its; held keys are released
// when the focus goes.
func TestPlayKeys(t *testing.T) {
	h := newHarness(t, Col(
		Canvas(func(*Painter) {}).ID("piano").PlayKeys(true).W(Px(200)).H(Px(100)),
		Button(&DarkTheme, "other", "Other"),
	))
	h.w.SetShortcuts([]Shortcut{{ID: "play", Key: ' ', Mods: ModCtrl}, {ID: "z", Key: 'z'}})
	h.click(h.node("piano"))
	h.events()
	press := func(sym, code uint32, mods Mods, repeat bool) {
		h.w.handle(platform.KeyEvent{Keysym: sym, Unshifted: sym, Code: code, Pressed: true, Mods: uint32(appMods(mods)), Repeat: repeat}) // as the keyboard has them (⌘ on a Mac)
	}
	release := func(sym, code uint32) { h.w.handle(platform.KeyEvent{Keysym: sym, Unshifted: sym, Code: code}) }

	press('z', 44, 0, false)
	press('z', 44, 0, true)
	ev := h.events()
	if k := only[KeyPressed](ev); len(k) != 2 || k[0].ID != "piano" || k[0].Key != 'z' || k[0].Repeat || !k[1].Repeat {
		t.Fatalf("pressed %+v", k)
	}
	if s := only[ShortcutPressed](ev); len(s) != 0 {
		t.Fatalf("its key was a shortcut too: %+v", s)
	}
	release('z', 44)
	if r := only[KeyReleased](h.events()); len(r) != 1 || r[0].ID != "piano" || r[0].Key != 'z' || r[0].Code != 44 {
		t.Fatalf("released %+v", r)
	}
	// Ctrl+Space is the window's.
	press(' ', 57, ModCtrl, false)
	release(' ', 57)
	ev = h.events()
	if len(only[KeyPressed](ev)) != 0 || len(only[KeyReleased](ev)) != 0 || len(only[ShortcutPressed](ev)) != 1 {
		t.Fatalf("Ctrl+Space: %+v", ev)
	}
	// Held as the focus moves on (Tab, not its): released then.
	press('x', 45, 0, false)
	h.events()
	press(uint32(KeyTab), 15, 0, false)
	ev = h.events()
	if r := only[KeyReleased](ev); len(r) != 1 || r[0].Code != 45 {
		t.Fatalf("held key on leaving: %+v", ev)
	}
	release('x', 45) // (no second release)
	if r := only[KeyReleased](h.events()); len(r) != 0 {
		t.Fatalf("released twice: %+v", r)
	}
}

// TestClickMods: a click says which modifiers were held.
func TestClickMods(t *testing.T) {
	h := newHarness(t, Col(Row(Text("ch")).ID("ch").W(Px(100)).H(Px(40))))
	h.click(h.node("ch"))
	if c := only[Click](h.events()); len(c) != 1 || c[0].Mods != 0 {
		t.Fatalf("plain %+v", c)
	}
	h.w.handle(platform.KeyEvent{Keysym: uint32(keyShiftL), Pressed: true})
	h.click(h.node("ch"))
	if c := only[Click](h.events()); len(c) != 1 || c[0].Mods != ModShift {
		t.Fatalf("shift %+v", c)
	}
	h.w.handle(platform.KeyEvent{Keysym: uint32(keyShiftL), Mods: uint32(appMods(ModShift))})
	h.click(h.node("ch"))
	if c := only[Click](h.events()); len(c) != 1 || c[0].Mods != 0 {
		t.Fatalf("after %+v", c)
	}
}

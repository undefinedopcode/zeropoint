package zeropoint

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

func TestMacChord(t *testing.T) {
	for in, want := range map[string]string{
		"Ctrl+Shift+T":   "⇧⌘T",
		"Ctrl+K":         "⌘K",
		"Alt+Ctrl+F":     "⌥⌘F",
		"Super+Space":    "⌃Space",
		"Ctrl++":         "⌘+",
		"Ctrl+Click":     "⌘Click",
		"F11":            "F11",
		"Ctrl+Backspace": "⌘⌫",
		"Shift+Tab":      "⇧⇥",
		"Alt+Up":         "⌥↑",
		"Escape":         "⎋",
		"Ctrl+Enter":     "⌘↩",
	} {
		if got := macChord(in); got != want {
			t.Errorf("macChord(%q) = %q, want %q", in, got, want)
		}
	}
	if got := ChordLabel("Ctrl+Shift+T"); macCommand != (got == "⇧⌘T") {
		t.Errorf("ChordLabel: %q", got)
	}
}

// A Ctrl shortcut fires on this system's primary key, Ctrl or (macOS)
// Command, and not the other; a terminal gets the other as it is.
func TestPrimaryModifier(t *testing.T) {
	primary, other := platform.ModCtrl, platform.ModSuper
	if macCommand {
		primary, other = platform.ModSuper, platform.ModCtrl
	}
	h := newHarness(t, Col())
	h.w.SetShortcuts([]Shortcut{{ID: "new", Key: Key('t'), Mods: ModCtrl}})
	press := func(mods uint32) {
		h.w.handle(platform.KeyEvent{Keysym: 't', Unshifted: 't', Code: 20, Pressed: true, Mods: mods})
		h.w.handle(platform.KeyEvent{Keysym: 't', Unshifted: 't', Code: 20, Mods: mods})
	}
	press(primary)
	if got := only[ShortcutPressed](h.events()); len(got) != 1 {
		t.Fatalf("primary: %+v", got)
	}
	press(other)
	if got := only[ShortcutPressed](h.events()); len(got) != 0 {
		t.Fatalf("other: %+v", got)
	}
	if appMods(Mods(primary)) != ModCtrl || appMods(Mods(other|platform.ModShift)) != ModSuper|ModShift {
		t.Fatal("appMods")
	}
	if !termClipboardChord(ModCtrl|ModShift) || termClipboardChord(ModCtrl) || termClipboardChord(ModSuper) != macCommand {
		t.Fatal("terminal copy chords")
	}
}

package web

import (
	"fmt"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// TestKeyNames: keys as Chrome 159 names them on Linux, recorded from it.
func TestKeyNames(t *testing.T) {
	for _, c := range []struct {
		k    zp.WebKey
		want string
	}{
		{zp.WebKey{Key: 'a', Unshifted: 'a', Code: 30, Text: "a"}, "a KeyA 65 0"},
		{zp.WebKey{Key: 'A', Unshifted: 'a', Code: 30, Mods: zp.ModCtrl, Text: "\x01"}, "A KeyA 65 0"},
		{zp.WebKey{Key: '!', Unshifted: '1', Code: 2, Text: "!"}, "! Digit1 49 0"},
		{zp.WebKey{Key: '.', Unshifted: '.', Code: 52, Text: "."}, ". Period 190 0"},
		{zp.WebKey{Key: '>', Unshifted: '.', Code: 52, Text: ">"}, "> Period 190 0"},
		{zp.WebKey{Key: 0xffe2, Unshifted: 0xffe2, Code: 54}, "Shift ShiftRight 16 2"},
		{zp.WebKey{Key: 0xffe5, Code: 58}, "CapsLock CapsLock 20 0"},
		{zp.WebKey{Key: 0xffb7, Unshifted: 0xff95, Code: 71, Text: "7"}, "7 Numpad7 103 3"},
		{zp.WebKey{Key: zp.KeyHome, Unshifted: 0xff95, Code: 71}, "Home Numpad7 36 3"},
		{zp.WebKey{Key: 0xff9d, Unshifted: 0xff9d, Code: 76}, "Clear Numpad5 12 3"},
		{zp.WebKey{Key: 0xffae, Unshifted: 0xff9f, Code: 83, Text: "."}, ". NumpadDecimal 110 3"},
		{zp.WebKey{Key: zp.KeyEnter, Unshifted: 0xff8d, Code: 96}, "Enter NumpadEnter 13 3"},
		{zp.WebKey{Key: zp.KeyTab, Code: 15}, "Tab Tab 9 0"},
		// German, French and Russian.
		{zp.WebKey{Key: 'z', Unshifted: 'z', Code: 21, Text: "z"}, "z KeyY 90 0"},
		{zp.WebKey{Key: 0xdf, Unshifted: 0xdf, Code: 12, Text: "ß"}, "ß Minus 219 0"},
		{zp.WebKey{Key: '-', Unshifted: '-', Code: 53, Text: "-"}, "- Slash 189 0"},
		{zp.WebKey{Key: 0xfe03, Unshifted: 0xfe03, Code: 100}, "AltGraph AltRight 225 2"},
		{zp.WebKey{Key: '@', Unshifted: 'q', Code: 16, Text: "@"}, "@ KeyQ 81 0"},
		{zp.WebKey{Key: 0xfe51, Unshifted: 0xfe51, Code: 13}, "Dead Equal 187 0"},
		{zp.WebKey{Key: '&', Unshifted: '&', Code: 2, Text: "&"}, "& Digit1 49 0"},
		{zp.WebKey{Key: ';', Unshifted: ';', Code: 51, Text: ";"}, "; Comma 190 0"},
		{zp.WebKey{Key: 0x6ca, Unshifted: 0x6ca, Char: 'й', Code: 16, Text: "й"}, "й KeyQ 81 0"},
		{zp.WebKey{Key: 0x6ca, Unshifted: 0x6ca, Char: 'й', Code: 16, Mods: zp.ModCtrl}, "й KeyQ 81 0"},
		{zp.WebKey{Key: '.', Unshifted: '.', Code: 53, Text: "."}, ". Slash 191 0"},
		// Where only what it types is known.
		{zp.WebKey{Key: 'b', Text: "b"}, "b KeyB 66 0"},
		{zp.WebKey{Key: '?', Text: "?"}, "? Slash 191 0"},
		{zp.WebKey{Key: zp.KeyLeft}, "ArrowLeft ArrowLeft 37 0"},
		{zp.WebKey{Key: KeyF12}, "F12 F12 123 0"},
	} {
		key, code, vk, loc := domKey(c.k)
		if got := fmt.Sprint(key, " ", code, " ", vk, " ", loc); got != c.want {
			t.Errorf("%+v: got %s, want %s", c.k, got, c.want)
		}
	}
}

// TestKeyEvents: what listeners see of a key: a keypress's character, a
// repeat, what's locked, and what constructed events may say.
func TestKeyEvents(t *testing.T) {
	z := scripted(t, onePage(`<body tabindex=0><script>var L = []; ["keydown", "keypress", "keyup"].forEach(function (y) { addEventListener(y, function (e) { L.push([y, e.key, e.keyCode, e.charCode, e.which, e.repeat, e.ctrlKey || e.metaKey, e.getModifierState("CapsLock")].join(" ")); }); });</script>`), "https://e.com/")
	z.Key(zp.WebKey{Key: 'a', Code: 30, Text: "a", Pressed: true, Repeat: true, Locks: zp.LockCaps})
	z.Key(zp.WebKey{Key: zp.KeyEnter, Code: 28, Text: "\r", Pressed: true, Mods: zp.ModCtrl})
	if got, want := eval(t, z, `L.join("|")`), "keydown a 65 0 65 true false true|keypress a 97 97 97 true false true|keydown Enter 13 0 13 false true false|keypress Enter 10 10 10 false true false"; got != want {
		t.Errorf("got %s", got)
	}
	if got, want := eval(t, z, `var k = new KeyboardEvent("x", {modifierAltGraph: 1, modifierNumLock: true}), m = new MouseEvent("x", {button: -32768}), x = document.createEvent("TextEvent"); x.initTextEvent("foo");
[k.getModifierState("AltGraph"), k.getModifierState("NumLock"), k.getModifierState("CapsLock"), "modifierAltGraph" in k, m.button, new MouseEvent("x", {button: -1}).button, x.data, new KeyboardEvent("keypress", {charCode: 6, keyCode: 5}).which].join()`), "true,true,false,false,-32768,0,undefined,5"; got != want {
		t.Errorf("constructed: got %s", got)
	}
}

// TestShortcutKept: a page keeps a browser's shortcut with preventDefault,
// wherever the focus is; one that's stuck doesn't hold it up.
func TestShortcutKept(t *testing.T) {
	w := openThreadWindow(t, onePage(`<input id=i><iframe id=f srcdoc="<body tabindex=0><script>onkeydown = function (e) { if (e.key == 'p') e.preventDefault(); }</script>"></iframe>
<script>addEventListener("keydown", function (e) { if ((e.ctrlKey || e.metaKey) && e.key == "s") e.preventDefault(); if (e.key == "F5") { var t = Date.now(); while (Date.now() - t < 2500); } }); onload = function () { document.title = "up"; };</script>`))
	w.z.Load("https://e.com/")
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "up" })
	unused := func(k zp.WebKey, d time.Duration) bool {
		w.state.Effects = nil
		if !w.z.ShortcutKey("", k) {
			t.Fatal("not asked")
		}
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			w.frame()
			for _, e := range w.state.Effects {
				if u, ok := e.(zp.WebShortcutUnused); ok && u.Key == k.Key {
					return true
				}
			}
		}
		return false
	}
	if unused(zp.WebKey{Key: 's', Mods: zp.ModCtrl, Pressed: true}, 1300*time.Millisecond) {
		t.Error("Ctrl+S: done though the page kept it")
	}
	if !unused(zp.WebKey{Key: 'p', Mods: zp.ModCtrl, Pressed: true}, 3*time.Second) {
		t.Error("Ctrl+P: not done")
	}
	t0 := time.Now()
	if !unused(zp.WebKey{Key: zp.KeyF5, Pressed: true}, 2400*time.Millisecond) {
		t.Errorf("F5 on a page that's stuck: not done after %v", time.Since(t0))
	}
}

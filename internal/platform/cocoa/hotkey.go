//go:build darwin

package cocoa

/*
#include "cp.h"
*/
import "C"

import (
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

var (
	hotkeyMu sync.Mutex
	hotkeys  = map[int]func(){}
)

var _ platform.HotKeys = (*Display)(nil)

// RegisterHotKey binds keys as hot key id (platform.HotKeys).
func (d *Display) RegisterHotKey(id int, keys string, pressed func()) bool {
	code, mods, ok := virtualKey(keys)
	if !ok {
		return false
	}
	d.UnregisterHotKey(id)
	hotkeyMu.Lock()
	hotkeys[id] = pressed
	hotkeyMu.Unlock()
	if C.cp_hotkey_register(C.int(id), C.int(code), C.uint32_t(mods)) == 0 {
		hotkeyMu.Lock()
		delete(hotkeys, id)
		hotkeyMu.Unlock()
		return false
	}
	return true
}

// UnregisterHotKey unbinds hot key id.
func (d *Display) UnregisterHotKey(id int) {
	hotkeyMu.Lock()
	delete(hotkeys, id)
	hotkeyMu.Unlock()
	C.cp_hotkey_unregister(C.int(id))
}

//export cpHotKey
func cpHotKey(id C.int) {
	hotkeyMu.Lock()
	f := hotkeys[int(id)]
	hotkeyMu.Unlock()
	if f != nil {
		go f()
	}
}

// virtualKey is a chord ("Ctrl+Alt+Space") as a virtual key code (the
// US layout's) and CP_MOD_* modifiers.
func virtualKey(chord string) (code int, mods uint32, ok bool) {
	parts := strings.Split(chord, "+")
	key := ""
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" && i+1 < len(parts) {
			key = "="
			mods |= platform.ModShift
			i++
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control", "cmd", "command":
			mods |= platform.ModCtrl
		case "shift":
			mods |= platform.ModShift
		case "alt", "option":
			mods |= platform.ModAlt
		case "super", "meta":
			mods |= platform.ModSuper
		default:
			key = strings.ToLower(p)
		}
	}
	code, ok = vkeys[key]
	return code, mods, ok
}

// vkeys are the virtual key codes (Carbon's kVK_*), US layout.
var vkeys = map[string]int{
	"a": 0x00, "s": 0x01, "d": 0x02, "f": 0x03, "h": 0x04, "g": 0x05, "z": 0x06, "x": 0x07, "c": 0x08, "v": 0x09,
	"b": 0x0B, "q": 0x0C, "w": 0x0D, "e": 0x0E, "r": 0x0F, "y": 0x10, "t": 0x11, "1": 0x12, "2": 0x13, "3": 0x14,
	"4": 0x15, "6": 0x16, "5": 0x17, "=": 0x18, "9": 0x19, "7": 0x1A, "-": 0x1B, "8": 0x1C, "0": 0x1D, "]": 0x1E,
	"o": 0x1F, "u": 0x20, "[": 0x21, "i": 0x22, "p": 0x23, "return": 0x24, "enter": 0x24, "l": 0x25, "j": 0x26,
	"'": 0x27, "k": 0x28, ";": 0x29, "\\": 0x2A, ",": 0x2B, "/": 0x2C, "n": 0x2D, "m": 0x2E, ".": 0x2F,
	"tab": 0x30, "space": 0x31, "`": 0x32, "backspace": 0x33, "escape": 0x35, "esc": 0x35,
	"f1": 0x7A, "f2": 0x78, "f3": 0x63, "f4": 0x76, "f5": 0x60, "f6": 0x61, "f7": 0x62, "f8": 0x64,
	"f9": 0x65, "f10": 0x6D, "f11": 0x67, "f12": 0x6F,
	"left": 0x7B, "right": 0x7C, "down": 0x7D, "up": 0x7E,
	"home": 0x73, "end": 0x77, "pageup": 0x74, "pgup": 0x74, "pagedown": 0x79, "pgdn": 0x79, "delete": 0x75, "del": 0x75,
	"comma": 0x2B, "period": 0x2F, "minus": 0x1B, "slash": 0x2C,
}

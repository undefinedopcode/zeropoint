package web

import (
	"runtime"
	"strings"
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
)

// Keys as the DOM names them: what a key is (KeyboardEvent.key), which
// key of the keyboard it is (code, by where it is, whatever's on it) and
// the number old pages go by (keyCode: Windows' virtual keys).

// physKey is a key of the keyboard: its code, and its keyCode if that's
// the key's whatever the layout (0: it goes by what's on it).
type physKey struct {
	code string
	vk   int
}

// physKeys are the keys by evdev's numbers.
var physKeys = map[uint32]physKey{
	1: {"Escape", 27}, 2: {"Digit1", 0}, 3: {"Digit2", 0}, 4: {"Digit3", 0}, 5: {"Digit4", 0}, 6: {"Digit5", 0},
	7: {"Digit6", 0}, 8: {"Digit7", 0}, 9: {"Digit8", 0}, 10: {"Digit9", 0}, 11: {"Digit0", 0}, 12: {"Minus", 0},
	13: {"Equal", 0}, 14: {"Backspace", 8}, 15: {"Tab", 9}, 16: {"KeyQ", 0}, 17: {"KeyW", 0}, 18: {"KeyE", 0},
	19: {"KeyR", 0}, 20: {"KeyT", 0}, 21: {"KeyY", 0}, 22: {"KeyU", 0}, 23: {"KeyI", 0}, 24: {"KeyO", 0},
	25: {"KeyP", 0}, 26: {"BracketLeft", 0}, 27: {"BracketRight", 0}, 28: {"Enter", 13}, 29: {"ControlLeft", 17},
	30: {"KeyA", 0}, 31: {"KeyS", 0}, 32: {"KeyD", 0}, 33: {"KeyF", 0}, 34: {"KeyG", 0}, 35: {"KeyH", 0},
	36: {"KeyJ", 0}, 37: {"KeyK", 0}, 38: {"KeyL", 0}, 39: {"Semicolon", 0}, 40: {"Quote", 0}, 41: {"Backquote", 0},
	42: {"ShiftLeft", 16}, 43: {"Backslash", 0}, 44: {"KeyZ", 0}, 45: {"KeyX", 0}, 46: {"KeyC", 0}, 47: {"KeyV", 0},
	48: {"KeyB", 0}, 49: {"KeyN", 0}, 50: {"KeyM", 0}, 51: {"Comma", 0}, 52: {"Period", 0}, 53: {"Slash", 0},
	54: {"ShiftRight", 16}, 55: {"NumpadMultiply", 106}, 56: {"AltLeft", 18}, 57: {"Space", 32}, 58: {"CapsLock", 20},
	59: {"F1", 112}, 60: {"F2", 113}, 61: {"F3", 114}, 62: {"F4", 115}, 63: {"F5", 116}, 64: {"F6", 117},
	65: {"F7", 118}, 66: {"F8", 119}, 67: {"F9", 120}, 68: {"F10", 121}, 69: {"NumLock", 144}, 70: {"ScrollLock", 145},
	71: {"Numpad7", 0}, 72: {"Numpad8", 0}, 73: {"Numpad9", 0}, 74: {"NumpadSubtract", 109}, 75: {"Numpad4", 0},
	76: {"Numpad5", 0}, 77: {"Numpad6", 0}, 78: {"NumpadAdd", 107}, 79: {"Numpad1", 0}, 80: {"Numpad2", 0},
	81: {"Numpad3", 0}, 82: {"Numpad0", 0}, 83: {"NumpadDecimal", 0}, 86: {"IntlBackslash", 226}, 87: {"F11", 122},
	88: {"F12", 123}, 85: {"Lang5", 135}, 89: {"IntlRo", 226}, 92: {"Convert", 28}, 93: {"KanaMode", 21}, 94: {"NonConvert", 29},
	96: {"NumpadEnter", 13}, 97: {"ControlRight", 17}, 98: {"NumpadDivide", 111}, 99: {"PrintScreen", 44},
	100: {"AltRight", 18}, 102: {"Home", 36}, 103: {"ArrowUp", 38}, 104: {"PageUp", 33}, 105: {"ArrowLeft", 37},
	106: {"ArrowRight", 39}, 107: {"End", 35}, 108: {"ArrowDown", 40}, 109: {"PageDown", 34}, 110: {"Insert", 45},
	111: {"Delete", 46}, 113: {"AudioVolumeMute", 173}, 114: {"AudioVolumeDown", 174}, 115: {"AudioVolumeUp", 175},
	117: {"NumpadEqual", 187}, 119: {"Pause", 19}, 121: {"NumpadComma", 188}, 122: {"Lang1", 21}, 123: {"Lang2", 25},
	124: {"IntlYen", 220}, 125: {"MetaLeft", 91}, 126: {"MetaRight", 92}, 127: {"ContextMenu", 93},
}

// vkChars are keyCodes by what a key types with no modifiers, in layouts
// of Latin letters (as Chrome has them on Linux): US punctuation, and the
// German and French keys' that aren't where that is.
var vkChars = map[rune]int{'-': 189, '=': 187, '[': 219, ']': 221, ';': 186, '\'': 222, '`': 192, '\\': 220, ',': 188,
	'.': 190, '/': 191, '+': 187, ')': 219, '*': 220, ':': 191, '!': 223, '<': 220,
	'#': 191, '$': 186, 'ß': 219, 'ü': 186, 'ö': 192, 'ä': 222, 'ù': 192, '²': 222}

// usKeys are what the keys that type have on them on a US keyboard, plain
// and with Shift: what a key is called where what it types says nothing
// (Cyrillic's), and which key it was where only what it typed is known.
var usKeys = map[string][2]rune{"Minus": {'-', '_'}, "Equal": {'=', '+'}, "BracketLeft": {'[', '{'}, "BracketRight": {']', '}'},
	"Semicolon": {';', ':'}, "Quote": {'\'', '"'}, "Backquote": {'`', '~'}, "Backslash": {'\\', '|'}, "Comma": {',', '<'},
	"Period": {'.', '>'}, "Slash": {'/', '?'}, "Digit1": {'1', '!'}, "Digit2": {'2', '@'}, "Digit3": {'3', '#'},
	"Digit4": {'4', '$'}, "Digit5": {'5', '%'}, "Digit6": {'6', '^'}, "Digit7": {'7', '&'}, "Digit8": {'8', '*'},
	"Digit9": {'9', '('}, "Digit0": {'0', ')'}, "Space": {' ', ' '}}

// usPhys is which key types a character on a US keyboard.
var usPhys = func() map[rune]uint32 {
	m := map[rune]uint32{}
	for n, k := range physKeys {
		if on, ok := usKeys[k.code]; ok {
			m[on[0]], m[on[1]] = n, n
		} else if l, ok := strings.CutPrefix(k.code, "Key"); ok {
			m[rune(l[0])], m[rune(l[0]|0x20)] = n, n
		}
	}
	return m
}()

// namedKeys are the keys that type nothing, by keysym: what they're called
// and which key (evdev's number) they are if that isn't known.
var namedKeys = map[zp.Key]struct {
	key  string
	phys uint32
}{
	zp.KeyBackspace: {"Backspace", 14}, zp.KeyTab: {"Tab", 15}, 0xfe20: {"Tab", 15}, zp.KeyEnter: {"Enter", 28},
	zp.KeyEscape: {"Escape", 1}, zp.KeyPageUp: {"PageUp", 104}, zp.KeyPageDown: {"PageDown", 109}, zp.KeyEnd: {"End", 107},
	zp.KeyHome: {"Home", 102}, zp.KeyLeft: {"ArrowLeft", 105}, zp.KeyUp: {"ArrowUp", 103}, zp.KeyRight: {"ArrowRight", 106},
	zp.KeyDown: {"ArrowDown", 108}, zp.KeyInsert: {"Insert", 110}, zp.KeyDelete: {"Delete", 111}, zp.KeyMenu: {"ContextMenu", 127},
	0xff0b: {"Clear", 76}, 0xff13: {"Pause", 119}, 0xff14: {"ScrollLock", 70}, 0xff61: {"PrintScreen", 99}, 0xff7f: {"NumLock", 69},
	0xff8d: {"Enter", 96}, 0xff95: {"Home", 71}, 0xff96: {"ArrowLeft", 75}, 0xff97: {"ArrowUp", 72}, 0xff98: {"ArrowRight", 77},
	0xff99: {"ArrowDown", 80}, 0xff9a: {"PageUp", 73}, 0xff9b: {"PageDown", 81}, 0xff9c: {"End", 79}, 0xff9d: {"Clear", 76},
	0xff9e: {"Insert", 82}, 0xff9f: {"Delete", 83},
	0xffe1: {"Shift", 42}, 0xffe2: {"Shift", 54}, 0xffe3: {"Control", 29}, 0xffe4: {"Control", 97}, 0xffe5: {"CapsLock", 58},
	0xffe9: {"Alt", 56}, 0xffea: {"Alt", 100}, 0xffe7: {"Meta", 125}, 0xffe8: {"Meta", 126}, 0xffeb: {"Meta", 125}, 0xffec: {"Meta", 126},
	0xfe03: {"AltGraph", 100}, 0xff7e: {"AltGraph", 100},
	0xff23: {"Convert", 92}, 0xff22: {"NonConvert", 94}, 0xff27: {"HiraganaKatakana", 93}, 0xff31: {"HangulMode", 122}, 0xff34: {"HanjaMode", 123},
	0x1008ff11: {"AudioVolumeDown", 114}, 0x1008ff12: {"AudioVolumeMute", 113}, 0x1008ff13: {"AudioVolumeUp", 115},
}

// navCodes are the keyCodes of what the number pad's keys do with Num Lock
// off.
var navCodes = map[string]int{"Home": 36, "ArrowUp": 38, "PageUp": 33, "ArrowLeft": 37, "Clear": 12, "ArrowRight": 39,
	"End": 35, "ArrowDown": 40, "PageDown": 34, "Insert": 45, "Delete": 46}

// symRune is the character a keysym is, 0 if it's none.
func symRune(k zp.Key) rune {
	switch {
	case k >= 0x20 && k < 0x7f, k >= 0xa0 && k < 0x100:
		return rune(k)
	case k >= 0x01000100 && k <= 0x0110ffff:
		return rune(k - 0x01000000)
	case k >= 0xffaa && k <= 0xffb9: // the number pad's * + , - . / and digits
		return rune(k - 0xff80)
	case k == 0xffbd:
		return '='
	case k == 0xff80:
		return ' '
	}
	return 0
}

// domKey is a key as the DOM names it: its key, code, old keyCode and
// location.
func domKey(k zp.WebKey) (key, code string, keyCode, location int) {
	phys := k.Code
	typed := k.Char
	if typed < ' ' || typed == 0x7f {
		typed = symRune(k.Key)
	}
	if r, _ := utf8.DecodeRuneInString(k.Text); k.Text != "" && r >= ' ' && r != 0x7f && r != utf8.RuneError {
		typed = r
	}
	named, isNamed := namedKeys[k.Key]
	switch {
	case isNamed:
		key = named.key
		if phys == 0 {
			phys = named.phys
		}
	case k.Key >= 0xffbe && k.Key <= 0xffd5: // F1…F24
		n := int(k.Key-0xffbe) + 1
		key = "F" + itoa(n)
		if phys == 0 {
			return key, key, 111 + n, 0
		}
	case k.Key >= 0xfe50 && k.Key <= 0xfe8f:
		key = "Dead"
	case typed != 0:
		key = string(typed)
		if phys == 0 {
			phys = usPhys[typed]
		}
	default:
		key = "Unidentified"
	}
	pk := physKeys[phys]
	code, keyCode = pk.code, pk.vk
	switch {
	case strings.HasPrefix(code, "Numpad"):
		location = 3
		if n := navCodes[key]; n != 0 {
			keyCode = n
		} else if c := rune(code[len(code)-1]); c >= '0' && c <= '9' {
			keyCode = 96 + int(c-'0')
		} else if code == "NumpadDecimal" {
			keyCode = 110
		}
	case key == "Shift" || key == "Control" || key == "Alt" || key == "Meta" || key == "AltGraph":
		location = 1
		if strings.HasSuffix(code, "Right") {
			location = 2
		}
		keyCode = map[string]int{"Shift": 16, "Control": 17, "Alt": 18, "Meta": 91, "AltGraph": 225}[key]
		if key == "Meta" && location == 2 && macKeys {
			keyCode = 93
		}
	case keyCode == 0 || code == "IntlBackslash":
		keyCode = typedCode(k, code, typed)
	}
	return key, code, keyCode, location
}

// typedCode is the keyCode of a key that types: by what's on it in Latin
// layouts, and by where it is otherwise.
func typedCode(k zp.WebKey, code string, typed rune) int {
	if d, ok := strings.CutPrefix(code, "Digit"); ok {
		return int(d[0])
	}
	base := symRune(k.Unshifted)
	if base == 0 && k.Unshifted == 0 {
		base = typed
	}
	switch {
	case base >= 'a' && base <= 'z':
		return int(base - 'a' + 'A')
	case base >= 'A' && base <= 'Z', base >= '0' && base <= '9':
		return int(base)
	case code == "Comma" && base == ';': // (French)
		return 190
	case code == "Slash" && base == '.', code == "IntlBackslash" && base == '/': // (Russian)
	case vkChars[base] != 0:
		return vkChars[base]
	}
	if on, ok := usKeys[code]; ok {
		return vkChars[on[0]]
	}
	if l, ok := strings.CutPrefix(code, "Key"); ok {
		return int(l[0])
	}
	if code == "IntlBackslash" {
		return 226
	}
	return int(typed)
}

// macKeys: the keyboard is a Mac's, whose Command is zp's ModCtrl.
var macKeys = runtime.GOOS == "darwin"

// modInit gives an event's fields the modifiers held.
func modInit(init map[string]any, mods zp.Mods, locks zp.Locks) {
	ctrl, meta := mods&zp.ModCtrl != 0, mods&zp.ModSuper != 0
	if macKeys {
		ctrl, meta = meta, ctrl
	}
	init["ctrlKey"], init["metaKey"] = ctrl, meta
	init["shiftKey"], init["altKey"] = mods&zp.ModShift != 0, mods&zp.ModAlt != 0
	for name, l := range map[string]zp.Locks{"modifierCapsLock": zp.LockCaps, "modifierNumLock": zp.LockNum, "modifierAltGraph": zp.LockAltGr} {
		if locks&l != 0 {
			init[name] = true
		}
	}
}

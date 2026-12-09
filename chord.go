package zeropoint

import "strings"

// ChordLabel is a chord written "Ctrl+Shift+T" as this system writes it:
// as it is, or on macOS with the Mac's symbols in its order, "⇧⌘T" (Ctrl
// being Command there). Shortcut hints in menus, the palette and keycaps
// go through it, so apps can write their chords one way.
func ChordLabel(chord string) string {
	if !macCommand || chord == "" {
		return chord
	}
	return macChord(chord)
}

// macChord writes chord with the Mac's modifier symbols, ⌃⌥⇧⌘ in that
// order, then its key. Ctrl is ⌘ and Super ⌃, as appMods swaps them.
func macChord(chord string) string {
	parts := strings.Split(chord, "+")
	var mods Mods
	var keys []string
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" && i+1 < len(parts) { // "Ctrl++": the plus key
			keys = append(keys, "+")
			i++
			continue
		}
		switch strings.ToLower(p) {
		case "ctrl", "control", "cmd", "command":
			mods |= ModCtrl
		case "shift":
			mods |= ModShift
		case "alt", "option":
			mods |= ModAlt
		case "super", "meta":
			mods |= ModSuper
		default:
			keys = append(keys, p)
		}
	}
	var b strings.Builder
	for _, m := range []struct {
		m Mods
		s string
	}{{ModSuper, "⌃"}, {ModAlt, "⌥"}, {ModShift, "⇧"}, {ModCtrl, "⌘"}} {
		if mods&m.m != 0 {
			b.WriteString(m.s)
		}
	}
	for i, k := range keys {
		if g, ok := macKeyGlyphs[strings.ToLower(k)]; ok {
			keys[i] = g
		}
	}
	b.WriteString(strings.Join(keys, "+"))
	return b.String()
}

// macKeyGlyphs are the symbols the Mac's menus show for keys with no
// character of their own.
var macKeyGlyphs = map[string]string{
	"backspace": "⌫", "delete": "⌦", "del": "⌦", "enter": "↩", "return": "↩", "escape": "⎋", "esc": "⎋",
	"tab": "⇥", "up": "↑", "down": "↓", "left": "←", "right": "→",
	"pageup": "⇞", "pgup": "⇞", "pagedown": "⇟", "pgdn": "⇟", "home": "↖", "end": "↘",
}

// chordText is a chord's label (as ChordLabel wrote it) as an element:
// its text, with any ⇧ drawn as IconShift, which reads better than the
// fonts' thin arrow.
func chordText(label string, size float32, fg Color) *El {
	if !strings.ContainsRune(label, '⇧') {
		return Text(label).Size(size).Fg(fg)
	}
	row := Row().Align(Center).Shrink(0).Fg(fg) // its parts inherit it: a state can change it
	for i, part := range strings.Split(label, "⇧") {
		if i > 0 {
			row.Kids(Icon(IconShift, size*1.1))
		}
		if part != "" {
			row.Kids(Text(part).Size(size))
		}
	}
	return row
}

// isMacModifier: one of the Mac's modifier symbols, a keycap of its own.
func isMacModifier(r rune) bool { return r == '⌃' || r == '⌥' || r == '⇧' || r == '⌘' }

// termClipboardChord: copy and paste in a terminal, whose Ctrl+C and
// Ctrl+V are the program's: Ctrl+Shift+C and V, and on macOS Command+C
// and V (with Shift or not).
func termClipboardChord(m Mods) bool {
	return m == ModCtrl|ModShift || macCommand && m&^ModShift == ModSuper
}

// isLinkKey: the key held to open a terminal's links with a click, Ctrl
// (Command on macOS).
func isLinkKey(k Key) bool {
	if macCommand {
		return k == keySuperL || k == keySuperR
	}
	return k == keyControlL || k == keyControlR
}

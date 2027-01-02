package zeropoint

import (
	"fmt"
	"strings"
	"unicode"
)

// A shortcut cheat sheet: the app's shortcuts, grouped and searchable.

// ShortcutHelp is a shortcut as the cheat sheet lists it: its group,
// what it does, and its chord (Key and Mods, or Keys written out for
// those that aren't one, like "Ctrl+Click").
type ShortcutHelp struct {
	Group string
	Label string
	Key   Key
	Mods  Mods
	Keys  string
}

// chord is h's chord as written: Keys, or Key and Mods.
func (h ShortcutHelp) chord() string {
	if h.Keys != "" {
		return h.Keys
	}
	return ShortcutLabel(h.Key, h.Mods)
}

// HelpFor lists shortcuts for the cheat sheet, with label's group and
// description for each ID (those it gives no label are left out).
func HelpFor(shortcuts []Shortcut, label func(id string) (group, label string)) []ShortcutHelp {
	var out []ShortcutHelp
	for _, s := range shortcuts {
		if g, l := label(s.ID); l != "" {
			out = append(out, ShortcutHelp{Group: g, Label: l, Key: s.Key, Mods: s.Mods})
		}
	}
	return out
}

// ShortcutLabel writes a chord as people read it: "Ctrl+Shift+T" (on
// macOS "⇧⌘T": see ChordLabel).
func ShortcutLabel(k Key, m Mods) string {
	return ChordLabel(plainLabel(k, m))
}

// plainLabel is "Ctrl+Shift+T".
func plainLabel(k Key, m Mods) string {
	var b strings.Builder
	for _, p := range []struct {
		m    Mods
		name string
	}{{ModCtrl, "Ctrl"}, {ModAlt, "Alt"}, {ModShift, "Shift"}, {ModSuper, "Super"}} {
		if m&p.m != 0 {
			b.WriteString(p.name + "+")
		}
	}
	b.WriteString(keyName(k))
	return b.String()
}

// keyName is k's name on a keycap.
func keyName(k Key) string {
	switch k {
	case KeyBackspace:
		return "Backspace"
	case KeyTab, keyLeftTab:
		return "Tab"
	case KeyEnter, keyKPEnter:
		return "Enter"
	case KeyEscape:
		return "Esc"
	case KeyHome:
		return "Home"
	case KeyEnd:
		return "End"
	case KeyLeft:
		return "←"
	case KeyRight:
		return "→"
	case KeyUp:
		return "↑"
	case KeyDown:
		return "↓"
	case KeyPageUp:
		return "PgUp"
	case KeyPageDown:
		return "PgDn"
	case KeyDelete:
		return "Del"
	case KeyMenu:
		return "Menu"
	case keySpace:
		return "Space"
	}
	if k >= 0xffbe && k <= 0xffc9 { // F1–F12
		return fmt.Sprintf("F%d", k-0xffbe+1)
	}
	if k > 0x20 && k < 0x7f {
		return string(unicode.ToUpper(rune(k)))
	}
	return fmt.Sprintf("0x%x", uint32(k))
}

// Kbd is a chord as keycaps: "Ctrl+Shift+T" as three (on macOS "⇧⌘T"
// as three).
func Kbd(t *Theme, chord string) *El {
	row := Row().Gap(3).Align(Center).Shrink(0).widget("kbd")
	keycap := func(p string) {
		var cap *El
		if strings.ContainsRune(p, '⇧') {
			cap = Row(chordText(p, t.FontSize-2, t.Text)).Align(Center).Justify(Center).MinH(Px(t.FontSize * 1.25))
		} else {
			cap = Text(p).Size(t.FontSize - 2).Mono()
		}
		cap.Padding(1, 6).Radius(4).Bg(t.Raise(t.Surface, 0.08)).Border(1, t.Border)
		if t.spec().halo {
			haloRaise(t, cap)
			cap.style.Shadows = cap.style.Shadows[:1]
		}
		row.Kids(cap.widget("keycap"))
	}
	if macCommand {
		rest := []rune(ChordLabel(chord))
		for len(rest) > 0 && isMacModifier(rest[0]) {
			keycap(string(rest[0]))
			rest = rest[1:]
		}
		if len(rest) > 0 {
			keycap(string(rest))
		}
		return row
	}
	parts := strings.Split(chord, "+")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if p == "" && i+1 < len(parts) { // "Ctrl++": the plus key
			p, i = "+", i+1
		}
		keycap(p)
	}
	return row
}

// KeyPill is a chord as one rounded pill, "Ctrl+Shift+T" (on macOS
// "⇧⌘T"), dimmed: a shortcut beside what it does, in a palette or list.
// A sequence's strokes are separated by spaces: "Ctrl+A X".
func KeyPill(t *Theme, chord string) *El {
	strokes := strings.Fields(chord)
	for i, s := range strokes {
		strokes[i] = ChordLabel(s)
	}
	return Row(chordText(strings.Join(strokes, " "), t.FontSize-2, t.TextDim)).Align(Center).Padding(2, 8).
		Radius(t.FontSize).Bg(t.Text.WithAlpha(0.08)).Shrink(0).widget("key-pill")
}

// ShortcutSheet is the cheat sheet, for a Modal: a search field (ID id +
// ".search", which takes the keyboard; give its TextChanged back as
// query) and the shortcuts matching it, by group in the order they come.
// A shortcut matches when every word of query is in its label, group or
// chord.
func ShortcutSheet(t *Theme, id string, items []ShortcutHelp, query string) *El {
	words := strings.Fields(strings.ToLower(query))
	var groups []string
	byGroup := map[string][]ShortcutHelp{}
	for _, h := range items {
		hay := strings.ToLower(h.Group + " " + h.Label + " " + h.chord())
		match := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if _, ok := byGroup[h.Group]; !ok {
			groups = append(groups, h.Group)
		}
		byGroup[h.Group] = append(byGroup[h.Group], h)
	}
	body := Col().Gap(14)
	for _, g := range groups {
		sec := Col().Gap(2)
		if g != "" {
			sec.Kids(Text(g).Size(t.FontSize-1).Bold().Fg(t.TextDim).Padding(0, 0, 4, 0))
		}
		for _, h := range byGroup[g] {
			sec.Kids(Row(Col(highlight(h.Label, words)).Grow(1).MinW(Px(0)), Kbd(t, h.chord())).
				Gap(12).Align(Center).Padding(4, 6).Radius(6).Hover(func(s *Style) { s.Background = t.Hover }))
		}
		body.Kids(sec)
	}
	if len(groups) == 0 {
		body.Kids(Text("No shortcuts match.").Fg(t.TextDim).Padding(12, 6))
	}
	return Col(
		Row(Text("Keyboard shortcuts").Size(t.FontSize+3).Bold().Grow(1), IconButton(t, id+".close", IconClose).Tooltip("Close")).Align(Center),
		TextInput(t, id+".search", query).Placeholder("Search shortcuts").W(Pct(100)).AutoFocus(),
		Scroll(body).MaxH(Px(420)),
	).Gap(12).W(Px(520)).widget("shortcut-sheet")
}

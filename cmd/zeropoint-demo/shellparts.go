package main

import (
	"strings"

	"github.com/undefinedopcode/zeropoint"
)

// The Shell's smaller pieces, in the demo: its toolbar overflowing into a
// menu, a rail between the sidebar's breakpoints, an inspector, an inbox
// (a list beside a message, one then the other when narrow, an empty
// state when none is chosen), an info bar and a command palette (Ctrl+K).

type message struct{ id, from, subject, body string }

var messages = []message{
	{"m1", "quiet-moth", "Nightly build passed", "All 412 tests passed in 3m 12s.\n\nArtifacts are in ~/builds/nightly."},
	{"m2", "brisk-drake", "Disk almost full", "/home has 2.1 GB left. The largest folder is ~/.cache (38 GB)."},
	{"m3", "pallid-owl", "Backup finished", "Backed up 1,204 files (3.4 GB) to pallid-owl:/backup."},
	{"m4", "ninjakittylx", "Certificate renews soon", "The certificate for ninjakittylx expires in 9 days; renewal runs on Thursday."},
}

// shellState is the demo's state for these pieces.
type shellState struct {
	tb        zeropoint.ToolbarState
	ins       zeropoint.SidebarState
	inbox     bool   // the content is the inbox, not the panes
	gallery   bool   // the content is the widget gallery
	message   string // the message shown
	info      bool   // the info bar's shown
	palette   bool
	query     string
	palSel    string
	winW      float32
	narrowBox bool
}

func newShellState() shellState {
	return shellState{
		tb:   zeropoint.ToolbarState{ID: "tb"},
		ins:  zeropoint.SidebarState{ID: "inspector", Width: 260, MinW: 200, MaxW: 420, DefaultW: 260, Trailing: true, Breakpoint: 760},
		info: true,
	}
}

// shellToolbar is the toolbar's items, highest priority staying longest.
func shellToolbar(s *state) *zeropoint.El {
	menu := zeropoint.Menu(t,
		zeropoint.MenuItem(t, "new-tab", "New tab…", "Ctrl+T"),
		zeropoint.MenuItem(t, "palette", "Commands…", "Ctrl+K"),
		zeropoint.MenuSeparator(t),
		zeropoint.MenuItem(t, "quit", "Quit", "Ctrl+Q"),
	)
	sep := func() *zeropoint.El {
		return zeropoint.Col().W(zeropoint.Px(1)).H(zeropoint.Px(18)).Bg(t.Border).Margin(0, 6)
	}
	inbox := "Inbox"
	if s.sh.inbox {
		inbox = "Panes"
	}
	gallery := "Widgets"
	if s.sh.gallery {
		gallery = "Panes"
	}
	return zeropoint.OverflowToolbar(t, &s.sh.tb,
		zeropoint.ToolbarItem{ID: "menu", El: zeropoint.IconButton(t, "menu", zeropoint.IconMenu).Tooltip("Menu").Popover(s.menuOpen, menu), Priority: 100},
		zeropoint.ToolbarItem{ID: "new-tab", El: zeropoint.IconButton(t, "new-tab", zeropoint.IconPlus).Tooltip("New tab"), Label: "New Tab", Shortcut: "Ctrl+T", Priority: 90},
		zeropoint.ToolbarItem{ID: "split-v", El: zeropoint.IconButton(t, "split-v", zeropoint.IconColumns).Tooltip("Split vertically"), Label: "Split Vertically", Priority: 40},
		zeropoint.ToolbarItem{ID: "split-h", El: zeropoint.IconButton(t, "split-h", zeropoint.IconRows).Tooltip("Split horizontally"), Label: "Split Horizontally", Priority: 40},
		zeropoint.ToolbarItem{El: sep(), Priority: 40},
		zeropoint.ToolbarItem{ID: "inbox", El: zeropoint.Button(t, "inbox", inbox).Tooltip("A list beside its detail"), Label: inbox, Priority: 80},
		zeropoint.ToolbarItem{ID: "gallery", El: zeropoint.Button(t, "gallery", gallery).Tooltip("The widget gallery"), Label: gallery, Priority: 75},
		zeropoint.ToolbarItem{ID: "toast", El: zeropoint.Button(t, "toast", "Toast").Tooltip("Show a toast"), Label: "Show a Toast", Priority: 20},
		zeropoint.ToolbarItem{ID: "corner", El: zeropoint.Button(t, "corner", "Corner").Tooltip("Move the toasts to the next corner"), Label: "Next Toast Corner", Priority: 10},
		zeropoint.ToolbarItem{ID: "fx", El: zeropoint.Button(t, "fx", "Effects").Tooltip("Sweep, flash and pulse the panes"), Label: "Effects", Priority: 10},
		zeropoint.ToolbarItem{ID: "theme", El: themeButton(), Label: "Next Theme", Priority: 30},
		zeropoint.ToolbarItem{ID: "look", El: zeropoint.Button(t, "look", "Look: "+look.Label()).Tooltip("The controls' and window's shapes: Halo (zeropoint's), classic, macOS-, Windows-, GNOME- or Breeze-like"), Label: "Next Look", Priority: 65},
		zeropoint.ToolbarItem{ID: "layout", El: zeropoint.Button(t, "layout", "Layout: "+layouts[s.layout].name).Tooltip("The demo's own layout, or zeropoint's Shell's"), Label: "Next Layout", Priority: 70},
		zeropoint.ToolbarItem{ID: "aura", El: zeropoint.Button(t, "aura", "Aura: "+aura).Tooltip("Halo's accent wash and floating sidebar: neither, both, or one"), Label: "Next Aura", Priority: 60},
		zeropoint.ToolbarItem{El: sep(), Priority: 5},
		zeropoint.ToolbarItem{El: zeropoint.Text(s.size).Fg(t.TextDim).Size(12), Priority: 5},
	)
}

// inspector is the selected session's details.
func inspector(s *state) *zeropoint.El {
	var it session
	for _, x := range s.sessions {
		if x.id == s.selected {
			it = x
		}
	}
	row := func(k, v string) *zeropoint.El {
		return zeropoint.Col(zeropoint.Text(k).Size(11).Fg(t.TextDim), zeropoint.Text(v).Ellipsis()).Gap(2)
	}
	return zeropoint.Col(
		zeropoint.Text("Inspector").Bold().Fg(t.TextDim).Size(11),
		row("Title", it.title),
		row("Details", it.sub),
		row("ID", it.id),
		zeropoint.Switch(t, "ins.pin", "Pinned", false),
		zeropoint.Switch(t, "ins.watch", "Watch for silence", true),
	).Gap(12).Padding(14).MinW(zeropoint.Px(0))
}

// inbox is the messages beside the one chosen; narrow, one then the other.
func inbox(s *state) *zeropoint.El {
	var rows []*zeropoint.El
	var shown *message
	for i, m := range messages {
		rows = append(rows, zeropoint.Col(
			zeropoint.Text(m.subject).Bold().Ellipsis(),
			zeropoint.Text(m.from).Size(12).Fg(t.TextDim).Ellipsis(),
		).Key(m.id).Gap(2).Padding(8, 10).MinW(zeropoint.Px(0)))
		if m.id == s.sh.message {
			shown = &messages[i]
		}
	}
	list := zeropoint.ListView(t, "inbox.list", s.sh.message, rows...).Grow(1)
	var detail *zeropoint.El
	title := ""
	if shown != nil {
		title = shown.subject
		detail = zeropoint.Col(
			zeropoint.Text(shown.subject).Bold().Size(t.FontSize+4),
			zeropoint.Text("From "+shown.from).Fg(t.TextDim),
			zeropoint.Text(shown.body).Margin(10, 0, 0, 0),
		).Gap(4).Padding(16)
	} else if !s.sh.narrowBox {
		detail = zeropoint.EmptyState(t, zeropoint.IconSearch, "No message chosen",
			"Choose one from the list to read it here.", zeropoint.Button(t, "inbox.first", "Open the Newest"))
	}
	return zeropoint.MasterDetail(t, zeropoint.MasterDetailOpts{ID: "inbox", Narrow: s.sh.narrowBox, Showing: shown != nil,
		Title: title, ListW: 280}, list, detail).Padding(8)
}

// infoBar is the demo's banner, above the content.
func infoBar(s *state) *zeropoint.El {
	if !s.sh.info {
		return nil
	}
	return zeropoint.InfoBar(t, "info", zeropoint.ToastInfo,
		"Narrow the window: the toolbar moves into its menu, the sidebar becomes a rail, then a drawer.",
		zeropoint.Button(t, "palette", "Commands…").Tooltip("Ctrl+K")).Margin(8, 8, 0, 8)
}

// commands are the palette's: the toolbar's buttons, by name.
var commands = []zeropoint.PaletteItem{
	{Key: "new-tab", Label: "New Tab", Hint: "Ctrl+T"},
	{Key: "inbox", Label: "Inbox / Panes"},
	{Key: "gallery", Label: "Widget Gallery / Panes"},
	{Key: "insp", Label: "Show or Hide the Inspector"},
	{Key: "shell.toggle", Label: "Show or Hide the Sidebar", Hint: "Ctrl+\\"},
	{Key: "split-v", Label: "Split Vertically"},
	{Key: "split-h", Label: "Split Horizontally"},
	{Key: "toast", Label: "Show a Toast"},
	{Key: "theme.dark", Label: "Theme: zeropoint dark"},
	{Key: "theme.light", Label: "Theme: zeropoint light"},
	{Key: "theme.style-dark", Label: "Theme: the look's own, dark"},
	{Key: "theme.style-light", Label: "Theme: the look's own, light"},
	{Key: "theme.desktop", Label: "Theme: the desktop's colors and fonts"},
	{Key: "look", Label: "Next Look"},
	{Key: "layout", Label: "Next Layout"},
	{Key: "aura", Label: "Next Aura"},
	{Key: "info", Label: "Show the Info Bar"},
}

func paletteItems(q string) []zeropoint.PaletteItem {
	var out []zeropoint.PaletteItem
	for _, c := range commands {
		if strings.Contains(strings.ToLower(c.Label), strings.ToLower(strings.TrimSpace(q))) {
			out = append(out, c)
		}
	}
	return out
}

func palette(s *state) *zeropoint.El {
	items := paletteItems(s.sh.query)
	sel := s.sh.palSel
	if len(items) > 0 && !containsKey(items, sel) {
		sel = items[0].Key
	}
	return zeropoint.Palette(t, "pal", s.sh.palette, zeropoint.PaletteSpec{
		Placeholder: "Type a command", Query: s.sh.query, Items: items, Selected: sel, Empty: "No commands match",
	})
}

func containsKey(items []zeropoint.PaletteItem, k string) bool {
	for _, it := range items {
		if it.Key == k {
			return true
		}
	}
	return false
}

// shellEvent handles these pieces' events; it reports whether it took ev.
// A command (from the palette) comes back as the click it stands for.
func shellEvent(s *state, ev zeropoint.Event) (zeropoint.Event, bool) {
	sh := &s.sh
	if sh.tb.Event(ev) || sh.ins.Event(ev) || galleryEvent(s, ev) {
		return nil, true
	}
	switch e := ev.(type) {
	case zeropoint.Resize:
		sh.winW = e.W
		sh.narrowBox = e.W < 900
	case zeropoint.ShortcutPressed:
		if e.ID == "palette" {
			sh.palette, sh.query = !sh.palette, ""
			return nil, true
		}
	case zeropoint.Selected:
		switch e.ID {
		case "inbox.list":
			sh.message = e.Value
			return nil, true
		case "pal":
			sh.palSel = e.Value
			return nil, true
		}
	case zeropoint.TextChanged:
		if e.ID == "pal.query" {
			sh.query = e.Text
			return nil, true
		}
	case zeropoint.Activated:
		if e.ID == "pal" {
			sh.palette = false
			return paletteCommand(s, e.Value), true
		}
	case zeropoint.Click:
		switch e.ID {
		case "pal":
			sh.palette = false
			return nil, true
		case "palette":
			s.menuOpen = false
			sh.palette, sh.query = true, ""
			return nil, true
		case "inbox":
			sh.inbox = !sh.inbox
			return nil, true
		case "gallery":
			sh.gallery = !sh.gallery
			return nil, true
		case "inbox.back":
			sh.message = ""
			return nil, true
		case "inbox.first":
			sh.message = messages[0].id
			return nil, true
		case "info.close":
			sh.info = false
			return nil, true
		}
	}
	return nil, false
}

// paletteCommand is what a palette command does: most are a toolbar
// button's click.
func paletteCommand(s *state, key string) zeropoint.Event {
	switch key {
	case "insp":
		s.sh.ins.Toggle()
	case "info":
		s.sh.info = true
	case "shell.toggle":
		s.sb.Toggle()
	default:
		return zeropoint.Click{ID: key}
	}
	return nil
}

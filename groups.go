package zeropoint

// Groups and bars: a group box, a tab view, a status bar, a list's add
// and remove buttons, toolbar groups, a pull-down button and a menu's
// section headings. Each has its look's version (macctl.go's for the
// macOS looks).

import "slices"

// GroupBox is a softly filled, rounded panel holding related controls.
func GroupBox(t *Theme, kids ...*El) *El {
	e := Col(kids...).Gap(8).Padding(14).widget("group-box")
	if t.spec().mac {
		return e.Bg(macGroupFill(t)).Border(0.5, macGroupEdge(t)).Radius(macM(t).groupR)
	}
	if t.spec().halo {
		return haloCard(t, e)
	}
	return e.Bg(t.Sunken()).Border(1, t.Border).Radius(t.Radius)
}

// Card styles e, the app's own box of content, as the look's cards: in Halo
// a raised one with a lit edge, on macOS a group box, and otherwise the
// Surface with a border. Padding and size are e's own. It returns e.
func Card(t *Theme, e *El) *El {
	switch {
	case t.spec().halo:
		return haloCard(t, e)
	case t.spec().mac:
		return e.Bg(macGroupFill(t)).Border(0.5, macGroupEdge(t)).Radius(macM(t).groupR)
	}
	return e.Bg(t.Surface).Border(1, t.Border).Radius(t.Radius)
}

// TabView is pages under a Segmented control, which sits across the top
// edge of a GroupBox holding the chosen page: choosing a tab sends
// Selected{ID: id}, and the app passes the page for the new value.
//
// In Halo the tabs are words over a hairline, the chosen one underlined
// in the accent, and the page sits under them.
func TabView(t *Theme, id string, tabs []Option, value string, page *El) *El {
	if t.spec().halo {
		return Col(underlineTabs(t, id, tabs, value), page.Grow(max(page.style.Grow, 1))).
			Gap(14).Grow(1).widget("tab-view")
	}
	box := GroupBox(t, page).Margin(11, 0, 0, 0).Padding(26, 14, 14, 14).Grow(1)
	seg := Col(Segmented(t, id, tabs, value).Self(Center))
	return Stack(box, seg).widget("tab-view")
}

// StatusBar is a thin bar for a window's foot: counts, state, small
// buttons (AddRemoveButtons), in small dimmed text.
func StatusBar(t *Theme, kids ...*El) *El {
	line := t.Border
	if t.spec().mac {
		line = macSeparator(t)
	}
	bar := Row(kids...).H(Px(25)).Gap(10).Align(Center).Padding(0, 6).Size(t.FontSize - 2).Fg(t.TextDim)
	return Col(Col().H(Px(1)).Bg(line), bar).Shrink(0).widget("status-bar")
}

// AddRemoveButtons are the + and − under a list or table, to add an item
// and remove the selected one: they send Click{ID: id + ".add"} and
// Click{ID: id + ".remove"}; remove is dimmed and inert when canRemove
// is false.
func AddRemoveButtons(t *Theme, id string, canRemove bool) *El {
	btn := func(suffix string, ic *IconImage, on bool) *El {
		b := Row(Icon(ic, 11)).ID(id + "." + suffix).W(Px(24)).H(Px(20)).Justify(Center).Align(Center).
			Fg(t.Text).Transition(t.Transition).
			Active(func(s *Style) { s.Background = t.Pressed })
		if !t.spec().mac {
			b.Cursor(CursorPointer).Hover(func(s *Style) { s.Background = t.Hover })
		}
		if !on {
			b.Opacity(0.35).Inert(true)
		}
		return b
	}
	sep := Col().W(Px(1)).H(Px(14)).Self(Center).Bg(t.Border)
	if t.spec().mac {
		sep.Bg(macSeparator(t))
	}
	e := Row(btn("add", IconPlus, true), sep, btn("remove", IconMinus, canRemove)).Shrink(0)
	if t.spec().mac && macM(t).flatFace { // Tahoe's: in a box of the controls' fill
		m := macM(t)
		e.H(Px(m.btnH)).Align(Center).Padding(0, 1).Radius(m.btnR).Bg(macControlFill(t)).Self(Start)
	}
	return e.widget("add-remove")
}

// ToolbarGroup joins toolbar buttons (IconButtons) that go together:
// back and forward, say. In the Tahoe look it's one glass capsule as tall
// as a lone item's (36), as AppKit's NSToolbarItemGroup is: its buttons
// side by side with a short line between each, a pressed one a circle
// within it.
func ToolbarGroup(t *Theme, kids ...*El) *El {
	if !t.spec().tahoe {
		return Row(kids...).Gap(2).Align(Center).Shrink(0).widget("toolbar-group")
	}
	sep := black.WithAlpha(0.05)
	if !t.IsLight() {
		sep = white.WithAlpha(0.09)
	}
	e := tahoePlatter(t).Shrink(0).Padding(0, 1).widget("toolbar-group")
	for i, k := range kids {
		if k == nil {
			continue
		}
		if i > 0 {
			e.Kids(Col().W(Px(1)).H(Px(20)).Shrink(0).Bg(sep))
		}
		if slices.Contains(k.classes, "icon-button") {
			platterButton(t, k)
		}
		e.Kids(k)
	}
	return e
}

// tahoePlatter is a toolbar's glass capsule, 36 tall, for items to share.
func tahoePlatter(t *Theme) *El {
	return Row().Align(Center).H(Px(36)).Radius(18).
		Bg(macGlass(t)).BackdropBlur(8).Border(0.5, macSeparator(t)).
		Shadow(Shadow{Y: 2, Blur: 8, Color: black.WithAlpha(0.08)})
}

// platterButton makes an icon button one of a platter's: a 36px slot,
// pressed a 28px circle in it.
func platterButton(t *Theme, k *El) *El {
	press := black.WithAlpha(0.1)
	if !t.IsLight() {
		press = white.WithAlpha(0.14)
	}
	k.hover, k.baseHover = nil, 0
	k.active, k.baseActive = nil, 0
	return glassFg(t, k).W(Px(28)).H(Px(28)).Shrink(0).Radius(14).Margin(0, 4).Cursor(CursorDefault).
		Active(func(s *Style) { s.Background = press })
}

// glassFg gives a toolbar item on glass the text's colour, as AppKit's
// are, unless the app gave it its own (an accent for a toggle that's on).
func glassFg(t *Theme, k *El) *El {
	if k.style.Foreground == t.TextDim || k.style.Foreground.A == 0 {
		k.Fg(t.Text)
	}
	return k
}

// ToolbarSpace parts a toolbar's items: in the Tahoe look, icon buttons
// side by side share a glass capsule, as AppKit's do, and a ToolbarSpace
// between them starts another (a ToolbarGroup is its own already).
// Elsewhere it's a little room.
func ToolbarSpace(t *Theme) *El {
	return Col().W(Px(2)).Shrink(0).widget("toolbar-space")
}

// PullDown is a button with a ⌄ that opens a menu of actions (unlike a
// Select, it doesn't show a choice): a DropdownMenu, which see. Its items
// send their Clicks; menu is called while it's open.
func PullDown(t *Theme, id, label string, menu func() *El) *El {
	var e *El
	if t.spec().mac {
		e = macSelect(t, Row().ID(id), nil, label)
		ind := e.kids[len(e.kids)-1]
		ind.kids[0] = Icon(IconChevronDown, 12).Fg(ind.kids[0].style.Foreground)
	} else {
		e = Button(t, id, "").Gap(6)
		e.kids = []*El{Text(label), Icon(IconChevronDown, 14).Fg(t.TextDim)}
	}
	if menu != nil {
		e.DropdownMenu(menu)
	}
	return e.Focusable().widget("pull-down")
}

// MenuHeader is a small heading over a group of menu items.
func MenuHeader(t *Theme, label string) *El {
	e := Text(label).Size(t.FontSize - 2).Bold().Fg(t.TextDim)
	if t.spec().mac {
		return e.Padding(4, 9, 2, 22).widget("menu-header")
	}
	return e.Padding(6, 10, 2, 10).widget("menu-header")
}

// GroupedRows is rows of settings in one rounded panel, a thin line
// between each, as macOS's System Settings shows them: each row a label
// (and a caption) with its control at the end (SmallSwitch, PlainSelect).
func GroupedRows(t *Theme, rows ...*El) *El {
	line := t.Border
	if t.spec().mac {
		line = macSeparator(t)
	}
	box := GroupBox(t).Padding(0).Gap(0).widget("grouped-rows")
	for i, r := range rows {
		if i > 0 {
			box.Kids(Col().H(Px(1)).Margin(0, 10).Bg(line))
		}
		box.Kids(r.MinH(Px(38)).Padding(7, 10).Align(Center))
	}
	return box
}

// underlineTabs is Halo's TabView's row of tabs: options, the chosen one
// (value) underlined in the accent. Clicking one, or the arrow keys,
// sends Selected{ID: id}.
func underlineTabs(t *Theme, id string, options []Option, value string) *El {
	row := Row().ID(id).Gap(20).Align(Stretch).Shadow(Shadow{Y: -1, Color: haloEdge(t), Inset: true})
	for _, o := range options {
		on := o.Value == value
		tab := Row().ID(id+"\x00"+o.Value).Key(o.Value).Focusable().Gap(6).Align(Center).
			Padding(8, 0, 10, 0).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
			Hover(func(s *Style) { s.Foreground = t.Text }).
			FocusVisible(func(s *Style) { s.Background = t.Accent.WithAlpha(0.12) })
		if on {
			tab.Fg(t.Text).Shadow(Shadow{Y: -2, Color: t.Accent, Inset: true})
		}
		if o.Icon != nil {
			tab.Kids(Icon(o.Icon, 15))
		}
		if o.Label != "" {
			tab.Kids(Text(o.Label).NoWrap())
		}
		if o.Detail != "" {
			tab.Tooltip(o.Detail)
		}
		tab.role, tab.optOf, tab.optValue, tab.on = roleOption, id, o.Value, on
		row.Kids(tab)
	}
	return row.widget("tabs")
}

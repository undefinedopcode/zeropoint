package zeropoint

// Groups and bars: a group box, a tab view, a status bar, a list's add
// and remove buttons, toolbar groups, a pull-down button and a menu's
// section headings. Each has its look's version (macctl.go's for the
// macOS looks).

// GroupBox is a softly filled, rounded panel holding related controls.
func GroupBox(t *Theme, kids ...*El) *El {
	e := Col(kids...).Gap(8).Padding(14).widget("group-box")
	if t.spec().mac {
		return e.Bg(macGroupFill(t)).Border(0.5, macGroupEdge(t)).Radius(macM(t).groupR)
	}
	return e.Bg(t.Sunken()).Border(1, t.Border).Radius(t.Radius)
}

// TabView is pages under a Segmented control, which sits across the top
// edge of a GroupBox holding the chosen page: choosing a tab sends
// Selected{ID: id}, and the app passes the page for the new value.
func TabView(t *Theme, id string, tabs []Option, value string, page *El) *El {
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
	return Row(btn("add", IconPlus, true), sep, btn("remove", IconMinus, canRemove)).Shrink(0).widget("add-remove")
}

// ToolbarGroup joins toolbar buttons (IconButtons) that go together:
// back and forward, say. In the Tahoe look it's a glass capsule.
func ToolbarGroup(t *Theme, kids ...*El) *El {
	e := Row(kids...).Gap(2).Align(Center).Shrink(0).widget("toolbar-group")
	if t.spec().tahoe {
		glass := white.WithAlpha(0.62)
		if !t.IsLight() {
			glass = Hex("#46464a").WithAlpha(0.55)
		}
		e.Padding(2).Radius(99).Bg(glass).BackdropBlur(8).Border(0.5, macSeparator(t)).
			Shadow(Shadow{Y: 2, Blur: 8, Color: black.WithAlpha(0.08)})
		for _, k := range kids {
			k.Radius(99)
		}
	}
	return e
}

// PullDown is a button with a ⌄ that opens a menu of actions (unlike a
// Select, it doesn't show a choice): clicking it sends Click{ID: id}, and
// menu is its popover while open (Dismiss carries id).
func PullDown(t *Theme, id, label string, open bool, menu *El) *El {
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
		e.Popover(open, menu).PopoverSide(SideBelow)
	}
	return e.widget("pull-down")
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

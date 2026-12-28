package zeropoint

const tabListIcon = 36 // a compact TabList's tabs' width and height

// TabList is a TabStrip stood on its side, for a window's sidebar: its
// tabs one under another, the list scrolling when they don't fit, faded
// into bg at the edges with more beyond, and a New tab row after them. It
// sends what a TabStrip does (Selected, Closed, Reordered and
// Click{ID: id + ".new"}). Compact, it's their icons alone (each tab's
// title is its tooltip), with small marks for their sound and activity:
// they have no close button, but a middle click closes one, and Tab.Menu
// can. It fills its parent, whose width it's to have.
func TabList(t *Theme, id string, tabs []Tab, active string, compact bool, bg Color) *El {
	col := Col().ID(id).Gap(2).Reorderable()
	for _, tb := range tabs {
		col.Kids(listTab(t, id, tb, tb.Key == active, compact))
	}
	sc := Scroll(col).EdgeFade(20, bg).Shrink(1).MinH(Px(0)).W(Pct(100))
	add := Row(Icon(IconPlus, 14).Shrink(0)).ID(id + ".new").Gap(9).Align(Center).H(Px(32)).Shrink(0).Radius(8).
		Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).Label("New tab").
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).Role(RoleButton)
	if compact {
		col.Align(Center)
		add.W(Px(tabListIcon)).H(Px(tabListIcon)).Self(Center).Justify(Center).Tooltip("New tab").TooltipSide(SideRight)
	} else {
		add.Padding(0, 10).Kids(Text("New tab"))
	}
	list := Col(sc, add).Gap(4).MinH(Px(0)).Grow(1)
	list.role, list.optValue, list.optOf = roleTabs, active, id
	return list.widget("tab-list")
}

func listTab(t *Theme, strip string, tb Tab, active, compact bool) *El {
	fg := t.TextDim
	if active {
		fg = t.Text
	}
	e := Row().Key(tb.Key).ID(tb.Key).Align(Center).Radius(8).Shrink(0).Cursor(CursorPointer).Transition(t.Transition).HoverGroup()
	if active {
		e.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
	} else {
		e.Border(1, Transparent).Hover(func(s *Style) { s.Background = t.Hover })
	}
	if tb.Menu != nil {
		e.ContextMenu(tb.Menu)
	}
	pic := Row().Shrink(0)
	if tb.Image != nil {
		pic = Image(tb.Image).W(Px(16)).H(Px(16)).Shrink(0)
	} else if tb.Icon != nil {
		pic = Icon(tb.Icon, 15).Fg(fg).Shrink(0)
	}
	var dot *El
	switch {
	case tb.Dot.A > 0:
		dot = Dot(tb.Dot, 6)
	case tb.Activity && !active:
		dot = Dot(t.Accent, 6)
	}
	e.role, e.optOf, e.optValue = roleTab, strip, tb.Key
	if compact {
		// (the marks are in the corners: they'd move the icon beside it)
		in := Stack(pic.Place(Center, Center)).W(Pct(100)).H(Pct(100))
		if dot != nil {
			in.Kids(dot.Place(End, Start).Margin(4, 4, 0, 0))
		}
		if snd := tabSound(t, tb, t.Text); snd != nil {
			snd.kids = []*El{Icon(map[bool]*IconImage{true: IconMuted, false: IconSpeaker}[tb.Sound == SoundMuted], 10)}
			in.Kids(snd.W(Px(15)).H(Px(15)).Radius(7.5).Bg(t.Surface).Place(End, End))
		}
		return e.W(Px(tabListIcon)).H(Px(tabListIcon)).Tooltip(tb.Title).TooltipSide(SideRight).Label(tb.Title).Kids(in).widget("tab")
	}
	x := Row(Icon(IconClose, 11)).ID(tb.Key + "\x00close").W(Px(20)).H(Px(20)).Shrink(0).Radius(5).
		Justify(Center).Align(Center).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).widget("tab-close")
	if !active {
		x.Opacity(0).GroupHover(func(s *Style) { s.Opacity = 1 })
	}
	x.role, x.optOf, x.optValue = roleTabClose, strip, tb.Key
	e.H(Px(32)).Gap(9).Padding(0, 6, 0, 9).
		Kids(pic, Text(tb.Title).Fg(fg).Ellipsis().Grow(1).Shrink(1).MinW(Px(0)))
	if snd := tabSound(t, tb, fg); snd != nil {
		e.Kids(snd)
	}
	if dot != nil {
		e.Kids(dot)
	}
	return e.Kids(x).widget("tab")
}

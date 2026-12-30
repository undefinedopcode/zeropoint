package zeropoint

// Closed reports a request to close a TabStrip's tab: its close button,
// or a middle click. Value is the tab's Key.
type Closed struct {
	ID    string
	Value string
}

func (Closed) isEvent() {}

// Tab is one of a TabStrip's tabs.
type Tab struct {
	Key   string // also the tab's ID, for right clicks (context menus)
	Title string
	Icon  *IconImage
	// Image is a picture in Icon's place, in its own colours: a web
	// page's favicon.
	Image    *ImageData
	Activity bool // a dot: something happened while it was in the background
	// Dot is a status dot in its own colour (zero alpha none), shown
	// whether the tab's active or not; it takes Activity's place.
	Dot Color
	// Sound is a speaker after the title: the tab's page playing sound,
	// or muted. Clicking it sends Click{ID: TabSoundID(Key)}.
	Sound TabSound
	// Pinned is a small tab, its icon alone (its title's the tooltip): it
	// has no close button, but a middle click closes it. The app keeps
	// them before the others.
	Pinned bool
	// Dim draws it faint: a tab whose page isn't loaded.
	Dim bool
	// Menu, if set, is the tab's context menu (ContextMenu's); its right
	// click is no Click then.
	Menu func() *El
}

// TabSound is what a tab's speaker shows (Tab.Sound).
type TabSound uint8

const (
	SoundNone    TabSound = iota
	SoundPlaying          // a speaker
	SoundMuted            // a speaker struck through
)

// TabSoundID is the ID of the speaker on the tab with this Key.
func TabSoundID(key string) string { return key + "\x00sound" }

// tabSound is a tab's speaker, if it has one.
func tabSound(t *Theme, tb Tab, fg Color) *El {
	ic := IconSpeaker
	switch tb.Sound {
	case SoundNone:
		return nil
	case SoundMuted:
		ic = IconMuted
	}
	tip := "Mute tab"
	if tb.Sound == SoundMuted {
		tip = "Unmute tab"
	}
	return Row(Icon(ic, 13)).ID(TabSoundID(tb.Key)).W(Px(20)).H(Px(20)).Shrink(0).Radius(5).
		Justify(Center).Align(Center).Fg(fg).Cursor(CursorPointer).Tooltip(tip).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).widget("tab-sound")
}

// TabStyle is how a TabStrip's (and NavTabs') tabs are drawn: Theme.Tabs.
type TabStyle uint8

const (
	// TabsDefault is the look's own style: TabsUnderline in Halo,
	// TabsButtons in the others.
	TabsDefault TabStyle = iota
	// TabsUnderline: plain words, the active tab's darker and underlined
	// in the accent, over a hairline across the strip.
	TabsUnderline
	// TabsButtons: the active tab raised like a button (TabLook), the
	// others plain until hovered. For a window's tabs of documents or
	// terminals.
	TabsButtons
	// TabsPills: the tabs on a tinted track, the active one raised on it
	// (as a Segmented control's choice).
	TabsPills
	// TabsCapsules: as Safari's on macOS 26: the tabs share a rounded
	// track, split by hairlines, the active one a raised capsule; titles
	// centred, a tab's close button at its left while it's hovered.
	TabsCapsules
)

// tabStyle is the style t's tabs are drawn in.
func (t *Theme) tabStyle() TabStyle {
	if t.Tabs != TabsDefault {
		return t.Tabs
	}
	if t.spec().halo {
		return TabsUnderline
	}
	if t.spec().tahoe {
		return TabsCapsules
	}
	return TabsButtons
}

const capsuleH = 26 // a capsule tab's height; its track's is 4 more

const (
	tabMaxW = 200
	tabMinW = 110
	tabGap  = 4
	pinnedW = 38 // a pinned tab's width
)

// TabStrip is a row of tabs, active the selected one's Key, for a title
// bar or the top of a window; bg is what's behind it. The tabs share the
// width, narrowing to a minimum and then scrolling sideways, faded at the
// edges with more beyond. Clicking a tab sends Selected{ID: id}; its
// close button or a middle click sends Closed; a right click sends Click
// with the tab's Key. Tabs can be dragged to reorder them (Reordered).
// The ⌄ button lists every tab (Selected again), and + sends
// Click{ID: id + ".new"}. The active tab is scrolled into view when it
// changes.
func TabStrip(t *Theme, id string, tabs []Tab, active string, bg Color) *El {
	row := Row().ID(id).Gap(tabGap).Align(Center).Reorderable()
	opts, pinned := make([]Option, len(tabs)), 0
	for i, tb := range tabs {
		e := tabEl(t, id, tb, tb.Key == active)
		if tb.Pinned {
			pinned++
			e = pinnedTab(t, id, tb, tb.Key == active)
		}
		if tb.Menu != nil {
			e.ContextMenu(tb.Menu)
		}
		row.Kids(e)
		opts[i] = Option{Value: tb.Key, Label: tb.Title, Icon: tb.Icon}
	}
	sc := Scroll(row).ScrollAxes(true, false).EdgeFade(28, bg).Grow(1).Basis(Px(0)).MinW(Px(0))
	sc.kids[0].W(Pct(100)).MinW(Px(float32(len(tabs)-pinned)*(tabMinW+tabGap)+float32(pinned)*(pinnedW+tabGap)-tabGap)).Justify(Center).Padding(4, 0)
	tabTrack(t, sc, row)
	all := Select(t, id+".all", opts, active).MinW(Px(0)).Padding(0).bare().
		W(Px(28)).H(Px(26)).Justify(Center).
		Hover(func(s *Style) { s.Background = t.Hover })
	all.kids = []*El{Icon(IconChevronDown, 14).Fg(t.TextDim)}
	all.selectAs = id
	strip := Row(sc, all, IconButton(t, id+".new", IconPlus)).Gap(2).Align(Center).MinW(Px(0))
	strip.role, strip.optValue, strip.optOf = roleTabs, active, id
	return strip.widget("tab-strip")
}

// tabTrack styles a strip of tabs, sc scrolling row, for t's tab style:
// a hairline under underlined tabs, a tinted track under pills.
func tabTrack(t *Theme, sc, row *El) {
	switch t.tabStyle() {
	case TabsUnderline: // the underline on the strip's hairline
		row.style.Padding.Bottom = 0
		sc.kids[0].style.Padding.Bottom = 0
		sc.Shadow(Shadow{Y: -1, Color: haloEdge(t), Inset: true})
	case TabsPills: // (the track's padding added to the tabs' least width)
		row.Padding(3)
		if row.style.MinW.v > 0 {
			row.style.MinW.v += 6
		}
		sc.Bg(haloTrack(t)).Radius(t.ControlRadius + 2)
	case TabsCapsules: // tabs edge to edge on a capsule, split by hairlines
		// The tabs share the track's width evenly, down to their least
		// widths; then it scrolls.
		row.Gap(0).Padding(2).W(Pct(100))
		var least float32 = 4
		for _, tab := range row.kids {
			if tab.style.MinW.v != pinnedW {
				tab.Grow(1).Shrink(1).Basis(Px(0))
			}
			least += tab.style.MinW.v
		}
		row.MinW(Px(least))
		sc.Bg(haloTrack(t)).Radius(capsuleH/2 + 2)
		capsuleDividers(row)
	}
}

// capsuleDividers hides the hairlines that would touch the active tab
// (its own and the next's), and the first's.
func capsuleDividers(row *El) {
	prevActive := true // the first tab's: nothing before it
	for _, tab := range row.kids {
		active := false
		for _, k := range tab.kids {
			if k.role == roleTabDivider {
				active = k.optValue == "active"
				if prevActive || active {
					k.Opacity(0)
				}
			}
		}
		prevActive = active
	}
}

// TabLook styles e as a tab is: the active one raised (the surface, a
// border, a shadow), the others plain until hovered. For an app's own
// tab-like items (cards in a sidebar) to look like TabStrip's buttons
// (TabsButtons).
func TabLook(t *Theme, e *El, active bool) *El {
	if t.spec().halo {
		if active {
			return e.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
		}
		return e.Bg(Transparent).Border(1, Transparent).Hover(func(s *Style) { s.Background = t.Hover })
	}
	if active {
		return e.Bg(t.Surface).Border(1, t.Border).Shadow(Shadow{Y: 1, Blur: 4, Color: Hex("#000000").WithAlpha(0.25)})
	}
	return e.Bg(Transparent).Border(1, Transparent).Hover(func(s *Style) { s.Background = t.Hover })
}

func tabEl(t *Theme, strip string, tb Tab, active bool) *El {
	e := Row().Key(tb.Key).ID(tb.Key).Gap(7).Align(Center).H(Px(30)).
		W(Px(tabMaxW)).MinW(Px(tabMinW)).Shrink(1).Padding(0, 4, 0, 10).Radius(8).
		Cursor(CursorPointer).Transition(t.Transition)
	fg := t.TextDim
	if active {
		fg = t.Text
	}
	switch t.tabStyle() {
	case TabsUnderline: // words, the active one's underlined; no faces
		e.Radius(0).Border(1, Transparent)
		if active {
			e.Shadow(Shadow{Y: -2, Color: t.Accent, Inset: true})
		}
	case TabsCapsules:
		return capsuleTab(t, strip, tb, active, e, fg)
	case TabsPills:
		e.H(Px(26)).Radius(t.ControlRadius - 1)
		if active {
			e.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
		} else {
			e.Border(1, Transparent).Hover(func(s *Style) { s.Background = t.Hover })
		}
	default:
		TabLook(t, e, active)
		if t.spec().halo {
			e.Radius(t.ControlRadius - 1)
		}
	}
	if tb.Image != nil {
		e.Kids(dimTab(tb, Image(tb.Image).W(Px(16)).H(Px(16)).Shrink(0)))
	} else if tb.Icon != nil {
		e.Kids(dimTab(tb, Icon(tb.Icon, 14).Fg(fg)))
	}
	e.Kids(dimTab(tb, Text(tb.Title).Fg(fg).Ellipsis().Grow(1).Shrink(1).MinW(Px(0))))
	if snd := tabSound(t, tb, fg); snd != nil {
		e.Kids(snd)
	}
	switch {
	case tb.Dot.A > 0:
		e.Kids(Dot(tb.Dot, 6))
	case tb.Activity && !active:
		e.Kids(Dot(t.Accent, 6))
	}
	x := Row(Icon(IconClose, 12)).ID(tb.Key + "\x00close").W(Px(20)).H(Px(20)).Shrink(0).Radius(5).
		Justify(Center).Align(Center).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground, s.Opacity = t.Hover, t.Text, 1 }).
		widget("tab-close")
	if !active {
		x.Opacity(0.45)
	}
	x.role, x.optOf, x.optValue = roleTabClose, strip, tb.Key
	e.Kids(x)
	e.role, e.optOf, e.optValue = roleTab, strip, tb.Key
	return e.widget("tab")
}

// pinnedTab is tb as its icon alone (Tab.Pinned).
func pinnedTab(t *Theme, strip string, tb Tab, active bool) *El {
	e := Row().Key(tb.Key).ID(tb.Key).H(Px(30)).W(Px(pinnedW)).MinW(Px(pinnedW)).Shrink(0).Radius(8).
		Cursor(CursorPointer).Transition(t.Transition)
	switch t.tabStyle() {
	case TabsUnderline:
		e.Radius(0).Border(1, Transparent)
		if active {
			e.Shadow(Shadow{Y: -2, Color: t.Accent, Inset: true})
		}
	case TabsPills, TabsCapsules:
		h := float32(26)
		e.H(Px(h)).Radius(t.ControlRadius - 1)
		if t.tabStyle() == TabsCapsules {
			e.Radius(h / 2)
		}
		if active {
			e.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
		} else {
			e.Border(1, Transparent).Hover(func(s *Style) { s.Background = t.Hover })
		}
	default:
		TabLook(t, e, active)
	}
	e.role, e.optOf, e.optValue = roleTab, strip, tb.Key
	return e.Tooltip(tb.Title).Label(tb.Title).Kids(tabMarks(t, tb, active, 15, 1)).widget("tab")
}

// tabMarks is a small tab's icon, with its marks in the corners (they'd
// move the icon beside it), in from the side ones.
func tabMarks(t *Theme, tb Tab, active bool, size, in float32) *El {
	fg := t.TextDim
	if active {
		fg = t.Text
	}
	pic := Row().Shrink(0)
	if tb.Image != nil {
		pic = Image(tb.Image).W(Px(16)).H(Px(16)).Shrink(0)
	} else if tb.Icon != nil {
		pic = Icon(tb.Icon, size).Fg(fg).Shrink(0)
	}
	if tb.Dim {
		pic.Opacity(tabDim)
	}
	all := Stack(pic.Place(Center, Center)).W(Pct(100)).H(Pct(100))
	switch {
	case tb.Dot.A > 0:
		all.Kids(Dot(tb.Dot, 6).Place(End, Start).Margin(4, 4+in, 0, 0))
	case tb.Activity && !active:
		all.Kids(Dot(t.Accent, 6).Place(End, Start).Margin(4, 4+in, 0, 0))
	}
	if snd := tabSound(t, tb, t.Text); snd != nil {
		snd.kids = []*El{Icon(map[bool]*IconImage{true: IconMuted, false: IconSpeaker}[tb.Sound == SoundMuted], 10)}
		all.Kids(snd.W(Px(15)).H(Px(15)).Radius(7.5).Bg(t.Surface).Place(End, End))
	}
	return all
}

// tabDim is how faint a Dim tab's icon and title are.
const tabDim = 0.65

// dimTab is e, a tab's icon or title, faint if tb is.
func dimTab(tb Tab, e *El) *El {
	if tb.Dim {
		e.Opacity(tabDim)
	}
	return e
}

// capsuleTab is tb drawn as a capsule (TabsCapsules), e the tab begun:
// a hairline at its left (capsuleDividers hides the ones by the active
// tab), its close button next, then its icon and title centred, and its
// dot.
func capsuleTab(t *Theme, strip string, tb Tab, active bool, e *El, fg Color) *El {
	e.H(Px(capsuleH)).Radius(capsuleH/2).Gap(0).Padding(0, 6, 0, 0).Border(1, Transparent).HoverGroup()
	div := Col().W(Px(1)).H(Px(14)).Shrink(0).Bg(haloEdge(t)).Margin(0, 5, 0, 0).Transition(t.Transition).
		GroupHover(func(s *Style) { s.Opacity = 0 })
	div.role = roleTabDivider
	if active {
		div.optValue = "active"
		e.Bg(haloRaised(t)).Border(1, haloEdge(t)).Shadow(haloLift(t))
	} else {
		e.Hover(func(s *Style) { s.Background = t.Hover })
	}
	x := Row(Icon(IconClose, 11)).ID(tb.Key + "\x00close").W(Px(18)).H(Px(18)).Shrink(0).Radius(9).
		Justify(Center).Align(Center).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground = t.Hover, t.Text }).
		widget("tab-close")
	if !active {
		x.Opacity(0).GroupHover(func(s *Style) { s.Opacity = 1 })
	}
	x.role, x.optOf, x.optValue = roleTabClose, strip, tb.Key
	mid := Row().Gap(6).Align(Center).Justify(Center).Grow(1).Shrink(1).MinW(Px(0)).Padding(0, 4)
	if tb.Image != nil {
		mid.Kids(dimTab(tb, Image(tb.Image).W(Px(16)).H(Px(16)).Shrink(0)))
	} else if tb.Icon != nil {
		mid.Kids(dimTab(tb, Icon(tb.Icon, 14).Fg(fg).Shrink(0)))
	}
	mid.Kids(dimTab(tb, Text(tb.Title).Fg(fg).Ellipsis().Shrink(1).MinW(Px(0))))
	if snd := tabSound(t, tb, fg); snd != nil {
		mid.Kids(snd)
	}
	end := Row().W(Px(18)).Shrink(0).Justify(Center).Align(Center) // the dot's, or as wide as the close
	switch {
	case tb.Dot.A > 0:
		end.Kids(Dot(tb.Dot, 6))
	case tb.Activity && !active:
		end.Kids(Dot(t.Accent, 6))
	}
	e.Kids(div, x, mid, end)
	e.role, e.optOf, e.optValue = roleTab, strip, tb.Key
	return e.widget("tab")
}

// tabClick handles clicks on tabs: it reports whether it took the click.
func (w *Window) tabClick(n *node, b MouseButton) bool {
	e := n.el
	switch {
	case e.role == roleTab && b == ButtonLeft:
		w.emit(Selected{ID: e.optOf, Value: e.optValue})
		w.reveal(n)
	case e.role == roleTab && b == ButtonMiddle, e.role == roleTabClose && b == ButtonLeft:
		w.emit(Closed{ID: e.optOf, Value: e.optValue})
	default:
		return false
	}
	return true
}

// revealTabs scrolls tab strips whose active tab changed to show it, once
// they're laid out with it, and trees to the item they're to show.
func (w *Window) revealTabs() {
	if !w.tabsChanged {
		return
	}
	w.tabsChanged = false
	w.tree.walk(func(n *node) bool {
		if n.el.role == roleTabs && n.tabShown != n.el.optValue {
			n.tabShown = n.el.optValue
			n.walk(func(k *node) bool {
				if k.el.role == roleTab && k.el.optValue == n.el.optValue {
					w.reveal(k)
				}
				return true
			})
		}
		if n.el.role == roleList && n.treeShown != n.el.treeShow {
			if n.el.treeShow == "" {
				n.treeShown = ""
			}
			for _, k := range listItems(n) { // (it may not be there yet)
				if n.el.treeShow != "" && k.el.optValue == n.el.treeShow {
					n.treeShown = n.el.treeShow
					w.reveal(k)
				}
			}
		}
		return true
	})
}

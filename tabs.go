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
	Key      string // also the tab's ID, for right clicks (context menus)
	Title    string
	Icon     *IconImage
	Activity bool // a dot: something happened while it was in the background
	// Dot is a status dot in its own colour (zero alpha none), shown
	// whether the tab's active or not; it takes Activity's place.
	Dot Color
}

const (
	tabMaxW = 200
	tabMinW = 110
	tabGap  = 4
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
	opts := make([]Option, len(tabs))
	for i, tb := range tabs {
		row.Kids(tabEl(t, id, tb, tb.Key == active))
		opts[i] = Option{Value: tb.Key, Label: tb.Title, Icon: tb.Icon}
	}
	sc := Scroll(row).ScrollAxes(true, false).EdgeFade(28, bg).Grow(1).Basis(Px(0)).MinW(Px(0))
	sc.kids[0].W(Pct(100)).MinW(Px(float32(len(tabs))*(tabMinW+tabGap)-tabGap)).Justify(Center).Padding(4, 0)
	all := Select(t, id+".all", opts, active).MinW(Px(0)).Padding(0).Bg(Transparent).Border(0, Transparent).
		W(Px(28)).H(Px(26)).Justify(Center).
		Hover(func(s *Style) { s.Background = t.Hover })
	all.kids = []*El{Icon(IconChevronDown, 14).Fg(t.TextDim)}
	all.selectAs = id
	strip := Row(sc, all, IconButton(t, id+".new", IconPlus)).Gap(2).Align(Center).MinW(Px(0))
	strip.role, strip.optValue, strip.optOf = roleTabs, active, id
	return strip.widget("tab-strip")
}

// TabLook styles e as a tab is: the active one raised (the surface, a
// border, a shadow), the others plain until hovered. For an app's own
// tab-like items (cards in a sidebar) to look like TabStrip's.
func TabLook(t *Theme, e *El, active bool) *El {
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
	TabLook(t, e, active)
	if tb.Icon != nil {
		e.Kids(Icon(tb.Icon, 14).Fg(fg))
	}
	e.Kids(Text(tb.Title).Fg(fg).Ellipsis().Grow(1).Shrink(1).MinW(Px(0)))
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
// they're laid out with it.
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
		return true
	})
}

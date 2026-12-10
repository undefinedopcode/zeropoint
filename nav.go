package zeropoint

import (
	"slices"
	"strings"
)

// Navigation: an app's places (its tabs, mailboxes, documents) described
// once as a Nav, and drawn by the pieces that show them: a Sidebar, a row
// of NavTabs, or a Shell that switches between them. The app keeps the
// state (which items, which is selected, their order); the pieces send
// events, which Nav.Event reads.

// NavItem is one of a Nav's items.
type NavItem struct {
	ID       string
	Label    string
	Icon     *IconImage
	Badge    string // a count or short text, in a pill; "" none
	Dot      Color  // a status dot; zero alpha none
	Section  string // the NavSection it's under; "" none
	Closable bool   // a close button (and middle click closes it)
	Tooltip  string
	// Row and Tab draw the item in a Sidebar and in NavTabs, in place of
	// the default rows and tabs: the app's own (a card with a preview,
	// say). They're keyed with the item's ID (for reordering); the app
	// gives them IDs and handles their clicks itself.
	Row, Tab *El
}

// NavSection is a heading items can go under, folded or not. Items whose
// Section has no NavSection go without a heading.
type NavSection struct {
	Key       string
	Label     string
	Collapsed bool // its items are hidden
	// Header draws the heading in place of the default (a ListHeader):
	// the app's own, whose clicks it handles.
	Header *El
}

// Nav is an app's navigation: its items in order, the sections they go
// under, and the one selected.
type Nav struct {
	ID          string // the events' ID, and the prefix of its elements'
	Items       []NavItem
	Sections    []NavSection
	Selected    string // the selected item's ID
	Reorderable bool   // items can be dragged to reorder them (within their section)
}

// NavEventKind is what a NavEvent reports.
type NavEventKind int

const (
	NavSelect        NavEventKind = iota // Item was chosen
	NavClose                             // Item's close button, or a middle click
	NavMove                              // Item was dragged to a new place: Order is the new order
	NavToggleSection                     // Section's heading was clicked: Collapsed is its new state
)

// NavEvent is a Nav's event, as Nav.Event reads it.
type NavEvent struct {
	Kind      NavEventKind
	Item      string
	Section   string
	Collapsed bool
	// Order is every item's ID in the new order, for NavMove.
	Order []string
}

// Event reads ev as one of n's: a default row or tab chosen or closed, an
// item dragged to a new place, or a default heading clicked. Clicks on
// the app's own rows, tabs and headings are the app's.
func (n Nav) Event(ev Event) (NavEvent, bool) {
	switch e := ev.(type) {
	case Selected:
		if e.ID == n.ID && n.has(e.Value) {
			return NavEvent{Kind: NavSelect, Item: e.Value}, true
		}
	case Closed:
		if e.ID == n.ID && n.has(e.Value) {
			return NavEvent{Kind: NavClose, Item: e.Value}, true
		}
	case Toggled:
		if key, ok := strings.CutPrefix(e.ID, n.ID+".section."); ok {
			return NavEvent{Kind: NavToggleSection, Section: key, Collapsed: !e.On}, true
		}
	case Reordered:
		var section string
		switch {
		case e.ID == n.ID+".items", e.ID == n.ID+".tabs":
		case strings.HasPrefix(e.ID, n.ID+".items."):
			section = strings.TrimPrefix(e.ID, n.ID+".items.")
		default:
			return NavEvent{}, false
		}
		order, ok := n.moved(e.ID == n.ID+".tabs", section, e.From, e.To)
		if !ok {
			return NavEvent{}, false
		}
		return NavEvent{Kind: NavMove, Item: e.Key, Section: section, Order: order}, true
	}
	return NavEvent{}, false
}

func (n Nav) has(id string) bool {
	return slices.ContainsFunc(n.Items, func(it NavItem) bool { return it.ID == id })
}

// moved is every item's ID with one moved from from to to among those of
// a container: all of them (tabs), or a section's (in the sidebar).
func (n Nav) moved(all bool, section string, from, to int) ([]string, bool) {
	var ids, slot []string
	for _, it := range n.Items {
		ids = append(ids, it.ID)
		if all || n.sectionOf(it) == section {
			slot = append(slot, it.ID)
		}
	}
	if from < 0 || from >= len(slot) || to < 0 || to >= len(slot) {
		return nil, false
	}
	id := slot[from]
	slot = slices.Delete(slot, from, from+1)
	slot = slices.Insert(slot, to, id)
	next := 0
	for i, it := range n.Items {
		if all || n.sectionOf(it) == section {
			ids[i] = slot[next]
			next++
		}
	}
	return ids, true
}

// sectionOf is the section an item is shown under: its own, if the Nav
// has it; else none.
func (n Nav) sectionOf(it NavItem) string {
	if it.Section != "" && slices.ContainsFunc(n.Sections, func(s NavSection) bool { return s.Key == it.Section }) {
		return it.Section
	}
	return ""
}

// ---------------------------------------------------------- the sidebar --

// SidebarOpts are a Sidebar's parts besides its items.
type SidebarOpts struct {
	Header *El // above the items (a title, a switcher)
	Footer *El // pinned below them (a New button)
	Gap    float32
	// Padding is around the items (default 8).
	Padding float32
}

// Sidebar is n's items as a column of rows, those without a section
// first, then each section's under its heading, scrolling, with o's header and footer. Choosing a row sends
// NavSelect, its close button NavClose; with n.Reorderable, rows drag to
// reorder (NavMove); a heading folds its section (NavToggleSection). It
// fills its parent's width: a Shell gives it the sidebar's.
func Sidebar(t *Theme, n Nav, o SidebarOpts) *El {
	pad := o.Padding
	if pad == 0 {
		pad = 8
	}
	gap := o.Gap
	if gap == 0 {
		gap = 2
	}
	var body []*El
	// Items without a section first, then each section's (in the Nav's
	// order of sections), each in the items' order.
	group := func(key string) []*El {
		var rows []*El
		for _, it := range n.Items {
			if n.sectionOf(it) != key {
				continue
			}
			row := it.Row
			if row == nil {
				row = navRow(t, n.ID, it, it.ID == n.Selected)
			}
			rows = append(rows, row.Key(it.ID))
		}
		return rows
	}
	container := func(id string, rows []*El) *El {
		c := Col(rows...).ID(id).Gap(gap)
		if n.Reorderable {
			c.Reorderable()
		}
		return c
	}
	if rows := group(""); len(rows) > 0 {
		body = append(body, container(n.ID+".items", rows))
	}
	for _, sec := range n.Sections {
		rows := group(sec.Key)
		if len(rows) == 0 {
			continue
		}
		h := sec.Header
		if h == nil {
			h = ListHeader(t, n.ID+".section."+sec.Key, sec.Label, len(rows), !sec.Collapsed)
		}
		body = append(body, h)
		if !sec.Collapsed {
			body = append(body, container(n.ID+".items."+sec.Key, rows))
		}
	}
	col := Col()
	if o.Header != nil {
		col.Kids(Col(o.Header).Padding(pad, pad, 4, pad).Shrink(0))
	}
	col.Kids(Scroll(Col(body...).Gap(gap).Padding(4, pad, pad, pad)).Grow(1).MinH(Px(0)))
	if o.Footer != nil {
		col.Kids(Col(o.Footer).Padding(0, pad, pad, pad).Shrink(0))
	}
	return col.Grow(1).MinH(Px(0)).widget("sidebar")
}

// navRow is an item's default row: its icon, label, badge and dot, and a
// close button.
func navRow(t *Theme, nav string, it NavItem, selected bool) *El {
	fg := t.TextDim
	e := Row().ID(it.ID).Gap(8).Align(Center).H(Px(30)).Padding(0, 4, 0, 10).Radius(t.ControlRadius).
		Cursor(CursorPointer).Transition(t.Transition)
	mac := t.spec().mac
	switch {
	case mac: // macOS: words at full strength, icons in the accent, a grey selection, no hover
		fg = t.Text
		e.H(Px(28)).Gap(7).Radius(6).Cursor(CursorDefault)
		if m := macM(t); m.flatFace { // Tahoe's: 24px, a fainter pill, the words in the accent
			e.H(Px(24)).Radius(7)
			if selected {
				e.Bg(t.Text.WithAlpha(map[bool]float32{true: 0.06, false: 0.08}[t.IsLight()]))
			}
		} else if selected {
			e.Bg(macMid(t))
		}
	case selected && t.spec().halo: // tinted, the words in the accent
		fg = haloOnTint(t)
		e.Bg(haloTint(t))
	case selected:
		fg = t.Text
		e.Bg(t.Accent.WithAlpha(0.22))
	default:
		e.Hover(func(s *Style) { s.Background = t.Hover })
	}
	if it.Icon != nil && mac {
		e.Kids(Icon(it.Icon, 17).Fg(t.Accent).Shrink(0).WindowInactive(func(s *Style) { s.Foreground = t.TextDim }))
	} else if it.Icon != nil {
		e.Kids(Icon(it.Icon, 15).Fg(fg).Shrink(0))
	}
	label := Text(it.Label).Fg(fg).Ellipsis().Grow(1).Shrink(1).MinW(Px(0))
	if selected && t.spec().halo {
		label.Bold()
	} else if selected && mac && macM(t).flatFace {
		label.Fg(t.Accent).WindowInactive(func(s *Style) { s.Foreground = t.Text })
	} else if selected {
		label.Fg(t.Text)
	}
	e.Kids(label)
	if it.Dot.A > 0 {
		e.Kids(Dot(it.Dot, 7))
	}
	if it.Badge != "" {
		e.Kids(Text(it.Badge).Size(t.FontSize-2).Fg(t.TextDim).Padding(0, 6).Radius(8).Bg(t.Border.WithAlpha(0.6)).Shrink(0))
	}
	if it.Closable {
		e.Kids(navClose(t, nav, it.ID, selected))
	} else if mac {
		e.Padding(0, 8, 0, 8)
	} else {
		e.Padding(0, 10, 0, 10)
	}
	if it.Tooltip != "" {
		e.Tooltip(it.Tooltip)
	}
	e.role, e.optOf, e.optValue = roleTab, nav, it.ID
	return e.widget("nav-row")
}

func navClose(t *Theme, nav, id string, selected bool) *El {
	x := Row(Icon(IconClose, 12)).ID(id + "\x00close").W(Px(20)).H(Px(20)).Shrink(0).Radius(5).
		Justify(Center).Align(Center).Fg(t.TextDim).Cursor(CursorPointer).Transition(t.Transition).
		Hover(func(s *Style) { s.Background, s.Foreground, s.Opacity = t.Hover, t.Text, 1 }).
		widget("tab-close")
	if !selected {
		x.Opacity(0.45)
	}
	x.role, x.optOf, x.optValue = roleTabClose, nav, id
	return x
}

// ---------------------------------------------------------------- tabs --

// NavTabsOpts are what goes beside NavTabs' tabs.
type NavTabsOpts struct {
	Leading, Trailing *El   // before and after the tabs (a switcher; New, a list of all)
	Bg                Color // what's behind the tabs, for the fade at a scrolled edge
}

// NavTab is the tab NavTabs draws for it (in the Nav with ID navID),
// TabStrip's: for an app to take as NavItem.Tab with something of its own
// added (a context menu, an effect). Clicking it sends Selected{ID:
// navID, Value: it.ID}; closing it, Closed. Its Dot shows in its colour,
// selected or not.
func NavTab(t *Theme, navID string, it NavItem, selected bool) *El {
	tab := tabEl(t, navID, Tab{Key: it.ID, Title: it.Label, Icon: it.Icon, Dot: it.Dot}, selected)
	if !it.Closable && t.tabStyle() == TabsCapsules { // (its place kept, for the title's centre)
		for _, k := range tab.kids {
			if k.role == roleTabClose {
				k.kids, k.role, k.hover, k.groupHover = nil, 0, nil, nil
			}
		}
	} else if !it.Closable {
		tab.kids = slices.DeleteFunc(tab.kids, func(k *El) bool { return k.role == roleTabClose })
		tab.Padding(0, 10, 0, 10)
	}
	if it.Tooltip != "" {
		tab.Tooltip(it.Tooltip)
	}
	return tab
}

// NavTabs is n's items as a row of tabs (sections ignored), scrolling
// sideways when they don't fit, with o's leading and trailing content.
// Choosing a tab sends NavSelect, its close button or a middle click
// NavClose; with n.Reorderable, tabs drag to reorder (NavMove).
func NavTabs(t *Theme, n Nav, o NavTabsOpts) *El {
	row := Row().ID(n.ID + ".tabs").Gap(tabGap).Align(Center)
	if n.Reorderable {
		row.Reorderable()
	}
	for _, it := range n.Items {
		tab := it.Tab
		if tab == nil {
			tab = NavTab(t, n.ID, it, it.ID == n.Selected)
		}
		row.Kids(tab.Key(it.ID))
	}
	bg := o.Bg
	if bg.A == 0 {
		bg = t.Titlebar
	}
	sc := Scroll(row.Padding(4, 0)).ScrollAxes(true, false).EdgeFade(28, bg).Grow(1).Basis(Px(0)).MinW(Px(0))
	tabTrack(t, sc, row)
	strip := Row().Gap(6).Align(Center).MinW(Px(0))
	if o.Leading != nil {
		strip.Kids(o.Leading.Shrink(0))
	}
	strip.Kids(sc)
	if o.Trailing != nil {
		strip.Kids(o.Trailing.Shrink(0))
	}
	strip.role, strip.optValue, strip.optOf = roleTabs, n.Selected, n.ID
	return strip.widget("nav-tabs")
}

// ------------------------------------------------------------ the rest --

// SidebarToggle is the button that shows and hides a sidebar: its ID is
// id + ".toggle", as SidebarState.Event reads it (as it does a
// ShortcutPressed with that ID: SidebarShortcut). open draws it checked.
func SidebarToggle(t *Theme, id string, open bool) *El {
	b := IconButton(t, id+".toggle", IconSidebar).Tooltip("Show or hide the sidebar (Ctrl+\\)")
	if open && !t.spec().tahoe { // (Tahoe's is a plain icon in the sidebar, glass in the toolbar)
		b.Bg(t.Pressed).Fg(t.Text)
	}
	return b
}

// SidebarShortcut is Ctrl+\, the usual chord for the sidebar, as a
// Shortcut for the SidebarState with this ID.
func SidebarShortcut(id string) Shortcut {
	return Shortcut{ID: id + ".toggle", Key: Key('\\'), Mods: ModCtrl}
}

// ContentToolbar is a toolbar for the top of a window's content (or the
// whole window): a row as tall as the title bar whose empty space moves
// the window.
func ContentToolbar(t *Theme, kids ...*El) *El {
	e := Row(kids...).H(Px(t.ToolbarHeight())).Padding(0, 6, 0, 6).Gap(4).Align(Center).Shrink(0).
		DragsWindow().widget("content-toolbar")
	if t.spec().tahoe {
		e.Padding(0, 8).Gap(8)
		tahoeToolbarItems(t, e)
	}
	return e
}

// tahoeToolbarItems puts toolbar's items on glass, as macOS 26 has them
// (AppKit's measures, 26.7): every item 36 tall and 8 apart; icon buttons
// side by side share a capsule (a ToolbarSpace parts them), one alone a
// 37 by 36 capsule; a push button a capsule (a ToolbarGroup is one
// already). It looks inside plain rows and columns (an app's own row of
// items), not inside other widgets.
func tahoeToolbarItems(t *Theme, toolbar *El) {
	has := func(e *El, c string) bool { return slices.Contains(e.classes, c) }
	button := func(e *El) bool { return e != nil && has(e, "icon-button") && e.style.Background != macGlass(t) }
	// Icon buttons side by side: two or more share a platter, which gives
	// way as they would (Collapse: it leaves out its own, and goes when
	// they all have).
	var kids []*El
	for i := 0; i < len(toolbar.kids); i++ {
		j := i
		for j < len(toolbar.kids) && button(toolbar.kids[j]) {
			j++
		}
		if j-i < 2 {
			kids = append(kids, toolbar.kids[i])
			continue
		}
		p := tahoePlatter(t).Shrink(1).Clip().widget("toolbar-platter")
		keep, last := 0, 0 // the buttons that never go; the last to go's order
		for _, b := range toolbar.kids[i:j] {
			p.Kids(platterButton(t, b))
			if o := b.style.Collapse; o == 0 {
				keep++
			} else {
				last = max(last, o)
			}
		}
		// It's as small as the buttons that stay (one, if they may all
		// go): then, if they may, it goes too.
		p.MinW(Px(36 * float32(max(keep, 1))))
		if keep == 0 {
			p.Collapse(last)
		}
		kids = append(kids, p)
		i = j - 1
	}
	toolbar.kids = kids
	for _, k := range kids {
		if k != nil && (has(k, "icon-button") || has(k, "toolbar-group") || has(k, "toolbar-platter") || has(k, "button")) {
			toolbar.style.Gap = max(toolbar.style.Gap, 8) // (glass items are 8 apart)
			break
		}
	}
	for _, k := range toolbar.kids {
		switch {
		case k == nil || k.style.Background == macGlass(t) || has(k, "toolbar-group"): // done already
		case has(k, "icon-button"):
			glassItem(t, k).W(Px(37)).H(Px(36)).Radius(18)
		case has(k, "button") && !has(k, "primary"):
			glassItem(t, k).H(Px(36)).MinH(Px(36)).Radius(18).Padding(0, 9) // ("Export": 56 wide)
		case len(k.classes) == 0 || has(k, "overflow-toolbar"):
			tahoeToolbarItems(t, k)
		}
	}
}

// glassItem makes e a toolbar item on glass: no hover (macOS's toolbar
// items have none), darker pressed.
func glassItem(t *Theme, e *El) *El {
	e.hover, e.baseHover = nil, 0
	e.active, e.baseActive = nil, 0
	return glassFg(t, e).Bg(macGlass(t)).BackdropBlur(8).Border(0.5, macSeparator(t)).Cursor(CursorDefault).
		Shadow(Shadow{Y: 2, Blur: 8, Color: black.WithAlpha(0.08)}).
		Active(func(s *Style) { s.Background = macGlass(t).Mix(t.Text, 0.12) })
}

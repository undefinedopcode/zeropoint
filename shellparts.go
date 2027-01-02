package zeropoint

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The Shell's smaller pieces: a rail (the sidebar as icons), a toolbar
// whose items move into a menu as it narrows, a list beside its detail
// (one then the other on a narrow window), an info bar and an empty
// state.

// ---------------------------------------------------------------- rail --

// RailW is a Rail's width.
const RailW = 56

// RailOpts are a Rail's parts besides its items.
type RailOpts struct {
	Header, Footer *El
}

// Rail is n's items as a column of icons (an item without one shows its
// label's initial), with their badges and dots, and their labels as
// tooltips; a rule between sections. Choosing one sends NavSelect, as a
// Sidebar's rows do. A Shell shows it for the sidebar between
// SidebarState's breakpoints (see RailBreakpoint).
func Rail(t *Theme, n Nav, o RailOpts) *El {
	// As a Sidebar orders them: those without a section, then each
	// section's (folded or not: a rail has no headings), a rule between.
	var body []*El
	keys := []string{""}
	for _, sec := range n.Sections {
		keys = append(keys, sec.Key)
	}
	for _, key := range keys {
		var group []*El
		for _, it := range n.Items {
			if n.sectionOf(it) == key {
				group = append(group, railItem(t, n.ID, it, it.ID == n.Selected))
			}
		}
		if len(group) == 0 {
			continue
		}
		if len(body) > 0 {
			body = append(body, Col().H(Px(1)).W(Px(24)).Bg(t.Border).Margin(4, 0).Self(Center))
		}
		body = append(body, group...)
	}
	col := Col().W(Px(RailW)).Grow(1).MinH(Px(0)).Align(Center)
	if o.Header != nil {
		col.Kids(Col(o.Header).Padding(8, 0, 4, 0).Align(Center).Shrink(0))
	}
	col.Kids(Scroll(Col(body...).Gap(4).Padding(4, 0, 8, 0).Align(Center)).Grow(1).MinH(Px(0)))
	if o.Footer != nil {
		col.Kids(Col(o.Footer).Padding(0, 0, 8, 0).Align(Center).Shrink(0))
	}
	return col.widget("rail")
}

// railItem is an item in a Rail: its icon or initial, its badge or dot in
// the corner.
func railItem(t *Theme, nav string, it NavItem, selected bool) *El {
	fg := t.TextDim
	if selected {
		fg = t.Text
		if t.spec().halo {
			fg = haloOnTint(t)
		}
	}
	var glyph *El
	if it.Icon != nil {
		glyph = Icon(it.Icon, 18).Fg(fg)
	} else {
		glyph = Text(initial(it.Label)).Bold().Fg(fg)
	}
	face := Row(glyph).W(Px(40)).H(Px(36)).Justify(Center).Align(Center)
	var mark *El
	switch {
	case it.Badge != "":
		mark = Text(it.Badge).Size(t.FontSize-3).Bold().Fg(Hex("#ffffff")).Padding(0, 4).Radius(7).Bg(t.Accent).MinW(Px(14))
	case it.Dot.A > 0:
		mark = Dot(it.Dot, 8)
	}
	layers := []*El{face}
	if mark != nil {
		layers = append(layers, Row(mark).Justify(End).Align(Start).Padding(2, 2, 0, 0))
	}
	tip := it.Label
	if it.Tooltip != "" {
		tip += "\n" + it.Tooltip
	}
	// (The stack is inside: the item's role is a tab's, not a stack's.)
	e := Row(Stack(layers...).Grow(1)).ID(it.ID).W(Px(40)).H(Px(36)).Radius(t.ControlRadius).Cursor(CursorPointer).
		Transition(t.Transition).Tooltip(tip)
	switch {
	case selected && t.spec().halo:
		haloSelect(t, e)
	case selected:
		e.Bg(t.Accent.WithAlpha(0.22))
	default:
		e.Hover(func(s *Style) { s.Background = t.Hover })
	}
	e.role, e.optOf, e.optValue = roleTab, nav, it.ID
	return e.widget("rail-item")
}

// initial is a label's first letter or digit (past a user@ or any
// punctuation), upper-cased.
func initial(label string) string {
	if _, after, ok := strings.Cut(label, "@"); ok && after != "" {
		label = after
	}
	for _, r := range label {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	if r, _ := utf8.DecodeRuneInString(label); r != utf8.RuneError {
		return string(r)
	}
	return "•"
}

// ------------------------------------------------------ toolbar overflow --

// ToolbarItem is one of an OverflowToolbar's items.
type ToolbarItem struct {
	ID string // what its menu entry sends Click with (its button's own ID)
	El *El    // in the toolbar
	// Label and Shortcut are its menu entry's; no Label, and it isn't in
	// the menu (a separator: it's just gone).
	Label, Shortcut string
	// Priority orders what moves to the menu: the lowest first (and of
	// those, the last first).
	Priority int
}

// ToolbarState is an OverflowToolbar's: its width and its items' (as
// they're laid out), and the menu open or not. The app keeps it and
// passes it events.
type ToolbarState struct {
	ID       string
	MenuOpen bool

	avail  float32
	widths map[string]float32
}

// Event takes the toolbar's sizes and its menu button (and the menu's
// dismissal). A click on one of the menu's entries closes it but isn't
// taken: it's the app's, as the item's own.
func (s *ToolbarState) Event(ev Event) bool {
	switch e := ev.(type) {
	case Sized:
		if e.ID == s.ID {
			s.avail = e.W
			return true
		}
		if key, ok := strings.CutPrefix(e.ID, s.ID+".i."); ok {
			if s.widths == nil {
				s.widths = map[string]float32{}
			}
			s.widths[key] = e.W
			return true
		}
	case Click:
		if e.ID == s.ID+".more" {
			s.MenuOpen = !s.MenuOpen
			return true
		}
		s.MenuOpen = false
	case Dismiss:
		if e.ID == s.ID+".more" {
			s.MenuOpen = false
			return true
		}
	}
	return false
}

const toolbarGap = 2

// shown are the items that fit, by priority: all of them, or as many as
// fit beside the menu button. Items not yet measured count as nothing
// (they're shown, and measured).
func (s *ToolbarState) shown(items []ToolbarItem) []bool {
	keep := make([]bool, len(items))
	for i := range keep {
		keep[i] = true
	}
	if s.avail <= 0 {
		return keep
	}
	w := func(i int) float32 { return s.widths[itemKey(items[i], i)] }
	total := float32(0)
	for i := range items {
		total += w(i) + toolbarGap
	}
	if total <= s.avail+0.5 {
		return keep
	}
	total += 28 + toolbarGap // the menu button
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if items[a].Priority != items[b].Priority {
			return items[a].Priority - items[b].Priority
		}
		return b - a // later first
	})
	for _, i := range order {
		if total <= s.avail+0.5 {
			break
		}
		keep[i] = false
		total -= w(i) + toolbarGap
	}
	return keep
}

func itemKey(it ToolbarItem, i int) string {
	if it.ID != "" {
		return it.ID
	}
	return "#" + string(rune('a'+i%26)) + string(rune('a'+i/26))
}

// OverflowToolbar is a toolbar's items in a row as wide as its place
// (give it Grow; a Shell's Toolbar does): those that don't fit, lowest
// Priority first, move into a menu behind a "more" button at its end.
// The row's and items' sizes come back as Sized events for s.Event.
func OverflowToolbar(t *Theme, s *ToolbarState, items ...ToolbarItem) *El {
	keep := s.shown(items)
	row := Row().ID(s.ID).ReportSize().Gap(toolbarGap).Align(Center).Grow(1).Shrink(1).Basis(Px(0)).MinW(Px(0)).clipShadows()
	var menu []*El
	for i, it := range items {
		if !keep[i] {
			if it.Label != "" {
				menu = append(menu, MenuItem(t, it.ID, it.Label, it.Shortcut))
			}
			continue
		}
		row.Kids(Row(it.El).ID(s.ID + ".i." + itemKey(it, i)).ReportSize().Shrink(0).Align(Center))
	}
	if slices.Contains(keep, false) {
		more := IconButton(t, s.ID+".more", IconMore).Tooltip("More").Shrink(0)
		if len(menu) > 0 {
			more.Popover(s.MenuOpen, Menu(t, menu...)).PopoverSide(SideBelow)
		}
		row.Kids(more)
	}
	return row.widget("overflow-toolbar")
}

// ---------------------------------------------------- master and detail --

// MasterDetailOpts are a MasterDetail's layout and state.
type MasterDetailOpts struct {
	ID string // the back button is ID+".back"
	// Narrow shows one at a time: the list, or (Showing) the detail under
	// a back button and Title.
	Narrow, Showing bool
	Title           string
	ListW           float32 // the list's width, side by side (default 260)
	NoDivider       bool
}

// MasterDetail is a list beside its detail; on a narrow window, the list,
// then the detail with a back button (Click{ID: o.ID+".back"}: the app
// clears what it shows), crossfading between them.
func MasterDetail(t *Theme, o MasterDetailOpts, list, detail *El) *El {
	if o.Narrow {
		body := list
		key := "list"
		if o.Showing && detail != nil {
			key = "detail"
			head := Row(IconButton(t, o.ID+".back", IconChevronLeft).Tooltip("Back")).Gap(6).Align(Center).Shrink(0).Margin(0, 0, 6, 0)
			if o.Title != "" {
				head.Kids(Text(o.Title).Bold().Size(t.FontSize + 1).Ellipsis().Shrink(1).MinW(Px(0)))
			}
			body = Col(head, detail.Grow(1).MinH(Px(0)))
		}
		return Col(body.Key(key).Grow(1).MinH(Px(0)).MinW(Px(0))).Grow(1).MinH(Px(0)).
			Crossfade(150 * time.Millisecond).widget("master-detail")
	}
	w := o.ListW
	if w <= 0 {
		w = 260
	}
	kids := []*El{list.W(Px(w)).Shrink(0)}
	if !o.NoDivider {
		kids = append(kids, Col().W(Px(1)).Self(Stretch).Bg(t.Border.WithAlpha(0.6)).Shrink(0))
	}
	if detail == nil {
		detail = Col()
	}
	kids = append(kids, detail.Grow(1).MinW(Px(0)))
	return Row(kids...).Gap(16).Grow(1).MinH(Px(0)).widget("master-detail")
}

// ------------------------------------------------- info bar, empty state --

// InfoBar is a bar across the top of the content: an icon for its kind,
// its text, the app's buttons (actions) and, with an id, a close button
// (Click{ID: id+".close"}). It slides in and out as it's added and
// removed.
func InfoBar(t *Theme, id string, kind ToastKind, text string, actions ...*El) *El {
	accent, icon := t.Accent, IconInfo
	switch kind {
	case ToastSuccess:
		accent, icon = Hex("#3fb950"), IconCheck
	case ToastWarning:
		accent, icon = Hex("#d29922"), IconWarning
	case ToastError:
		accent, icon = t.Danger, IconWarning
	}
	bar := Row(
		Icon(icon, 16).Fg(accent).Shrink(0),
		Text(text).Grow(1).Shrink(1).MinW(Px(0)),
	).Gap(10).Align(Center).Padding(6, 8, 6, 12).Bg(accent.WithAlpha(0.14)).
		Border(1, accent.WithAlpha(0.35)).Radius(t.ControlRadius).Shrink(0).Key("infobar." + id).
		Transition(180 * time.Millisecond).
		Enter(func(s *Style) { s.Opacity, s.TranslateY = 0, -8 }).
		Exit(func(s *Style) { s.Opacity, s.TranslateY = 0, -8 })
	for _, a := range actions {
		bar.Kids(a.Shrink(0))
	}
	if id != "" {
		bar.Kids(IconButton(t, id+".close", IconClose).Size(12).Tooltip("Dismiss").Shrink(0))
	}
	return bar.widget("info-bar")
}

// EmptyState is what a page shows with nothing in it: a large dimmed
// icon, a title, a line or two of text, and an action (a button), centred
// in the space it's given.
func EmptyState(t *Theme, icon *IconImage, title, text string, action *El) *El {
	c := Col().Align(Center).Gap(8).MaxW(Px(360))
	if icon != nil {
		c.Kids(Icon(icon, 48).Fg(t.TextDim).Opacity(0.6).Margin(0, 0, 6, 0))
	}
	c.Kids(Text(title).Bold().Size(t.FontSize + 3))
	if text != "" {
		c.Kids(Text(text).Fg(t.TextDim))
	}
	if action != nil {
		c.Kids(action.Margin(8, 0, 0, 0))
	}
	return Col(c).Grow(1).Justify(Center).Align(Center).Padding(24).widget("empty-state")
}

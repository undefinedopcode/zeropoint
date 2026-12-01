package zeropoint

import "time"

// Shell is a ready-made window layout from the navigation pieces: a
// sidebar of the app's Nav beside its content, with the window's buttons
// and a toolbar placed for the layout, or (with the sidebar closed, or
// the window narrow) the Nav as tabs along the top or the sidebar as a
// drawer over the content. The app keeps a SidebarState and passes events
// to it; the root it shows needs OwnTitlebar(true), since the Shell draws
// the title bar.

// SidebarState is a sidebar's: open or not, its width, the drawer out on
// a narrow window. The app keeps it (and saves Open and Width as it
// likes); Event updates it.
type SidebarState struct {
	ID    string // its elements' prefix: ID+".toggle", ID+".edge", ...
	Open  bool
	Width float32
	// MinW and MaxW bound the width (default 160 and 480); DefaultW is
	// what a double click on the edge gives (default 240); the edge
	// dragged to narrower than CloseW closes the sidebar (default half
	// MinW).
	MinW, MaxW, DefaultW, CloseW float32
	// Breakpoint is the window width below which the sidebar doesn't sit
	// beside the content (0: never): a Shell shows it as a drawer, or
	// tabs.
	Breakpoint float32
	// Drawer is the drawer out, on a narrow window.
	Drawer bool
	// WinW is the window's width, from its Resize events.
	WinW float32

	dragFrom float32
	dragging bool
}

func (s *SidebarState) limits() (lo, hi, def float32) {
	lo, hi, def = s.MinW, s.MaxW, s.DefaultW
	if lo <= 0 {
		lo = 160
	}
	if hi <= 0 {
		hi = 480
	}
	if def <= 0 {
		def = 240
	}
	return lo, max(lo, hi), min(max(def, lo), max(lo, hi))
}

// W is the sidebar's width, held within its bounds.
func (s *SidebarState) W() float32 {
	lo, hi, def := s.limits()
	if s.Width <= 0 {
		return def
	}
	return min(max(s.Width, lo), hi)
}

// Narrow reports whether the window is narrower than the breakpoint.
func (s *SidebarState) Narrow() bool {
	return s.Breakpoint > 0 && s.WinW > 0 && s.WinW < s.Breakpoint
}

// Toggle shows or hides the sidebar: the drawer, on a narrow window.
func (s *SidebarState) Toggle() {
	if s.Narrow() {
		s.Drawer = !s.Drawer
		return
	}
	s.Open = !s.Open
}

// Event updates s from ev: the toggle (clicked, or its shortcut: see
// SidebarShortcut), the edge dragged (into the window's edge closes the
// sidebar, keeping its width) or double-clicked (the default width), a
// click beside the drawer (closing it), and the window's size (Resize,
// which it notes but doesn't take). It reports whether ev was one of its
// own.
func (s *SidebarState) Event(ev Event) bool {
	switch e := ev.(type) {
	case Resize:
		s.WinW = e.W
		if !s.Narrow() {
			s.Drawer = false
		}
		return false
	case ShortcutPressed:
		if e.ID != s.ID+".toggle" {
			return false
		}
		s.Toggle()
	case Drag:
		if e.ID != s.ID+".edge" {
			return false
		}
		lo, hi, _ := s.limits()
		if e.Phase == DragStart {
			s.dragFrom, s.dragging = s.W(), true
		}
		want := s.dragFrom + e.DX
		s.Width = min(max(want, lo), hi)
		if e.Phase == DragEnd {
			s.dragging = false
			closeW := s.CloseW
			if closeW <= 0 {
				closeW = lo / 2
			}
			if want < closeW {
				s.Open, s.Width = false, s.dragFrom
			}
		}
	case Click:
		switch e.ID {
		case s.ID + ".toggle":
			s.Toggle()
		case s.ID + ".edge":
			if e.Count == 2 {
				_, _, def := s.limits()
				s.Width = def
			}
		case s.ID + ".scrim":
			s.Drawer = false
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// ShellLayout is where a Shell's sidebar and toolbar go.
type ShellLayout int

const (
	// ShellFullHeight: the sidebar runs the window's height, its header
	// holding the window's buttons that lead (macOS's); the content has
	// its own toolbar, with the buttons that trail. Closed into tabs, the
	// tabs are the title bar, the toolbar below them.
	ShellFullHeight ShellLayout = iota
	// ShellInset: the toolbar spans the window's top as its title bar,
	// with every window button; the sidebar, or the tabs, below it.
	ShellInset
)

// ShellOpts are a Shell's parts and layout.
type ShellOpts struct {
	Layout ShellLayout
	State  *SidebarState
	// TabsWhenClosed shows the Nav as tabs while the sidebar is closed
	// (or the window narrow); otherwise a closed sidebar is just gone,
	// and on a narrow window it's a drawer.
	TabsWhenClosed bool
	Title          string // in the toolbar
	Toolbar        *El    // the toolbar's content, after the title
	NoToggle       bool   // the app has its own SidebarToggle (in Toolbar, say)
	// Sidebar is the sidebar's header, footer and spacing.
	Sidebar      SidebarOpts
	TabsLeading  *El // before the tabs
	TabsTrailing *El // after them
	// SidebarTheme draws the sidebar's items and the tabs (default the
	// Shell's), on SidebarBg (default the theme's Titlebar).
	SidebarTheme *Theme
	SidebarBg    Color
	NoDivider    bool // no line between the sidebar and the content
	// Crossfade is the fade between arrangements (sidebar and tabs, one
	// layout and another): default 180ms, negative none.
	Crossfade time.Duration
}

// Shell lays out n, o's parts and content as o says (see ShellLayout).
// Its sidebar opens and closes by changing width (with t's Transition);
// changing between the sidebar and tabs, or layouts, crossfades.
func Shell(t *Theme, n Nav, o ShellOpts, content *El) *El {
	s := o.State
	if s == nil {
		s = &SidebarState{ID: "shell", Open: true}
	}
	st := o.SidebarTheme
	if st == nil {
		st = t
	}
	sbBg := o.SidebarBg
	if sbBg.A == 0 {
		sbBg = t.Titlebar
	}
	narrow := s.Narrow()
	open := s.Open && !narrow
	tabs := o.TabsWhenClosed && !open
	drawer := narrow && !tabs
	content.Grow(1).MinW(Px(0)).MinH(Px(0))

	toggle := func(on bool) *El {
		if o.NoToggle {
			return nil
		}
		return SidebarToggle(t, s.ID, on)
	}
	title := func() *El {
		if o.Title == "" {
			return nil
		}
		// Short of room, the title gives way first (to an ellipsis), then
		// the toolbar is cut off at its end.
		return Text(o.Title).Bold().Ellipsis().Shrink(100).MinW(Px(0)).MaxW(Px(420)).Margin(0, 8, 0, 4)
	}
	// bar is a toolbar row: the leading buttons (if lead), the toggle (if
	// tog), the title and toolbar, the trailing buttons (if trail).
	bar := func(lead, tog, trail bool) *El {
		r := ContentToolbar(t)
		if lead {
			r.Kids(WindowControls(t, Leading))
		}
		if tog {
			r.Kids(toggle(open || s.Drawer))
		}
		r.Kids(title())
		if o.Toolbar != nil {
			// Room short, it's cut off at the end rather than squeezed.
			r.Kids(Row(o.Toolbar.Shrink(0)).Grow(1).Shrink(1).MinW(Px(0)).Clip())
		} else {
			r.Kids(Spacer())
		}
		if trail {
			r.Kids(WindowControls(t, Trailing))
		}
		return r
	}
	items := func() *El {
		return Sidebar(st, n, o.Sidebar)
	}
	// column is the sidebar beside the content: at its width, or none
	// (closed: it's there to animate, but inert).
	column := func(header *El) *El {
		c := Col()
		if header != nil {
			c.Kids(header)
		}
		c.Kids(items())
		w := s.W()
		if !open {
			w = 0
		}
		c.W(Px(w)).Shrink(0).Clip().Bg(sbBg).Inert(!open).Key("sidebar")
		if !s.dragging {
			c.Transition(t.Transition)
		}
		return c
	}
	edge := func() *El {
		e := Row().ID(s.ID+".edge").W(Px(6)).Margin(0, 0, 0, -5).Self(Stretch).Shrink(0).Justify(End).
			Draggable().Cursor(CursorResizeCol).Transition(t.Transition).
			Hover(func(st *Style) { st.Background = t.Border.WithAlpha(0.5) }).
			Tooltip("Drag to size the sidebar; double-click for the default")
		if !o.NoDivider {
			e.Kids(Col().W(Px(1)).Self(Stretch).Bg(t.Border.WithAlpha(0.6)))
		}
		return e
	}
	tabRow := func(lead, tog, trail bool) *El {
		r := Row().H(Px(titleHeight+4)).Padding(0, 6, 0, 6).Gap(4).Align(Center).Shrink(0).Bg(sbBg).DragsWindow()
		if lead {
			r.Kids(WindowControls(t, Leading))
		}
		if tog {
			r.Kids(toggle(false))
		}
		r.Kids(NavTabs(st, n, NavTabsOpts{Leading: o.TabsLeading, Trailing: o.TabsTrailing, Bg: sbBg}).Grow(1))
		if trail {
			r.Kids(WindowControls(t, Trailing))
		}
		return r
	}
	// withDrawer lays the drawer over body, when it's out.
	withDrawer := func(body *El) *El {
		if !drawer {
			return body
		}
		panel := Col(items()).W(Px(s.W())).Shrink(0).Bg(sbBg).Shadow(Shadow{X: 4, Blur: 24, Color: t.Shadow})
		scrim := Col().ID(s.ID + ".scrim").Grow(1).Bg(Hex("#000000").WithAlpha(0.25))
		layer := Row(panel, scrim).Grow(1).Hidden(!s.Drawer)
		return Stack(body, layer).Grow(1).MinH(Px(0))
	}

	var body *El
	key := ""
	switch {
	case o.Layout == ShellFullHeight && tabs:
		key = "full-tabs"
		rows := []*El{tabRow(true, true, true)}
		if o.Title != "" || o.Toolbar != nil {
			rows = append(rows, bar(false, false, false))
		}
		body = Col(append(rows, content)...)
	case o.Layout == ShellFullHeight:
		key = "full"
		var header *El
		if open {
			header = Row(WindowControls(t, Leading), Spacer(), toggle(true)).
				H(Px(titleHeight)).Padding(0, 6, 0, 6).Gap(4).Align(Center).Shrink(0).DragsWindow()
		}
		main := Col(bar(!open, !open, true), withDrawer(content)).Grow(1).MinW(Px(0))
		kids := []*El{column(header)}
		if open {
			kids = append(kids, edge())
		}
		body = Row(append(kids, main)...)
	case tabs: // inset
		key = "inset-tabs"
		body = Col(bar(true, true, true).Bg(t.Titlebar), tabRow(false, false, false), content)
	default: // inset
		key = "inset"
		kids := []*El{column(nil)}
		if open {
			kids = append(kids, edge())
		}
		body = Col(bar(true, true, true).Bg(t.Titlebar), withDrawer(Row(append(kids, content)...).Grow(1).MinH(Px(0))))
	}
	d := o.Crossfade
	if d == 0 {
		d = 180 * time.Millisecond
	}
	root := Col(body.Key(key).Grow(1).MinH(Px(0))).Grow(1).MinH(Px(0))
	if d > 0 {
		root.Crossfade(d)
	}
	return root.widget("shell")
}

package zeropoint

import (
	"slices"
	"time"
)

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
	// RailBreakpoint is the window width below which (and above
	// Breakpoint) the open sidebar is a Rail, its items as icons (0:
	// never).
	RailBreakpoint float32
	// Trailing is an inspector's: it's at the window's end, so its edge
	// drags the other way.
	Trailing bool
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

// Rail reports whether the window is narrow enough for the sidebar to be
// a Rail, but not for it to be a drawer.
func (s *SidebarState) Rail() bool {
	return s.RailBreakpoint > 0 && s.WinW > 0 && s.WinW < s.RailBreakpoint && !s.Narrow()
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
		dx := e.DX
		if s.Trailing {
			dx = -dx
		}
		want := s.dragFrom + dx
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
	// Subtitle is under the title, smaller (macOS's: a folder's count of
	// items, a document's state); the Tahoe look shows it.
	Subtitle string
	// Toolbar is the toolbar's content, after the title, filling the room
	// to the window buttons: a Spacer in it puts what follows at the end
	// (settings, notifications). Room short, it's cut off at its end; one
	// that grows (an OverflowToolbar, or the app's own row given Grow, its
	// items shrinking and collapsing) fits the room instead.
	Toolbar       *El
	NoToggle      bool   // the app has its own SidebarToggle (in Toolbar, say)
	ToggleTooltip string // the toggle's, for the app's own shortcut (default Ctrl+\'s)
	// Sidebar is the sidebar's header, footer and spacing.
	Sidebar SidebarOpts
	// SidebarBody is the app's own sidebar (a list or tree of its own, a
	// file browser), filling it in place of the Nav's items (and a Rail's:
	// leave RailBreakpoint unset).
	SidebarBody  *El
	TabsLeading  *El // before the tabs
	TabsTrailing *El // after them
	// SidebarTheme draws the sidebar's items and the tabs (default the
	// Shell's), on SidebarBg (default the theme's Titlebar).
	SidebarTheme *Theme
	SidebarBg    Color
	// SidebarGlass makes the sidebar (or its drawer) glass of this
	// material (El.Glass), tinted by SidebarBg: give that some
	// transparency.
	SidebarGlass Material
	// NoTint keeps a Tahoe Shell's window and sidebar their solid colors.
	// On macOS they're otherwise the system's materials, tinted by the
	// wallpaper behind the window as native windows are (the sidebar
	// only when the app gives no SidebarBg or SidebarGlass); with Reduce
	// Transparency, solid.
	NoTint    bool
	NoDivider bool // no line between the sidebar and the content
	// Wash washes the window's top with the accent, fading down into its
	// color, behind the toolbar, the sidebar and whatever of the content
	// has no background of its own (see Wash). FloatSidebar has the
	// sidebar a panel floating a little inside the window, rather than a
	// column of it. Either goes without the other: an app whose content is
	// terminals or pages may want only the sidebar. They're Halo's; other
	// looks have neither (Tahoe's sidebar always floats).
	Wash, FloatSidebar bool
	// Crossfade is the fade between arrangements (sidebar and tabs, one
	// layout and another): default 180ms, negative none.
	Crossfade time.Duration
	// RailWhenClosed shows the sidebar as a Rail while it's closed
	// (rather than tabs, or nothing); Rail is its header and footer.
	RailWhenClosed bool
	Rail           RailOpts
	// Inspector is a sidebar at the content's end (properties, details),
	// shown as InspectorState says: its toggle goes at the toolbar's end,
	// its edge drags to size it, and on a narrow window it's a drawer.
	// InspectorBg is behind it (default the theme's Surface).
	Inspector      *El
	InspectorState *SidebarState
	InspectorBg    Color
	// Toaster (a Toaster) lies over the content, below the toolbar; and
	// Palette (a Palette) over the whole window.
	Toaster, Palette *El
}

// InspectorToggle is the button that shows and hides an inspector: its ID
// is id + ".toggle", as the inspector's SidebarState.Event reads it.
func InspectorToggle(t *Theme, id string, open bool) *El {
	b := IconButton(t, id+".toggle", IconInspector).Tooltip("Show or hide the inspector")
	if open {
		b.Bg(t.Pressed).Fg(t.Text)
	}
	return b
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
	// tint: the window's material, the wallpaper's tint; sideTint, the
	// sidebar's too (unless the app has its own).
	tint := t.spec().tahoe && wallpaperTint && !o.NoTint
	sideTint := tint && sbBg.A == 0 && o.SidebarGlass == GlassNone
	sbFill := Transparent // where there's no glass: solid
	if sbBg.A == 0 {
		sbBg = t.Titlebar
		if t.spec().tahoe {
			sbBg = macSidebarFill(t)
		}
	}
	if sideTint {
		sbFill, sbBg = sbBg, sbBg.WithAlpha(0)
		o.SidebarGlass = GlassSidebar
	}
	wash, float := o.Wash && t.spec().halo, o.FloatSidebar && t.spec().halo
	sideFill, tabsBg := sbBg, sbBg // the sidebar's as a column, and behind the tabs
	if wash && o.SidebarBg.A == 0 {
		sideFill, tabsBg = sbBg.WithAlpha(0.72), haloWash(t)
	}
	floatFill := sbBg
	if o.SidebarBg.A == 0 {
		floatFill = haloSideFill(t)
	}
	barBg := t.Titlebar // (Tahoe's is the window's: tinted, the window's material shows)
	if tint || wash || float {
		barBg = Transparent
	}
	// windowBg makes e the window's background: tinted, or solid c.
	windowBg := func(e *El, c Color) *El {
		if tint {
			return e.Bg(Transparent).Glass(GlassWindowBackground).GlassFallback(c)
		}
		return e.Bg(c)
	}
	narrow := s.Narrow()
	rail := !narrow && (s.Open && s.Rail() || o.RailWhenClosed && !s.Open)
	open := s.Open && !narrow && !rail // the sidebar, at its width
	tabs := o.TabsWhenClosed && !open && !rail
	drawer := narrow && !tabs
	content.Grow(1).MinW(Px(0)).MinH(Px(0))

	toggle := func(on bool) *El {
		if o.NoToggle {
			return nil
		}
		b := SidebarToggle(t, s.ID, on)
		if o.ToggleTooltip != "" {
			b.Tooltip(o.ToggleTooltip)
		}
		return b
	}
	title := func() *El {
		if o.Title == "" {
			return nil
		}
		// Short of room, the title gives way first (to an ellipsis), then
		// the toolbar is cut off at its end.
		tt := Text(o.Title).Bold().Ellipsis().Shrink(100).MinW(Px(0)).MaxW(Px(420)).Margin(0, 8, 0, 4)
		if !t.spec().tahoe {
			return tt
		}
		// macOS 26's: larger, its subtitle under it.
		tt.Size(t.FontSize + 2).Margin(0)
		c := Col(tt).Shrink(100).MinW(Px(0)).MaxW(Px(420)).Margin(0, 8, 0, 4).Justify(Center)
		if o.Subtitle != "" {
			c.Kids(Text(o.Subtitle).Size(t.FontSize - 2).Fg(t.TextDim).Ellipsis().MinW(Px(0)))
		}
		return c
	}
	// bar is a toolbar row: the leading buttons (if lead), the toggle (if
	// tog), the title and toolbar, the trailing buttons (if trail).
	bar := func(lead, tog, trail bool) *El {
		r := ContentToolbar(t)
		if float {
			r.H(Px(haloFloatBar))
		}
		if lead {
			r.Kids(WindowControls(t, Leading))
		}
		if tog {
			r.Kids(toggle(open || rail || s.Drawer))
		}
		r.Kids(title())
		switch {
		case o.Toolbar != nil && (slices.Contains(o.Toolbar.classes, "overflow-toolbar") || o.Toolbar.style.Grow > 0):
			// It fills the room, and moves what doesn't fit into its menu.
			r.Kids(Row(o.Toolbar).Grow(1).Shrink(1).Basis(Px(0)).MinW(Px(0)))
		case o.Toolbar != nil:
			// Room short, it's cut off at the end rather than squeezed;
			// with room, it fills it, so a Spacer in it puts what follows
			// at the end (before trailing window buttons). (A copy: the
			// app's El is left alone.)
			tb := *o.Toolbar
			tb.style.Shrink, tb.style.Grow = 0, 1
			r.Kids(Row(&tb).Grow(1).Shrink(1).MinW(Px(0)).clipShadows())
		default:
			r.Kids(Spacer())
		}
		if ins := o.InspectorState; ins != nil && o.Inspector != nil && !o.NoToggle {
			r.Kids(InspectorToggle(t, ins.ID, ins.Open && !ins.Narrow() || ins.Drawer))
		}
		if trail {
			r.Kids(WindowControls(t, Trailing))
		}
		if t.spec().tahoe {
			tahoeToolbarItems(t, r)
		}
		return r
	}
	items := func() *El {
		if o.SidebarBody != nil {
			return Col(o.SidebarBody.Grow(1).MinH(Px(0)).MinW(Px(0))).Grow(1).MinH(Px(0))
		}
		return Sidebar(st, n, o.Sidebar)
	}
	// column is the sidebar beside the content: at its width, a rail, or
	// none (closed: it's there to animate, but inert).
	column := func(header *El) *El {
		fill := sbFill
		c := Col()
		if header != nil {
			c.Kids(header)
		}
		w := s.W()
		switch {
		case rail:
			c.Kids(Rail(st, n, o.Rail))
			w = RailW
			if float {
				w += haloFloatGap
			}
		case open:
			c.Kids(items())
		default:
			c.Kids(items())
			w = 0
		}
		c.W(Px(w)).Shrink(0).Clip().Bg(sideFill).Glass(o.SidebarGlass).GlassFallback(fill).Inert(!open && !rail).Key("sidebar")
		if t.spec().tahoe && w > 0 { // macOS 26: a panel floating inside the window, 8px in
			c.Bg(Transparent).Glass(GlassNone).Padding(8, 0, 8, 8)
			panel := Col(c.kids...).Grow(1).MinH(Px(0)).Clip().Bg(sbBg).Glass(o.SidebarGlass).GlassFallback(sbFill).Radius(18).
				Border(0.5, macSeparator(t)).Shadow(Shadow{Y: 4, Blur: 16, Color: black.WithAlpha(0.08)})
			c.kids = []*El{panel}
		}
		if float {
			top := float32(haloFloatGap)
			if o.Layout == ShellInset { // (below the toolbar)
				top = 0
			}
			panel := haloFloat(t, floatFill, c.kids...).Glass(o.SidebarGlass).GlassFallback(fill)
			c.Bg(Transparent).Glass(GlassNone).Clip().Padding(top, 0, haloFloatGap, haloFloatGap)
			c.clipRoom = [2]float32{16, 0} // for its shadow
			if w == 0 {
				c.clipRoom[0] = 0
			}
			c.kids = []*El{panel}
		}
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
		if !o.NoDivider && !t.spec().tahoe && !float { // Tahoe's sidebar floats: no line
			e.Kids(Col().W(Px(1)).Self(Stretch).Bg(t.Border.WithAlpha(0.6)))
		}
		return e
	}
	tabRow := func(lead, tog, trail bool) *El {
		r := Row().H(Px(t.TitleHeight()+4)).Padding(0, 6, 0, 6).Gap(4).Align(Center).Shrink(0).Bg(tabsBg).DragsWindow()
		if lead {
			r.Kids(WindowControls(t, Leading))
		}
		if tog {
			r.Kids(toggle(false))
		}
		r.Kids(NavTabs(st, n, NavTabsOpts{Leading: o.TabsLeading, Trailing: o.TabsTrailing, Bg: tabsBg}).Grow(1))
		if trail {
			r.Kids(WindowControls(t, Trailing))
		}
		return r
	}
	// drawerOver lays a drawer (panel, with a scrim beside it) over body:
	// from the start, or the end.
	drawerOver := func(body, panel *El, id string, end, out bool) *El {
		dx := float32(4)
		if end {
			dx = -4
		}
		panel.Shrink(0).Shadow(Shadow{X: dx, Blur: 24, Color: t.Shadow})
		scrim := Col().ID(id + ".scrim").Grow(1).Bg(Hex("#000000").WithAlpha(0.25))
		layer := Row(panel, scrim).Grow(1).Hidden(!out)
		if end {
			layer = Row(scrim, panel).Grow(1).Hidden(!out)
		}
		return Stack(body, layer).Grow(1).MinH(Px(0)).MinW(Px(0))
	}
	// withDrawer lays the sidebar's drawer over body, when it's out.
	withDrawer := func(body *El) *El {
		if !drawer {
			return body
		}
		return drawerOver(body, Col(items()).W(Px(s.W())).Bg(sbBg).Glass(o.SidebarGlass).GlassFallback(sbFill), s.ID, false, s.Drawer)
	}
	// area is the content with the toaster over it, and the inspector
	// beside it (or its drawer over it).
	area := func() *El {
		body := content
		if o.Toaster != nil {
			body = Stack(content, o.Toaster).Grow(1).MinW(Px(0)).MinH(Px(0))
		}
		ins := o.InspectorState
		if ins == nil || o.Inspector == nil {
			return body
		}
		ibg := o.InspectorBg
		if ibg.A == 0 {
			ibg = t.Surface
			if wash && !ins.Narrow() {
				ibg = ibg.WithAlpha(0.6)
			}
		}
		if ins.Narrow() {
			return drawerOver(body, Col(o.Inspector).W(Px(ins.W())).Bg(ibg), ins.ID, true, ins.Drawer)
		}
		w := ins.W()
		if !ins.Open {
			w = 0
		}
		col := Col(o.Inspector.Grow(1).MinH(Px(0))).W(Px(w)).Shrink(0).Clip().Bg(ibg).Inert(!ins.Open).Key("inspector")
		if !ins.dragging {
			col.Transition(t.Transition)
		}
		kids := []*El{body}
		if ins.Open {
			e := Row().ID(ins.ID+".edge").W(Px(6)).Margin(0, -5, 0, 0).Self(Stretch).Shrink(0).Justify(Start).
				Draggable().Cursor(CursorResizeCol).Transition(t.Transition).
				Hover(func(st *Style) { st.Background = t.Border.WithAlpha(0.5) }).
				Tooltip("Drag to size the inspector; double-click for the default")
			if !o.NoDivider {
				e.Kids(Col().W(Px(1)).Self(Stretch).Bg(t.Border.WithAlpha(0.6)))
			}
			kids = append(kids, e)
		}
		kids = append(kids, col)
		return Row(kids...).Grow(1).MinW(Px(0)).MinH(Px(0))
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
		body = Col(append(rows, area())...)
	case o.Layout == ShellFullHeight:
		key = "full"
		var header *El
		if open {
			// Level with the bar: the title bar's height; in Tahoe's
			// sidebar, floating 8px in, the toolbar's less those 8px
			// above and below.
			h := t.TitleHeight()
			if t.spec().tahoe {
				h = t.ToolbarHeight() - 16
			} else if float {
				h = haloFloatBar - 2*haloFloatGap
			}
			header = Row(WindowControls(t, Leading), Spacer(), toggle(true)).
				H(Px(h)).Padding(0, 6, 0, 6).Gap(4).Align(Center).Shrink(0).DragsWindow()
		}
		main := Col(bar(!open, !open, true), withDrawer(area())).Grow(1).MinW(Px(0))
		kids := []*El{column(header)}
		if open {
			kids = append(kids, edge())
		}
		body = Row(append(kids, main)...)
		if t.spec().tahoe && open { // the content's color behind the floating sidebar and the toolbar
			windowBg(body, t.Surface)
		} else if tint {
			windowBg(body, t.Window)
		}
	case tabs: // inset
		key = "inset-tabs"
		body = Col(bar(true, true, true).Bg(barBg), tabRow(false, false, false), area())
		if tint {
			windowBg(body, t.Window)
		}
	default: // inset
		key = "inset"
		kids := []*El{column(nil)}
		if open {
			kids = append(kids, edge())
		}
		body = Col(bar(true, true, true).Bg(barBg), withDrawer(Row(append(kids, area())...).Grow(1).MinH(Px(0))))
		if tint {
			windowBg(body, t.Window)
		}
	}
	d := o.Crossfade
	if d == 0 {
		d = 180 * time.Millisecond
	}
	root := Col(body.Key(key).Grow(1).MinH(Px(0))).Grow(1).MinH(Px(0))
	if d > 0 {
		root.Crossfade(d)
	}
	if wash {
		root = Wash(t, root).MinH(Px(0))
	}
	if o.Palette != nil {
		root = Stack(root, o.Palette).Grow(1).MinH(Px(0))
	}
	return root.widget("shell")
}

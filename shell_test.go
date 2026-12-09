package zeropoint

import (
	"slices"
	"testing"
)

func testNav(sections bool) Nav {
	n := Nav{ID: "nav", Selected: "b", Reorderable: true, Items: []NavItem{
		{ID: "a", Label: "Inbox", Badge: "3", Section: "mail"},
		{ID: "b", Label: "Drafts", Section: "mail", Closable: true},
		{ID: "c", Label: "Notes", Section: "other"},
		{ID: "d", Label: "Todo", Section: "mail"},
	}}
	if sections {
		n.Sections = []NavSection{{Key: "mail", Label: "Mail"}, {Key: "other", Label: "Other"}}
	}
	return n
}

func TestNavEvents(t *testing.T) {
	n := testNav(true)
	for _, c := range []struct {
		ev   Event
		want NavEvent
		ok   bool
	}{
		{Selected{ID: "nav", Value: "c"}, NavEvent{Kind: NavSelect, Item: "c"}, true},
		{Selected{ID: "nav", Value: "zz"}, NavEvent{}, false},
		{Selected{ID: "other", Value: "c"}, NavEvent{}, false},
		{Closed{ID: "nav", Value: "b"}, NavEvent{Kind: NavClose, Item: "b"}, true},
		{Toggled{ID: "nav.section.mail", On: false}, NavEvent{Kind: NavToggleSection, Section: "mail", Collapsed: true}, true},
		// Within the mail section (a, b, d): d to the front; c keeps its place.
		{Reordered{ID: "nav.items.mail", Key: "d", From: 2, To: 0}, NavEvent{Kind: NavMove, Item: "d", Section: "mail", Order: []string{"d", "a", "c", "b"}}, true},
		// Tabs: all of them.
		{Reordered{ID: "nav.tabs", Key: "a", From: 0, To: 3}, NavEvent{Kind: NavMove, Item: "a", Order: []string{"b", "c", "d", "a"}}, true},
		{Reordered{ID: "nav.items.mail", Key: "d", From: 2, To: 9}, NavEvent{}, false},
	} {
		got, ok := n.Event(c.ev)
		if ok != c.ok || got.Kind != c.want.Kind || got.Item != c.want.Item || got.Section != c.want.Section ||
			got.Collapsed != c.want.Collapsed || !slices.Equal(got.Order, c.want.Order) {
			t.Errorf("%+v: %+v %v, want %+v %v", c.ev, got, ok, c.want, c.ok)
		}
	}
	// Without sections, the sidebar's one container is all of them.
	n = testNav(false)
	if e, ok := n.Event(Reordered{ID: "nav.items", Key: "a", From: 0, To: 1}); !ok || !slices.Equal(e.Order, []string{"b", "a", "c", "d"}) {
		t.Errorf("unsectioned: %+v %v", e, ok)
	}
}

// The sidebar's rows: chosen and closed by click, under headings that
// fold their sections.
func TestSidebarRows(t *testing.T) {
	n := testNav(true)
	h := newHarness(t, Col(Sidebar(&DarkTheme, n, SidebarOpts{})).W(Px(240)).H(Px(500)))
	for _, id := range []string{"nav.section.mail", "nav.section.other", "nav.items.mail", "nav.items.other", "a", "c"} {
		if !h.has(id) {
			t.Fatalf("no %s", id)
		}
	}
	// Mail's items together (c comes between them in the Nav's order).
	if a, d := h.node("a"), h.node("d"); d.abs.Y-a.abs.Y > 3*a.abs.H {
		t.Fatal("a section's items not together")
	}
	h.click(h.node("c"))
	h.click(h.node("b\x00close"))
	h.click(h.node("nav.section.other"))
	var got []NavEvent
	for _, ev := range h.events() {
		if e, ok := n.Event(ev); ok {
			got = append(got, e)
		}
	}
	if len(got) != 3 || got[0].Kind != NavSelect || got[0].Item != "c" || got[1].Kind != NavClose || got[1].Item != "b" ||
		got[2].Kind != NavToggleSection || got[2].Section != "other" || !got[2].Collapsed {
		t.Fatalf("%+v", got)
	}
	n.Sections[1].Collapsed = true
	h.show(Col(Sidebar(&DarkTheme, n, SidebarOpts{})).W(Px(240)).H(Px(500)))
	if h.has("c") || !h.has("nav.section.other") {
		t.Fatal("a folded section's items shown, or its heading gone")
	}
}

func TestSidebarState(t *testing.T) {
	s := &SidebarState{ID: "sb", Open: true, Width: 250, Breakpoint: 600}
	s.Event(Drag{ID: "sb.edge", Phase: DragStart})
	s.Event(Drag{ID: "sb.edge", Phase: DragMove, DX: 40})
	if s.W() != 290 || !s.dragging {
		t.Fatalf("dragged to %v", s.W())
	}
	s.Event(Drag{ID: "sb.edge", Phase: DragEnd, DX: 40})
	// Past the minimum: held to it; into the window's edge: closed, its
	// width kept.
	s.Event(Drag{ID: "sb.edge", Phase: DragStart})
	s.Event(Drag{ID: "sb.edge", Phase: DragMove, DX: -200})
	if s.W() != 160 {
		t.Fatalf("held at %v", s.W())
	}
	s.Event(Drag{ID: "sb.edge", Phase: DragEnd, DX: -250})
	if s.Open || s.W() != 290 {
		t.Fatalf("snap: open %v width %v", s.Open, s.W())
	}
	s.Event(ShortcutPressed{ID: "sb.toggle"})
	s.Event(Click{ID: "sb.edge", Count: 2})
	if !s.Open || s.W() != 240 {
		t.Fatalf("toggle and default: %v %v", s.Open, s.W())
	}
	// Narrow: the toggle works the drawer; widening puts it away.
	if s.Event(Resize{W: 500, H: 400}) {
		t.Fatal("took the Resize")
	}
	s.Event(Click{ID: "sb.toggle"})
	if !s.Drawer || !s.Open {
		t.Fatalf("drawer %v open %v", s.Drawer, s.Open)
	}
	s.Event(Click{ID: "sb.scrim"})
	s.Event(Click{ID: "sb.toggle"})
	s.Event(Resize{W: 900, H: 400})
	if s.Drawer {
		t.Fatal("drawer out on a wide window")
	}
	if s.Event(Click{ID: "other"}) {
		t.Fatal("took another click")
	}
}

// The Shell's arrangements: where the window's buttons, the toggle and
// the Nav go in each.
func TestShellLayouts(t *testing.T) {
	th := &DarkTheme
	n := testNav(false)
	s := &SidebarState{ID: "shell", Open: true, Width: 220}
	o := ShellOpts{State: s, Title: "Mail", Toolbar: Row(Button(th, "compose", "Compose")), TabsWhenClosed: false}
	show := func(h *harness) {
		h.show(Shell(th, n, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	}
	h := newHarness(t, Col())
	right := func(id string) bool { nd := h.node(id); return nd.abs.X > 400*h.w.scale }
	inSidebar := func(id string) bool { nd := h.node(id); return nd.abs.X < (shadowMargin+220)*h.w.scale }

	// Full height, the default layout: the buttons trail, in the content's
	// toolbar; the toggle in the sidebar's header.
	show(h)
	if !right("zeropoint:close") || !inSidebar("shell.toggle") || !inSidebar("b") || !h.has("shell.edge") {
		t.Fatal("full height, open")
	}
	// Leading buttons go in the sidebar's header.
	h.w.SetButtonLayout(ButtonLayout{Leading: []WindowButton{ButtonClose}})
	h.w.sync()
	show(h)
	if !inSidebar("zeropoint:close") || h.node("zeropoint:close").abs.X > h.node("shell.toggle").abs.X {
		t.Fatal("leading buttons not in the sidebar's header")
	}
	// Closed: the sidebar has no width; the buttons and toggle are in the
	// content's toolbar, at its start.
	s.Open = false
	show(h)
	sb := h.w.tree
	sb.walk(func(nd *node) bool {
		if nd.el.key == "sidebar" {
			sb = nd
			return false
		}
		return true
	})
	if sb.el.key != "sidebar" || sb.abs.W > 1 || h.has("shell.edge") {
		t.Fatalf("closed sidebar %v wide", sb.abs.W)
	}
	if cl, tg := h.node("zeropoint:close"), h.node("shell.toggle"); cl.abs.X > tg.abs.X || h.node("content").abs.X > (shadowMargin+40)*h.w.scale {
		t.Fatal("closed: buttons or content misplaced")
	}
	// Closed into tabs: the Nav as tabs in the title bar row; the toolbar
	// below.
	o.TabsWhenClosed = true
	show(h)
	if !h.has("nav.tabs") || h.node("b").abs.Y > h.node("compose").abs.Y || h.has("shell.edge") {
		t.Fatal("tabs: not above the toolbar")
	}
	h.click(h.node("a"))
	if e, ok := n.Event(h.events()[0]); !ok || e.Kind != NavSelect || e.Item != "a" {
		t.Fatalf("tab click: %+v", e)
	}
	// Inset: the toolbar spans the top, with every button; the sidebar
	// below it.
	o.Layout, o.TabsWhenClosed, s.Open = ShellInset, false, true
	h.w.SetButtonLayout(DefaultButtonLayout)
	h.w.sync()
	show(h)
	if !right("zeropoint:close") || h.node("zeropoint:close").abs.Y > h.node("b").abs.Y || !inSidebar("b") {
		t.Fatal("inset")
	}
	// Narrow: a drawer over the content, out with the toggle.
	s.Breakpoint = 900
	s.Event(Resize{W: 800, H: 600})
	show(h)
	if h.has("shell.scrim") && h.node("shell.scrim").abs.W > 0 {
		t.Fatal("drawer out before the toggle")
	}
	s.Event(Click{ID: "shell.toggle"})
	show(h)
	if !h.has("shell.scrim") || h.node("shell.scrim").abs.W == 0 {
		t.Fatal("no drawer")
	}
}

// TestShellSidebarBody: the app's own sidebar fills the sidebar in place
// of the Nav's items, and a toolbar that grows fills the toolbar's room.
func TestShellSidebarBody(t *testing.T) {
	th := &DarkTheme
	s := &SidebarState{ID: "shell", Open: true, Width: 220}
	body := Col(TextInput(th, "filter", ""), Col().ID("list").Grow(1)).ID("files")
	bar := Row(Button(th, "go", "Go"), Spacer(), Button(th, "last", "Last")).ID("bar").Grow(1)
	o := ShellOpts{State: s, Toolbar: bar, SidebarBody: body}
	h := newHarness(t, Col())
	h.show(Shell(th, Nav{ID: "nav"}, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	files, list := h.node("files"), h.node("list")
	if files.abs.X > (shadowMargin+10)*h.w.scale || files.abs.W < 200*h.w.scale || files.abs.W > 230*h.w.scale {
		t.Fatalf("sidebar body at %v, %v wide", files.abs.X, files.abs.W)
	}
	if list.abs.Y+list.abs.H < h.node("content").abs.Y+h.node("content").abs.H-20*h.w.scale {
		t.Fatal("sidebar body doesn't fill the sidebar's height")
	}
	// The growing toolbar reaches the window's buttons.
	if last, cl := h.node("last"), h.node("zeropoint:close"); cl.abs.X-(last.abs.X+last.abs.W) > 120*h.w.scale {
		t.Fatalf("toolbar didn't grow: its end %v, the buttons at %v", last.abs.X+last.abs.W, cl.abs.X)
	}
	// Closed, the body's out of the way.
	s.Open = false
	h.show(Shell(th, Nav{ID: "nav"}, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	if h.node("content").abs.X > (shadowMargin+40)*h.w.scale {
		t.Fatal("closed: content doesn't take the room")
	}
}

// TestShellToolbarSpacer: a toolbar that doesn't grow still fills the bar,
// so a Spacer in it puts what follows by the window buttons; short of
// room, it's cut off, not squeezed.
func TestShellToolbarSpacer(t *testing.T) {
	th := &DarkTheme
	s := &SidebarState{ID: "shell", Open: false, Width: 220}
	bar := Row(IconButton(th, "first", IconPlus), Spacer(), IconButton(th, "inbox", IconMore), IconButton(th, "settings", IconSidebar)).ID("bar")
	o := ShellOpts{State: s, Toolbar: bar, Layout: ShellFullHeight}
	h := newHarness(t, Col())
	h.show(Shell(th, Nav{ID: "nav"}, o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	set, cl := h.node("settings"), h.node("zeropoint:minimize")
	if gap := cl.abs.X - (set.abs.X + set.abs.W); gap < 0 || gap > 20*h.w.scale {
		t.Fatalf("settings ends at %v, the window buttons start at %v", set.abs.X+set.abs.W, cl.abs.X)
	}
	if first := h.node("first"); first.abs.X > set.abs.X-200*h.w.scale {
		t.Fatal("the first button went right too")
	}
	if bar.style.Grow != 0 {
		t.Fatal("the app's toolbar El written to")
	}
	if w := h.node("settings").abs.W; w != 28*h.w.scale {
		t.Fatalf("a button squeezed to %v", w)
	}
}

// In every look, the full-height sidebar's toggle is level with the
// window buttons in the content's toolbar (Tahoe's floating sidebar's
// header too: 8px in, the toolbar's height less those 8px each side).
func TestShellToggleLevel(t *testing.T) {
	for _, look := range Looks {
		th := look.Theme(true)
		s := &SidebarState{ID: "shell", Open: true, Width: 220}
		o := ShellOpts{State: s, Title: "Mail"}
		h := newHarness(t, Col())
		h.show(Shell(&th, testNav(false), o, Col(Text("content")).ID("content")).OwnTitlebar(true))
		mid := func(id string) float32 { nd := h.node(id); return (nd.abs.Y + nd.abs.H/2) / h.w.scale }
		if d := mid("shell.toggle") - mid("zeropoint:close"); d > 1 || d < -1 {
			t.Errorf("%v: the toggle's %.1fpx from level with the buttons", look, d)
		}
	}
}

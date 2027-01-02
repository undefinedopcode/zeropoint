package zeropoint

import (
	"slices"
	"testing"
)

// keyed is the node with key k, or nil.
func keyed(h *harness, k string) *node {
	var found *node
	h.w.tree.walk(func(nd *node) bool {
		if nd.el.key == k {
			found = nd
			return false
		}
		return true
	})
	return found
}

func TestRail(t *testing.T) {
	n := testNav(true)
	n.Items[2].Icon = IconSearch
	h := newHarness(t, Col(Rail(&DarkTheme, n, RailOpts{})).H(Px(400)))
	for _, id := range []string{"a", "b", "c", "d"} {
		if !h.has(id) || h.node(id).abs.W > 40*h.w.scale+1 {
			t.Fatalf("rail item %s", id)
		}
	}
	// Mail's (a, b, d) together, then other's (c).
	if a, d, c := h.node("a"), h.node("d"), h.node("c"); !(a.abs.Y < d.abs.Y && d.abs.Y < c.abs.Y) {
		t.Fatal("rail not grouped by section")
	}
	h.click(h.node("c"))
	if e, ok := n.Event(h.events()[0]); !ok || e.Kind != NavSelect || e.Item != "c" {
		t.Fatalf("rail click: %+v", e)
	}
	for in, want := range map[string]string{"april@quiet-moth:~": "Q", "~/src": "S", "": "•", "42": "4"} {
		if got := initial(in); got != want {
			t.Errorf("initial(%q) = %q, want %q", in, got, want)
		}
	}
}

// Between the breakpoints, the open sidebar is a rail; narrower, a
// drawer; closed with RailWhenClosed, a rail too.
func TestShellRail(t *testing.T) {
	th := &DarkTheme
	n := testNav(false)
	s := &SidebarState{ID: "shell", Open: true, Width: 220, Breakpoint: 600, RailBreakpoint: 900}
	o := ShellOpts{State: s, Title: "Mail"}
	h := newHarness(t, Col())
	show := func() { h.show(Shell(th, n, o, Col(Text("content")).ID("content")).OwnTitlebar(true)) }
	width := func() float32 { return keyed(h, "sidebar").abs.W / h.w.scale }

	s.Event(Resize{W: 1000, H: 600})
	show()
	if width() != 220 || !h.has("shell.edge") {
		t.Fatalf("wide: %v", width())
	}
	s.Event(Resize{W: 800, H: 600})
	if !s.Rail() {
		t.Fatal("not a rail at 800")
	}
	show()
	if width() != RailW || h.has("shell.edge") || !h.has("a") {
		t.Fatalf("rail: %v", width())
	}
	s.Event(Resize{W: 500, H: 600})
	show()
	if width() != 0 || s.Rail() {
		t.Fatalf("narrow: %v", width())
	}
	s.Event(Resize{W: 1000, H: 600})
	s.Open, o.RailWhenClosed = false, true
	show()
	if width() != RailW {
		t.Fatalf("closed, rail: %v", width())
	}
}

// The inspector: at the content's end, toggled from the toolbar, its edge
// dragged leftward to widen it; a drawer on a narrow window.
func TestShellInspector(t *testing.T) {
	th := &DarkTheme
	n := testNav(false)
	s := &SidebarState{ID: "shell", Open: true, Width: 220}
	ins := &SidebarState{ID: "insp", Open: true, Width: 260, MinW: 200, MaxW: 400, Trailing: true, Breakpoint: 700}
	o := ShellOpts{State: s, Title: "Mail", Inspector: Col(Text("props")).ID("props"), InspectorState: ins}
	h := newHarness(t, Col())
	show := func() { h.show(Shell(th, n, o, Col(Text("content")).ID("content")).OwnTitlebar(true)) }
	ins.Event(Resize{W: 1000, H: 600})
	show()
	insp := keyed(h, "inspector")
	if insp == nil || insp.abs.W/h.w.scale != 260 || !h.has("insp.toggle") || !h.has("insp.edge") {
		t.Fatal("inspector")
	}
	if h.node("props").abs.X < h.node("content").abs.X {
		t.Fatal("inspector before the content")
	}
	ins.Event(Drag{ID: "insp.edge", Phase: DragStart})
	ins.Event(Drag{ID: "insp.edge", Phase: DragEnd, DX: -40})
	if ins.W() != 300 {
		t.Fatalf("dragged to %v", ins.W())
	}
	h.click(h.node("insp.toggle"))
	for _, ev := range h.events() {
		ins.Event(ev)
	}
	show()
	if ins.Open || keyed(h, "inspector").abs.W > 0 || h.has("insp.edge") {
		t.Fatal("toggled closed")
	}
	ins.Open = true
	ins.Event(Resize{W: 600, H: 600})
	s.Event(Resize{W: 600, H: 600})
	ins.Event(Click{ID: "insp.toggle"})
	show()
	if !ins.Drawer || !h.has("insp.scrim") || h.node("insp.scrim").abs.W == 0 {
		t.Fatal("no drawer")
	}
	if h.node("props").abs.X < h.node("insp.scrim").abs.X {
		t.Fatal("drawer not at the end")
	}
}

func TestShellOverlays(t *testing.T) {
	th := &DarkTheme
	o := ShellOpts{State: &SidebarState{ID: "shell", Open: true},
		Toaster: Toaster(th, "toasts", []Toast{{Key: "k", Title: "Hello", Progress: NoProgress}}, ToasterSpec{}),
		Palette: Palette(th, "pal", true, PaletteSpec{Items: []PaletteItem{{Key: "x", Label: "Thing"}}, Selected: "x"}),
	}
	h := newHarness(t, Shell(th, testNav(false), o, Col(Text("content")).ID("content")).OwnTitlebar(true))
	if !h.has("toasts/k/close") || !h.has("pal.query") {
		t.Fatal("toaster or palette missing")
	}
	// The toast is over the content, not the sidebar.
	if h.node("toasts/k/close").abs.X < h.node("content").abs.X {
		t.Fatal("toast over the sidebar")
	}
}

// Items move into the menu as the toolbar narrows: the lowest priority
// first, of those the last.
func TestOverflowToolbar(t *testing.T) {
	th := &DarkTheme
	s := &ToolbarState{ID: "tb"}
	items := func() []ToolbarItem {
		return []ToolbarItem{
			{ID: "new", El: Button(th, "new", "New"), Label: "New", Priority: 9},
			{ID: "open", El: Button(th, "open", "Open"), Label: "Open", Priority: 5},
			{ID: "share", El: Button(th, "share", "Share"), Label: "Share", Priority: 1},
			{ID: "print", El: Button(th, "print", "Print"), Label: "Print", Priority: 1},
		}
	}
	h := newHarness(t, Col())
	settle := func(w float32) {
		for range 4 {
			h.show(Row(OverflowToolbar(th, s, items()...)).W(Px(w)))
			for _, ev := range h.events() {
				s.Event(ev)
			}
		}
	}
	in := func(id string) bool { return h.has("tb.i." + id) } // in the toolbar, not its menu
	settle(600)
	if h.has("tb.more") || !in("print") {
		t.Fatal("wide: all shown")
	}
	wide := s.avail
	settle(s.widths["new"] + s.widths["open"] + s.widths["share"] + 40)
	if !h.has("tb.more") || in("print") || !in("share") || !in("new") {
		t.Fatalf("narrower: print should go first (avail %v of %v)", s.avail, wide)
	}
	settle(s.widths["new"] + 36)
	if in("open") || in("share") || !in("new") {
		t.Fatal("narrow: only new")
	}
	h.click(h.node("tb.more"))
	for _, ev := range h.events() {
		s.Event(ev)
	}
	h.show(Row(OverflowToolbar(th, s, items()...)).W(Px(s.avail)))
	if !s.MenuOpen || !h.has("open") || !h.has("print") || in("open") {
		t.Fatal("menu: hidden items not in it")
	}
	h.click(h.node("print"))
	ev := h.events()
	if len(ev) != 1 || ev[0].(Click).ID != "print" {
		t.Fatalf("menu entry: %+v", ev)
	}
	if s.Event(ev[0]) || s.MenuOpen {
		t.Fatal("the entry's click should close the menu, and be the app's")
	}
	// Unit: nothing measured yet, all shown.
	if k := (&ToolbarState{avail: 10}).shown(items()); slices.Contains(k, false) {
		t.Fatal("unmeasured items hidden")
	}
}

func TestMasterDetail(t *testing.T) {
	th := &DarkTheme
	o := MasterDetailOpts{ID: "md", Title: "Inbox"}
	view := func() *El {
		return Col(MasterDetail(th, o, Col(Text("list")).ID("list"), Col(Text("detail")).ID("detail"))).W(Px(700)).H(Px(400))
	}
	h := newHarness(t, view())
	if !h.has("list") || !h.has("detail") || h.has("md.back") || h.node("detail").abs.X <= h.node("list").abs.X {
		t.Fatal("wide: side by side")
	}
	o.Narrow = true
	h.show(view())
	if !h.has("list") || h.has("detail") {
		t.Fatal("narrow: the list")
	}
	o.Showing = true
	h.show(view())
	if h.has("list") || !h.has("detail") || !h.has("md.back") {
		t.Fatal("narrow: the detail, with back")
	}
	h.click(h.node("md.back"))
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "md.back" {
		t.Fatalf("back: %+v", ev)
	}
}

func TestInfoBarAndEmptyState(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(
		InfoBar(th, "upd", ToastWarning, "An update is ready", Button(th, "restart", "Restart")),
		EmptyState(th, IconSearch, "No results", "Try other words.", Button(th, "clear", "Clear Search")),
	).W(Px(600)).H(Px(400)))
	for _, id := range []string{"upd.close", "restart", "clear"} {
		if !h.has(id) {
			t.Fatalf("no %s", id)
		}
	}
	h.click(h.node("upd.close"))
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "upd.close" {
		t.Fatalf("close: %+v", ev)
	}
}

// TestRailBadge: a badge lies over its icon's corner, and doesn't push it.
func TestRailBadge(t *testing.T) {
	h := newHarness(t, Rail(&DarkTheme, Nav{ID: "n", Items: []NavItem{{ID: "a", Label: "A", Icon: IconFolder}, {ID: "b", Label: "B", Icon: IconFolder, Badge: "3"}}}, RailOpts{}))
	glyph := func(id string) float32 { return h.node(id).kids[0].kids[0].kids[0].abs.X }
	if a, b := glyph("a"), glyph("b"); a != b {
		t.Fatalf("icon at %v, with a badge %v", a, b)
	}
}

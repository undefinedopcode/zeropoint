package zeropoint

import (
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

func TestParseButtonLayout(t *testing.T) {
	m, x, c := ButtonMinimize, ButtonMaximize, ButtonClose
	for s, want := range map[string]ButtonLayout{
		"icon:minimize,maximize,close": {Trailing: []WindowButton{m, x, c}}, // Plasma's, mirrored
		"appmenu:close":                {Trailing: []WindowButton{c}},       // GNOME's default
		"close,minimize,maximize:":     {Leading: []WindowButton{c, m, x}},  // macOS-like
		"close:spacer,menu":            {Leading: []WindowButton{c}},
		" : ":                          {},
	} {
		got, ok := ParseButtonLayout(s)
		if !ok || !slices.Equal(got.Leading, want.Leading) || !slices.Equal(got.Trailing, want.Trailing) {
			t.Errorf("%q: %+v, want %+v", s, got, want)
		}
	}
	if _, ok := ParseButtonLayout("close,minimize"); ok {
		t.Error("no colon read as a layout")
	}
}

// The app's own title bar: the window draws none; the buttons go where
// the app puts them (a sidebar's header), on the side the layout says;
// the header's empty space and plain text move the window, its buttons
// still click.
func TestOwnTitlebar(t *testing.T) {
	th := &DarkTheme
	root := func() *El {
		header := Row(
			WindowControls(th, Leading),
			Text("Sidebar").ID("").Grow(1),
			IconButton(th, "toggle", IconPlus),
			WindowControls(th, Trailing),
		).ID("").H(Px(38)).DragsWindow()
		sidebar := Col(header, Col().Grow(1)).W(Px(220)).Key("sidebar")
		return Row(sidebar, Col().ID("body").Grow(1)).OwnTitlebar(true)
	}
	h := newHarness(t, root())
	if h.has("zeropoint:titlebar") {
		t.Fatal("the window drew its title bar")
	}
	// The default layout: the buttons trail, in the header.
	cl := h.node("zeropoint:close")
	if cl == nil || !h.has("zeropoint:minimize") || cl.abs.X > 220*h.w.scale+shadowMargin*h.w.scale {
		t.Fatalf("close %v: not in the sidebar header", cl)
	}
	// macOS's: close, minimize, maximize leading.
	h.w.SetButtonLayout(ButtonLayout{Leading: []WindowButton{ButtonClose, ButtonMinimize, ButtonMaximize}})
	h.w.sync()
	h.show(root())
	cl, mn, tg := h.node("zeropoint:close"), h.node("zeropoint:minimize"), h.node("toggle")
	if cl == nil || mn == nil || !(cl.abs.X < mn.abs.X && mn.abs.X < tg.abs.X) {
		t.Fatalf("leading: close %v minimize %v toggle %v", cl, mn, tg)
	}
	h.click(cl)
	h.click(h.node("zeropoint:maximize"))
	h.click(mn)
	h.click(tg)
	ev := h.events()
	if len(ev) != 2 || h.native.maximized != 1 || h.native.minimized != 1 {
		t.Fatalf("clicks: %+v, maximized %d minimized %d", ev, h.native.maximized, h.native.minimized)
	}
	if _, ok := ev[0].(CloseRequest); !ok {
		t.Fatalf("close gave %+v", ev[0])
	}
	if c, ok := ev[1].(Click); !ok || c.ID != "toggle" {
		t.Fatalf("toggle gave %+v", ev[1])
	}
	// The header's text, and its empty space, move the window.
	sc := h.w.scale
	h.at((tg.abs.X-30)/sc, (tg.abs.Y+tg.abs.H/2)/sc)
	h.press()
	h.release()
	if h.native.moved != 1 {
		t.Fatalf("dragging the header moved the window %d times", h.native.moved)
	}
	// Elsewhere doesn't.
	body := h.node("body")
	h.at((body.abs.X+body.abs.W/2)/sc, (body.abs.Y+body.abs.H/2)/sc)
	h.press()
	h.release()
	if h.native.moved != 1 {
		t.Fatal("the body moved the window")
	}

	// The compositor's frame: no buttons of the app's; the content fills
	// the window (no bar of the app's own over it either).
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationServer, Serial: 2})
	h.show(root())
	if h.has("zeropoint:close") || h.has("zeropoint:titlebar") {
		t.Fatal("buttons or a title bar with the compositor's frame")
	}
}

// The window's own title bar follows the layout too: close before the
// title when it leads.
func TestTitlebarButtonLayout(t *testing.T) {
	h := newHarness(t, Col())
	tb := h.node("zeropoint:titlebar")
	if cl := h.node("zeropoint:close"); cl == nil || cl.abs.X < tb.abs.X+tb.abs.W/2 {
		t.Fatal("close not trailing by default")
	}
	h.w.SetButtonLayout(ButtonLayout{Leading: []WindowButton{ButtonClose}})
	h.w.sync()
	h.show(Col())
	cl := h.node("zeropoint:close")
	if cl == nil || cl.abs.X > tb.abs.X+tb.abs.W/2 || h.has("zeropoint:minimize") {
		t.Fatalf("close-only, leading: close %v", cl)
	}
	// Maximized: the restore icon (the tree is made again for the state).
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated | platform.StateMaximized, Decoration: platform.DecorationClient, Serial: 3})
	h.w.SetButtonLayout(DefaultButtonLayout)
	h.w.sync()
	h.show(Col())
	if mx := h.node("zeropoint:maximize"); mx == nil || mx.el.kids[0].icon != iconWinRestore {
		t.Fatal("no restore icon when maximized")
	}
}

// has reports whether the tree has a node by this ID.
func (h *harness) has(id string) bool {
	found := false
	h.w.tree.walk(func(n *node) bool {
		found = found || n.el.id == id
		return !found
	})
	return found
}

// SetServerDecorations asks the compositor for its frame (or none) while
// the window's open; ServerDecorated follows what it says it's drawing.
func TestSetServerDecorations(t *testing.T) {
	h := newHarness(t, Col())
	if h.w.ServerDecorated() || !h.has("zeropoint:close") {
		t.Fatal("not zeropoint's frame to start")
	}
	h.w.SetServerDecorations(true)
	h.w.sync()
	if len(h.native.deco) != 1 || h.native.deco[0] != platform.DecorationServer {
		t.Fatalf("asked for %v", h.native.deco)
	}
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationServer, Serial: 2})
	h.frame()
	if !h.w.ServerDecorated() || h.has("zeropoint:close") {
		t.Fatal("the compositor's frame: still zeropoint's buttons")
	}
	if bg := h.w.tree.el.style.Background; bg != DarkTheme.Window {
		t.Fatalf("the compositor's frame: window background %v, not painted", bg)
	}
	h.w.SetServerDecorations(false)
	h.w.sync()
	h.w.sync() // asked once
	if len(h.native.deco) != 2 || h.native.deco[1] != platform.DecorationClient {
		t.Fatalf("asked for %v", h.native.deco)
	}
	// A compositor without server decorations keeps saying client.
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationClient, Serial: 3})
	h.frame()
	if h.w.ServerDecorated() || !h.has("zeropoint:close") {
		t.Fatal("back: no zeropoint frame")
	}
}

// Under the system's border and shadow (macOS), zeropoint draws its
// title bar and buttons, but no margin, border, shadow or resize edges.
func TestTitlebarDecoration(t *testing.T) {
	h := newHarness(t, Col())
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationTitlebar, Serial: 2})
	h.frame()
	if h.w.ServerDecorated() || !h.has("zeropoint:close") || !h.has("zeropoint:titlebar") {
		t.Fatal("not zeropoint's title bar")
	}
	if m := h.w.margin(); m != 0 {
		t.Fatalf("margin %d", m)
	}
	var fr *node // the frame: the title bar's parent
	bar := h.node("zeropoint:titlebar")
	h.w.tree.walk(func(n *node) bool {
		for _, k := range n.kids {
			if k == bar {
				fr = n
			}
		}
		return fr == nil
	})
	if fr == nil || fr.el.style.BorderWidth != 0 || len(fr.el.style.Shadows) != 0 {
		t.Fatalf("frame drawn: %+v", fr)
	}
	if h.w.edgeAt(799, 599) != 0 || h.w.edgeAt(1, 1) != 0 {
		t.Fatal("resize edges")
	}
	if _, ch := h.w.contentSize(); ch != 600-h.w.theme.TitleHeight() {
		t.Fatalf("content %v high", ch)
	}
}

// ctlNative is a window with the system's buttons (macOS's traffic
// lights): 52 by 14, put where it's told.
type ctlNative struct {
	*fakeNative
	placed []([3]int)
}

func (c *ctlNative) ControlsSize() (int, int) { return 52, 14 }
func (c *ctlNative) PlaceControls(x, y int, show bool) {
	s := 0
	if show {
		s = 1
	}
	c.placed = append(c.placed, [3]int{x, y, s})
}

// With NativeButtons, zeropoint's title bar leaves room for the system's
// buttons on the leading side, draws none of its own, and puts them in
// the room: zeropoint's title bar's, an app's own WindowControls', or
// nowhere (hidden).
func TestNativeButtons(t *testing.T) {
	h := newHarness(t, Col())
	cn := &ctlNative{fakeNative: h.native}
	h.w.native = cn
	h.w.SetNativeButtons(true)
	h.w.sync()
	if d := h.native.deco; len(d) != 1 || d[0] != platform.DecorationControls {
		t.Fatalf("asked for %v", d)
	}
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationControls, Serial: 2})
	h.frame()
	for _, id := range []string{"zeropoint:close", "zeropoint:minimize", "zeropoint:maximize"} {
		if h.has(id) {
			t.Fatalf("zeropoint drew %s", id)
		}
	}
	if !h.has("zeropoint:titlebar") || h.w.margin() != 0 || h.w.ServerDecorated() {
		t.Fatal("not zeropoint's title bar under the system's border")
	}
	if b := h.w.ButtonLayout(); len(b.Leading) != 3 || len(b.Trailing) != 0 {
		t.Fatalf("layout %+v", b)
	}
	var room *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.winctl != nil && n.el.winctl.side == Leading {
			room = n
		}
		return room == nil
	})
	if room == nil || room.abs.W != 52 || room.abs.H != 14 {
		t.Fatalf("room %+v", room)
	}
	th := h.w.theme.TitleHeight()
	want := [3]int{int(room.abs.X), int((th - 14) / 2), 1}
	if len(cn.placed) == 0 || cn.placed[len(cn.placed)-1] != want {
		t.Fatalf("placed %v, want %v", cn.placed, want)
	}

	// Painted again unchanged: not placed again.
	n := len(cn.placed)
	h.w.treeDirty = true
	h.frame()
	if len(cn.placed) != n {
		t.Fatalf("placed again: %v", cn.placed[n:])
	}

	// An app's own title bar: in its WindowControls, wherever that is.
	h.show(Col(Row(Col().W(Px(100)).Shrink(0), WindowControls(h.w.theme, Leading)).H(Px(40)).Align(Center), Col().Grow(1)).OwnTitlebar(true))
	if got := cn.placed[len(cn.placed)-1]; got != [3]int{100 + 6, 13, 1} {
		t.Fatalf("in the app's title bar: %v", got)
	}
	// None: hidden.
	h.show(Col(Text("no controls")).OwnTitlebar(true))
	if got := cn.placed[len(cn.placed)-1]; got[2] != 0 {
		t.Fatalf("not hidden: %v", got)
	}

	// Back to zeropoint's own buttons.
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationTitlebar, Serial: 3})
	h.show(Col())
	if !h.has("zeropoint:close") {
		t.Fatal("zeropoint's buttons not back")
	}
}

// In the Shell, the system's buttons go in its top row: the sidebar's
// header while it's open, the toolbar when it's closed.
func TestNativeButtonsShell(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col())
	cn := &ctlNative{fakeNative: h.native}
	h.w.native = cn
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationControls, Serial: 2})
	for _, open := range []bool{true, false} {
		o := ShellOpts{State: &SidebarState{ID: "shell", Open: open}, Title: "Title"}
		h.show(Shell(th, testNav(false), o, Col(Text("content")).ID("content")).OwnTitlebar(true))
		if h.has("zeropoint:close") {
			t.Fatal("zeropoint's buttons drawn")
		}
		got := cn.placed[len(cn.placed)-1]
		if got[2] != 1 || got[0] < 0 || got[0] > 20 || got[1] < 0 || float32(got[1]) > th.TitleHeight() {
			t.Fatalf("open %v: placed %v", open, got)
		}
		// The title clear of them.
		var title *node
		h.w.tree.walk(func(n *node) bool {
			if n.el.text == "Title" {
				title = n
			}
			return title == nil
		})
		if !open && (title == nil || title.abs.X < float32(got[0]+52)) {
			t.Fatalf("title at %+v, buttons at %v", title, got)
		}
	}
}

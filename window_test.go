package zeropoint

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// A headless window: real reconcile, style, layout, paint and input
// handling, with a fake display and native window.

type fakeSys struct {
	mods      uint32
	clipboard string
	primary   string
	items     []platform.ClipData
}

func (f *fakeSys) Wake()        {}
func (f *fakeSys) Mods() uint32 { return f.mods }
func (f *fakeSys) SetClipboard(s string, primary bool) {
	if primary {
		f.primary = s
	} else {
		f.clipboard = s
	}
}
func (f *fakeSys) SetClipboardData(items []platform.ClipData) { f.items = items }
func (f *fakeSys) ClipboardTypes() (out []string) {
	for _, it := range f.items {
		out = append(out, it.MIME)
	}
	return out
}
func (f *fakeSys) ClipboardData(mime string) ([]byte, bool) {
	for _, it := range f.items {
		if it.MIME == mime {
			return it.Data, true
		}
	}
	return nil, false
}
func (f *fakeSys) Clipboard(primary bool) (string, bool) {
	if primary {
		return f.primary, f.primary != ""
	}
	return f.clipboard, f.clipboard != ""
}

func (f *fakeNative) SetTextInput(st platform.TextInputState) { f.ime = append(f.ime, st) }

func (f *fakeNative) NewPopup(p platform.PopupPlacement) (platform.Popup, error) {
	if !f.popupsOK {
		return nil, errors.New("no popups")
	}
	fp := &fakePopup{place: p}
	f.popups = append(f.popups, fp)
	return fp, nil
}

type fakePopup struct {
	place     platform.PopupPlacement
	moves     int
	destroyed bool
	cursor    platform.Cursor
}

func (p *fakePopup) Prepare(platform.Frame) error { return nil }
func (p *fakePopup) Present() error               { return nil }
func (p *fakePopup) SetCursor(c platform.Cursor)  { p.cursor = c }
func (p *fakePopup) Reposition(pl platform.PopupPlacement) bool {
	p.place = pl
	p.moves++
	return true
}
func (p *fakePopup) Destroy() { p.destroyed = true }

type fakeNative struct {
	attention int
	ime       []platform.TextInputState
	popupsOK  bool
	popups    []*fakePopup
	cursor    platform.Cursor
	moved     int
	minimized int
	maximized int
	resized   int
	appMenu   bool      // the desktop takes a global menu
	deco      []int     // decoration modes asked for
	menuAt    [2]string // where it was told the menu is
}

func (f *fakeNative) SetTitle(string)             {}
func (f *fakeNative) SetMinSize(int, int)         {}
func (f *fakeNative) StartMove()                  { f.moved++ }
func (f *fakeNative) StartResize(int)             { f.resized++ }
func (f *fakeNative) SetMaximized(bool)           { f.maximized++ }
func (f *fakeNative) Minimize()                   { f.minimized++ }
func (f *fakeNative) RequestAttention()           { f.attention++ }
func (f *fakeNative) ActivateToken(string)        {}
func (f *fakeNative) RequestDecorations(mode int) { f.deco = append(f.deco, mode) }
func (f *fakeNative) SetAppMenu(service, path string) bool {
	f.menuAt = [2]string{service, path}
	return f.appMenu
}
func (f *fakeNative) ShowWindowMenu(int, int)      {}
func (f *fakeNative) SetCursor(c platform.Cursor)  { f.cursor = c }
func (f *fakeNative) Prepare(platform.Frame) error { return nil }
func (f *fakeNative) Present() error               { return nil }
func (f *fakeNative) Destroy()                     {}

var (
	testTextOnce sync.Once
	testText     *text.System
)

type harness struct {
	t      *testing.T
	w      *Window
	sys    *fakeSys
	native *fakeNative
	now    time.Time

	focusMoves []string // the FocusMoved IDs events() set aside
}

func newHarness(t *testing.T, root *El) *harness {
	testTextOnce.Do(func() { testText = text.New(1024, nil) })
	sys := &fakeSys{}
	app := &App{sys: sys, text: testText}
	w := &Window{app: app, theme: &DarkTheme, events: make(chan Event, 256), title: "test", scale: 1}
	nat := &fakeNative{}
	w.native = nat
	h := &harness{t: t, w: w, sys: sys, native: nat, now: time.Now()}
	w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationClient, Serial: 1})
	w.handle(platform.FocusEvent{Focused: true})
	h.show(root)
	h.events() // Resize, Focus
	return h
}

func (h *harness) show(root *El) {
	h.w.content, h.w.treeDirty = root, true
	h.frame()
}

// frame paints, letting all transitions finish.
func (h *harness) frame() {
	h.now = h.now.Add(time.Second)
	h.paint()
	for range 4 {
		if !h.w.styleDirty && !h.w.treeDirty && !h.w.animating && !h.w.dirty {
			break
		}
		h.now = h.now.Add(time.Second)
		h.paint()
	}
}

// paint does what Window.render does, minus the GPU.
func (h *harness) paint() {
	h.w.dirty = false
	h.w.paintFrame(h.now)
	h.w.syncPopups()
	h.w.syncTextInput()
	h.w.syncControls()
	h.w.rehover()
	h.w.flushFocus()
}

func (h *harness) node(id string) *node {
	var found *node
	h.w.tree.walk(func(n *node) bool {
		if n.el.id == id {
			found = n
		}
		return found == nil
	})
	if found == nil {
		h.t.Fatalf("no node %q", id)
	}
	return found
}

// at moves the pointer to the logical surface point (x, y).
func (h *harness) at(x, y float32) {
	h.w.handle(platform.PointerEvent{Kind: platform.PointerMove, X: x, Y: y})
}

// over moves the pointer to the center of a node.
func (h *harness) over(n *node) {
	h.at((n.abs.X+n.abs.W/2)/h.w.scale, (n.abs.Y+n.abs.H/2)/h.w.scale)
}

func (h *harness) press() {
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonLeft})
}
func (h *harness) release() {
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonLeft})
}

func (h *harness) click(n *node) {
	h.over(n)
	h.press()
	h.release()
	h.frame()
}

func (h *harness) key(k Key, text string, mods Mods) {
	h.w.handle(platform.KeyEvent{Keysym: uint32(k), Text: text, Pressed: true, Mods: uint32(appMods(mods))}) // as the keyboard has them
	h.frame()
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.key(Key(r), string(r), 0)
	}
}

// events is what the window sent since the last call, leaving out
// FocusMoved (see focusEvents).
func (h *harness) events() []Event {
	var out []Event
	for {
		select {
		case e := <-h.w.events:
			if f, ok := e.(FocusMoved); ok {
				h.focusMoves = append(h.focusMoves, f.ID)
				continue
			}
			out = append(out, e)
		default:
			return out
		}
	}
}

func TestSplitDrag(t *testing.T) {
	h := newHarness(t, Split(&DarkTheme, "split", false, 0.5,
		Col().ID("left"), Col().ID("right")))
	h.events()
	left, right := h.node("left"), h.node("right")
	if d := left.abs.W - right.abs.W; d < -1 || d > 1 {
		t.Fatalf("panes unequal at 0.5: %v vs %v", left.abs.W, right.abs.W)
	}
	div := h.node("split").kids[1]
	h.over(div)
	if h.native.cursor != platform.CursorResizeCol {
		t.Errorf("divider cursor = %v", h.native.cursor)
	}
	h.press()
	h.at(h.w.ptrX+100, h.w.ptrY)
	h.release()
	h.frame()
	if left.abs.W-right.abs.W < 190 {
		t.Fatalf("drag didn't move the divider: %v vs %v", left.abs.W, right.abs.W)
	}
	var got *SplitChanged
	for _, e := range h.events() {
		if s, ok := e.(SplitChanged); ok {
			got = &s
		}
		if _, ok := e.(Click); ok {
			t.Errorf("a divider drag produced %v", e)
		}
	}
	if got == nil || got.ID != "split" || got.Ratio <= 0.55 {
		t.Fatalf("SplitChanged = %+v", got)
	}
	// Re-showing with the original ratio keeps the dragged one; a new
	// ratio moves it.
	h.show(Split(&DarkTheme, "split", false, 0.5, Col().ID("left"), Col().ID("right")))
	if h.node("left").abs.W-h.node("right").abs.W < 190 {
		t.Fatal("re-show reset the dragged ratio")
	}
	h.show(Split(&DarkTheme, "split", false, 0.25, Col().ID("left"), Col().ID("right")))
	if h.node("left").abs.W >= h.node("right").abs.W {
		t.Fatal("a new ratio was ignored")
	}
}

func TestScroll(t *testing.T) {
	rows := make([]*El, 40)
	for i := range rows {
		rows[i] = Row(Text("row")).H(Px(30)).Shrink(0)
	}
	rows[0].ID("first")
	rows[39].ID("last")
	h := newHarness(t, Col(Col(Scroll(rows...).ID("scroll").Grow(1)).H(Px(300))))
	sc := h.node("scroll")
	first := h.node("first")
	y0 := first.abs.Y
	if sc.contentH < 40*30 || sc.viewH > 301 {
		t.Fatalf("content %v view %v", sc.contentH, sc.viewH)
	}
	h.over(sc)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 5})
	h.frame()
	if first.abs.Y != y0-5 {
		t.Fatalf("after scrolling 5px the first row moved from %v to %v", y0, first.abs.Y)
	}
	for range 100 {
		h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 50})
	}
	h.frame()
	last := h.node("last")
	if bottom := last.abs.Y + last.abs.H; bottom > sc.abs.Y+sc.abs.H+0.5 || bottom < sc.abs.Y+sc.abs.H-0.5 {
		t.Fatalf("scrolled to the end, the last row ends at %v, the view at %v", bottom, sc.abs.Y+sc.abs.H)
	}
	if sc.thumb.H <= 0 || sc.barAlpha.cur < 0.99 {
		t.Fatalf("hovered scrollbar not shown: thumb %+v alpha %v", sc.thumb, sc.barAlpha.cur)
	}
	// Drag the thumb back to the top.
	h.at((sc.thumb.X+sc.thumb.W/2)/h.w.scale, (sc.thumb.Y+sc.thumb.H/2)/h.w.scale)
	h.press()
	h.at(h.w.ptrX, h.w.ptrY-1000)
	h.release()
	h.frame()
	if first.abs.Y != y0 {
		t.Fatalf("thumb drag to the top left the first row at %v, want %v", first.abs.Y, y0)
	}
}

func TestTextInput(t *testing.T) {
	h := newHarness(t, Col(TextInput(&DarkTheme, "name", "").Placeholder("Name")).Padding(20))
	in := h.node("name")
	h.click(in)
	if h.w.focus != in {
		t.Fatal("clicking the input didn't focus it")
	}
	h.typeText("hello")
	h.key(KeyLeft, "", ModCtrl|ModShift)
	h.key('c', "\x03", ModCtrl)
	if h.sys.clipboard != "hello" {
		t.Fatalf("clipboard %q", h.sys.clipboard)
	}
	h.key(KeyEnd, "", 0)
	h.typeText(" ")
	h.key('v', "\x16", ModCtrl)
	h.key(KeyEnter, "\r", 0)
	var changed []string
	var submit *Submit
	for _, e := range h.events() {
		switch e := e.(type) {
		case TextChanged:
			changed = append(changed, e.Text)
		case Submit:
			submit = &e
		case KeyPress:
			t.Errorf("a key the input handled leaked: %+v", e)
		}
	}
	if len(changed) != 7 || changed[6] != "hello hello" {
		t.Fatalf("TextChanged: %q", changed)
	}
	if submit == nil || submit.Text != "hello hello" {
		t.Fatalf("Submit = %+v", submit)
	}
	// Escape isn't the input's: it reaches the app.
	h.key(KeyEscape, "\x1b", 0)
	if ev := h.events(); len(ev) != 1 || ev[0].(KeyPress).Key != KeyEscape {
		t.Fatalf("escape: %+v", ev)
	}
	// The app echoing the text back changes nothing; then clearing it
	// replaces the text.
	h.show(Col(TextInput(&DarkTheme, "name", "hello hello").Placeholder("Name")).Padding(20))
	if s := string(h.node("name").edit.text); s != "hello hello" {
		t.Fatalf("after echo: %q", s)
	}
	h.show(Col(TextInput(&DarkTheme, "name", "").Placeholder("Name")).Padding(20))
	if s := string(h.node("name").edit.text); s != "" {
		t.Fatalf("after reset: %q", s)
	}
}

func TestFocusAndModal(t *testing.T) {
	th := &DarkTheme
	view := func(open bool) *El {
		return Stack(
			Col(Button(th, "a", "A"), Button(th, "b", "B")),
			Modal(th, "backdrop", open, Col(Text("Sure?"), Button(th, "ok", "OK"), Button(th, "cancel", "Cancel"))),
		)
	}
	h := newHarness(t, view(false))
	h.key(KeyTab, "\t", 0)
	if h.w.focus == nil || h.w.focus.el.id != "a" {
		t.Fatalf("tab focused %v", h.w.focus)
	}
	h.key(KeyTab, "\t", 0)
	if h.w.focus.el.id != "b" {
		t.Fatalf("second tab focused %q", h.w.focus.el.id)
	}
	h.key(KeyEnter, "\r", 0)
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "b" {
		t.Fatalf("enter on a focused button: %+v", ev)
	}
	// Clicks reach the base layer through a closed (inert) modal.
	h.click(h.node("a"))
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "a" {
		t.Fatalf("click through closed modal: %+v", ev)
	}

	h.show(view(true))
	if h.w.focus == nil || h.w.focus.el.id != "ok" {
		t.Fatalf("opening the modal focused %v", h.w.focus)
	}
	for range 3 {
		h.key(KeyTab, "\t", 0)
		if id := h.w.focus.el.id; id != "ok" && id != "cancel" {
			t.Fatalf("focus escaped the modal to %q", id)
		}
	}
	// A click on the dialog's padding hits nothing (the dialog blocks
	// clicks); one outside it is a backdrop click.
	dialog := h.node("backdrop").kids[0]
	h.at((dialog.abs.X+5)/h.w.scale, (dialog.abs.Y+dialog.abs.H/2)/h.w.scale)
	h.press()
	h.release()
	h.at(5+shadowMargin, h.w.ptrY)
	h.press()
	h.release()
	var ids []string
	for _, e := range h.events() {
		if c, ok := e.(Click); ok {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) != 1 || ids[0] != "backdrop" {
		t.Fatalf("clicks: %q", ids)
	}
	// Nodes under the modal aren't hit while it's open.
	h.over(h.node("a"))
	h.press()
	h.release()
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "a" {
			t.Fatal("clicked through an open modal")
		}
	}
}

func TestDragEvents(t *testing.T) {
	h := newHarness(t, Col(Col().ID("knob").Draggable().W(Px(50)).H(Px(50))).Padding(40))
	h.events()
	h.over(h.node("knob"))
	h.press()
	h.at(h.w.ptrX+2, h.w.ptrY) // under the threshold
	h.at(h.w.ptrX+20, h.w.ptrY+10)
	h.release()
	var phases []DragPhase
	var last Drag
	for _, e := range h.events() {
		switch e := e.(type) {
		case Drag:
			phases = append(phases, e.Phase)
			last = e
		case Click:
			t.Fatal("a drag also clicked")
		}
	}
	if len(phases) != 3 || phases[0] != DragStart || phases[1] != DragMove || phases[2] != DragEnd {
		t.Fatalf("phases %v", phases)
	}
	if last.DX != 22 || last.DY != 10 {
		t.Fatalf("delta %v,%v", last.DX, last.DY)
	}
}

// A Draggable with a DropdownMenu drags when it's dragged, and opens its
// menu when it's clicked.
func TestDraggableDropdown(t *testing.T) {
	menu := func() *El { return Menu(&DarkTheme, MenuItem(&DarkTheme, "m1", "One", "")) }
	h := newHarness(t, Col(Col().ID("block").Draggable().DropdownMenu(menu).W(Px(80)).H(Px(50))).Padding(40))
	n := h.node("block")
	h.events()
	h.over(n)
	h.press()
	if n.ctxOpen {
		t.Fatal("the press opened the menu")
	}
	h.at(h.w.ptrX, h.w.ptrY+30)
	h.release()
	var drags int
	for _, e := range h.events() {
		if _, ok := e.(Drag); ok {
			drags++
		}
	}
	if drags != 3 || n.ctxOpen {
		t.Fatalf("%d drag events, menu open %v", drags, n.ctxOpen)
	}
	h.over(n)
	h.press()
	h.release()
	if !h.node("block").ctxOpen {
		t.Fatal("a click didn't open the menu")
	}
}

func TestTitlebarContent(t *testing.T) {
	h := newHarness(t, Col().Titlebar(Row(IconButton(&DarkTheme, "tb-add", IconPlus))))
	n := h.node("tb-add")
	if n.abs.Y > (shadowMargin+titleHeight)*h.w.scale {
		t.Fatalf("titlebar button at y=%v, below the title bar", n.abs.Y)
	}
	h.click(n)
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "tb-add" {
		t.Fatalf("%+v", ev)
	}
	// Empty title bar space still moves the window.
	tb := h.node("zeropoint:titlebar")
	h.at((tb.abs.X+tb.abs.W/2)/h.w.scale, (tb.abs.Y+4)/h.w.scale)
	h.press()
	if h.native.moved != 1 {
		t.Fatal("dragging the title bar's empty space didn't move the window")
	}
	h.release()

	// With the compositor's frame, the content goes in a bar at the top,
	// over the app's content.
	h.w.handle(platform.ConfigureEvent{W: 800, H: 600, State: platform.StateActivated, Decoration: platform.DecorationServer, Serial: 2})
	h.show(Col(Col().ID("body").Grow(1)).Titlebar(Row(IconButton(&DarkTheme, "tb-add", IconPlus))))
	n, body := h.node("tb-add"), h.node("body")
	if n == nil || n.abs.Y >= body.abs.Y || body.abs.Y < titleHeight*h.w.scale {
		t.Fatalf("server-side frame: button %v, body %v", n, body.abs)
	}
}

func TestFrameTheme(t *testing.T) {
	h := newHarness(t, Col())
	if c := h.node("zeropoint:titlebar").el.style.Background; c != DarkTheme.Titlebar {
		t.Fatalf("title bar %v, want the window theme's", c)
	}
	ft := DarkTheme
	ft.Titlebar, ft.Window = Hex("#300a24"), Hex("#2c0922")
	h.show(Col().FrameTheme(&ft))
	if c := h.node("zeropoint:titlebar").el.style.Background; c != ft.Titlebar {
		t.Fatalf("title bar %v, want the frame theme's %v", c, ft.Titlebar)
	}
	h.show(Col())
	if c := h.node("zeropoint:titlebar").el.style.Background; c != DarkTheme.Titlebar {
		t.Fatalf("title bar %v after the frame theme went", c)
	}
}

func TestEnterTransition(t *testing.T) {
	h := newHarness(t, Col())
	h.w.content, h.w.treeDirty = Col(Col().ID("box").Opacity(1).Transition(time.Second).Enter(func(s *Style) { s.Opacity = 0 })), true
	h.w.paintFrame(h.now)
	n := h.node("box")
	if n.opacity.cur != 0 {
		t.Fatalf("enter opacity %v", n.opacity.cur)
	}
	h.w.paintFrame(h.now.Add(500 * time.Millisecond))
	if n.opacity.cur <= 0 || n.opacity.cur >= 1 || !h.w.animating {
		t.Fatalf("midway opacity %v animating %v", n.opacity.cur, h.w.animating)
	}
	h.w.paintFrame(h.now.Add(2 * time.Second))
	if n.opacity.cur != 1 {
		t.Fatalf("final opacity %v", n.opacity.cur)
	}
}

func TestStackFitsWindow(t *testing.T) {
	rows := make([]*El, 60)
	for i := range rows {
		rows[i] = Text("row").Shrink(0)
	}
	h := newHarness(t, Stack(
		Col(Row(Scroll(rows...).Grow(1)).Grow(1).Basis(Px(0)), Row(Text("status")).ID("status")),
		Modal(&DarkTheme, "m", false, Text("x")),
	))
	st := h.node("status")
	frame := h.w.tree.kids[0] // inside the shadow margin
	bottom := frame.abs.Y + frame.abs.H
	if st.abs.Y+st.abs.H > bottom+0.5 || st.abs.Y+st.abs.H < bottom-2 {
		t.Fatalf("status bar ends at %v, not at the window's bottom %v", st.abs.Y+st.abs.H, bottom)
	}
}

func TestTextArea(t *testing.T) {
	h := newHarness(t, Col(TextArea(&DarkTheme, "notes", "")).Padding(20))
	in := h.node("notes")
	h.click(in)
	h.typeText("first line")
	h.key(KeyEnter, "\r", 0)
	h.typeText("2nd")
	h.key(KeyEnter, "\r", 0)
	h.typeText("third line")
	ed := in.edit
	if string(ed.text) != "first line\n2nd\nthird line" {
		t.Fatalf("text %q", string(ed.text))
	}
	// Up from the end of "third line" lands at the end of the short line,
	// and up again keeps the original column.
	h.key(KeyUp, "", 0)
	if ed.caret != len("first line\n2nd") {
		t.Fatalf("up: caret %d", ed.caret)
	}
	h.key(KeyUp, "", 0)
	if ed.caret != len("first line") {
		t.Fatalf("up again: caret %d", ed.caret)
	}
	h.key(KeyHome, "", 0)
	h.key(KeyDown, "", ModShift)
	if ed.selected() != "first line\n" {
		t.Fatalf("selection %q", ed.selected())
	}
	h.key(KeyEnd, "", ModCtrl)
	if ed.caret != len(ed.text) {
		t.Fatalf("ctrl+end: caret %d", ed.caret)
	}
	// Clicking on the second line puts the caret there. (Click counting
	// uses the real clock: forget the earlier click so this isn't a
	// double-click.)
	h.w.lastClickAt = time.Time{}
	lh := in.block.LineHeight
	h.at((in.textX+1)/h.w.scale, (in.textY+lh*1.5)/h.w.scale)
	h.press()
	h.release()
	h.frame()
	if ed.caret != len("first line\n") {
		t.Fatalf("click: caret %d", ed.caret)
	}
	h.events()
	h.key(KeyEnter, "\r", ModCtrl)
	ev := h.events()
	if len(ev) != 1 {
		t.Fatalf("ctrl+enter: %+v", ev)
	}
	if s, ok := ev[0].(Submit); !ok || s.Text != string(ed.text) {
		t.Fatalf("ctrl+enter: %+v", ev)
	}
	// Pasted CRLF text keeps its lines.
	h.sys.clipboard = "a\r\nb"
	h.key('v', "\x16", ModCtrl)
	if !strings.Contains(string(ed.text), "a\nb") {
		t.Fatalf("paste %q", string(ed.text))
	}
}

func TestTextAreaScrollsToCaret(t *testing.T) {
	h := newHarness(t, Col(TextArea(&DarkTheme, "notes", "")).Padding(20))
	in := h.node("notes")
	h.click(in)
	for i := range 20 {
		h.typeText(fmt.Sprint(i))
		h.key(KeyEnter, "\r", 0)
	}
	ed := in.edit
	if ed.scrollY <= 0 {
		t.Fatal("didn't scroll to follow the caret")
	}
	lh := in.block.LineHeight
	if cy := in.textY + 20*lh; cy+lh > in.abs.Y+in.abs.H {
		t.Fatalf("caret line at %v is below the input (bottom %v)", cy, in.abs.Y+in.abs.H)
	}
	// The wheel scrolls it back up, and the view stays there.
	h.over(in)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: -1000})
	h.frame()
	if ed.scrollY != 0 {
		t.Fatalf("wheel: scrollY %v", ed.scrollY)
	}
}

func menuView(open bool, bottom bool) *El {
	th := &DarkTheme
	btn := Button(th, "menu-btn", "File").Popover(open, Menu(th,
		MenuItem(th, "new", "New", "Ctrl+N"),
		MenuItem(th, "open", "Open…", "Ctrl+O"),
		MenuSeparator(th),
		MenuItem(th, "quit", "Quit", ""),
	))
	var top, under *El
	if bottom {
		top = Spacer()
	}
	under = Button(th, "under", "Under the menu")
	// The anchor sits in a clipped box: the popover must escape the clip.
	box := Col(btn).Clip().H(Px(40)).Shrink(0)
	kids := []*El{}
	if top != nil {
		kids = append(kids, top)
	}
	if bottom {
		kids = append(kids, under, box)
	} else {
		kids = append(kids, box, under)
	}
	return Col(kids...).Padding(20).Gap(4).Grow(1)
}

func TestPopoverMenu(t *testing.T) {
	h := newHarness(t, menuView(false, false))
	btn := h.node("menu-btn")
	h.click(btn)
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "menu-btn" {
		t.Fatalf("open click: %+v", ev)
	}
	h.show(menuView(true, false))
	item := h.node("new")
	if item.abs.Y < btn.abs.Y+btn.abs.H || item.abs.W == 0 {
		t.Fatalf("menu item at %+v, anchor %+v: not below", item.abs, btn.abs)
	}
	// The popover paints outside the anchor's clip.
	panel := false
	for _, q := range h.w.list.Quads {
		if q.Rect == btn.pop.abs {
			panel = true
			if q.Clip != render.NoClip {
				t.Fatalf("popover clipped by %+v", q.Clip)
			}
		}
	}
	if !panel {
		t.Fatal("menu panel not painted")
	}
	// It's on top: hovering where it overlaps the button below finds the
	// menu, and clicking an item sends its Click.
	h.click(h.node("open"))
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "open" {
		t.Fatalf("item click: %+v", ev)
	}
	// A press outside dismisses it and goes no further.
	under := h.node("under")
	h.at(under.abs.X/h.w.scale+2, (under.abs.Y+under.abs.H)/h.w.scale-2)
	h.frame()
	if h.w.hoverPath[0] != h.w.tree {
		// Pointer is over the menu; pick a point clear of it.
		h.at((under.abs.X+under.abs.W)/h.w.scale-2, (under.abs.Y+under.abs.H)/h.w.scale-2)
	}
	h.press()
	h.release()
	h.frame()
	if ev := h.events(); len(ev) != 1 || ev[0] != (Dismiss{ID: "menu-btn"}) {
		t.Fatalf("outside press: %+v", ev)
	}
	// Keyboard: with no item focused, Down focuses the first; arrows move
	// through the items (wrapping), Enter clicks, Escape dismisses.
	h.w.setFocus(nil)
	h.key(KeyDown, "", 0)
	if h.w.focus != h.node("new") {
		t.Fatalf("down: focus %q", h.w.focus.el.id)
	}
	h.key(KeyUp, "", 0)
	if h.w.focus != h.node("quit") {
		t.Fatalf("up wraps: focus %q", h.w.focus.el.id)
	}
	h.key(KeyUp, "", 0)
	h.key(KeyEnter, "\r", 0)
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "open" {
		t.Fatalf("enter: %+v", ev)
	}
	h.key(KeyEscape, "\x1b", 0)
	if ev := h.events(); len(ev) != 1 || ev[0] != (Dismiss{ID: "menu-btn"}) {
		t.Fatalf("escape: %+v", ev)
	}
	// Closing it returns focus to the button.
	h.show(menuView(false, false))
	h.frame()
	if h.w.focus != btn {
		t.Fatalf("focus after close: %v", h.w.focus)
	}
	if len(h.w.openPopovers()) != 0 {
		t.Fatal("still open")
	}
}

func TestPopoverFlipsAbove(t *testing.T) {
	h := newHarness(t, menuView(true, true))
	btn, item := h.node("menu-btn"), h.node("quit")
	if item.abs.Y+item.abs.H > btn.abs.Y {
		t.Fatalf("menu (last item %+v) should be above the anchor %+v", item.abs, btn.abs)
	}
}

func TestTooltip(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Row(SymbolButton(th, "save", "S").Tooltip("Save the file"), Spacer()).Padding(20))
	b := h.node("save")
	h.over(b)
	h.frame() // the harness clock runs ahead of the delay
	h.frame()
	if !h.w.tip.visible || len(h.w.overlays) != 1 || !h.w.overlays[0].tip {
		t.Fatalf("tooltip not shown: %+v", h.w.tip)
	}
	tip := h.w.overlays[0].root
	if tip.abs.Y < b.abs.Y+b.abs.H {
		t.Fatalf("tooltip %+v not below %+v", tip.abs, b.abs)
	}
	// It doesn't take the pointer, and a press hides it.
	h.at((tip.abs.X+tip.abs.W/2)/h.w.scale, (tip.abs.Y+tip.abs.H/2)/h.w.scale)
	for _, n := range h.w.hoverPath {
		if n == tip {
			t.Fatal("tooltip is hoverable")
		}
	}
	h.over(b)
	h.press()
	h.release()
	h.frame()
	if h.w.tip.visible || len(h.w.overlays) != 0 {
		t.Fatal("press didn't hide the tooltip")
	}
}

func scrollView() *El {
	rows := make([]*El, 60)
	for i := range rows {
		rows[i] = Row(Text("row")).H(Px(30)).W(Px(1500)).Shrink(0)
	}
	return Col(Col(Scroll(rows...).ScrollAxes(true, true).ID("scroll").Grow(1)).H(Px(300)).W(Px(400)))
}

// swipe sends a touchpad gesture: n events of dy logical pixels 10ms
// apart, then the fingers lift after rest ms.
func (h *harness) swipe(dy float32, n int, rest uint32) {
	t := uint32(1000)
	for range n {
		h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: dy, Source: platform.SourceFinger, Time: t})
		t += 10
	}
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, Source: platform.SourceFinger, ScrollStop: true, Time: t - 10 + rest})
}

func TestKineticScroll(t *testing.T) {
	defer func(e bool) { elasticScroll = e }(elasticScroll)
	elasticScroll = false // (TestElasticScroll has macOS's)
	h := newHarness(t, scrollView())
	sc := h.node("scroll")
	h.over(sc)
	h.swipe(10, 9, 5) // 1000 px/s
	if sc.kvy == 0 {
		t.Fatal("no fling after a fast swipe")
	}
	h.frame()
	// It coasts about v*tau further than the 90px the fingers moved.
	want := float32(90 + 1000*kineticTau)
	if d := sc.sy.cur - want; d < -2 || d > 2 {
		t.Fatalf("coasted to %v, want about %v", sc.sy.cur, want)
	}
	if sc.kvy != 0 {
		t.Fatal("still moving after it settled")
	}
	// Resting before lifting the fingers doesn't fling.
	h.swipe(10, 9, 200)
	if sc.kvy != 0 {
		t.Fatal("flung after the fingers rested")
	}
	// A press catches a fling.
	h.swipe(-10, 9, 5)
	h.press()
	h.release()
	if sc.kvy != 0 {
		t.Fatal("press didn't stop the fling")
	}
}

func TestHorizontalScroll(t *testing.T) {
	h := newHarness(t, scrollView())
	sc := h.node("scroll")
	h.over(sc)
	h.frame()
	if sc.thumbX.Empty() || sc.thumb.Empty() {
		t.Fatalf("thumbs: vertical %+v horizontal %+v", sc.thumb, sc.thumbX)
	}
	// The tracks leave the corner free: neither bar runs under the other.
	trackV, trackH := sc.tracks(h.w.scale)
	if trackV >= sc.viewH-2*scrollbarInset || trackH >= sc.viewW-2*scrollbarInset {
		t.Fatalf("tracks %v, %v overlap the corner", trackV, trackH)
	}
	// Shift+wheel scrolls sideways.
	h.sys.mods = uint32(ModShift)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: 40, Source: platform.SourceWheel})
	h.sys.mods = 0
	h.frame()
	if sc.sx.cur != 40 || sc.sy.cur != 0 {
		t.Fatalf("shift+wheel: sx %v sy %v", sc.sx.cur, sc.sy.cur)
	}
	// Dragging the horizontal thumb to the far right reaches the end.
	tx := sc.thumbX
	h.at((tx.X+tx.W/2)/h.w.scale, (tx.Y+tx.H/2)/h.w.scale)
	h.press()
	h.at((tx.X+tx.W/2)/h.w.scale+1000, (tx.Y+tx.H/2)/h.w.scale)
	h.release()
	h.frame()
	if end := sc.contentW - sc.viewW; sc.sx.cur != end {
		t.Fatalf("thumb drag: sx %v, want %v", sc.sx.cur, end)
	}
}

func TestPrimarySelection(t *testing.T) {
	th := &DarkTheme
	view := Col(TextInput(th, "a", "hello world"), TextInput(th, "b", "")).Padding(20).Gap(10)
	h := newHarness(t, view)
	a, b := h.node("a"), h.node("b")
	// Double-clicking a word selects it and makes it the primary selection.
	h.at((a.textX+2)/h.w.scale, (a.abs.Y+a.abs.H/2)/h.w.scale)
	h.w.lastClickAt = time.Time{}
	h.press()
	h.release()
	h.press()
	h.release()
	h.frame()
	if h.sys.primary != "hello" {
		t.Fatalf("primary %q", h.sys.primary)
	}
	if h.sys.clipboard != "" {
		t.Fatal("selecting touched the clipboard")
	}
	// Shift+End extends it; the primary selection follows.
	h.key(KeyEnd, "", ModShift)
	if h.sys.primary != "hello world" {
		t.Fatalf("primary after shift+end %q", h.sys.primary)
	}
	h.events()
	// Middle-click pastes it into the other input, focusing it.
	h.over(b)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonMiddle})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonMiddle})
	h.frame()
	if string(b.edit.text) != "hello world" || h.w.focus != b {
		t.Fatalf("after middle-click: %q, focus %v", string(b.edit.text), h.w.focus == b)
	}
	ev := h.events()
	if len(ev) != 1 || ev[0] != (TextChanged{ID: "b", Text: "hello world"}) {
		t.Fatalf("events %+v", ev)
	}
}

func TestIME(t *testing.T) {
	th := &DarkTheme
	h := newHarness(t, Col(TextInput(th, "q", ""), Button(th, "b", "B")).Padding(20).Gap(8))
	in := h.node("q")
	h.click(in)
	h.w.handle(platform.TextInputFocusEvent{In: true})
	h.frame()
	nat := h.native
	last := func() platform.TextInputState { return nat.ime[len(nat.ime)-1] }
	if st := last(); !st.Enabled || st.Caret[3] == 0 {
		t.Fatalf("not enabled on focus: %+v", st)
	}
	h.events()

	// A composition shows at the caret without changing the text.
	h.w.handle(platform.IMEEvent{Preedit: "にほ", PreeditCursor: len("にほ")})
	h.frame()
	ed := in.edit
	if len(ed.text) != 0 || len(h.events()) != 0 {
		t.Fatalf("preedit changed the text: %q", string(ed.text))
	}
	if _, x, show := ed.caretPos(); !show || x <= 0 {
		t.Fatalf("caret not after the preedit: x %v shown %v", x, show)
	}
	if ed.dispLine(0) != "にほ" {
		t.Fatalf("display %q", ed.dispLine(0))
	}
	// Committing replaces it with text.
	h.w.handle(platform.IMEEvent{Commit: "日本", PreeditCursor: -1})
	h.frame()
	if string(ed.text) != "日本" || len(ed.preedit) != 0 {
		t.Fatalf("after commit %q, preedit %q", string(ed.text), string(ed.preedit))
	}
	if ev := h.events(); len(ev) != 1 || ev[0] != (TextChanged{ID: "q", Text: "日本"}) {
		t.Fatalf("events %+v", ev)
	}
	if st := last(); st.Text != "日本" || st.Cursor != len("日本") || !st.FromIME {
		t.Fatalf("state after commit %+v", st)
	}
	// A correction deletes surrounding bytes, then commits.
	h.typeText(" wrold")
	h.w.handle(platform.IMEEvent{DeleteBefore: len("wrold"), Commit: "world", PreeditCursor: -1})
	h.frame()
	if string(ed.text) != "日本 world" {
		t.Fatalf("after correction %q", string(ed.text))
	}
	// Moving focus away disables it, dropping any composition.
	h.w.handle(platform.IMEEvent{Preedit: "x", PreeditCursor: 1})
	h.click(h.node("b"))
	if st := last(); st.Enabled {
		t.Fatalf("still enabled after blur: %+v", st)
	}
	if len(ed.preedit) != 0 {
		t.Fatal("preedit survived blur")
	}
}

func TestSurroundingTextLimit(t *testing.T) {
	var e textEdit
	e.set(strings.Repeat("é", 5000)) // 10000 bytes
	e.moveTo(2500, false)
	text, cur, anc := e.surrounding()
	if len(text) > 4000 || cur != anc || text[:cur] != strings.Repeat("é", cur/2) || cur == 0 {
		t.Fatalf("len %d cursor %d anchor %d", len(text), cur, anc)
	}
}

func TestPopoverInPopup(t *testing.T) {
	h := newHarness(t, menuView(false, false))
	h.native.popupsOK = true
	btn := h.node("menu-btn")
	h.show(menuView(true, false))
	if len(h.native.popups) != 1 {
		t.Fatalf("%d popups made", len(h.native.popups))
	}
	fp := h.native.popups[0]
	m := float32(h.w.margin())
	sc := h.w.scale
	// The anchor is the button, relative to the window's geometry.
	want := [4]int{int(btn.abs.X/sc - m), int(btn.abs.Y/sc - m), int(btn.abs.W / sc), int(btn.abs.H / sc)}
	if fp.place.Anchor != want || !fp.place.Grab || fp.place.W == 0 || fp.place.H == 0 {
		t.Fatalf("placement %+v, want anchor %v", fp.place, want)
	}
	// Nothing shows until the compositor places it: far below the window,
	// as if the menu were near the bottom of the screen.
	if len(h.w.overlays) != 0 {
		t.Fatal("drawn before it was configured")
	}
	px, py := want[0], want[1]+want[3]+popoverGap+700
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PopupConfigureEvent{X: px, Y: py, W: fp.place.W, H: fp.place.H, Serial: 7}})
	h.frame()
	ps := h.w.popups[btn]
	if ps == nil || !ps.configured || ps.serial != 7 {
		t.Fatalf("popup state %+v", ps)
	}
	root := btn.pop
	// Laid out where the compositor put it, in window coordinates...
	if root.abs.X != (m+float32(px))*sc || root.abs.Y != (m+float32(py))*sc {
		t.Fatalf("menu at %+v, want (%v, %v)", root.abs, (m+float32(px))*sc, (m+float32(py))*sc)
	}
	// ...and drawn into the popup's list, inside its shadow margin.
	panel := false
	for _, q := range ps.list.Quads {
		if q.Rect.X == float32(ps.room)*sc && q.Rect.Y == float32(ps.room)*sc && q.Rect.W == root.abs.W {
			panel = true
		}
	}
	// Its shadows fit in that margin, and its panel's solid: a popup has
	// nothing behind it to blur.
	for _, sh := range haloPop(&DarkTheme) {
		if !sh.Inset && float32(ps.room) < sh.Y+sh.Blur+sh.Spread {
			t.Fatalf("%d px round the popup, for a shadow %+v", ps.room, sh)
		}
	}
	if q := ps.list.Quads[0]; q.Fill.A != 1 {
		t.Fatalf("the popup's panel is see-through: %v", q.Fill)
	}
	if !panel || len(ps.list.Glyphs) == 0 {
		t.Fatalf("popup list: panel %v, %d glyphs", panel, len(ps.list.Glyphs))
	}
	// Pointer events from the popup hit its items.
	item := h.node("open")
	ix := (item.abs.X+item.abs.W/2)/sc - (m + float32(px) - float32(ps.room))
	iy := (item.abs.Y+item.abs.H/2)/sc - (m + float32(py) - float32(ps.room))
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PointerEvent{Kind: platform.PointerLeave}})
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PointerEvent{Kind: platform.PointerEnter, X: ix, Y: iy}})
	h.frame()
	if !item.hovered || fp.cursor != platform.CursorPointer {
		t.Fatalf("item hovered %v, popup cursor %v", item.hovered, fp.cursor)
	}
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonLeft}})
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonLeft}})
	h.frame()
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "open" {
		t.Fatalf("click in popup: %+v", ev)
	}
	// The grab moves the keyboard to the popup: not a focus change for the
	// app, and keys still reach the window.
	h.w.handle(platform.FocusEvent{Focused: false})
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.FocusEvent{Focused: true}})
	h.frame()
	if ev := h.events(); len(ev) != 0 || !h.w.windowFocused {
		t.Fatalf("focus moved to popup: %+v (focused %v)", ev, h.w.windowFocused)
	}
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.KeyEvent{Keysym: uint32(KeyEscape), Pressed: true}})
	if ev := h.events(); len(ev) != 1 || ev[0] != (Dismiss{ID: "menu-btn"}) {
		t.Fatalf("escape in popup: %+v", ev)
	}
	// The compositor dismissing it (a click in another app) sends Dismiss
	// and destroys it; a press on the anchor right after doesn't reopen it.
	h.w.handle(platform.PopupEvent{Popup: fp, Event: platform.PopupDoneEvent{}})
	if ev := h.events(); len(ev) != 1 || ev[0] != (Dismiss{ID: "menu-btn"}) || !fp.destroyed {
		t.Fatalf("popup done: %+v destroyed %v", ev, fp.destroyed)
	}
	h.show(menuView(false, false))
	h.click(btn)
	if ev := h.events(); len(ev) != 0 {
		t.Fatalf("press after dismiss reached the anchor: %+v", ev)
	}
	// Opening again makes a new popup; closing destroys it.
	h.w.dismissedAnchor = nil
	h.show(menuView(true, false))
	if len(h.native.popups) != 2 {
		t.Fatalf("%d popups", len(h.native.popups))
	}
	h.show(menuView(false, false))
	if !h.native.popups[1].destroyed || len(h.w.popups) != 0 {
		t.Fatal("closing didn't destroy the popup")
	}
}

func TestTextWrapsInLayout(t *testing.T) {
	para := "The quick brown fox jumps over the lazy dog, again and again and again."
	h := newHarness(t, Col(
		Col(Text(para).ID("wrap")).W(Px(120)),
		Row(Text(para).ID("ell").Ellipsis(), Text("END").ID("end").NoWrap()).W(Px(200)),
		Row(Text("short").ID("short"), Spacer()).W(Px(300)),
		Col(Text(para).ID("clamp").MaxLines(2)).W(Px(120)),
	).Padding(10).Gap(6))
	one := h.node("short").ln.Layout.H
	wrap := h.node("wrap")
	if wrap.ln.Layout.H < 3*one || wrap.ln.Layout.W > 120 {
		t.Fatalf("wrapped text is %vx%v (one line is %v)", wrap.ln.Layout.W, wrap.ln.Layout.H, one)
	}
	// The ellipsis label gives way so its neighbour stays inside the row.
	ell, end := h.node("ell"), h.node("end")
	if end.abs.X+end.abs.W > ell.abs.X+200+0.5 || ell.ln.Layout.H != one {
		t.Fatalf("ellipsis row: label %+v, end %+v", ell.abs, end.abs)
	}
	ellGlyphs := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y >= ell.abs.Y && g.Rect.Y < ell.abs.Y+ell.abs.H && g.Rect.X < end.abs.X {
			ellGlyphs++
			if g.Rect.X+g.Rect.W > ell.abs.X+ell.abs.W+1 {
				t.Fatalf("ellipsis glyph at %+v overflows the label %+v", g.Rect, ell.abs)
			}
		}
	}
	if ellGlyphs == 0 {
		t.Fatal("ellipsis label drew nothing")
	}
	// Short text isn't stretched or wrapped.
	if s := h.node("short"); s.ln.Layout.H != one {
		t.Fatalf("short text is %v tall", s.ln.Layout.H)
	}
	if c := h.node("clamp"); c.ln.Layout.H != 2*one {
		t.Fatalf("MaxLines(2) is %v tall, want %v", c.ln.Layout.H, 2*one)
	}
}

func TestScrollContentFitsWidth(t *testing.T) {
	title := "april@ninjakittylx:~ and then some more"
	card := Row(Col().W(Px(44)).H(Px(30)).Shrink(0),
		Col(Text(title).ID("ct").Ellipsis()).Shrink(1).MinW(Px(0))).ID("c").Gap(10).Padding(8).Shrink(0)
	h := newHarness(t, Col(Scroll(card)).W(Px(165)))
	if c := h.node("c"); c.ln.Layout.W != 165 {
		t.Fatalf("card in a vertical Scroll is %v wide, want the view's 165", c.ln.Layout.W)
	}
	if tt := h.node("ct"); tt.ln.Layout.W >= 165 {
		t.Fatalf("ellipsis text is %v wide", tt.ln.Layout.W)
	}
}

func TestScaleTransform(t *testing.T) {
	h := newHarness(t, Col(Col(Text("hi")).ID("box").W(Px(100)).H(Px(50)).Bg(Hex("#ff0000")).Scale(0.5)).Padding(10))
	b := h.node("box")
	var q *render.Quad
	for i := range h.w.list.Quads {
		if h.w.list.Quads[i].Fill.R == 1 && h.w.list.Quads[i].Fill.G == 0 {
			q = &h.w.list.Quads[i]
		}
	}
	if q == nil {
		t.Fatal("no box quad")
	}
	cx, cy := b.abs.X+b.abs.W/2, b.abs.Y+b.abs.H/2
	if q.Rect.W != b.abs.W/2 || q.Rect.X+q.Rect.W/2 != cx || q.Rect.Y+q.Rect.H/2 != cy {
		t.Fatalf("scaled quad %+v, box %+v", q.Rect, b.abs)
	}
	n := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y+g.Rect.H < b.abs.Y || g.Rect.Y > b.abs.Y+b.abs.H {
			continue // the title bar's
		}
		n++
		if g.Rect.X < q.Rect.X || g.Rect.X+g.Rect.W > q.Rect.X+q.Rect.W {
			t.Fatalf("glyph %+v outside the scaled box %+v", g.Rect, q.Rect)
		}
	}
	if n != 2 {
		t.Fatalf("%d glyphs in the box, want 2", n)
	}
}

func TestLayoutTransition(t *testing.T) {
	ui := func(open bool) *El {
		w := float32(0)
		if open {
			w = 200
		}
		return Row(
			Col(Text("a long sidebar title that wraps")).ID("side").W(Px(w)).Shrink(0).Clip().
				LayoutTransition(200*time.Millisecond),
			Col().ID("main").Grow(1),
		).W(Px(600)).H(Px(100))
	}
	h := newHarness(t, ui(true))
	side, main := h.node("side"), h.node("main")
	if side.ln.Layout.W != 200 || main.ln.Layout.X != 200 {
		t.Fatalf("open: side %v wide, main at %v", side.ln.Layout.W, main.ln.Layout.X)
	}
	h.w.content, h.w.treeDirty = ui(false), true
	h.paint() // the change: starts the transition
	h.now = h.now.Add(100 * time.Millisecond)
	h.paint()
	mid := side.ln.Layout.W
	if mid <= 0 || mid >= 200 || main.ln.Layout.X != mid {
		t.Fatalf("halfway: side %v wide, main at %v", mid, main.ln.Layout.X)
	}
	if !h.w.animating {
		t.Fatal("not animating halfway")
	}
	h.frame()
	if side.ln.Layout.W != 0 || main.ln.Layout.X != 0 || h.w.animating {
		t.Fatalf("closed: side %v wide, main at %v, animating %v", side.ln.Layout.W, main.ln.Layout.X, h.w.animating)
	}
	// Without LayoutTransition sizes change at once; units that differ
	// don't animate either.
	h.show(Row(Col().ID("p").W(Px(50)).LayoutTransition(time.Second)).W(Px(600)))
	h.w.content, h.w.treeDirty = Row(Col().ID("p").W(Pct(50)).LayoutTransition(time.Second)).W(Px(600)), true
	h.paint()
	if p := h.node("p"); p.ln.Layout.W != 300 {
		t.Fatalf("Px to Pct: %v wide, want 300 at once", p.ln.Layout.W)
	}
}

// A Scroll inside a clipped, width-animated slot still scrolls when its
// column fills the slot.
func TestScrollInSlot(t *testing.T) {
	items := []*El{}
	for range 20 {
		items = append(items, Col().H(Px(40)).Shrink(0))
	}
	side := Col(Text("hdr"), Scroll(Col(items...)).ID("sc").Grow(1)).W(Px(250)).Shrink(0).Grow(1).Basis(Px(0))
	h := newHarness(t, Row(Col(side).W(Px(250)).Shrink(0).Clip().LayoutTransition(100*time.Millisecond)))
	sc := h.node("sc")
	if sc.viewH >= sc.contentH {
		t.Fatalf("view %v, content %v: nothing to scroll", sc.viewH, sc.contentH)
	}
	h.at(100, 300)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, X: 100, Y: 300, ScrollY: 120})
	h.frame()
	if sc.sy.cur <= 0 {
		t.Fatalf("wheel didn't scroll: sy %v", sc.sy.cur)
	}
}

func TestIconElement(t *testing.T) {
	h := newHarness(t, Col(Icon(IconPlus, 16).ID("ic").Fg(Hex("#ff0000"))).Padding(10))
	n := h.node("ic")
	var gs []render.Glyph
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y >= n.abs.Y && g.Rect.Y < n.abs.Y+n.abs.H {
			gs = append(gs, g)
		}
	}
	if len(gs) != 1 {
		t.Fatalf("%d glyphs for the icon", len(gs))
	}
	g := gs[0]
	if g.Rect.W != 16 || g.Rect.H != 16 || g.Rect.X != float32(int(g.Rect.X)) || g.Color.R != 1 || g.Color.G != 0 {
		t.Fatalf("icon glyph %+v", g)
	}
	// The mask has the plus: covered at the centre, clear in the corner.
	a := &testText.Atlas
	px := func(x, y int) byte { return a.Pix[((int(g.UV[1])+y)*a.W+int(g.UV[0])+x)*4+3] }
	if px(8, 8) == 0 || px(1, 1) != 0 {
		t.Fatalf("mask: centre %d corner %d", px(8, 8), px(1, 1))
	}
	// Repainting reuses the cached mask.
	uv := g.UV
	h.w.dirty = true
	h.frame()
	for _, g := range h.w.list.Glyphs {
		if g.Rect == gs[0].Rect && g.UV != uv {
			t.Fatal("icon rasterized again")
		}
	}
}

func TestGroupOpacityLayer(t *testing.T) {
	card := func(op float32) *El {
		return Col(
			Col(Text("inner")).ID("inner").Bg(Hex("#ff0000")).Opacity(0.5),
		).ID("card").Bg(Hex("#0000ff")).Padding(10).Opacity(op).
			Shadow(Shadow{Y: 4, Blur: 8, Color: Hex("#000000")})
	}
	h := newHarness(t, Col(card(0.5)).Padding(20))
	l := &h.w.list
	var kinds []render.Kind
	for _, b := range l.Batches {
		kinds = append(kinds, b.Kind)
	}
	// Two nested layers: the card's and the inner box's.
	var begins, ends int
	for _, k := range kinds {
		switch k {
		case render.KindLayerBegin:
			begins++
		case render.KindLayerEnd:
			ends++
		}
	}
	if begins != 2 || ends != 2 || len(l.Layers) != 2 {
		t.Fatalf("batches %v, %d layers", kinds, len(l.Layers))
	}
	// Members draw at full opacity; the layers carry it.
	for _, q := range l.Quads {
		if (q.Fill.B == 1 || q.Fill.R == 1) && q.Opacity != 1 {
			t.Fatalf("quad %+v drawn at %v inside a layer", q.Fill, q.Opacity)
		}
	}
	if l.Layers[0].Opacity != 0.5 || l.Layers[1].Opacity != 0.5 {
		t.Fatalf("layer opacities %v %v", l.Layers[0].Opacity, l.Layers[1].Opacity)
	}
	// The card's layer covers its shadow's blur.
	card0 := h.node("card").abs
	if lr := l.Layers[0].Rect; lr.Y+lr.H < card0.Y+card0.H+4+8 || lr.X > card0.X {
		t.Fatalf("layer %+v doesn't cover the card %+v and its shadow", lr, card0)
	}
	// Opaque groups and leaves don't get layers.
	h.show(Col(card(1)).Padding(20))
	if len(h.w.list.Layers) != 1 { // only the inner box (opacity 0.5, has a text child)
		t.Fatalf("%d layers for an opaque card", len(h.w.list.Layers))
	}
	h.show(Col(Text("leaf").Opacity(0.5)))
	if len(h.w.list.Layers) != 0 {
		t.Fatal("a leaf got a layer")
	}
}

func TestBackdropBlur(t *testing.T) {
	h := newHarness(t, Col(Col(Text("x")).ID("frost").BackdropBlur(10).Radius(8).Opacity(0.5)).Padding(20))
	l := &h.w.list
	if len(l.Backdrops) != 1 {
		t.Fatalf("%d backdrops", len(l.Backdrops))
	}
	b := l.Backdrops[0]
	if b.Sigma != 10 || b.Radii[0] != 8 || b.Opacity != 0.5 || b.Rect != h.node("frost").abs {
		t.Fatalf("backdrop %+v", b)
	}
	// It reads the window, not the element's own layer: it comes first.
	for _, bt := range l.Batches {
		if bt.Kind == render.KindLayerBegin {
			t.Fatal("layer began before the backdrop")
		}
		if bt.Kind == render.KindBackdrop {
			break
		}
	}
}

func TestBidiInput(t *testing.T) {
	const s = "ab שלום cd"
	h := newHarness(t, Col(TextInput(&DarkTheme, "in", s).W(Px(300))).Padding(10))
	n := h.node("in")
	h.click(n)
	h.key(KeyHome, "", 0)
	e := n.edit
	if !e.line(0).RTL(3) {
		t.Skip("no right-to-left run (no Hebrew font?)")
	}
	xOf := func() float32 { _, x := e.pos(e.caret); return x }
	seen := map[int]bool{e.caret: true}
	last := xOf()
	for range 20 {
		h.key(KeyRight, "", 0)
		if x := xOf(); x <= last {
			if seen[e.caret] {
				break // at the visual end
			}
			t.Fatalf("Right moved the caret left: %v -> %v (at %d)", last, x, e.caret)
		}
		last = xOf()
		seen[e.caret] = true
	}
	if last != e.line(0).Width {
		t.Fatalf("Right stopped at x %v, not the end %v", last, e.line(0).Width)
	}
	if len(seen) < 10 { // 11 positions, two pairs of which share an x
		t.Fatalf("Right visited %d positions: %v", len(seen), seen)
	}
	for range 20 {
		before := xOf()
		h.key(KeyLeft, "", 0)
		if x := xOf(); x >= before {
			break
		}
	}
	if xOf() != 0 {
		t.Fatalf("Left stopped at x %v", xOf())
	}
	// Selecting "b ש" paints two pieces.
	e.caret, e.anchor = 1, 4
	h.w.dirty = true
	h.frame()
	sel := 0
	for _, q := range h.w.list.Quads {
		if q.Fill.A > 0.3 && q.Fill.A < 0.4 { // the accent at 0.35
			sel++
		}
	}
	if sel != 2 {
		t.Fatalf("%d selection quads, want 2", sel)
	}
}

func TestWindowState(t *testing.T) {
	h := newHarness(t, Col(Text("x")))
	h.frame()
	states := func() []WindowState { return only[WindowState](h.events()) }
	h.w.handle(platform.ConfigureEvent{W: 800, H: 640})
	s := states()
	if len(s) != 1 || s[0].Maximized || s[0].W != 800 {
		t.Fatalf("normal %+v", s)
	}
	normalH := s[0].H
	h.w.handle(platform.ConfigureEvent{W: 1920, H: 1080, State: platform.StateMaximized})
	if s := states(); len(s) != 1 || !s[0].Maximized || s[0].W != 800 || s[0].H != normalH {
		t.Fatalf("maximized %+v", s)
	}
	h.w.handle(platform.ConfigureEvent{W: 1920, H: 1080, State: platform.StateMaximized | platform.StateActivated})
	if s := states(); len(s) != 0 {
		t.Fatalf("no change, but %+v", s)
	}
	h.w.handle(platform.ConfigureEvent{W: 700, H: 500})
	if s := states(); len(s) != 1 || s[0].Maximized || s[0].W != 700 {
		t.Fatalf("restored %+v", s)
	}
}

func TestRequestAttention(t *testing.T) {
	h := newHarness(t, Col(Text("x")))
	h.frame()
	h.w.RequestAttention()
	h.w.sync()
	if h.native.attention != 0 {
		t.Fatal("asked for attention while focused")
	}
	h.w.handle(platform.FocusEvent{Focused: false})
	h.w.RequestAttention()
	h.w.sync()
	h.w.sync()
	if h.native.attention != 1 {
		t.Fatalf("attention asked %d times", h.native.attention)
	}
}

func TestCapture(t *testing.T) {
	h := newHarness(t, Col(Col().ID("panel").W(Px(120)).H(Px(50))).Align(Start))
	h.frame()
	h.w.Capture("panel")
	h.w.Capture("missing")
	h.w.sync()
	h.frame()
	var asked [4]int
	h.w.capture(800, 600, 1, func(x, y, w, hh, bufH int) []byte {
		asked = [4]int{x, y, w, hh}
		return make([]byte, w*hh*4)
	})
	c := only[Captured](h.events())
	if len(c) != 2 || c[0].ID != "panel" || c[0].Image == nil || c[0].Image.Bounds().Dx() != 120 || c[0].Image.Bounds().Dy() != 50 {
		t.Fatalf("captured %+v", c)
	}
	if a := h.node("panel").abs; asked[0] != int(a.X) || asked[1] != int(a.Y) {
		t.Fatalf("read %v, element at %+v", asked, a)
	}
	if c[1].Image != nil {
		t.Fatal("an image for a missing element")
	}
	if len(h.w.capturing) != 0 {
		t.Fatal("captures kept")
	}
	// Clipboard data goes to the system.
	h.w.app.SetClipboardData("image/png", []byte{1, 2})
	for _, f := range h.w.app.posted {
		f()
	}
	if its := h.sys.items; len(its) != 1 || its[0].MIME != "image/png" || len(its[0].Data) != 2 {
		t.Fatalf("clipboard %v", its)
	}
}

func TestShortcuts(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).W(Px(200)).H(Px(100)).AutoFocus()))
	h.frame()
	h.events()
	h.w.SetShortcuts([]Shortcut{{ID: "new-tab", Key: 't', Mods: ModCtrl | ModShift}, {ID: "prev", Key: KeyTab, Mods: ModCtrl | ModShift}})
	h.key('T', "T", ModCtrl|ModShift)
	h.key('x', "x", 0)
	h.key(keyLeftTab, "", ModCtrl|ModShift) // xkb's Shift+Tab
	if s := only[ShortcutPressed](h.events()); len(s) != 2 || s[0].ID != "new-tab" || s[1].ID != "prev" {
		t.Fatalf("shortcuts %+v", s)
	}
	h.w.handle(platform.KeyEvent{Keysym: 'T', Code: 20, Mods: uint32(appMods(ModCtrl | ModShift)), Pressed: true})
	h.w.handle(platform.KeyEvent{Keysym: 'T', Code: 20, Mods: uint32(appMods(ModCtrl | ModShift))})
	if len(ft.keys) != 1 || ft.keys[0].Key != 'x' { // not T's press or release
		t.Fatalf("terminal got %+v", ft.keys)
	}
}

func TestFocusByID(t *testing.T) {
	th := &DarkTheme
	view := func(active int) *El {
		return Stack(
			TextInput(th, "a", "").Hidden(active != 0).AutoFocus(),
			TextInput(th, "b", "").Hidden(active != 1).AutoFocus(),
		)
	}
	h := newHarness(t, view(0))
	h.events()
	if h.w.focus == nil || h.w.focus.el.id != "a" {
		t.Fatalf("auto focus %v", h.w.focus)
	}
	// Hiding the focused element drops focus; a shown AutoFocus takes it
	// the first time.
	h.show(view(1))
	if h.w.focus == nil || h.w.focus.el.id != "b" {
		t.Fatalf("b shown: focus %v", h.w.focus)
	}
	h.show(view(0))
	if h.w.focus != nil {
		t.Fatalf("a shown again: focus %q, want none (AutoFocus is once)", h.w.focus.el.id)
	}
	h.w.Focus("a")
	h.w.sync()
	h.frame()
	if h.w.focus == nil || h.w.focus.el.id != "a" {
		t.Fatalf("Focus(a): %v", h.w.focus)
	}
	// A hidden element can't be given focus.
	h.w.Focus("b")
	h.w.sync()
	h.frame()
	if h.w.focus.el.id != "a" {
		t.Fatalf("Focus(hidden b) moved focus to %q", h.w.focus.el.id)
	}
	h.events()
	if want := []string{"a", "b", "", "a"}; !slices.Equal(h.focusMoves, want) {
		t.Fatalf("FocusMoved %q, want %q", h.focusMoves, want)
	}
}

// A drag says which modifiers are held, and hears of Shift going down
// mid-drag without the pointer moving.
func TestDragMods(t *testing.T) {
	h := newHarness(t, Col(Col().ID("knob").Draggable().W(Px(50)).H(Px(50))).Padding(40))
	h.events()
	h.over(h.node("knob"))
	h.press()
	h.at(h.w.ptrX+20, h.w.ptrY+10)
	h.w.handle(platform.KeyEvent{Keysym: uint32(keyShiftL), Pressed: true})
	h.w.handle(platform.KeyEvent{Keysym: uint32(keyShiftL), Mods: platform.ModShift})
	h.release()
	var mods []Mods
	for _, e := range only[Drag](h.events()) {
		mods = append(mods, e.Mods)
	}
	if len(mods) != 5 || mods[0] != 0 || mods[2] != ModShift || mods[3] != 0 || mods[4] != 0 {
		t.Fatalf("mods through the drag %v", mods)
	}
}

// A frame callback that never comes doesn't freeze the window: after
// frameLimit it draws without it, and the event loop wakes for that.
func TestFrameCallbackOverdue(t *testing.T) {
	h := newHarness(t, Col(Text("hi")))
	w := h.w
	w.frameWait, w.frameAt, w.dirty, w.needRender = true, time.Now(), true, false
	if w.wantsFrame() {
		t.Fatal("drew while the callback is pending")
	}
	if d := w.frameDeadline(); d.IsZero() || d.After(time.Now().Add(frameLimit)) {
		t.Fatalf("deadline %v", d)
	}
	w.frameAt = time.Now().Add(-2 * frameLimit)
	if !w.wantsFrame() || w.frameWait {
		t.Fatal("still waiting for a late callback")
	}
	// Nothing to draw: no deadline to wake for.
	w.frameWait, w.frameAt, w.dirty, w.treeDirty, w.styleDirty, w.animating = true, time.Now(), false, false, false, false
	if !w.frameDeadline().IsZero() {
		t.Fatal("a deadline with nothing to draw")
	}
}

// A Stack layer that only groups others (closed dialogs, say) doesn't take
// the clicks meant for the layers under it.
func TestStackLayerPassesClicks(t *testing.T) {
	closed := Stack(Col(Text("dialog")).Hidden(true), Col(Text("other")).Hidden(true))
	h := newHarness(t, Stack(Col(Col().ID("under").Grow(1)).Grow(1), closed).Grow(1))
	h.click(h.node("under"))
	got := false
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "under" {
			got = true
		}
	}
	if !got {
		t.Fatal("the empty layer took the click")
	}
	// A layer that draws something (a backdrop) still takes them.
	h = newHarness(t, Stack(Col(Col().ID("under").Grow(1)).Grow(1), Stack().Bg(Hex("#000000").WithAlpha(0.3))).Grow(1))
	h.click(h.node("under"))
	for _, e := range h.events() {
		if c, ok := e.(Click); ok && c.ID == "under" {
			t.Fatal("a backdrop let the click through")
		}
	}
}

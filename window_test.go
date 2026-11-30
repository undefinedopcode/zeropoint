package gopu

import (
	"sync"
	"testing"
	"time"

	"github.com/undefinedopcode/gopu/internal/platform"
	"github.com/undefinedopcode/gopu/internal/text"
)

// A headless window: real reconcile, style, layout, paint and input
// handling, with a fake display and native window.

type fakeSys struct {
	mods      uint32
	clipboard string
}

func (f *fakeSys) Wake()                     {}
func (f *fakeSys) Mods() uint32              { return f.mods }
func (f *fakeSys) SetClipboard(s string)     { f.clipboard = s }
func (f *fakeSys) Clipboard() (string, bool) { return f.clipboard, f.clipboard != "" }

type fakeNative struct {
	cursor  platform.Cursor
	moved   int
	resized int
}

func (f *fakeNative) SetTitle(string)              {}
func (f *fakeNative) SetMinSize(int, int)          {}
func (f *fakeNative) StartMove()                   { f.moved++ }
func (f *fakeNative) StartResize(int)              { f.resized++ }
func (f *fakeNative) SetMaximized(bool)            {}
func (f *fakeNative) Minimize()                    {}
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
	h.w.paintFrame(h.now)
	h.w.rehover()
	if h.w.styleDirty || h.w.treeDirty {
		h.now = h.now.Add(time.Second)
		h.w.paintFrame(h.now)
	}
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
	h.w.handle(platform.KeyEvent{Keysym: uint32(k), Text: text, Pressed: true, Mods: uint32(mods)})
	h.frame()
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		h.key(Key(r), string(r), 0)
	}
}

func (h *harness) events() []Event {
	var out []Event
	for {
		select {
		case e := <-h.w.events:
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

func TestTitlebarContent(t *testing.T) {
	h := newHarness(t, Col().Titlebar(Row(IconButton(&DarkTheme, "tb-add", "+"))))
	n := h.node("tb-add")
	if n.abs.Y > (shadowMargin+titleHeight)*h.w.scale {
		t.Fatalf("titlebar button at y=%v, below the title bar", n.abs.Y)
	}
	h.click(n)
	if ev := h.events(); len(ev) != 1 || ev[0].(Click).ID != "tb-add" {
		t.Fatalf("%+v", ev)
	}
	// Empty title bar space still moves the window.
	tb := h.node("gopu:titlebar")
	h.at((tb.abs.X+tb.abs.W/2)/h.w.scale, (tb.abs.Y+4)/h.w.scale)
	h.press()
	if h.native.moved != 1 {
		t.Fatal("dragging the title bar's empty space didn't move the window")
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

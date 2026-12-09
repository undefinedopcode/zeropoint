package zeropoint

import (
	"fmt"
	"image"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// fakeTerm is a TermEngine holding a screen the test writes.
type fakeTerm struct {
	cols, rows   int
	cellW, cellH float32
	lines        []string
	fg, bg       Color
	keys         []TermKey
	pastes       []string
	scrolled     int
	focused      bool
	title        string
	exited       bool
	dirty        bool
	updates      int
	wake         func()
	mouse        []TermMouse
	tracking     bool     // the program has the mouse
	autoscroll   int      // what drags report
	selection    string   // what Selection returns
	cellBg       Color    // every cell's background
	cellAttrs    TermAttr // and attributes
	images       []TermImage
	scroll       TermScroll
	links        map[[2]int]string // OSC 8 links by cell
	effects      []TermEffect
	colors       TermColors
	imageWake    time.Time
}

func (f *fakeTerm) Update(s *TermScreen) {
	f.updates++
	if s.Cols != f.cols || s.Rows != f.rows {
		s.SetSize(f.cols, f.rows)
		f.dirty = true
	}
	s.Fg, s.Bg, s.Title, s.Exited = f.fg, f.bg, f.title, f.exited
	s.Cursor = TermCursor{X: 0, Y: 0, Visible: true}
	s.Images, s.Wake, s.Scroll = f.images, f.imageWake, f.scroll
	s.Effects = append(s.Effects, f.effects...)
	f.effects = nil
	if !f.dirty {
		return
	}
	f.dirty = false
	for y := range f.rows {
		row := s.Row(y)
		var want []TermCell
		if y < len(f.lines) {
			for _, r := range f.lines[y] {
				c := TermCell{Text: string(r)}
				if r >= 0x1100 && (r <= 0x115f || r >= 0x2e80 && r < 0xa4d0 || r >= 0x1f300) {
					c.Attrs = TermWide
					want = append(want, c, TermCell{})
					continue
				}
				want = append(want, c)
			}
		}
		for x := range row {
			nc := TermCell{}
			if x < len(want) {
				nc = want[x]
			}
			nc.Bg = f.cellBg
			if nc.Text != "" {
				nc.Attrs |= f.cellAttrs
			}
			if f.links[[2]int{x, y}] != "" {
				nc.Attrs |= TermLink
			}
			if row[x] != nc {
				row[x] = nc
				s.Dirty[y] = true
			}
		}
	}
}
func (f *fakeTerm) Resize(cols, rows int, cw, ch float32) {
	f.cols, f.rows, f.cellW, f.cellH = cols, rows, cw, ch
}
func (f *fakeTerm) SetColors(c TermColors) { f.fg, f.bg, f.colors = c.Fg, c.Bg, c }
func (f *fakeTerm) Key(k TermKey)          { f.keys = append(f.keys, k) }
func (f *fakeTerm) Paste(s string)         { f.pastes = append(f.pastes, s) }
func (f *fakeTerm) Focus(in bool)          { f.focused = in }
func (f *fakeTerm) Scroll(n int) {
	f.scrolled += n
	f.scroll.Offset = max(0, min(f.scroll.Offset+n, f.scroll.Total-f.scroll.Len))
}
func (f *fakeTerm) Notify(wake func()) { f.wake = wake }
func (f *fakeTerm) Selection() string  { return f.selection }
func (f *fakeTerm) LinkAt(col, row int) string {
	return f.links[[2]int{col, row}]
}
func (f *fakeTerm) Mouse(m TermMouse) TermMouseResult {
	f.mouse = append(f.mouse, m)
	if f.tracking && m.Mods&ModShift == 0 {
		return TermMouseResult{Reported: true}
	}
	if m.Action == TermMouseMove && m.Held || m.Action == TermMouseTick {
		return TermMouseResult{Autoscroll: f.autoscroll}
	}
	return TermMouseResult{}
}
func (f *fakeTerm) write(y int, s string) {
	for len(f.lines) <= y {
		f.lines = append(f.lines, "")
	}
	f.lines[y] = s
	f.dirty = true
	f.wake()
}

func termHarness(t *testing.T) (*harness, *fakeTerm) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).W(Px(400)).H(Px(200)).Padding(4)).Align(Start))
	h.frame()
	return h, ft
}

func TestTerminalGrid(t *testing.T) {
	h, ft := termHarness(t)
	n := h.node("term")
	ts := n.term
	if ts == nil || ts.cellW <= 0 || ts.cellH <= 0 {
		t.Fatalf("no metrics: %+v", ts)
	}
	if want := int(392 / ts.cellW); ft.cols != want || ft.rows != int(192/ts.cellH) {
		t.Fatalf("grid %dx%d, want %dx%d (cell %vx%v)", ft.cols, ft.rows, want, int(192/ts.cellH), ts.cellW, ts.cellH)
	}
	if ft.cellW != ts.cellW || ft.wake == nil || ft.bg.A != 1 {
		t.Fatalf("engine told %v, wake %v, bg %+v", ft.cellW, ft.wake != nil, ft.bg)
	}

	// Output wakes the window; only the changed row is rebuilt.
	ft.write(0, "hello")
	ft.write(1, "world")
	if !h.w.termWake.Load() {
		t.Fatal("no wake")
	}
	h.w.sync()
	h.frame()
	if got := joinCells(ts.screen.Row(0)); got != "hello" {
		t.Fatalf("row 0 %q", got)
	}
	if len(ts.rowCache[0].glyphs) != 5 || len(ts.rowCache[1].glyphs) != 5 {
		t.Fatalf("glyphs %d, %d", len(ts.rowCache[0].glyphs), len(ts.rowCache[1].glyphs))
	}
	row1 := &ts.rowCache[1].glyphs[0]
	ft.write(0, "hellO")
	h.w.sync()
	h.frame()
	if &ts.rowCache[1].glyphs[0] != row1 {
		t.Fatal("unchanged row rebuilt")
	}
	// Each glyph's ink is inside its own cell.
	for i, g := range ts.rowCache[0].glyphs {
		x0, x1 := float32(i)*ts.cellW, float32(i+1)*ts.cellW
		if g.Rect.X < x0-1 || g.Rect.X+g.Rect.W > x1+1 || g.Rect.Y < -1 || g.Rect.Y+g.Rect.H > ts.cellH+1 {
			t.Fatalf("glyph %d at %+v, cell %v..%v x %v", i, g.Rect, x0, x1, ts.cellH)
		}
	}
	// Drawn offset into the element's content box.
	drawn := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y >= n.abs.Y+4-1 && g.Rect.Y < n.abs.Y+4+ts.cellH && g.Rect.X >= n.abs.X+4-1 {
			drawn++
		}
	}
	if drawn != 5 {
		t.Fatalf("%d glyphs drawn in row 0", drawn)
	}

	// Title and exit events.
	h.events()
	ft.title, ft.exited = "vim", true
	h.w.dirty = true
	h.frame()
	var title, exited bool
	for _, e := range h.events() {
		switch e := e.(type) {
		case TerminalTitle:
			title = e.Title == "vim" && e.ID == "term"
		case TerminalExited:
			exited = e.ID == "term"
		}
	}
	if !title || !exited {
		t.Fatalf("title %v, exited %v", title, exited)
	}
}

func TestTerminalFit(t *testing.T) {
	h, ft := termHarness(t)
	ts := h.node("term").term
	// A wide character spans two cells; anything drawn wider than its
	// cells is scaled to fit and centred.
	ft.write(0, "a漢bwmWy")
	ft.write(1, "⚙✔★🙂⇒∑λ")
	h.w.sync()
	h.frame()
	for y := range 2 {
		cells := ts.screen.Row(y)
		x := 0
		for x < len(cells) && cells[x].Text != "" {
			span := 1
			if cells[x].Attrs&TermWide != 0 {
				span = 2
			}
			c := &frameCtx{text: testText}
			v := ts.fit(c, cells[x].Text, 0, span)
			ink, ok := ts.ink(c, testText.Shape(cells[x].Text, v.st))
			avail := ts.cellW * float32(span)
			if !ok {
				t.Errorf("%q: no ink", cells[x].Text)
			} else if x0, y0 := v.dx+ink.X, v.dy+ink.Y; !ts.fromPrimary(testText.Shape(cells[x].Text, v.st)) && (x0 < -1 || y0 < -1 || x0+ink.W > avail+1 || y0+ink.H > ts.cellH+1) {
				t.Errorf("%q: ink %v,%v %vx%v outside %d cells of %vx%v", cells[x].Text, x0, y0, ink.W, ink.H, span, ts.cellW, ts.cellH)
			}
			if strings.ContainsAny(cells[x].Text, "abwmWy") && (v.st != ts.metricsKey || v.dy != ts.base-float32(math.Round(float64(testText.Shape(cells[x].Text, v.st).Ascent)))) {
				t.Errorf("%q from the primary font moved or resized: %+v", cells[x].Text, v)
			}
			if strings.ContainsAny(cells[x].Text, "⇒∑λ") && v.st.Size < ts.metricsKey.Size*0.7 {
				t.Errorf("%q shrunk to %v of %v", cells[x].Text, v.st.Size, ts.metricsKey.Size)
			}
			x += span
		}
	}
	for _, g := range ts.rowCache[1].glyphs {
		if g.Rect.X < -1 || g.Rect.X+g.Rect.W > ts.cellW*float32(ts.screen.Cols)+1 {
			t.Errorf("glyph outside the row: %+v", g.Rect)
		}
	}
}

func TestTerminalBoxDrawing(t *testing.T) {
	h, ft := termHarness(t)
	ts := h.node("term").term
	ft.write(0, "┌─┬╥╔═╗╭╮")
	ft.write(1, "│█▌░▚┃┇╳ ")
	ft.write(2, "│ab⇒│")
	h.w.sync()
	h.frame()
	if n := len(ts.rowCache[0].glyphs) + len(ts.rowCache[1].glyphs); n != 0 {
		t.Fatalf("%d glyphs for shapes", n)
	}
	deco := ts.rowCache[0].deco
	if len(deco) < 9 {
		t.Fatalf("%d quads", len(deco))
	}
	// Horizontal lines reach both edges of their cells, so they join.
	var span [2]float32
	span[0] = 1e9
	for _, q := range deco {
		if q.Segment || q.Rect.H > ts.line*3 {
			continue
		}
		if q.Rect.X >= ts.cellW && q.Rect.X+q.Rect.W <= 2*ts.cellW { // the ─ cell
			span[0], span[1] = min(span[0], q.Rect.X), max(span[1], q.Rect.X+q.Rect.W)
		}
	}
	if span[0] != ts.cellW || span[1] != 2*ts.cellW {
		t.Fatalf("─ spans %v, cell %v..%v", span, ts.cellW, 2*ts.cellW)
	}
	// Shapes before text survive the text being fitted.
	for _, col := range []int{0, 4} { // each │ covers its cell top to bottom
		y0, y1 := float32(1e9), float32(-1e9)
		for _, q := range ts.rowCache[2].deco {
			if q.Rect.X >= float32(col)*ts.cellW && q.Rect.X < float32(col+1)*ts.cellW {
				y0, y1 = min(y0, q.Rect.Y), max(y1, q.Rect.Y+q.Rect.H)
			}
		}
		if y0 != 0 || y1 != ts.cellH {
			t.Fatalf("│ in column %d covers %v..%v of %v", col, y0, y1, ts.cellH)
		}
	}
	// The full block fills its cell exactly.
	found := false
	for _, q := range ts.rowCache[1].deco {
		if q.Rect == (render.Rect{X: ts.cellW, W: ts.cellW, H: ts.cellH}) {
			found = true
		}
	}
	if !found {
		t.Fatal("no full block")
	}
	// Every box drawing, block and Powerline character draws something.
	for r := rune(0x2500); r <= 0xe0b7; r++ {
		if !isShape(r) {
			continue
		}
		var l render.List
		if !ts.drawShape(&l, r, 0, Hex("#fff")) || len(l.Quads) == 0 {
			t.Errorf("%U drew nothing", r)
		}
		for _, q := range l.Quads {
			if !q.Segment && (q.Rect.X < 0 || q.Rect.Y < 0 || q.Rect.X+q.Rect.W > ts.cellW+0.01 || q.Rect.Y+q.Rect.H > ts.cellH+0.01) {
				t.Errorf("%U outside its cell: %+v", r, q.Rect)
				break
			}
		}
	}
	// A round cap's flat side fills the cell's edge, top to bottom, where
	// the segment beside it meets it, and its round side reaches the
	// other edge in the middle.
	for _, r := range []rune{0xe0b4, 0xe0b6} {
		var l render.List
		ts.drawShape(&l, r, 0, Hex("#fff"))
		flat, round := float32(0), false
		for _, q := range l.Quads {
			if q.Fill.A < 0.99 {
				continue
			}
			if (r == 0xe0b4 && q.Rect.X == 0) || (r == 0xe0b6 && q.Rect.X+q.Rect.W == ts.cellW) {
				flat += q.Rect.H
			}
			if q.Rect.W >= ts.cellW-1 {
				round = true
			}
		}
		if flat < ts.cellH-2 || !round {
			t.Errorf("%U: flat edge %v of %v, reaches across %v", r, flat, ts.cellH, round)
		}
	}
}

func TestTerminalInput(t *testing.T) {
	h, ft := termHarness(t)
	n := h.node("term")
	h.click(n)
	if h.w.focus != n || !ft.focused {
		t.Fatalf("focus %v, engine focused %v", h.w.focus == n, ft.focused)
	}
	h.w.handle(platform.KeyEvent{Keysym: 'a', Unshifted: 'a', Code: 30, Text: "a", Pressed: true})
	h.w.handle(platform.KeyEvent{Keysym: 'a', Unshifted: 'a', Code: 30})
	h.w.handle(platform.KeyEvent{Keysym: uint32(KeyTab), Code: 15, Text: "\t", Pressed: true})
	if len(ft.keys) != 3 || ft.keys[0].Text != "a" || ft.keys[0].Code != 30 || ft.keys[1].Action != TermRelease || ft.keys[2].Key != KeyTab {
		t.Fatalf("keys %+v", ft.keys)
	}
	if h.w.focus != n {
		t.Fatal("Tab moved focus out of the terminal")
	}
	h.sys.clipboard = "pasted"
	h.w.handle(platform.KeyEvent{Keysym: 'V', Code: 47, Pressed: true, Mods: uint32(ModCtrl | ModShift)})
	if len(ft.pastes) != 1 || ft.pastes[0] != "pasted" || len(ft.keys) != 3 {
		t.Fatalf("pastes %q, keys %d", ft.pastes, len(ft.keys))
	}
	h.w.handle(platform.KeyEvent{Keysym: uint32(KeyPageUp), Code: 104, Pressed: true, Mods: uint32(ModShift)})
	if ft.scrolled >= 0 {
		t.Fatalf("scrolled %d", ft.scrolled)
	}
	ft.scrolled = 0
	h.over(n)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerScroll, ScrollY: -3 * n.term.cellH, Source: platform.SourceWheel})
	if ft.scrolled != -3 {
		t.Fatalf("wheel scrolled %d", ft.scrolled)
	}
}

func TestTerminalMouse(t *testing.T) {
	h, ft := termHarness(t)
	n := h.node("term")
	ts := n.term
	cw, ch := ts.cellW/h.w.scale, ts.cellH/h.w.scale // logical
	gx, gy := ts.ox/h.w.scale, ts.oy/h.w.scale
	at := func(col, row float32) { h.at(gx+(col+0.5)*cw, gy+(row+0.5)*ch) }

	// A drag selects: press, moves (held, even outside the grid), release.
	at(2, 1)
	h.press()
	if h.w.focus != n {
		t.Fatal("press didn't focus the terminal")
	}
	at(5, 3)
	ft.selection = "picked"
	h.at(gx+400, gy+8*ch) // past the right and bottom edges
	h.release()
	var m []TermMouse
	for _, e := range ft.mouse {
		if e.Action != TermMouseMove || e.Held {
			m = append(m, e) // not hover
		}
	}
	if len(m) != 4 || m[0].Action != TermMousePress || m[0].Col != 2 || m[0].Row != 1 ||
		m[1].Action != TermMouseMove || !m[1].Held || m[1].Col != 5 || m[1].Row != 3 ||
		m[2].Col != ts.cols-1 || m[2].Row != min(8, ts.rows-1) || m[2].X <= float32(ts.cols)*ts.cellW ||
		m[3].Action != TermMouseRelease {
		t.Fatalf("mouse %+v", m)
	}
	if h.sys.primary != "picked" {
		t.Fatalf("primary %q", h.sys.primary)
	}
	for _, e := range h.events() {
		if _, ok := e.(Click); ok {
			t.Fatal("a drag on a terminal clicked")
		}
	}

	// Ctrl+Shift+C copies; the engine doesn't see the key.
	keys := len(ft.keys)
	h.w.handle(platform.KeyEvent{Keysym: 'C', Code: 46, Pressed: true, Mods: uint32(ModCtrl | ModShift)})
	h.w.handle(platform.KeyEvent{Keysym: 'C', Code: 46, Mods: uint32(ModCtrl | ModShift)})
	if h.sys.clipboard != "picked" || len(ft.keys) != keys {
		t.Fatalf("clipboard %q, keys %d", h.sys.clipboard, len(ft.keys)-keys)
	}

	// The middle button pastes the primary selection.
	ft.mouse = nil
	at(1, 1)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonMiddle})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonMiddle})
	if len(ft.pastes) != 1 || ft.pastes[0] != "picked" {
		t.Fatalf("pastes %q", ft.pastes)
	}

	// A program that tracks the mouse gets the middle button instead, and
	// motion with no button held.
	ft.tracking, ft.mouse = true, nil
	at(1, 1)
	h.w.handle(platform.PointerEvent{Kind: platform.PointerPress, Button: platform.ButtonMiddle})
	h.w.handle(platform.PointerEvent{Kind: platform.PointerRelease, Button: platform.ButtonMiddle})
	at(3, 2)
	if len(ft.pastes) != 1 {
		t.Fatalf("pasted while the program had the mouse: %q", ft.pastes)
	}
	if last := ft.mouse[len(ft.mouse)-1]; last.Action != TermMouseMove || last.Held || last.Col != 3 || last.Row != 2 {
		t.Fatalf("hover %+v", last)
	}
	// ...and a release there doesn't replace the primary selection.
	ft.selection = "other"
	h.press()
	h.release()
	if h.sys.primary != "picked" {
		t.Fatalf("primary %q", h.sys.primary)
	}

	// Dragging past an edge ticks until the engine stops asking.
	ft.tracking, ft.autoscroll, ft.mouse = false, -1, nil
	at(2, 1)
	h.press()
	h.at(gx+2*cw, gy-20)
	start := time.Now()
	ticks := func() (n int) {
		for _, m := range ft.mouse {
			if m.Action == TermMouseTick {
				n++
			}
		}
		return
	}
	h.w.paintFrame(start)
	if ticks() != 0 || h.w.wakeAt.IsZero() {
		t.Fatalf("ticked at once, or no wake: %d %v", ticks(), h.w.wakeAt)
	}
	h.w.paintFrame(start.Add(termTick))
	h.w.paintFrame(start.Add(2 * termTick))
	if ticks() != 2 {
		t.Fatalf("%d ticks", ticks())
	}
	ft.autoscroll = 0
	h.w.paintFrame(start.Add(3 * termTick))
	h.w.paintFrame(start.Add(4 * termTick))
	if ticks() != 3 || !h.w.wakeAt.IsZero() && h.w.drag.autoscroll != 0 {
		t.Fatalf("%d ticks after stopping; autoscroll %d", ticks(), h.w.drag.autoscroll)
	}
	h.release()
}

func TestTerminalImages(t *testing.T) {
	h, ft := termHarness(t)
	img := func(c byte) *ImageData { return NewImageRGBA(1, 1, []byte{c, 0, 0, 255}) }
	under, mid, over := img(1), img(2), img(3)
	ft.images = []TermImage{
		{Image: under, SrcW: 1, SrcH: 1, X: 0, Y: 0, W: 20, H: 20, Layer: TermImageBelowBackground},
		{Image: mid, SrcW: 1, SrcH: 1, X: 10, Y: 5, W: 20, H: 20, Layer: TermImageBelowText},
		{Image: over, SrcW: 1, SrcH: 1, X: 0, Y: 0, W: 20, H: 20, Layer: TermImageAboveText},
	}
	ft.imageWake = h.now.Add(time.Hour + 50*time.Millisecond)
	ft.write(0, "hi")
	h.w.sync()
	h.frame()

	// Under the cells, then between their backgrounds and the text, then
	// over it; placed from the grid's top left.
	l := &h.w.list
	var order []string
	for _, b := range l.Batches {
		switch b.Kind {
		case render.KindImage:
			im := l.Images[b.Start]
			order = append(order, fmt.Sprint("img", im.Src.Pix[0]))
			if im.Src.Pix[0] == 2 {
				n := h.node("term")
				if im.Rect.X != n.term.ox+10 || im.Rect.Y != n.term.oy+5 || im.Rect.W != 20 {
					t.Fatalf("placed at %+v (grid at %v,%v)", im.Rect, n.term.ox, n.term.oy)
				}
			}
		case render.KindGlyph:
			if len(order) == 0 || order[len(order)-1] != "text" {
				order = append(order, "text")
			}
		}
	}
	if got := strings.Join(order, " "); !strings.Contains(got, "img1 img2 text img3") {
		t.Fatalf("order %q", got)
	}
	// An animation's next frame wakes the window.
	if h.w.wakeAt.IsZero() || h.w.wakeAt.After(ft.imageWake) {
		t.Fatalf("wake %v, want by %v", h.w.wakeAt, ft.imageWake)
	}
}

func TestTerminalScrollbar(t *testing.T) {
	h, ft := termHarness(t)
	n := h.node("term")
	ts := n.term
	h.frame()
	if !ts.track.Empty() {
		t.Fatal("a scrollbar with no history")
	}

	// Output following the bottom doesn't show it; scrolling back does,
	// for a moment.
	ft.scroll = TermScroll{Total: 200, Offset: 150, Len: 50}
	h.w.dirty = true
	h.paint()
	if n.barAlpha.to != 0 {
		t.Fatal("shown by output")
	}
	ft.Scroll(-10)
	h.w.dirty = true
	h.paint()
	if n.barAlpha.to != 1 {
		t.Fatal("not shown on scrolling back")
	}
	ft.Scroll(10)
	h.w.dirty = true
	h.paint()
	if ts.track.Empty() || ts.thumb.Y+ts.thumb.H < ts.track.Y+ts.track.H-1 {
		t.Fatalf("thumb %+v on track %+v", ts.thumb, ts.track)
	}
	if want := ts.track.H / 4; ts.thumb.H < want-1 || ts.thumb.H > want+1 {
		t.Fatalf("thumb length %v, want %v", ts.thumb.H, want)
	}
	h.frame()
	h.frame()
	if n.barAlpha.cur > 0.01 {
		t.Fatalf("still shown: %v", n.barAlpha.cur)
	}
	// Near the edge shows it again.
	sc := h.w.scale
	h.at((ts.track.X+ts.track.W/2)/sc, (ts.track.Y+ts.track.H/2)/sc)
	h.frame()
	if n.barAlpha.cur < 0.99 {
		t.Fatalf("not shown near the edge: %v", n.barAlpha.cur)
	}

	// Pressing the track's top jumps there; dragging down follows.
	h.at((ts.track.X+ts.track.W/2)/sc, (ts.track.Y+2)/sc)
	h.press()
	if ft.scroll.Offset != 0 || !n.barHeld {
		t.Fatalf("offset %d after pressing the top", ft.scroll.Offset)
	}
	h.frame()
	span := ts.track.H - ts.thumb.H
	h.at((ts.track.X+ts.track.W/2)/sc, (ts.track.Y+2+span/2)/sc)
	if ft.scroll.Offset < 70 || ft.scroll.Offset > 80 {
		t.Fatalf("offset %d halfway down", ft.scroll.Offset)
	}
	h.release()
	if n.barHeld {
		t.Fatal("still held")
	}
	for _, m := range ft.mouse {
		if m.Action != TermMouseMove {
			t.Fatalf("the program got %+v", m)
		}
	}

	// Hidden, or on the alternate screen (no history): none.
	ft.scroll = TermScroll{Total: 50, Offset: 0, Len: 50}
	h.w.dirty = true
	h.frame()
	if !ts.track.Empty() {
		t.Fatal("a scrollbar on the alternate screen")
	}
}

func TestTerminalCursorBlink(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).CursorBlink(TermBlinkOn).W(Px(400)).H(Px(200))).Align(Start))
	h.frame()
	n := h.node("term")
	h.click(n)
	if !n.term.focused {
		t.Fatal("not focused")
	}
	quads := func(at time.Duration) int {
		h.now = n.term.blinkStart.Add(at)
		h.w.dirty = true
		h.paint()
		return len(h.w.list.Quads)
	}
	on, off, on2 := quads(100*time.Millisecond), quads(termBlink+100*time.Millisecond), quads(2*termBlink+100*time.Millisecond)
	if on != off+1 || on2 != on {
		t.Fatalf("quads on %d, off %d, on again %d", on, off, on2)
	}
	if want := n.term.blinkStart.Add(3 * termBlink); !h.w.wakeAt.Equal(want) {
		t.Fatalf("wake %v, want %v", h.w.wakeAt, want)
	}
	// Typing restarts it solid.
	quads(termBlink + 100*time.Millisecond)
	h.key('a', "a", 0)
	if got := quads(100 * time.Millisecond); got != on {
		t.Fatalf("quads after typing %d, want %d", got, on)
	}
}

func TestTerminalLinks(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"https://example.com/a.", "https://example.com/a"},
		{"(see https://en.wikipedia.org/wiki/Go_(game))", "https://en.wikipedia.org/wiki/Go_(game)"},
		{"(https://example.com/x)", "https://example.com/x"},
		{"mail mailto:me@example.com,", "mailto:me@example.com"},
	} {
		u := urlRE.FindString(c.in)
		if got := u[:len(u)-trimURL(u)]; got != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}

	h, ft := termHarness(t)
	n := h.node("term")
	ts := n.term
	ft.write(0, "go to https://example.com/x. now")
	ft.write(1, "漢 http://a.b/c")
	ft.write(2, "docs here")
	ft.links = map[[2]int]string{{0, 2}: "https://docs/", {1, 2}: "https://docs/", {2, 2}: "https://docs/", {3, 2}: "https://docs/"}
	ft.dirty = true
	h.w.sync()
	h.frame()
	for _, c := range []struct {
		col, row int
		url      string
		from, to int
	}{
		{8, 0, "https://example.com/x", 6, 27},
		{27, 0, "", 0, 0}, // the full stop
		{1, 0, "", 0, 0},
		{4, 1, "http://a.b/c", 3, 15}, // after a wide character
		{2, 2, "https://docs/", 0, 4}, // the program's own
		{5, 2, "", 0, 0},
	} {
		l, ok := ts.linkAt(c.col, c.row, false, nil)
		if ok != (c.url != "") || l.url != c.url || ok && (l.from != c.from || l.to != c.to) {
			t.Errorf("at %d,%d: %+v %v", c.col, c.row, l, ok)
		}
	}

	// Ctrl over a link underlines it; Ctrl+click reports it, and the
	// program doesn't get the click.
	cell := func(col, row int) {
		h.at((ts.ox+(float32(col)+0.5)*ts.cellW)/h.w.scale, (ts.oy+(float32(row)+0.5)*ts.cellH)/h.w.scale)
	}
	cell(10, 0)
	if ts.link.url != "" {
		t.Fatal("a link without Ctrl")
	}
	h.w.handle(platform.KeyEvent{Keysym: uint32(linkKey()), Pressed: true})
	if ts.link.url != "https://example.com/x" {
		t.Fatalf("hovered %+v", ts.link)
	}
	h.sys.mods = uint32(appMods(ModCtrl))
	h.events()
	ft.mouse = nil
	h.press()
	h.release()
	var got []TerminalLink
	for _, e := range h.events() {
		if l, ok := e.(TerminalLink); ok {
			got = append(got, l)
		}
	}
	if len(got) != 1 || got[0].URL != "https://example.com/x" || got[0].Button != ButtonLeft {
		t.Fatalf("events %+v", got)
	}
	for _, m := range ft.mouse {
		if m.Action == TermMousePress {
			t.Fatal("the program got the click")
		}
	}
	h.sys.mods = 0
	h.w.handle(platform.KeyEvent{Keysym: uint32(linkKey())})
	if ts.link.url != "" {
		t.Fatal("still underlined")
	}
}

func TestTerminalEffects(t *testing.T) {
	ft := &fakeTerm{}
	view := func(clip bool) *El {
		return Col(Terminal(&DarkTheme, "term", ft).VisualBell(true).ClipboardWrite(clip).W(Px(400)).H(Px(200))).Align(Start)
	}
	h := newHarness(t, view(true))
	h.frame()
	h.events()
	ft.effects = []TermEffect{TerminalBell{}, TerminalCwd{Dir: "/tmp"}, TerminalClipboard{Text: "hi"}}
	h.w.dirty = true
	h.paint()
	evs := h.events()
	if b := only[TerminalBell](evs); len(b) != 1 || b[0].ID != "term" {
		t.Fatalf("bell %+v", evs)
	}
	if c := only[TerminalCwd](evs); len(c) != 1 || c[0] != (TerminalCwd{ID: "term", Dir: "/tmp"}) {
		t.Fatalf("cwd %+v", c)
	}
	if c := only[TerminalClipboard](evs); len(c) != 1 || !c[0].Set || h.sys.clipboard != "hi" {
		t.Fatalf("clipboard %+v %q", c, h.sys.clipboard)
	}
	// The flash: the default foreground over the terminal, fading.
	flash := func() float32 {
		for _, q := range h.w.list.Quads {
			if q.Rect.W >= 400 && q.Fill == ft.fg.r() {
				return q.Opacity
			}
		}
		return 0
	}
	if a := flash(); a < 0.1 {
		t.Fatalf("no flash: %v", a)
	}
	h.frame()
	if a := flash(); a != 0 {
		t.Fatalf("still flashing: %v", a)
	}

	// Clipboard writes off: reported, not set.
	h.show(view(false))
	h.events()
	ft.effects = []TermEffect{TerminalClipboard{Text: "secret"}}
	h.w.dirty = true
	h.paint()
	if c := only[TerminalClipboard](h.events()); len(c) != 1 || c[0].Set || h.sys.clipboard != "hi" {
		t.Fatalf("clipboard %+v %q", c, h.sys.clipboard)
	}
}

func TestTerminalColors(t *testing.T) {
	// Contrast: black on white is 21; a dark grey on black gets lifted
	// to the ratio, keeping its hue.
	if r := Hex("#000000").Contrast(Hex("#ffffff")); math.Abs(r-21) > 0.01 {
		t.Fatalf("contrast %v", r)
	}
	dim := Hex("#202a40")
	got := withContrast(dim, Hex("#000000"), 4.5)
	if r := got.Contrast(Hex("#000000")); r < 4.5 || r > 4.7 {
		t.Fatalf("lifted to %v (%s)", r, got.Hex())
	}
	if h0, _, _ := dim.HSV(); func() bool { h, _, _ := got.HSV(); return math.Abs(h-h0) > 1 }() {
		t.Fatalf("hue moved: %s → %s", dim.Hex(), got.Hex())
	}
	if withContrast(Hex("#ffffff"), Hex("#000000"), 4.5) != Hex("#ffffff") {
		t.Fatal("changed a color that was fine")
	}

	cs := ColorScheme{Name: "s", Foreground: Hex("#c0c0c0"), Background: Hex("#102030"), Cursor: Hex("#ff00ff"), Selection: Hex("#334455")}
	cs.Palette[1] = Hex("#aa0000")
	ft := &fakeTerm{}
	view := func(spacing float32) *El {
		return Col(Terminal(&DarkTheme, "term", ft).Scheme(cs).BoldBright(true).BgOpacity(0.5).LineSpacing(spacing).
			W(Px(400)).H(Px(200))).Align(Start)
	}
	h := newHarness(t, view(1))
	h.frame()
	ts := h.node("term").term
	if c := ft.colors; c.Fg != cs.Foreground || c.Bg != cs.Background || c.Cursor != cs.Cursor || c.Palette[1] != cs.Palette[1] || !c.BoldBright {
		t.Fatalf("engine got %+v", c)
	}
	// The default background at half opacity.
	found := false
	for _, q := range h.w.list.Quads {
		if q.Rect.W >= 400 && q.Fill == cs.Background.WithAlpha(0.5).r() {
			found = true
		}
	}
	if !found {
		t.Fatal("no translucent background")
	}
	// The scheme's selection color.
	cell := TermCell{Text: "a", Attrs: TermSelected}
	if got := ts.cellBg(&cell); got != cs.Selection {
		t.Fatalf("selection %s", got.Hex())
	}
	// Line spacing makes taller cells.
	h1 := ts.cellH
	h.show(view(1.5))
	h.frame()
	if want := float32(math.Round(float64(h1 * 1.5))); math.Abs(float64(ts.cellH-want)) > 1 {
		t.Fatalf("cell height %v, want about %v", ts.cellH, want)
	}
}

func TestTerminalMarginAndPaste(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).PasteTrim(true).PasteConfirm(true).W(Px(400)).H(Px(200)).Padding(8)).Align(Start))
	h.frame()
	ts := h.node("term").term
	if _, ok := ts.edgeBg(); ok {
		t.Fatal("a margin color with nothing on screen")
	}
	// A full-screen program paints everything blue but one corner cell.
	blue := Hex("#223366")
	sc := &ts.screen
	for i := range sc.Cells {
		sc.Cells[i].Bg = blue
	}
	sc.Cells[0].Bg = Color{}
	if c, ok := ts.edgeBg(); !ok || c != blue {
		t.Fatalf("edge %v %v", c, ok)
	}
	// Half the edge: not.
	for x := range sc.Cols {
		sc.Row(0)[x].Bg, sc.Row(sc.Rows - 1)[x].Bg = Color{}, Color{}
	}
	if _, ok := ts.edgeBg(); ok && sc.Cols > sc.Rows {
		t.Fatal("a margin color from part of the edge")
	}
	// An editor's: its background, but a cursor line along the top, a
	// status line and a message bar along the foot.
	for i := range sc.Cells {
		sc.Cells[i].Bg = blue
	}
	line, status := Hex("#334477"), Hex("#eeeeee")
	for x := range sc.Cols {
		sc.Row(0)[x].Bg, sc.Row(sc.Rows - 2)[x].Bg = line, status
	}
	sc.Row(sc.Rows - 1)[0].Bg = Color{}
	if c, ok := ts.edgeBg(); !ok || c != blue {
		t.Fatalf("an editor's edge %v %v", c, ok)
	}

	// Pastes: trailing newlines go; more than one line waits for the app.
	n := h.node("term")
	h.click(n)
	h.events()
	h.sys.clipboard = "ls -l\n\n"
	h.key('V', "V", ModCtrl|ModShift)
	h.sys.clipboard = "rm a\nrm b\n"
	h.key('V', "V", ModCtrl|ModShift)
	if strings.Join(ft.pastes, "|") != "ls -l" {
		t.Fatalf("pasted %q", ft.pastes)
	}
	if p := only[TerminalPaste](h.events()); len(p) != 1 || p[0].Text != "rm a\nrm b" {
		t.Fatalf("held back %+v", p)
	}
}

func TestTerminalHiddenAndPreview(t *testing.T) {
	ft := &fakeTerm{cols: 20, rows: 4, lines: []string{"hello world", "", "x"}, fg: Hex("#c0c0c0"), bg: Hex("#101820"), dirty: true}
	view := func(hidden bool) *El {
		return Col(
			Terminal(&DarkTheme, "term", ft).W(Px(200)).H(Px(80)).Hidden(hidden),
			TerminalPreview(&DarkTheme, ft).ID("pv").W(Px(100)).H(Px(40)),
		).Align(Start)
	}
	h := newHarness(t, view(true))
	h.frame()
	h.events()

	// Hidden, it still reports.
	ft.title = "vim"
	ft.effects = []TermEffect{TerminalBell{}}
	h.w.dirty = true
	h.frame()
	evs := h.events()
	if ti := only[TerminalTitle](evs); len(ti) != 1 || ti[0].Title != "vim" || len(only[TerminalBell](evs)) != 1 {
		t.Fatalf("hidden terminal events %v", evs)
	}

	// The preview draws text bars in the text color, and only reads.
	resizes := ft.cellW
	fg := ft.fg.WithAlpha(0.8).r()
	bars := func() (n int) {
		pv := h.node("pv")
		for _, q := range h.w.list.Quads {
			if q.Fill == fg && pv.abs.X <= q.Rect.X && q.Rect.X+q.Rect.W <= pv.abs.X+pv.abs.W+0.01 {
				n++
			}
		}
		return n
	}
	if n := bars(); n != 2 { // "hello world" joined, and "x"
		t.Fatalf("%d bars", n)
	}
	updates := ft.updates
	h.w.dirty = true
	h.frame()
	if ft.updates != updates+1 || ft.cellW != resizes {
		t.Fatalf("updates %d → %d, cell width %v → %v", updates, ft.updates, resizes, ft.cellW)
	}

	// New text: the preview follows.
	ft.lines = []string{"hello world", "one two", "x"}
	ft.dirty = true
	h.w.dirty = true
	h.frame()
	if n := bars(); n != 3 {
		t.Fatalf("%d bars after output", n)
	}

	// Shown, the Terminal draws its rows once (no double update).
	h.show(view(false))
	h.frame()
	updates = ft.updates
	h.w.dirty = true
	h.frame()
	if ft.updates != updates+1 {
		t.Fatalf("updates per frame %d", ft.updates-updates)
	}
}

func TestHiddenTerminalColors(t *testing.T) {
	ft := &fakeTerm{cols: 10, rows: 2}
	cs := ColorScheme{Foreground: Hex("#c0c0c0"), Background: Hex("#102030")}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).Scheme(cs).Hidden(true)))
	h.frame()
	if ft.colors.Bg != cs.Background {
		t.Fatalf("hidden terminal colors %+v", ft.colors)
	}
}

func TestTerminalActivity(t *testing.T) {
	ft := &fakeTerm{cols: 10, rows: 2}
	view := func(hidden bool) *El {
		return Stack(Col(Terminal(&DarkTheme, "term", ft)).Hidden(hidden)) // hidden by an ancestor
	}
	h := newHarness(t, view(true))
	ft.lines, ft.dirty = []string{"out 1"}, true
	h.frame() // in the grace period: a shell starting
	if a := only[TerminalActivity](h.events()); len(a) != 0 {
		t.Fatalf("activity while starting: %+v", a)
	}
	h.now = h.now.Add(activityGrace)
	ft.lines, ft.dirty = []string{"out"}, true
	h.w.termWake.Store(true)
	h.frame()
	ft.lines, ft.dirty = []string{"out 2"}, true
	h.frame()
	if a := only[TerminalActivity](h.events()); len(a) != 1 || a[0].ID != "term" {
		t.Fatalf("hidden output: %+v, want one", a)
	}
	// Shown, then hidden again: reported again.
	h.show(view(false))
	ft.lines, ft.dirty = []string{"out 3"}, true
	h.frame()
	if a := only[TerminalActivity](h.events()); len(a) != 0 {
		t.Fatalf("visible output reported: %+v", a)
	}
	h.show(view(true))
	ft.lines, ft.dirty = []string{"out 4"}, true
	h.frame()
	if a := only[TerminalActivity](h.events()); len(a) != 1 {
		t.Fatalf("hidden again: %+v", a)
	}
}

func TestContrastOnlyOnDefaultBg(t *testing.T) {
	sc := &TermScreen{Bg: Hex("#101010")}
	if !onDefaultBg(&TermCell{Fg: Hex("#202060")}, sc) || !onDefaultBg(&TermCell{Bg: Hex("#101010")}, sc) {
		t.Fatal("text on the default background isn't lifted")
	}
	if onDefaultBg(&TermCell{Fg: Hex("#ffffff"), Bg: Hex("#1ba8f0")}, sc) {
		t.Fatal("a prompt segment's white on blue would be changed")
	}
}

func TestInvisibleTerminalSized(t *testing.T) {
	shown, back := &fakeTerm{cols: 80, rows: 24}, &fakeTerm{cols: 80, rows: 24}
	view := func(backHidden bool) *El {
		b := Col(Terminal(&DarkTheme, "back", back).Grow(1)).Grow(1)
		if backHidden {
			b.Hidden(true)
		} else {
			b.Invisible(true)
		}
		return Stack(Col(Terminal(&DarkTheme, "shown", shown).Grow(1)).Grow(1), b).Grow(1)
	}
	h := newHarness(t, view(true))
	h.frame()
	if back.cols != 80 || shown.cols == 80 {
		t.Fatalf("hidden: back %dx%d, shown %dx%d", back.cols, back.rows, shown.cols, shown.rows)
	}
	h.show(view(false))
	if back.cols != shown.cols || back.rows != shown.rows {
		t.Fatalf("invisible: back %dx%d, shown %dx%d", back.cols, back.rows, shown.cols, shown.rows)
	}
	// Not drawn or hit, and still hidden for TerminalActivity.
	n := h.w.byID("back")
	if n.termHidden != true {
		t.Fatal("an invisible terminal isn't hidden")
	}
	for _, p := range h.w.tree.hitPath(20, 20, nil) {
		if p == n {
			t.Fatal("an invisible terminal is hit")
		}
	}
}

func TestReportTyping(t *testing.T) {
	ft := &fakeTerm{}
	view := func(on bool) *El {
		return Col(Terminal(&DarkTheme, "term", ft).ReportTyping(on).W(Px(400)).H(Px(200)))
	}
	h := newHarness(t, view(false))
	h.click(h.node("term"))
	key := func() {
		h.w.handle(platform.KeyEvent{Keysym: 'a', Unshifted: 'a', Code: 30, Text: "a", Pressed: true})
		h.w.handle(platform.KeyEvent{Keysym: 'a', Unshifted: 'a', Code: 30})
	}
	key()
	if ev := only[TerminalTyped](h.events()); len(ev) != 0 {
		t.Fatalf("typing reported while off: %+v", ev)
	}
	h.show(view(true))
	key()
	if ev := only[TerminalTyped](h.events()); len(ev) != 1 || ev[0].ID != "term" {
		t.Fatalf("typing %+v, want one (the press)", ev)
	}
	if len(ft.keys) != 4 {
		t.Fatalf("keys %d", len(ft.keys))
	}
}

func TestWindowCopyPaste(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).PasteConfirm(true).W(Px(400)).H(Px(200))))
	ft.selection = "picked"
	h.w.Copy("term")
	h.w.sync()
	if h.sys.clipboard != "picked" {
		t.Fatalf("copied %q", h.sys.clipboard)
	}
	h.sys.clipboard = "ls"
	h.w.Paste("term")
	h.w.Paste("nothing") // no such terminal: ignored
	h.w.sync()
	if len(ft.pastes) != 1 || ft.pastes[0] != "ls" {
		t.Fatalf("pasted %q", ft.pastes)
	}
	// Several lines go to the app to confirm, as with the keys.
	h.sys.clipboard = "a\nb"
	h.w.Paste("term")
	h.w.sync()
	if p := only[TerminalPaste](h.events()); len(p) != 1 || len(ft.pastes) != 1 {
		t.Fatalf("confirm: %+v, pasted %q", p, ft.pastes)
	}
}

func TestTerminalResized(t *testing.T) {
	ft := &fakeTerm{}
	view := func(w float32) *El { return Col(Terminal(&DarkTheme, "term", ft).W(Px(w)).H(Px(200))).Align(Start) }
	h := newHarness(t, view(400))
	h.show(view(400))
	h.events()
	h.show(view(600))
	ev := only[TerminalResized](h.events())
	if len(ev) != 1 || ev[0].ID != "term" || ev[0].Cols <= 0 || ev[0].Rows <= 0 {
		t.Fatalf("resized %+v", ev)
	}
	h.show(view(600))
	if ev := only[TerminalResized](h.events()); len(ev) != 0 {
		t.Fatalf("no change, but %+v", ev)
	}
}

func TestTerminalEdge(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).W(Px(400)).H(Px(200))).Align(Start))
	h.frame()
	if ev := only[TerminalEdge](h.events()); len(ev) != 0 {
		t.Fatalf("an edge with nothing on screen: %+v", ev)
	}
	// A full-screen program paints it all: reported once.
	blue := Hex("#223366")
	ft.cellBg, ft.dirty = blue, true
	h.w.dirty = true
	h.frame()
	h.w.dirty = true
	h.frame()
	if ev := only[TerminalEdge](h.events()); len(ev) != 1 || !ev[0].OK || ev[0].Color != blue || ev[0].ID != "term" {
		t.Fatalf("edge %+v", ev)
	}
	// And it goes.
	ft.cellBg, ft.dirty = Color{}, true
	h.w.dirty = true
	h.frame()
	if ev := only[TerminalEdge](h.events()); len(ev) != 1 || ev[0].OK {
		t.Fatalf("edge gone %+v", ev)
	}
}

type shapeTerm struct {
	fakeTerm
	shapes []TermCursorStyle
}

func (s *shapeTerm) SetCursorShape(c TermCursorStyle) { s.shapes = append(s.shapes, c) }

func TestCursorShapeOption(t *testing.T) {
	st := &shapeTerm{}
	view := func(s TermCursorStyle) *El {
		return Col(Terminal(&DarkTheme, "term", st).CursorShape(s).W(Px(400)).H(Px(200)))
	}
	h := newHarness(t, view(TermCursorBar))
	h.show(view(TermCursorBar))
	h.show(view(TermCursorUnderline))
	if len(st.shapes) != 2 || st.shapes[0] != TermCursorBar || st.shapes[1] != TermCursorUnderline {
		t.Fatalf("shapes sent %v, want bar then underline, once each", st.shapes)
	}
}

func TestTerminalSilence(t *testing.T) {
	ft := &fakeTerm{cols: 10, rows: 2}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).ReportSilence(10*time.Second)))
	h.now = h.now.Add(activityGrace)
	ft.lines, ft.dirty = []string{"building"}, true
	h.w.termWake.Store(true)
	h.frame()
	if s := only[TerminalSilence](h.events()); len(s) != 0 {
		t.Fatalf("silence while output arrives: %+v", s)
	}
	if h.w.wakeAt.IsZero() {
		t.Fatal("no wake asked for when the silence is due")
	}
	h.now = h.now.Add(11 * time.Second)
	h.w.dirty = true
	h.frame()
	h.w.dirty = true
	h.frame()
	if s := only[TerminalSilence](h.events()); len(s) != 1 || s[0].ID != "term" {
		t.Fatalf("silence %+v, want one", s)
	}
}

func TestSchemeWithMinContrast(t *testing.T) {
	cs := ColorScheme{Background: Hex("#fdf6e3"), Foreground: Hex("#93a1a1")}
	cs.Palette[3] = Hex("#b58900")
	got := cs.WithMinContrast(4.5)
	if got.Foreground.Contrast(cs.Background) < 4.4 || got.Palette[3].Contrast(cs.Background) < 4.4 {
		t.Fatalf("contrast %v %v", got.Foreground.Contrast(cs.Background), got.Palette[3].Contrast(cs.Background))
	}
	if cs.WithMinContrast(1) != cs {
		t.Fatal("1 changed it")
	}
}

func TestTerminalItalicOff(t *testing.T) {
	ft := &fakeTerm{cols: 10, rows: 2, lines: []string{"slanted"}, cellAttrs: TermItalic}
	view := func(on bool) *El { return Col(Terminal(&DarkTheme, "term", ft).Italic(on).W(Px(200)).H(Px(60))) }
	faces := func(h *harness) (italic bool) {
		for k := range h.node("term").term.fits {
			italic = italic || k.face&2 != 0
		}
		return italic
	}
	h := newHarness(t, view(true))
	ft.dirty = true
	h.w.termWake.Store(true)
	h.frame()
	if !faces(h) {
		t.Fatal("italic text not drawn in italics")
	}
	clear(h.node("term").term.fits)
	h.show(view(false))
	if faces(h) {
		t.Fatal("italic drawn with Italic(false)")
	}
}

func TestTerminalResizedCellAndReportSize(t *testing.T) {
	ft := &fakeTerm{cols: 10, rows: 2}
	view := func(w float32) *El {
		return Col(Col(Terminal(&DarkTheme, "term", ft).Grow(1)).ID("area").ReportSize().W(Px(w)).H(Px(100)))
	}
	h := newHarness(t, view(200)) // its first events are drained
	h.show(view(240))
	var rs *TerminalResized
	var sz *Sized
	for _, e := range h.events() {
		switch e := e.(type) {
		case TerminalResized:
			rs = &e
		case Sized:
			sz = &e
		}
	}
	if rs == nil || rs.CellW <= 0 || rs.CellH <= 0 || rs.Cols != int(240/rs.CellW) {
		t.Fatalf("resized %+v", rs)
	}
	if sz == nil || sz.ID != "area" || sz.W != 240 || sz.H != 100 {
		t.Fatalf("sized %+v", sz)
	}
	h.show(view(240))
	for _, e := range h.events() {
		switch e.(type) {
		case Sized, TerminalResized:
			t.Fatalf("%T again at the same size", e)
		}
	}
}

// A terminal's capture says where its grid is in the image, and its
// cells' size, for snapping a selection to cells.
func TestTerminalCaptureGrid(t *testing.T) {
	h, ft := termHarness(t)
	n := h.node("term")
	h.w.Capture("term")
	h.w.sync()
	h.frame()
	h.w.capture(800, 600, 1, func(x, y, w, hh, bufH int) []byte { return make([]byte, w*hh*4) })
	c := only[Captured](h.events())
	if len(c) != 1 || c[0].Image == nil {
		t.Fatalf("captured %+v", c)
	}
	ts := n.term
	cw, ch := int(ts.cellW), int(ts.cellH)
	ox, oy := int(ts.ox)-int(n.abs.X), int(ts.oy)-int(n.abs.Y)
	want := image.Rect(ox, oy, ox+ft.cols*cw, oy+ft.rows*ch)
	if c[0].Cell != image.Pt(cw, ch) || c[0].Grid != want || ox != 4 {
		t.Fatalf("grid %v cell %v, want %v %v", c[0].Grid, c[0].Cell, want, image.Pt(cw, ch))
	}
}

// A fixed grid: the engine gets it whatever the room; drawing is cut off
// at the content box; Grid(0, 0) fits again.
func TestTerminalFixedGrid(t *testing.T) {
	ft := &fakeTerm{}
	view := func(cols, rows int) *El {
		return Col(Terminal(&DarkTheme, "term", ft).Grid(cols, rows).W(Px(400)).H(Px(200)).Padding(4)).Align(Start)
	}
	h := newHarness(t, view(200, 3))
	if ft.cols != 200 || ft.rows != 3 {
		t.Fatalf("grid %dx%d", ft.cols, ft.rows)
	}
	ft.write(0, strings.Repeat("x", 200))
	h.w.sync()
	h.frame()
	n := h.node("term")
	right := n.abs.X + n.abs.W
	drawn := 0
	for _, g := range h.w.list.Glyphs {
		if g.Rect.Y < n.abs.Y || g.Rect.Y > n.abs.Y+n.abs.H {
			continue // the window's title
		}
		drawn++
		if g.Clip.Rect.X+g.Clip.Rect.W > right+1 {
			t.Fatalf("drawn to %v, past the box%cs %v (clip %+v, abs %+v, glyph %+v)", g.Clip.Rect.X+g.Clip.Rect.W, 39, right, g.Clip, n.abs, g.Rect)
		}
	}
	if drawn == 0 {
		t.Fatal("nothing drawn")
	}
	h.show(view(0, 0))
	n = h.node("term")
	if ts := n.term; ft.cols != int(392/ts.cellW) || ft.rows != int(192/ts.cellH) {
		t.Fatalf("fitted %dx%d", ft.cols, ft.rows)
	}
}

// A terminal that captures its keys sends them to the app first, shortcuts
// and all; those passed back are typed, their releases after them, even a
// release that came while the app was deciding.
func TestCaptureKeys(t *testing.T) {
	ft := &fakeTerm{}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).CaptureKeys(true).W(Px(400)).H(Px(200))))
	h.w.SetShortcuts([]Shortcut{{ID: "new", Key: 't', Mods: ModCtrl | ModShift}})
	h.click(h.node("term"))
	h.events()
	ft.keys = nil
	press := func(sym, code uint32, text string, mods Mods) {
		h.w.handle(platform.KeyEvent{Keysym: sym, Unshifted: sym, Code: code, Text: text, Pressed: true, Mods: uint32(mods)})
	}
	release := func(sym, code uint32) {
		h.w.handle(platform.KeyEvent{Keysym: sym, Unshifted: sym, Code: code})
	}
	// A shortcut's chord: the app's, not the window's shortcut.
	press('T', 20, "", ModCtrl|ModShift)
	release('T', 20)
	ev := h.events()
	if k := only[KeyPressed](ev); len(k) != 1 || k[0].ID != "term" || k[0].Key != 'T' || k[0].Mods != ModCtrl|ModShift {
		t.Fatalf("captured %+v", k)
	}
	if s := only[ShortcutPressed](ev); len(s) != 0 || len(ft.keys) != 0 {
		t.Fatalf("shortcut %+v, keys %+v", s, ft.keys)
	}
	// A modifier alone goes straight on.
	press(0xffe1, 42, "", 0)
	if k := only[KeyPressed](h.events()); len(k) != 0 || len(ft.keys) != 1 {
		t.Fatalf("shift captured %+v, keys %d", k, len(ft.keys))
	}
	release(0xffe1, 42)
	ft.keys = nil
	// Passed back: typed, then its release.
	press('a', 30, "a", 0)
	k := only[KeyPressed](h.events())
	if len(ft.keys) != 0 {
		t.Fatal("typed before the app passed it on")
	}
	release('a', 30) // released while the app decides
	h.w.TerminalKey("term", k[0])
	h.w.sync()
	if len(ft.keys) != 2 || ft.keys[0].Action != TermPress || ft.keys[0].Text != "a" || ft.keys[1].Action != TermRelease {
		t.Fatalf("keys %+v", ft.keys)
	}
	// Passed back before its release: the release follows as usual.
	ft.keys = nil
	press('b', 48, "b", 0)
	k = only[KeyPressed](h.events())
	h.w.TerminalKey("term", k[0])
	h.w.sync()
	release('b', 48)
	if len(ft.keys) != 2 || ft.keys[1].Action != TermRelease {
		t.Fatalf("keys %+v", ft.keys)
	}
	// Kept by the app: neither it nor its release reaches the terminal.
	ft.keys = nil
	press('c', 46, "c", 0)
	release('c', 46)
	if len(ft.keys) != 0 {
		t.Fatalf("a kept key reached the terminal: %+v", ft.keys)
	}
}

// PreviewTail's window: the rows up to the cursor, as wide as their text
// (at least 24 columns).
func TestPreviewTail(t *testing.T) {
	sc := &TermScreen{Cols: 80, Rows: 10, Cells: make([]TermCell, 800)}
	put := func(y int, s string) {
		for i, r := range s {
			sc.Row(y)[i].Text = string(r)
		}
	}
	put(0, strings.Repeat("x", 70)) // above the window: not counted
	put(4, "$ go test ./...")
	put(5, "ok  zeropoint 4.2s and then some more words here")
	put(6, "? Continue [y/N] ")
	sc.Cursor = TermCursor{X: 17, Y: 6}
	if r0, r1, c1 := tailWindow(sc, 3); r0 != 4 || r1 != 7 || c1 != 48 {
		t.Fatalf("window %d-%d × %d", r0, r1, c1)
	}
	sc.Cursor = TermCursor{X: 0, Y: 1}
	if r0, r1, c1 := tailWindow(sc, 3); r0 != 0 || r1 != 2 || c1 != 70 {
		t.Fatalf("at the top: %d-%d × %d", r0, r1, c1)
	}
}

// linkKey is the key held to open links: Ctrl, or Command on macOS.
func linkKey() Key {
	if macCommand {
		return keySuperL
	}
	return keyControlL
}

// A full-screen program's margin on a translucent terminal: opaque, as
// its cells are, only round the grid; the default background keeps the
// opacity.
func TestTerminalMarginOpaque(t *testing.T) {
	blue := Hex("#223366")
	ft := &fakeTerm{cellBg: blue}
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", ft).BgOpacity(0.5).W(Px(400)).H(Px(200)).Padding(8)).Align(Start))
	h.frame()
	ts := h.node("term").term
	grid := render.Rect{X: ts.ox, Y: ts.oy, W: float32(ts.screen.Cols) * ts.cellW, H: float32(ts.screen.Rows) * ts.cellH}
	var ring []render.Rect
	for _, q := range h.w.list.Quads {
		switch {
		case q.Fill == blue.WithAlpha(0.5).r():
			t.Fatal("the program's colour translucent")
		case q.Fill == blue.r() && q.Rect.W >= 400:
			ring = append(ring, q.Clip.Rect)
		}
	}
	if len(ring) != 4 {
		t.Fatalf("margin drawn through %d clips, want 4: %v", len(ring), ring)
	}
	for _, r := range ring {
		if in := r.Intersect(grid); in.W > 1.01 && in.H > 1.01 {
			t.Fatalf("the margin %v covers the grid %v", r, grid)
		}
	}
	// With nothing of the program's, no margin colour.
	ft.cellBg, ft.dirty = Color{}, true
	h.frame()
	for _, q := range h.w.list.Quads {
		if q.Fill == blue.r() {
			t.Fatal("margin left after the program went")
		}
	}
}

// With BgOpacity, the element's background (the default color) isn't
// also drawn solid under the terminal's own.
func TestTerminalBgOpacityClear(t *testing.T) {
	h := newHarness(t, Col(Terminal(&DarkTheme, "term", &fakeTerm{}).BgOpacity(0).W(Px(400)).H(Px(200))).Align(Start))
	h.frame()
	n := h.node("term")
	for _, q := range h.w.list.Quads {
		if q.Rect == n.abs && q.Fill.A > 0 {
			t.Fatalf("a solid background under the terminal: %+v", q.Fill)
		}
	}
}

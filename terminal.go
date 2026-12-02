package zeropoint

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// A TermEngine is a terminal emulator, usually with a program attached on
// a PTY, that a Terminal element shows. zeropoint draws the screen and
// passes input on; the engine parses output and encodes input. The
// ghostty subpackage implements one with libghostty-vt.
//
// Methods are called on the UI thread; the engine guards its own state
// against its output reader.
type TermEngine interface {
	// Update copies what changed since the last call into s, marking those
	// rows in s.Dirty (zeropoint clears the marks after drawing them).
	// Engines call s.SetSize when the size changes.
	Update(s *TermScreen)
	// Resize sets the grid size, and the cell size in physical pixels (for
	// pixel-reporting protocols).
	Resize(cols, rows int, cellW, cellH float32)
	// SetColors sets the colors cells are resolved with: the defaults,
	// cursor and palette, which programs may change.
	// may override.
	SetColors(c TermColors)
	Key(k TermKey)
	Paste(text string)
	Focus(focused bool)
	// Scroll moves the view into the scrollback by lines (negative: back
	// into history).
	Scroll(lines int)
	// Notify registers wake, which the engine calls (from any goroutine)
	// when there is something new to show.
	Notify(wake func())
	// Mouse handles a pointer event. A program that asked for mouse
	// reports gets it, unless Shift is held; otherwise the left button
	// selects text (a double click words, a triple click lines).
	Mouse(m TermMouse) TermMouseResult
	// Selection is the selected text, or "" if nothing is selected.
	Selection() string
	// LinkAt is the URL of the program's link (OSC 8) at a cell of the
	// view, or "".
	LinkAt(col, row int) string
}

// TermMouse is a pointer event over a terminal. While a button is held
// the terminal has the pointer, so it may be outside the grid.
type TermMouse struct {
	Action TermMouseAction
	Button MouseButton // pressed or released; for a move, the one held
	Held   bool        // a move with Button held: a drag
	// X, Y is where, in physical pixels from the grid's top left, and
	// Col, Row the cell there, clamped to the grid.
	X, Y     float32
	Col, Row int
	Mods     Mods
	Time     time.Time
}

// TermMouseAction is what a TermMouse is.
type TermMouseAction uint8

const (
	TermMousePress TermMouseAction = iota
	TermMouseRelease
	TermMouseMove
	// TermMouseTick comes at intervals while a drag selecting text is
	// past the top or bottom edge: the engine scrolls a line and extends
	// the selection.
	TermMouseTick
)

// TermMouseResult is what an engine did with a TermMouse.
type TermMouseResult struct {
	Reported   bool // the program has the mouse: it got the event
	Autoscroll int  // -1 or 1: a selecting drag is past the top or bottom; send ticks
}

// TermScreen is a copy of a terminal's visible screen, which an engine
// fills in.
type TermScreen struct {
	Cols, Rows int
	Cells      []TermCell // row by row
	Dirty      []bool     // per row: changed since drawn
	Fg, Bg     Color      // the default colors
	Cursor     TermCursor
	Title      string
	Exited     bool // the program has ended
	// Images are pictures programs placed (kitty graphics), in drawing
	// order: by layer, then Z.
	Images []TermImage
	Scroll TermScroll // the view's place in the history
	Search TermSearch
	// Effects are what programs did for the app to act on, in order;
	// the toolkit sends them as events and empties the list.
	Effects []TermEffect
	// Wake is when an animated image next changes (zero: none is playing);
	// the terminal is drawn again then.
	Wake time.Time
}

// TermImageLayer is where a TermImage is drawn among the cells.
type TermImageLayer uint8

const (
	TermImageBelowBackground TermImageLayer = iota // under cell backgrounds
	TermImageBelowText                             // over backgrounds, under text
	TermImageAboveText                             // over the text
)

// TermImage is a picture in the terminal: the region (SrcX, SrcY, SrcW,
// SrcH) of Image, in image pixels, drawn at X, Y from the grid's top
// left, W by H, in the pixels of the cell size the engine was given
// (parts outside the grid are clipped).
type TermImage struct {
	Image                  *ImageData
	SrcX, SrcY, SrcW, SrcH float32
	X, Y, W, H             float32
	Layer                  TermImageLayer
	Z                      int32
}

// SetSize resizes the screen, keeping what fits, and marks every row
// dirty.
func (s *TermScreen) SetSize(cols, rows int) {
	if cols != s.Cols || rows != s.Rows {
		cells := make([]TermCell, cols*rows)
		for y := range min(rows, s.Rows) {
			copy(cells[y*cols:y*cols+min(cols, s.Cols)], s.Cells[y*s.Cols:])
		}
		s.Cols, s.Rows, s.Cells = cols, rows, cells
		s.Dirty = make([]bool, rows)
	}
	for i := range s.Dirty {
		s.Dirty[i] = true
	}
}

// Row is row y's cells.
func (s *TermScreen) Row(y int) []TermCell { return s.Cells[y*s.Cols : (y+1)*s.Cols] }

// TermCell is one cell. A wide character's cell has TermWide and the
// next cell is empty.
type TermCell struct {
	Text  string // a grapheme cluster; "" or " " for blank
	Fg    Color  // zero: the default foreground
	Bg    Color  // zero: the default background
	Attrs TermAttr
}

// TermAttr is a cell's text attributes. Engines resolve inverse video
// into the colors.
type TermAttr uint16

const (
	TermBold TermAttr = 1 << iota
	TermItalic
	TermFaint
	TermUnderline
	TermStrike
	TermWide
	TermSelected
	TermLink         // part of a link the program made (OSC 8): see LinkAt
	TermMatch        // part of a search match
	TermMatchCurrent // part of the selected search match
)

// TermSearch is how a search of the terminal is going: Count matches
// (so far, until Done), the selected one at Index (-1: none), newest
// first.
type TermSearch struct {
	Active bool
	Count  int
	Index  int
	Done   bool
}

// TerminalSearch reports a terminal's search changing: more matches
// found, or another selected.
type TerminalSearch struct {
	ID string
	TermSearch
}

func (TerminalSearch) isEvent() {}

// TermCursor is the terminal's cursor.
type TermCursor struct {
	X, Y    int
	Visible bool
	Style   TermCursorStyle
	Color   Color // zero: the cell's foreground
	Blink   bool  // the program asked for a blinking cursor
}

// TermBlink is whether a terminal's cursor blinks.
type TermBlink uint8

const (
	TermBlinkProgram TermBlink = iota // as the program asks (DECSCUSR)
	TermBlinkOn
	TermBlinkOff
)

// CursorBlink sets whether a terminal's cursor blinks: as the program
// asks (the default), always, or never. It blinks only while focused,
// and restarts solid when the cursor moves or a key is typed.
func (e *El) CursorBlink(b TermBlink) *El {
	e.termBlink = b
	return e
}

const termBlink = 600 * time.Millisecond // each phase

// CursorShape sets the shape of a terminal's cursor when its program
// hasn't asked for one (or has reset it): an engine that can (it has
// SetCursorShape) takes it as its default. A change applies at once,
// even over a shape the program chose, until the program sets one again.
func (e *El) CursorShape(s TermCursorStyle) *El {
	e.termShape, e.termShapeSet = s, true
	return e
}

// TermCursorShaper is an engine that takes a default cursor shape.
type TermCursorShaper interface {
	SetCursorShape(s TermCursorStyle)
}

// TermCursorStyle is the cursor's shape.
type TermCursorStyle uint8

const (
	TermCursorBlock TermCursorStyle = iota
	TermCursorBar
	TermCursorUnderline
)

// TermKey is a key event for a terminal: key releases too, for the kitty
// keyboard protocol.
type TermKey struct {
	Key       Key    // the keysym, with modifiers applied
	Unshifted Key    // the keysym without modifiers
	Code      uint32 // the evdev scancode: the physical key
	Text      string // what the key types, if anything
	Mods      Mods
	Action    TermKeyAction
}

// TermKeyAction is a press, an auto-repeat or a release.
type TermKeyAction uint8

const (
	TermPress TermKeyAction = iota
	TermRepeat
	TermRelease
)

// TerminalTitle reports a program setting its terminal's title.
type TerminalTitle struct {
	ID    string
	Title string
}

// TerminalExited reports that a terminal's program has ended.
type TerminalExited struct{ ID string }

// TerminalActivity reports output in a terminal that's hidden (itself or
// an ancestor): once each time it's hidden, for an app's unseen-output
// mark on a background tab.
type TerminalActivity struct{ ID string }

func (TerminalActivity) isEvent() {}

// TerminalResized reports a terminal's grid changing size (it fits
// the space it's given): for a status bar's "80 × 24". It's sent too
// when only the cell changes (a new font): CellW and CellH are a cell's
// size in logical pixels, for an app laying out panes in whole cells.
type TerminalResized struct {
	ID           string
	Cols, Rows   int
	CellW, CellH float32
}

func (TerminalResized) isEvent() {}

// TerminalSilence reports a terminal set to ReportSilence going quiet:
// output, then none for the time it was given (a build finishing).
type TerminalSilence struct{ ID string }

func (TerminalSilence) isEvent() {}

// ReportSilence makes a terminal send TerminalSilence when its output
// stops for d after some arrives (0: off).
func (e *El) ReportSilence(d time.Duration) *El {
	e.termSilence = d
	return e
}

// TerminalTyped reports a key going to the program in a terminal set to
// ReportTyping.
type TerminalTyped struct{ ID string }

func (TerminalTyped) isEvent() {}

// activityGrace is how long after a terminal joins the window its output
// isn't reported as activity: a shell starting isn't news.
const activityGrace = 2 * time.Second

func (TerminalTitle) isEvent()  {}
func (TerminalExited) isEvent() {}

// Terminal shows a terminal engine's screen: a grid of monospace cells as
// many as fit, which it tells the engine about as it resizes. It takes
// keyboard focus, and while focused every key goes to the engine, except
// Ctrl+Shift+C (copy), Ctrl+Shift+V (paste) and Shift+PageUp/PageDown
// (scrollback); the wheel scrolls the scrollback. The mouse goes to the
// engine too: it selects text, which becomes the primary selection, and
// the middle button pastes that (programs that track the mouse get it
// instead, unless Shift is held). Its Font (monospace) and Size set the cells, and
// its Bg and Fg the default colors.
//
// Glyphs are fitted to the grid: a character from a fallback font that is
// wider than its cells, or much taller, is drawn smaller and centred, and
// box drawing and block elements are drawn as shapes that join from cell
// to cell, whatever the font has.
func Terminal(t *Theme, id string, engine TermEngine) *El {
	e := box(false, nil).ID(id).Focusable().Mono().Cursor(CursorText).
		Bg(t.TermBg()).Fg(t.Text)
	if t.Mono != "" {
		e.style.Font = t.Mono
	}
	if t.MonoSize > 0 {
		e.Size(t.MonoSize)
	}
	e.role = roleTerminal
	e.term = engine
	return e.widget("terminal")
}

// Grid fixes a terminal's grid at cols×rows, whatever room it has: a
// remote terminal another client sizes, say. What doesn't fit is cut
// off, and room to spare is margin. Grid(0, 0) is as many as fit again.
func (e *El) Grid(cols, rows int) *El {
	e.termGrid = [2]int{max(0, cols), max(0, rows)}
	return e
}

// termState is a terminal node's drawing state.
type termState struct {
	eng    TermEngine
	screen TermScreen
	// rowDirty is the rows changed since they were last drawn (the
	// screen's Dirty flags, moved here as each sync takes them); gen
	// counts syncs that changed something, for previews.
	rowDirty []bool
	gen      uint64

	// Cell metrics, physical pixels, for metricsKey.
	metricsKey   text.Style
	cellW, cellH float32
	base         float32 // baseline from the cell top
	line         float32 // light line thickness
	cols, rows   int
	reported     [3]float32 // the cell size and scale last in TerminalResized
	colors       TermColors // last sent
	selColor     Color      // the scheme's selection color, if any
	contrast     float64    // MinContrast
	noItalic     bool       // Italic(false)
	spacing      float32    // LineSpacing
	focused      bool
	title        string
	exited       bool
	edge         Color           // the last TerminalEdge reported
	shape        TermCursorStyle // the default cursor shape last sent
	shapeSent    bool
	lastOut      time.Time // output last changed the screen (with ReportSilence)
	quiet        bool      // TerminalSilence sent since
	edgeOK       bool
	wheel        float32 // wheel travel not yet scrolled, logical px
	ox, oy       float32 // the grid's top left in the window, physical px
	scale        float32
	win          *Window
	fits         map[fitKey]fitVal
	primary      map[*font.Face]bool // the font's regular and bold faces
	inkList      render.List
	rowCache     []termRow
	atlasGen     int
	scratch      render.List

	// The scrollbar (termbar.go), physical px.
	thumb, track render.Rect
	barOffset    int       // the offset last drawn
	barMoved     time.Time // when it changed
	barAway      bool      // the view was scrolled back

	blinkStart time.Time // the cursor's blink phase origin
	blinkAt    [2]int    // where the cursor was
	blinkMode  TermBlink

	barSent int      // the scrollbar's offset asked for while dragging
	near    bool     // the pointer is near the scrollbar
	link    termLink // the link under the pointer, Ctrl held
	search  TermSearch
	bellAt  time.Time // the visual bell rang
	synced  bool      // syncTerminal ran this frame

	born   time.Time // when the terminal joined the window
	active bool      // TerminalActivity was sent while it's been hidden
}

type termRow struct {
	valid  bool
	bg     []render.Quad
	deco   []render.Quad // box drawing, underlines
	glyphs []render.Glyph
}

type fitKey struct {
	s    string
	face uint8 // bold 1, italic 2
	span int8
}

type fitVal struct {
	st     text.Style
	dx, dy float32
}

func (n *node) termState(c *frameCtx) *termState {
	if n.term == nil || n.term.eng != n.el.term {
		n.term = &termState{eng: n.el.term, blinkAt: [2]int{-1, -1}, born: c.now}
		if n.term.eng != nil && c.win != nil {
			n.term.eng.Notify(c.win.wakeTerm)
		}
	}
	return n.term
}

// metrics sets the cell size from the font.
func (ts *termState) metrics(c *frameCtx, st text.Style, spacing float32) {
	if st == ts.metricsKey && spacing == ts.spacing && ts.cellW > 0 {
		return
	}
	ts.metricsKey, ts.spacing = st, spacing
	if spacing <= 0 {
		spacing = 1
	}
	b := c.text.Shape("M", st)
	ts.cellW = max(1, float32(math.Round(float64(b.Width))))
	ts.cellH = max(1, float32(math.Round(float64(b.LineHeight*spacing))))
	ts.base = float32(math.Round(float64(b.Ascent + (ts.cellH-b.LineHeight)/2)))
	ts.line = max(1, float32(math.Floor(float64(ts.cellH/15))))
	ts.primary = map[*font.Face]bool{}
	for _, w := range []font.Weight{font.WeightNormal, font.WeightBold} {
		for _, it := range []bool{false, true} {
			pst := st
			pst.Weight, pst.Italic = w, it
			for _, ln := range c.text.Shape("M", pst).Lines {
				for _, g := range ln.Glyphs {
					ts.primary[g.Face] = true
				}
			}
		}
	}
	ts.fits = map[fitKey]fitVal{}
	ts.invalidate()
}

func (ts *termState) invalidate() {
	for i := range ts.rowCache {
		ts.rowCache[i].valid = false
	}
}

// fit finds how to draw s in span cells: the style (smaller, for a glyph
// that doesn't fit) and the offset of its block from the cells' top left.
func (ts *termState) fit(c *frameCtx, s string, attrs TermAttr, span int) fitVal {
	if ts.noItalic {
		attrs &^= TermItalic
	}
	var face uint8
	if attrs&TermBold != 0 {
		face |= 1
	}
	if attrs&TermItalic != 0 {
		face |= 2
	}
	k := fitKey{s, face, int8(span)}
	if v, ok := ts.fits[k]; ok {
		return v
	}
	st := ts.metricsKey
	if face&1 != 0 {
		st.Weight = font.WeightBold
	}
	st.Italic = face&2 != 0
	b := c.text.Shape(s, st)
	avail := ts.cellW * float32(span)
	// On the baseline, centred by advance: where the primary font's glyphs
	// go.
	v := fitVal{
		st: st,
		dx: float32(math.Round(float64((avail - b.Width) / 2))),
		dy: ts.base - float32(math.Round(float64(b.Ascent))),
	}
	// The primary font's glyphs stay as the font designed them (some
	// overhang their cell a little). A fallback font's may be wider than
	// the cells, or taller, or sit too high or low: its ink decides (its
	// metrics say little: symbol fonts have huge line gaps around small
	// glyphs).
	if ts.fromPrimary(b) {
		ts.store(k, v)
		return v
	}
	ink, ok := ts.ink(c, b)
	if ok {
		x0, y0 := v.dx+ink.X, v.dy+ink.Y
		over := ink.W > avail+1 || ink.H > ts.cellH+1
		outside := x0 < -1 || x0+ink.W > avail+1 || y0 < -1 || y0+ink.H > ts.cellH+1
		if over {
			scale := min(avail/ink.W, ts.cellH/ink.H)
			v.st.Size = st.Size * scale
			b = c.text.Shape(s, v.st)
			ink, ok = ts.ink(c, b)
		}
		if ok && (over || outside) { // centre the ink in the cells
			v.dx = float32(math.Round(float64((avail-ink.W)/2 - ink.X)))
			v.dy = float32(math.Round(float64((ts.cellH-ink.H)/2 - ink.Y)))
		}
	}
	ts.store(k, v)
	return v
}

func (ts *termState) store(k fitKey, v fitVal) {
	if len(ts.fits) > 4096 {
		clear(ts.fits)
	}
	ts.fits[k] = v
}

// fromPrimary reports whether all of b's glyphs are from the primary font.
func (ts *termState) fromPrimary(b *text.Block) bool {
	for _, ln := range b.Lines {
		for _, g := range ln.Glyphs {
			if !ts.primary[g.Face] {
				return false
			}
		}
	}
	return true
}

// ink is the box b's glyphs cover when drawn at the origin.
func (ts *termState) ink(c *frameCtx, b *text.Block) (render.Rect, bool) {
	l := &ts.inkList // not scratch: rows are built in that while fitting
	l.Reset()
	c.text.Draw(l, b, 0, 0, render.Color{A: 1}, 1)
	if len(l.Glyphs) == 0 {
		return render.Rect{}, false
	}
	x0, y0 := float32(math.Inf(1)), float32(math.Inf(1))
	x1, y1 := float32(math.Inf(-1)), float32(math.Inf(-1))
	for _, g := range l.Glyphs {
		x0, y0 = min(x0, g.Rect.X), min(y0, g.Rect.Y)
		x1, y1 = max(x1, g.Rect.X+g.Rect.W), max(y1, g.Rect.Y+g.Rect.H)
	}
	l.Reset()
	return render.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, true
}

// sizeTerminal gives the terminal's engine the grid that fits content;
// resync says it changed. ts is nil without an engine.
func (n *node) sizeTerminal(c *frameCtx, content render.Rect) (ts *termState, resync bool) {
	ts = n.termState(c)
	if ts.eng == nil {
		return nil, false
	}
	ts.scale, ts.win, ts.blinkMode = c.scale, c.win, n.el.termBlink
	st := n.textStyle(c)
	st.Weight = font.WeightNormal
	ts.metrics(c, st, n.el.termSpacing)
	cols := max(1, int(content.W/ts.cellW))
	rows := max(1, int(content.H/ts.cellH))
	if g := n.el.termGrid; g[0] > 0 && g[1] > 0 {
		cols, rows = g[0], g[1]
	}
	if cols != ts.cols || rows != ts.rows {
		ts.cols, ts.rows = cols, rows
		ts.eng.Resize(cols, rows, ts.cellW, ts.cellH)
		resync = true
	}
	if cell := [3]float32{ts.cellW, ts.cellH, c.scale}; resync || cell != ts.reported {
		ts.reported = cell
		if c.win != nil && n.el.id != "" {
			c.win.emit(TerminalResized{ID: n.el.id, Cols: cols, Rows: rows, CellW: ts.cellW / c.scale, CellH: ts.cellH / c.scale})
		}
	}
	return ts, resync
}

// sizeTerms sizes the terminals in an invisible element, at (x, y), as
// painting would.
func (n *node) sizeTerms(c *frameCtx, x, y float32) {
	if n.style.Hidden {
		return
	}
	if n.el.role == roleTerminal && n.el.term != nil {
		s, sc := &n.style, c.scale
		p := s.Padding
		n.sizeTerminal(c, render.Rect{
			X: x + (p.Left+s.BorderWidth)*sc, Y: y + (p.Top+s.BorderWidth)*sc,
			W: n.ln.Layout.W - (p.Left+p.Right+2*s.BorderWidth)*sc, H: n.ln.Layout.H - (p.Top+p.Bottom+2*s.BorderWidth)*sc,
		})
	}
	for _, k := range n.kids {
		k.sizeTerms(c, x+k.ln.Layout.X, y+k.ln.Layout.Y)
	}
}

// paintTerminal draws the terminal in content, its default background over
// padBox.
func (n *node) paintTerminal(l *render.List, c *frameCtx, content, padBox render.Rect, op float32) {
	ts, resync := n.sizeTerminal(c, content)
	if ts == nil {
		return
	}
	if colors := n.termColors(); colors != ts.colors { // changed since the sync
		ts.colors = colors
		ts.eng.SetColors(colors)
		ts.invalidate()
		resync = true
	}
	sel := Color{}
	if cs := n.el.termScheme; cs != nil {
		sel = cs.Selection
	}
	if sel != ts.selColor || n.el.termContrast != ts.contrast || n.el.termNoItalic != ts.noItalic {
		ts.selColor, ts.contrast, ts.noItalic = sel, n.el.termContrast, n.el.termNoItalic
		ts.invalidate()
	}
	focused := n.focused && c.win != nil && c.win.windowFocused
	if focused != ts.focused && !c.ghost {
		ts.focused = focused
		ts.eng.Focus(focused)
	}
	sc := &ts.screen
	if (resync || !ts.synced) && !c.ghost { // a ghost draws what it last had
		n.syncTerminal(c)
	}
	ts.synced = false
	if sc.Rows == 0 || sc.Cols == 0 {
		return
	}
	if len(ts.rowCache) != sc.Rows {
		ts.rowCache = make([]termRow, sc.Rows)
	}
	if gen := c.text.Atlas.Generation; gen != ts.atlasGen {
		ts.atlasGen = gen
		ts.invalidate()
	}
	for y := range sc.Rows {
		if ts.rowDirty[y] {
			ts.rowCache[y].valid = false
			ts.rowDirty[y] = false
		}
		if !ts.rowCache[y].valid {
			ts.buildRow(c, y)
		}
	}

	ox := float32(math.Round(float64(content.X)))
	oy := float32(math.Round(float64(content.Y)))
	ts.ox, ts.oy = ox, oy
	// The grid, within the content box (a fixed grid may be larger).
	grid := render.Rect{X: ox, Y: oy, W: float32(sc.Cols) * ts.cellW, H: float32(sc.Rows) * ts.cellH}.
		Intersect(render.Rect{X: ox, Y: oy, W: content.X + content.W - ox, H: content.Y + content.H - oy})

	// The default background fills the padding box (programs can change
	// it), with the element's rounded corners, at the terminal's opacity.
	r := n.style.Radius
	bw := n.style.BorderWidth
	radii := render.Radii{
		max(0, r[0]-bw) * c.scale, max(0, r[1]-bw) * c.scale, max(0, r[2]-bw) * c.scale, max(0, r[3]-bw) * c.scale,
	}
	if sc.Bg.A > 0 {
		bgA := float32(1)
		if n.el.termOpacitySet {
			bgA = n.el.termOpacity
		}
		l.AddQuad(render.Quad{Rect: padBox, Radii: radii, Fill: sc.Bg.WithAlpha(bgA).r(), Opacity: op})
	}
	// A full-screen program's own background fills the margin round the
	// grid, so the margin matches it: opaque, as its cells are, or the
	// window would show through round them.
	if !n.el.termNoMargin {
		if bg, ok := ts.edgeBg(); ok {
			paintRing(l, padBox, grid, radii, bg.r(), op)
		}
	}
	l.PushClip(render.Clip{Rect: grid})
	addQuads := func(qs []render.Quad, x, y float32) {
		for _, q := range qs {
			q.Rect.X, q.Rect.Y = q.Rect.X+x, q.Rect.Y+y
			if q.Segment {
				q.Radii = render.Radii{q.Radii[0] + x, q.Radii[1] + y, q.Radii[2] + x, q.Radii[3] + y}
			}
			q.Opacity *= op
			l.AddQuad(q)
		}
	}
	// Backgrounds, then lines and shapes, then text, so glyphs that
	// overhang their cells aren't covered by the next row's background.
	// Images go between them by layer.
	images := func(layer TermImageLayer) {
		for _, im := range sc.Images {
			if im.Layer != layer || im.Image == nil {
				continue
			}
			src := im.Image.src.Load()
			if src == nil {
				continue
			}
			l.AddImage(render.Image{
				Rect:    render.Rect{X: ox + im.X, Y: oy + im.Y, W: im.W, H: im.H},
				Src:     src,
				SrcRect: render.Rect{X: im.SrcX, Y: im.SrcY, W: im.SrcW, H: im.SrcH},
				Opacity: op,
			})
		}
	}
	images(TermImageBelowBackground)
	for y := range sc.Rows {
		addQuads(ts.rowCache[y].bg, ox, oy+float32(y)*ts.cellH)
	}
	for y := range sc.Rows {
		addQuads(ts.rowCache[y].deco, ox, oy+float32(y)*ts.cellH)
	}
	images(TermImageBelowText)
	for y := range sc.Rows {
		ry := oy + float32(y)*ts.cellH
		for _, g := range ts.rowCache[y].glyphs {
			g.Rect.X, g.Rect.Y = g.Rect.X+ox, g.Rect.Y+ry
			g.Opacity *= op
			l.AddGlyph(g)
		}
	}
	images(TermImageAboveText)
	if !n.hovered {
		ts.link = termLink{}
	}
	ts.paintLink(l, c, ox, oy, op)
	if !sc.Wake.IsZero() && c.win != nil {
		c.win.wakeBy(sc.Wake)
	}
	ts.paintCursor(l, c, ox, oy, op)
	l.PopClip()
	if d := c.now.Sub(ts.bellAt); !ts.bellAt.IsZero() && d < bellFlash {
		a := 0.16 * (1 - float32(d)/float32(bellFlash))
		r := n.style.Radius
		bw := n.style.BorderWidth
		l.AddQuad(render.Quad{Rect: padBox, Radii: render.Radii{
			max(0, r[0]-bw) * c.scale, max(0, r[1]-bw) * c.scale, max(0, r[2]-bw) * c.scale, max(0, r[3]-bw) * c.scale,
		}, Fill: sc.Fg.WithAlpha(1).r(), Opacity: op * a})
		c.wantFrame = true
	}
	n.paintTermBar(l, c, padBox, op)
}

// buildRow draws row y into its cache, relative to the row's top left.
func (ts *termState) buildRow(c *frameCtx, y int) {
	sc := &ts.screen
	cells := sc.Row(y)
	row := &ts.rowCache[y]
	l := &ts.scratch
	l.Reset()

	// Backgrounds, merged into runs.
	for x := 0; x < len(cells); {
		bg := ts.cellBg(&cells[x])
		end := x + 1
		for end < len(cells) && ts.cellBg(&cells[end]) == bg {
			end++
		}
		if bg.A > 0 && bg != sc.Bg {
			l.AddQuad(render.Quad{Rect: render.Rect{X: float32(x) * ts.cellW, W: float32(end-x) * ts.cellW, H: ts.cellH}, Fill: bg.r(), Opacity: 1})
		}
		x = end
	}
	row.bg = append(row.bg[:0], l.Quads...)
	l.Reset()

	// Box drawing and decorations, then text.
	var glyphs render.List
	for x := range cells {
		cell := &cells[x]
		fg := cellFg(cell, sc)
		if ts.contrast > 1 && onDefaultBg(cell, sc) {
			fg = withContrast(fg, ts.cellBg(cell).WithAlpha(1), ts.contrast)
		}
		cx := float32(x) * ts.cellW
		span := 1
		if cell.Attrs&TermWide != 0 {
			span = 2
		}
		if cell.Attrs&TermUnderline != 0 {
			l.AddQuad(render.Quad{Rect: render.Rect{X: cx, Y: min(ts.base+ts.line, ts.cellH-ts.line), W: ts.cellW * float32(span), H: ts.line}, Fill: fg.r(), Opacity: 1})
		}
		if cell.Attrs&TermStrike != 0 {
			l.AddQuad(render.Quad{Rect: render.Rect{X: cx, Y: float32(math.Round(float64(ts.base * 0.65))), W: ts.cellW * float32(span), H: ts.line}, Fill: fg.r(), Opacity: 1})
		}
		if cell.Text == "" || cell.Text == " " {
			continue
		}
		r, size := utf8.DecodeRuneInString(cell.Text)
		if r == kittyPlaceholder { // stands for part of an image, drawn as one
			continue
		}
		if size == len(cell.Text) && ts.drawShape(l, r, cx, fg) {
			continue
		}
		v := ts.fit(c, cell.Text, cell.Attrs, span)
		c.text.Draw(&glyphs, c.text.Shape(cell.Text, v.st), cx+v.dx, v.dy, fg.r(), 1)
	}
	row.deco = append(row.deco[:0], l.Quads...)
	row.glyphs = append(row.glyphs[:0], glyphs.Glyphs...)
	row.valid = true
}

// kittyPlaceholder is the kitty graphics protocol's Unicode placeholder:
// cells of it (with diacritics giving the row and column) show an image.
const kittyPlaceholder = 0x10EEEE

// Search highlights: the selected match stands out; the others are a
// tint over the background, keeping their text color.
var (
	termMatch     = Hex("#e5b93c")
	termCurrentBg = Hex("#f7d154")
	termCurrentFg = Hex("#1a1a1a")
)

func cellFg(cell *TermCell, sc *TermScreen) Color {
	if cell.Attrs&TermMatchCurrent != 0 {
		return termCurrentFg
	}
	fg := cell.Fg
	if fg.A == 0 {
		fg = sc.Fg
	}
	if cell.Attrs&TermFaint != 0 {
		fg.A *= 0.55
	}
	return fg
}

func (ts *termState) cellBg(cell *TermCell) Color {
	sc := &ts.screen
	switch {
	case cell.Attrs&TermMatchCurrent != 0:
		return termCurrentBg
	case cell.Attrs&TermMatch != 0:
		return sc.Bg.WithAlpha(1).Mix(termMatch, 0.38)
	}
	bg := cell.Bg
	if bg.A == 0 {
		bg = sc.Bg
	}
	if cell.Attrs&TermSelected != 0 && ts.selColor.A > 0 {
		return ts.selColor
	}
	if cell.Attrs&TermSelected != 0 { // tinted toward the foreground, keeping its hue
		return bg.WithAlpha(1).Mix(sc.Fg.WithAlpha(1), 0.3)
	}
	return bg
}

// paintCursor draws the cursor over its cell: a block (hollow while the
// terminal isn't focused), a bar or an underline.
func (ts *termState) paintCursor(l *render.List, c *frameCtx, ox, oy, op float32) {
	sc := &ts.screen
	cur := sc.Cursor
	if !cur.Visible || cur.X < 0 || cur.Y < 0 || cur.X >= sc.Cols || cur.Y >= sc.Rows {
		return
	}
	if at := [2]int{cur.X, cur.Y}; at != ts.blinkAt {
		ts.blinkAt, ts.blinkStart = at, c.now
	}
	blink := cur.Blink && ts.blinkMode == TermBlinkProgram || ts.blinkMode == TermBlinkOn
	if blink && ts.focused {
		phase := c.now.Sub(ts.blinkStart) / termBlink
		if c.win != nil {
			c.win.wakeBy(ts.blinkStart.Add((phase + 1) * termBlink))
		}
		if phase%2 == 1 {
			return
		}
	}
	cell := &sc.Row(cur.Y)[cur.X]
	span := float32(1)
	if cell.Attrs&TermWide != 0 {
		span = 2
	}
	color := cur.Color
	if color.A == 0 {
		color = cellFg(cell, sc)
	}
	r := render.Rect{X: ox + float32(cur.X)*ts.cellW, Y: oy + float32(cur.Y)*ts.cellH, W: ts.cellW * span, H: ts.cellH}
	switch {
	case !ts.focused:
		l.AddQuad(render.Quad{Rect: r, Border: color.r(), BorderWidth: ts.line, Opacity: op})
	case cur.Style == TermCursorBar:
		r.W = ts.line * 2
		l.AddQuad(render.Quad{Rect: r, Fill: color.r(), Opacity: op})
	case cur.Style == TermCursorUnderline:
		r.Y, r.H = r.Y+ts.cellH-ts.line*2, ts.line*2
		l.AddQuad(render.Quad{Rect: r, Fill: color.r(), Opacity: op})
	default:
		l.AddQuad(render.Quad{Rect: r, Fill: color.r(), Opacity: op})
		// The character over the block, in the cell's background.
		if cell.Text != "" && cell.Text != " " {
			bg := ts.cellBg(cell).WithAlpha(1)
			if r0, size := utf8.DecodeRuneInString(cell.Text); size == len(cell.Text) && isShape(r0) {
				var shapes render.List
				ts.drawShape(&shapes, r0, 0, bg)
				for _, q := range shapes.Quads {
					q.Rect.X, q.Rect.Y = q.Rect.X+r.X, q.Rect.Y+r.Y
					if q.Segment {
						q.Radii = render.Radii{q.Radii[0] + r.X, q.Radii[1] + r.Y, q.Radii[2] + r.X, q.Radii[3] + r.Y}
					}
					q.Opacity = op
					l.AddQuad(q)
				}
				return
			}
			v := ts.fit(c, cell.Text, cell.Attrs, int(span))
			c.text.Draw(l, c.text.Shape(cell.Text, v.st), r.X+v.dx, r.Y+v.dy, bg.r(), op)
		}
	}
}

// ------------------------------------------------------------- shapes --

func isShape(r rune) bool { return r >= 0x2500 && r <= 0x259f || r >= 0xe0b0 && r <= 0xe0b7 }

// boxLines gives U+2500..U+257F's arms as up, right, down, left weights:
// 0 none, 1 light, 2 heavy, 3 double. Dashes, arcs and diagonals are
// handled separately.
const boxLines = "" +
	"0101020210102020" + "0101020210102020" + "0101020210102020" + // 2500-250B
	"0110" + "0210" + "0120" + "0220" + "0011" + "0012" + "0021" + "0022" + // 250C-2513
	"1100" + "1200" + "2100" + "2200" + "1001" + "1002" + "2001" + "2002" + // 2514-251B
	"1110" + "1210" + "2110" + "1120" + "2120" + "2210" + "1220" + "2220" + // 251C-2523
	"1011" + "1012" + "2011" + "1021" + "2021" + "2012" + "1022" + "2022" + // 2524-252B
	"0111" + "0112" + "0211" + "0212" + "0121" + "0122" + "0221" + "0222" + // 252C-2533
	"1101" + "1102" + "1201" + "1202" + "2101" + "2102" + "2201" + "2202" + // 2534-253B
	"1111" + "1112" + "1211" + "1212" + "2111" + "1121" + "2121" + "2112" + // 253C-2543
	"2211" + "1122" + "1221" + "2212" + "1222" + "2122" + "2221" + "2222" + // 2544-254B
	"0101" + "0202" + "1010" + "2020" + // 254C-254F
	"0303" + "3030" + "0310" + "0130" + "0330" + "0013" + "0031" + "0033" + // 2550-2557
	"1300" + "3100" + "3300" + "1003" + "3001" + "3003" + "1310" + "3130" + // 2558-255F
	"3330" + "1013" + "3031" + "3033" + "0313" + "0131" + "0333" + "1303" + // 2560-2567
	"3101" + "3303" + "1313" + "3131" + "3333" + // 2568-256C
	"0110" + "0011" + "1001" + "1100" + // 256D-2570 (arcs)
	"0000" + "0000" + "0000" + // 2571-2573 (diagonals)
	"0001" + "1000" + "0100" + "0010" + "0002" + "2000" + "0200" + "0020" + // 2574-257B
	"0201" + "1020" + "0102" + "2010" // 257C-257F

// drawCap draws Powerline's round caps (U+E0B4..E0B7): half an ellipse
// filling the cell, its flat side on the cell's edge, so it meets the
// segment beside it exactly, whatever the font's glyph would overhang.
func (ts *termState) drawCap(l *render.List, r rune, x float32, c Color) {
	w, h := ts.cellW, ts.cellH
	right := r == 0xe0b4 || r == 0xe0b5 // round on the right, flat on the left
	// half is the ellipse's width at height y from the top.
	half := func(y float32) float32 {
		d := (y - h/2) / (h / 2)
		return w * float32(math.Sqrt(float64(max(0, 1-d*d))))
	}
	if r == 0xe0b5 || r == 0xe0b7 { // an outline: the arc as short lines
		t := ts.line
		const n = 24
		px, py := float32(0), float32(0)
		for i := 0; i <= n; i++ {
			a := math.Pi * float64(i) / n // 0 at the top, π at the bottom
			ex := (w - t/2) * float32(math.Sin(a))
			ey := h/2 - (h/2-t/2)*float32(math.Cos(a))
			if !right {
				ex = w - ex
			}
			if i > 0 {
				l.AddLine(x+px, py, x+ex, ey, t, c.r(), 1)
			}
			px, py = ex, ey
		}
		return
	}
	// Filled, one pixel row at a time, its edge pixels' coverage sampled
	// four times down the row.
	const sub = 4
	for y := float32(0); y < h; y++ {
		var spans [sub]float32
		lo, hi := w, float32(0)
		for i := range spans {
			spans[i] = half(y + (float32(i)+0.5)/sub)
			lo, hi = min(lo, spans[i]), max(hi, spans[i])
		}
		whole := float32(math.Floor(float64(lo)))
		if whole > 0 {
			q := render.Rect{X: x, Y: y, W: whole, H: 1}
			if !right {
				q.X = x + w - whole
			}
			l.AddQuad(render.Quad{Rect: q, Fill: c.r(), Opacity: 1})
		}
		for col := whole; col < float32(math.Ceil(float64(hi))); col++ {
			var cover float32
			for _, sp := range spans {
				cover += max(0, min(1, sp-col))
			}
			cover /= sub
			if cover < 0.01 {
				continue
			}
			cc := c
			cc.A *= cover
			px := x + col
			if !right {
				px = x + w - col - 1
			}
			l.AddQuad(render.Quad{Rect: render.Rect{X: px, Y: y, W: 1, H: 1}, Fill: cc.r(), Opacity: 1})
		}
	}
}

// drawShape draws box drawing and block elements as geometry in a cell
// whose top left is (x, 0); it reports whether r is one.
func (ts *termState) drawShape(l *render.List, r rune, x float32, c Color) bool {
	if !isShape(r) {
		return false
	}
	w, h, t := ts.cellW, ts.cellH, ts.line
	fill := func(x0, y0, x1, y1 float32) {
		if x1 > x0 && y1 > y0 {
			l.AddQuad(render.Quad{Rect: render.Rect{X: x + x0, Y: y0, W: x1 - x0, H: y1 - y0}, Fill: c.r(), Opacity: 1})
		}
	}
	if r >= 0xe0b4 { // Powerline: solid and outline half circles, round on the right or left
		ts.drawCap(l, r, x, c)
		return true
	}
	if r >= 0xe0b0 { // Powerline: solid and outline arrows, pointing right or left
		right := r == 0xe0b0 || r == 0xe0b1
		if r == 0xe0b0 || r == 0xe0b2 {
			// A filled triangle, one quad per pixel row, with a
			// fractional edge for antialiasing.
			for y := float32(0); y < h; y++ {
				d := 1 - float32(math.Abs(float64((y+0.5)-h/2)))/(h/2) // 0 at the tips, 1 in the middle
				span := w * d
				whole := float32(math.Floor(float64(span)))
				if right {
					fill(0, y, whole, y+1)
				} else {
					fill(w-whole, y, w, y+1)
				}
				if frac := span - whole; frac > 0.01 {
					cc := c
					cc.A *= frac
					ex := whole
					if !right {
						ex = w - whole - 1
					}
					l.AddQuad(render.Quad{Rect: render.Rect{X: x + ex, Y: y, W: 1, H: 1}, Fill: cc.r(), Opacity: 1})
				}
			}
			return true
		}
		if right {
			l.AddLine(x, 0, x+w-t/2, h/2, t, c.r(), 1)
			l.AddLine(x+w-t/2, h/2, x, h, t, c.r(), 1)
		} else {
			l.AddLine(x+w, 0, x+t/2, h/2, t, c.r(), 1)
			l.AddLine(x+t/2, h/2, x+w, h, t, c.r(), 1)
		}
		return true
	}
	if r >= 0x2580 {
		ts.drawBlock(r, fill, func(a float32) {
			cc := c
			cc.A *= a
			l.AddQuad(render.Quad{Rect: render.Rect{X: x, W: w, H: h}, Fill: cc.r(), Opacity: 1})
		})
		return true
	}
	i := int(r - 0x2500)
	// Dashed lines: segments of a light or heavy line.
	dashes := 0
	switch {
	case i >= 0x04 && i <= 0x07:
		dashes = 3
	case i >= 0x08 && i <= 0x0b:
		dashes = 4
	case i >= 0x4c && i <= 0x4f:
		dashes = 2
	}
	// Lines are centred on the cell, on whole pixels.
	cx := float32(math.Floor(float64((w - t) / 2)))
	cy := float32(math.Floor(float64((h - t) / 2)))
	thick := func(wt byte) float32 {
		if wt == 2 {
			return t * 2
		}
		return t
	}
	if dashes > 0 { // dashed lines are straight: one dash per segment
		wt := boxLines[i*4+1] - '0'
		vertical := wt == 0
		if vertical {
			wt = boxLines[i*4] - '0'
		}
		th := thick(wt)
		for k := range dashes {
			if vertical {
				seg := h / float32(dashes)
				x0 := float32(math.Floor(float64(cx + t/2 - th/2)))
				fill(x0, float32(math.Round(float64(float32(k)*seg+seg*0.2))), x0+th, float32(math.Round(float64(float32(k)*seg+seg*0.8))))
			} else {
				seg := w / float32(dashes)
				y0 := float32(math.Floor(float64(cy + t/2 - th/2)))
				fill(float32(math.Round(float64(float32(k)*seg+seg*0.2))), y0, float32(math.Round(float64(float32(k)*seg+seg*0.8))), y0+th)
			}
		}
		return true
	}
	switch {
	case i >= 0x71 && i <= 0x73: // diagonals
		if i != 0x72 {
			l.AddLine(x, h, x+w, 0, t, c.r(), 1)
		}
		if i != 0x71 {
			l.AddLine(x, 0, x+w, h, t, c.r(), 1)
		}
		return true
	case i >= 0x6d && i <= 0x70: // arcs: a quarter circle into the arms
		rad := min(w, h) / 2
		mx, my := x+cx+t/2, cy+t/2 // the line's centre
		// Corner centre and the arms' directions.
		var sx, sy float32 // +1: the arc's arms go right / down
		switch i {
		case 0x6d:
			sx, sy = 1, 1
		case 0x6e:
			sx, sy = -1, 1
		case 0x6f:
			sx, sy = -1, -1
		default:
			sx, sy = 1, -1
		}
		ccx, ccy := mx+sx*rad, my+sy*rad
		const steps = 8
		px, py := mx, my+sy*rad
		for k := 1; k <= steps; k++ {
			a := float64(k) / steps * math.Pi / 2
			nx := ccx - sx*rad*float32(math.Cos(a))
			ny := ccy - sy*rad*float32(math.Sin(a))
			l.AddLine(px, py, nx, ny, t, c.r(), 1)
			px, py = nx, ny
		}
		// Straight on to the cell's edges.
		if sx > 0 {
			fill(cx+t/2+rad, cy, w, cy+t)
		} else {
			fill(0, cy, cx+t/2-rad, cy+t)
		}
		if sy > 0 {
			fill(cx, cy+t/2+rad, cx+t, h)
		} else {
			fill(cx, 0, cx+t, cy+t/2-rad)
		}
		return true
	}
	arms := boxLines[i*4 : i*4+4]
	up, right, down, left := arms[0]-'0', arms[1]-'0', arms[2]-'0', arms[3]-'0'
	// The widest line across each axis, so arms overlap at the centre.
	hw := max(thick(up), thick(down))
	vw := max(thick(left), thick(right))
	if up == 3 || down == 3 {
		hw = 3 * t
	}
	if left == 3 || right == 3 {
		vw = 3 * t
	}
	// Single lines: from the edge to past the centre.
	hline := func(x0, x1 float32, wt byte) {
		th := thick(wt)
		y0 := float32(math.Floor(float64(cy + t/2 - th/2)))
		fill(x0, y0, x1, y0+th)
	}
	vline := func(y0, y1 float32, wt byte) {
		th := thick(wt)
		x0 := float32(math.Floor(float64(cx + t/2 - th/2)))
		fill(x0, y0, x0+th, y1)
	}
	mid := func(c, extent float32) (float32, float32) { // overlap at the centre
		return c + t/2 - extent/2, c + t/2 + extent/2
	}
	g := t // half the distance between a double line's strokes
	// Double arms: two strokes, which stop short or run on at the centre
	// depending on the arms beside them, so corners and junctions join.
	stop := func(side byte, sign float32) float32 {
		switch side {
		case 3:
			return sign * g
		case 0:
			return -sign * g
		}
		return 0
	}
	if right != 0 {
		if right == 3 {
			fill(cx+stop(up, 1), cy-g, w, cy-g+t)
			fill(cx+stop(down, 1), cy+g, w, cy+g+t)
		} else {
			a, _ := mid(cx, max(hw, t))
			hline(a, w, right)
		}
	}
	if left != 0 {
		if left == 3 {
			fill(0, cy-g, cx+t-stop(up, 1), cy-g+t)
			fill(0, cy+g, cx+t-stop(down, 1), cy+g+t)
		} else {
			_, b := mid(cx, max(hw, t))
			hline(0, b, left)
		}
	}
	if down != 0 {
		if down == 3 {
			fill(cx-g, cy+stop(left, 1), cx-g+t, h)
			fill(cx+g, cy+stop(right, 1), cx+g+t, h)
		} else {
			a, _ := mid(cy, max(vw, t))
			vline(a, h, down)
		}
	}
	if up != 0 {
		if up == 3 {
			fill(cx-g, 0, cx-g+t, cy+t-stop(left, 1))
			fill(cx+g, 0, cx+g+t, cy+t-stop(right, 1))
		} else {
			_, b := mid(cy, max(vw, t))
			vline(0, b, up)
		}
	}
	return true
}

// drawBlock draws U+2580..U+259F: eighths, halves, quadrants and shades.
func (ts *termState) drawBlock(r rune, fill func(x0, y0, x1, y1 float32), shade func(a float32)) {
	w, h := ts.cellW, ts.cellH
	px := func(v float32) float32 { return float32(math.Round(float64(v))) }
	switch {
	case r == 0x2580:
		fill(0, 0, w, px(h/2))
	case r >= 0x2581 && r <= 0x2588: // lower eighths
		fill(0, px(h-h*float32(r-0x2580)/8), w, h)
	case r >= 0x2589 && r <= 0x258f: // left eighths
		fill(0, 0, px(w*float32(0x2590-r)/8), h)
	case r == 0x2590:
		fill(px(w/2), 0, w, h)
	case r >= 0x2591 && r <= 0x2593:
		shade(float32(r-0x2590) / 4)
	case r == 0x2594:
		fill(0, 0, w, px(h/8))
	case r == 0x2595:
		fill(px(w-w/8), 0, w, h)
	default: // quadrants
		const ul, ur, ll, lr = 1, 2, 4, 8
		q := [...]int{ll, lr, ul, ul | ll | lr, ul | lr, ul | ur | ll, ul | ur | lr, ur, ur | ll, ur | ll | lr}[r-0x2596]
		mx, my := px(w/2), px(h/2)
		if q&ul != 0 {
			fill(0, 0, mx, my)
		}
		if q&ur != 0 {
			fill(mx, 0, w, my)
		}
		if q&ll != 0 {
			fill(0, my, mx, h)
		}
		if q&lr != 0 {
			fill(mx, my, w, h)
		}
	}
}

// --------------------------------------------------------------- input --

// termKey sends a key event to a focused terminal; it reports whether the
// terminal took it.
func (w *Window) termKey(n *node, k Key, unshifted Key, code uint32, text string, mods Mods, pressed, repeat bool) bool {
	eng := n.el.term
	if eng == nil {
		return false
	}
	if pressed {
		w.hideTooltip()
		if n.term != nil {
			n.term.blinkStart, w.dirty = time.Now(), true
		}
		switch {
		case termClipboardChord(mods) && (k == 'C' || k == 'c'):
			if s := eng.Selection(); s != "" {
				w.app.sys.SetClipboard(s, false)
			}
			return true
		case termClipboardChord(mods) && (k == 'V' || k == 'v'):
			if s, ok := w.app.sys.Clipboard(false); ok && s != "" {
				w.termPaste(n, s)
			}
			return true
		case mods == ModShift && (k == KeyPageUp || k == KeyPageDown):
			lines := max(1, n.termRows()/2)
			if k == KeyPageUp {
				lines = -lines
			}
			eng.Scroll(lines)
			w.dirty = true
			return true
		}
	} else if termClipboardChord(mods) && (k == 'V' || k == 'v' || k == 'C' || k == 'c') {
		return true
	}
	action := TermPress
	switch {
	case !pressed:
		action = TermRelease
	case repeat:
		action = TermRepeat
	}
	eng.Key(TermKey{Key: k, Unshifted: unshifted, Code: code, Text: text, Mods: mods, Action: action})
	if pressed && n.el.termTyping && n.el.id != "" {
		w.emit(TerminalTyped{ID: n.el.id})
	}
	w.dirty = true // the view may scroll back to the bottom
	return true
}

func (n *node) termRows() int {
	if n.term == nil {
		return 0
	}
	return n.term.rows
}

// termWheel scrolls a terminal's scrollback; dy is logical pixels.
func (n *node) termWheel(dy float32) {
	ts := n.term
	if ts == nil || ts.eng == nil || ts.cellH == 0 {
		return
	}
	ts.wheel += dy
	cell := ts.cellH / max(ts.scale, 0.01)
	lines := int(ts.wheel / cell)
	if lines != 0 {
		ts.wheel -= float32(lines) * cell
		ts.eng.Scroll(lines)
		if c := ts.win; c != nil {
			c.dirty = true
		}
	}
}

// termMouse describes the pointer to a terminal's engine.
func (w *Window) termMouse(n *node, action TermMouseAction, b MouseButton, held bool) TermMouse {
	ts := n.term
	x, y := w.ptrX*w.scale-ts.ox, w.ptrY*w.scale-ts.oy
	col := int(math.Floor(float64(x / ts.cellW)))
	row := int(math.Floor(float64(y / ts.cellH)))
	return TermMouse{
		Action: action, Button: b, Held: held, X: x, Y: y,
		Col: max(0, min(col, ts.cols-1)), Row: max(0, min(row, ts.rows-1)),
		Mods: Mods(w.app.sys.Mods()), Time: time.Now(),
	}
}

func termReady(n *node) bool { return n.term != nil && n.term.eng != nil && n.term.cellW > 0 }

// termPress starts a press on a terminal: the terminal has the pointer
// until the release.
func (w *Window) termPress(n *node, b MouseButton) {
	w.setFocus(n)
	if !termReady(n) {
		return
	}
	if b == ButtonLeft && w.termBarPress(n) {
		return
	}
	mods := appMods(Mods(w.app.sys.Mods()))
	if b == ButtonLeft && mods&ModCtrl != 0 && w.termLinkClick(n, b) {
		return
	}
	if b == ButtonRight {
		w.termLinkClick(n, b)
	}
	eng := n.term.eng
	r := eng.Mouse(w.termMouse(n, TermMousePress, b, false))
	if b == ButtonMiddle && !r.Reported {
		if s, ok := w.app.sys.Clipboard(true); ok && s != "" {
			w.termPaste(n, s)
		}
	}
	if b == ButtonRight && !r.Reported && n.el.id != "" {
		w.click(n, ButtonRight, true) // for a context menu
	}
	w.drag = dragState{kind: dragTerm, node: n, button: b, reported: r.Reported}
	w.dirty = true
}

// termDrag passes the pointer moving with a button held.
func (w *Window) termDrag() {
	d := &w.drag
	if !termReady(d.node) {
		return
	}
	r := d.node.term.eng.Mouse(w.termMouse(d.node, TermMouseMove, d.button, true))
	w.termAutoscroll(r, time.Now())
	w.dirty = true
}

// termAutoscroll starts or stops autoscroll ticks.
func (w *Window) termAutoscroll(r TermMouseResult, now time.Time) {
	d := &w.drag
	if r.Autoscroll != 0 && d.autoscroll == 0 {
		d.tickAt = now.Add(termTick)
	}
	d.autoscroll = r.Autoscroll
}

const termTick = 50 * time.Millisecond

// termTick sends an autoscroll tick if one is due, and schedules the
// next; paintFrame calls it.
func (w *Window) termTick(now time.Time) {
	d := &w.drag
	if d.kind != dragTerm || d.autoscroll == 0 || !termReady(d.node) {
		return
	}
	if !now.Before(d.tickAt) {
		r := d.node.term.eng.Mouse(w.termMouse(d.node, TermMouseTick, d.button, true))
		d.autoscroll = r.Autoscroll
		d.tickAt = now.Add(termTick)
	}
	if d.autoscroll != 0 && (w.wakeAt.IsZero() || d.tickAt.Before(w.wakeAt)) {
		w.wakeAt = d.tickAt
	}
}

// termRelease ends a press on a terminal; a selection made becomes the
// primary selection.
func (w *Window) termRelease(d dragState) {
	if !termReady(d.node) {
		return
	}
	eng := d.node.term.eng
	eng.Mouse(w.termMouse(d.node, TermMouseRelease, d.button, false))
	if d.button == ButtonLeft && !d.reported {
		if s := eng.Selection(); s != "" && s != w.primary {
			w.primary = s
			w.app.sys.SetClipboard(s, true)
		}
	}
	w.dirty = true
}

// termHover passes the pointer moving over a terminal with no button
// held, for programs that track all motion.
func (w *Window) termHover() {
	if t := w.target(); t != nil && t.el.role == roleTerminal && termReady(t) {
		if near := t.term.barNear(w); near != t.term.near {
			t.term.near = near
			w.dirty = true
		}
		w.termLinkHover(t, appMods(Mods(w.app.sys.Mods()))&ModCtrl != 0)
		if t.term.eng.Mouse(w.termMouse(t, TermMouseMove, ButtonLeft, false)).Reported {
			w.dirty = true
		}
	}
}

// joinCells is the text of cells, trailing blanks trimmed (for tests and
// copying).
func joinCells(cells []TermCell) string {
	var sb strings.Builder
	tail := false // the cell after a wide character
	for _, c := range cells {
		switch {
		case tail:
		case c.Text == "":
			sb.WriteByte(' ')
		default:
			sb.WriteString(c.Text)
		}
		tail = c.Attrs&TermWide != 0
	}
	return strings.TrimRight(sb.String(), " ")
}

// syncTerminal brings a terminal's screen up to date from its engine and
// sends its events (effects, search, title, exit). Every terminal in the
// tree syncs each frame before painting, shown or not, so one in a hidden
// tab still reports its bell, notifications and exit (and previews of it
// stay current).
// onDefaultBg says whether a cell's text is on the default background,
// where minimum contrast applies: a background a program gave text is a
// pair it chose (a prompt's white on blue), as a scheme's palette lifted
// against its background would leave it.
func onDefaultBg(cell *TermCell, sc *TermScreen) bool {
	return cell.Bg.A == 0 || cell.Bg == sc.Bg
}

func (n *node) syncTerminal(c *frameCtx) {
	ts := n.termState(c)
	if ts.eng == nil {
		return
	}
	sc := &ts.screen
	// Colors go to the engine here, not when painting, so a hidden
	// terminal has its scheme too.
	if colors := n.termColors(); colors != ts.colors {
		ts.colors = colors
		ts.eng.SetColors(colors)
		ts.invalidate()
	}
	if n.el.termShapeSet && (!ts.shapeSent || ts.shape != n.el.termShape) {
		if sh, ok := ts.eng.(TermCursorShaper); ok {
			sh.SetCursorShape(n.el.termShape)
		}
		ts.shape, ts.shapeSent = n.el.termShape, true
	}
	rows, cols := sc.Rows, sc.Cols
	ts.eng.Update(sc)
	ts.synced = true
	changed := rows != sc.Rows || cols != sc.Cols
	if len(ts.rowDirty) != sc.Rows {
		ts.rowDirty = make([]bool, sc.Rows)
		for y := range ts.rowDirty {
			ts.rowDirty[y] = true
		}
		changed = true
	}
	for y := range min(sc.Rows, len(sc.Dirty)) {
		if sc.Dirty[y] {
			ts.rowDirty[y], sc.Dirty[y] = true, false
			changed = true
		}
	}
	if changed {
		ts.gen++
		if bg, ok := ts.edgeBg(); (ok != ts.edgeOK || bg != ts.edge) && c.win != nil && n.el.id != "" {
			ts.edge, ts.edgeOK = bg, ok
			c.win.emit(TerminalEdge{ID: n.el.id, Color: bg, OK: ok})
		}
	}
	// Silence: output that then stops for the time asked.
	if d := n.el.termSilence; d > 0 && c.win != nil && n.el.id != "" {
		switch {
		case changed && c.now.Sub(ts.born) > activityGrace:
			ts.lastOut, ts.quiet = c.now, false
			c.win.wakeBy(c.now.Add(d))
		case ts.quiet || ts.lastOut.IsZero():
		case c.now.Sub(ts.lastOut) >= d:
			ts.quiet = true
			c.win.emit(TerminalSilence{ID: n.el.id})
		default:
			c.win.wakeBy(ts.lastOut.Add(d))
		}
	}
	// Output in a hidden terminal is reported once each time it's hidden
	// (not in its first moments, while a shell starts).
	if !n.termHidden {
		ts.active = false
	} else if changed && !ts.active && c.now.Sub(ts.born) > activityGrace && c.win != nil && n.el.id != "" {
		ts.active = true
		c.win.emit(TerminalActivity{ID: n.el.id})
	}
	n.termEffects(c)
	if sc.Search != ts.search {
		ts.search = sc.Search
		if c.win != nil && n.el.id != "" {
			c.win.emit(TerminalSearch{ID: n.el.id, TermSearch: sc.Search})
		}
	}
	if sc.Title != ts.title {
		ts.title = sc.Title
		if c.win != nil && n.el.id != "" {
			c.win.emit(TerminalTitle{ID: n.el.id, Title: sc.Title})
		}
	}
	if sc.Exited && !ts.exited {
		ts.exited = true
		if c.win != nil && n.el.id != "" {
			c.win.emit(TerminalExited{ID: n.el.id})
		}
	}
}

// syncTerms syncs every terminal in the tree (the list is remade when the
// tree changes).
func (w *Window) syncTerms(c *frameCtx) {
	if w.termsStale {
		w.terms = w.terms[:0]
		var visit func(n *node, hidden bool)
		visit = func(n *node, hidden bool) {
			hidden = hidden || n.el.style.Hidden || n.el.style.Invisible
			if n.el.role == roleTerminal && n.el.term != nil {
				n.termHidden = hidden
				w.terms = append(w.terms, n)
			}
			for _, k := range n.kids {
				visit(k, hidden)
			}
			if n.pop != nil {
				visit(n.pop, hidden)
			}
		}
		if w.tree != nil {
			visit(w.tree, false)
		}
		w.termsStale = false
	}
	for _, n := range w.terms {
		n.syncTerminal(c)
	}
}

// termNode is the terminal in the tree showing eng, if any.
func (w *Window) termNode(eng TermEngine) *node {
	for _, n := range w.terms {
		if n.el.term == eng {
			return n
		}
	}
	return nil
}

// paintRing fills box (with its rounded corners) but for hole, the grid:
// the margin round it. The hole is a pixel smaller than the grid, so the
// ring runs under its edge cells, drawn over it, and leaves no seam.
func paintRing(l *render.List, box, hole render.Rect, radii render.Radii, fill render.Color, op float32) {
	quad := render.Quad{Rect: box, Radii: radii, Fill: fill, Opacity: op}
	// Whole pixels, so the strips meet without antialiased seams.
	hx0, hy0 := float32(math.Ceil(float64(hole.X+1))), float32(math.Ceil(float64(hole.Y+1)))
	hx1, hy1 := float32(math.Floor(float64(hole.X+hole.W-1))), float32(math.Floor(float64(hole.Y+hole.H-1)))
	hole = render.Rect{X: hx0, Y: hy0, W: hx1 - hx0, H: hy1 - hy0}
	if hole.Empty() {
		l.AddQuad(quad)
		return
	}
	x0, y0, x1, y1 := box.X, box.Y, box.X+box.W, box.Y+box.H
	for _, s := range []render.Rect{
		{X: x0, Y: y0, W: box.W, H: hole.Y - y0},      // above
		{X: x0, Y: hy1, W: box.W, H: y1 - hy1},        // below
		{X: x0, Y: hole.Y, W: hole.X - x0, H: hole.H}, // left
		{X: hx1, Y: hole.Y, W: x1 - hx1, H: hole.H},   // right
	} {
		if s.Empty() {
			continue
		}
		l.PushClip(render.Clip{Rect: s})
		l.AddQuad(quad)
		l.PopClip()
	}
}

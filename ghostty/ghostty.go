//go:build ghostty

package ghostty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	gt "go.mitchellh.com/libghostty"
	"golang.org/x/sys/unix"

	zp "github.com/undefinedopcode/zeropoint"
)

// Options start a terminal.
type Options struct {
	// Command is the program and its arguments; empty runs the user's
	// shell ($SHELL; else zsh on macOS, /bin/sh elsewhere) as a login
	// shell.
	Command    []string
	Dir        string   // the working directory; empty: the current one
	Env        []string // added to the environment
	Scrollback int      // lines of history; 0: 10000
	// Term is $TERM; empty: xterm-256color.
	Term string

	// ResumeToken signs program resume reports (OSC 7577), given to the
	// shell in $OSC7577_TOKEN; empty: a new random one. A restored
	// session can pass the old one so a program resumed in it keeps
	// reporting. NoResume turns the protocol off.
	ResumeToken string
	NoResume    bool

	// ImageStorage is the bytes kept for kitty graphics images; 0: 320
	// MB; negative turns kitty graphics off. NoImageFiles stops programs
	// sending images by file, temporary file or shared memory (they can
	// still send the data inline).
	ImageStorage int64
	NoImageFiles bool

	// OSCLimit is how many bytes of an OSC the terminal doesn't know are
	// kept for TerminalOSC; 0: 64 KiB; negative: none are reported.
	OSCLimit int

	// Source, if set, is where the program is instead of a local process
	// (Command, Dir, Env and Term are then unused): a tmux pane, a remote
	// session, a recording. Its output can include Ghostty snapshots to
	// start again from (see Snapshot).
	Source Source
	// NoReplies drops the terminal's answers to the program's queries
	// (device attributes, cursor position, colors), for a Source whose
	// server answers them itself (tmux, Rex).
	NoReplies bool
}

// A Source is a program a terminal shows that isn't a process it started:
// it reads the program's output from it and writes the user's input to
// it. The terminal reads it from its own goroutine until Read fails;
// io.EOF is the program exiting, with code 0 or ExitCode's.
type Source interface {
	io.Reader
	io.Writer
	// Resize tells the program the terminal's size, in cells and pixels.
	// It's called once before the first Read, then on every change,
	// with the terminal locked: it mustn't call back into the terminal.
	Resize(cols, rows, width, height int) error
	// Close ends it (the terminal is closed); Read should then fail.
	Close() error
}

// A SourceExit is a Source that knows its program's exit status.
type SourceExit interface {
	ExitCode() int
}

// Terminal is a program on a PTY, emulated by libghostty-vt. It is a
// zeropoint.TermEngine.
type Terminal struct {
	mu      sync.Mutex
	opts    Options
	sized   chan struct{} // closed by the first Resize: the program starts
	vt      *gt.Terminal
	titles  titleStrip // screen's title sequences, dropped from the output
	rs      *gt.RenderState
	ri      *gt.RenderStateRowIterator
	rc      *gt.RenderStateRowCells
	keys    *gt.KeyEncoder
	kev     *gt.KeyEvent
	pty     *os.File
	started bool // the program has started (or the Source been sized)
	cmd     *exec.Cmd
	in      *writer
	wake    func()
	exited  bool
	closed  bool
	code    int

	fg, bg zp.Color // defaults from the last Update, to notice changes
	gbuf   []uint32
	style  gt.RenderCellStyle

	// The mouse.
	mice                    *gt.MouseEncoder
	mev                     *gt.MouseEvent
	gesture                 *gt.SelectionGesture
	gPress, gDrag, gRelease *gt.SelectionGestureEvent
	gTick                   *gt.SelectionGestureEvent
	cols, rows              int
	cellW, cellH            float32
	mouseX, mouseY          float32 // the pointer, for wheel reports
	selecting               bool    // a left-button drag is selecting text

	// Kitty graphics (kitty.go).
	kitty  bool // kitty graphics on (the storage limit isn't 0)
	imgs   *gt.RenderStateImageIterator
	info   gt.RenderStateImageInfo
	images map[imageKey]*kittyImage

	boldBright bool            // draw bold text in palette 0-7 as 8-15
	colors     *zp.TermColors  // the last SetColors, for a restored terminal
	cursor     *gt.CursorStyle // the last SetCursorShape's, likewise
	find       findState       // search.go
	effects    []zp.TermEffect // effects.go: queued for Update
	syncSince  time.Time       // when synchronized output began (zero: it's off)
}

var _ zp.TermEngine = (*Terminal)(nil)

// Start runs a program on a new terminal.
func Start(o Options) (*Terminal, error) {
	t := &Terminal{in: newWriter(), sized: make(chan struct{}), opts: o}
	if !o.NoResume && o.ResumeToken == "" {
		t.opts.ResumeToken = zp.NewResumeToken()
	}
	vt, err := gt.NewTerminal(gt.WithSize(80, 24))
	if err != nil {
		return nil, err
	}
	t.vt = vt
	for _, step := range []func() error{
		func() error { return t.setUp(vt) },
		func() (err error) { t.rs, err = gt.NewRenderState(); return },
		func() (err error) { t.ri, err = gt.NewRenderStateRowIterator(); return },
		func() (err error) { t.rc, err = gt.NewRenderStateRowCells(); return },
		func() (err error) { t.keys, err = gt.NewKeyEncoder(); return },
		func() (err error) { t.kev, err = gt.NewKeyEvent(); return },
		func() (err error) { t.mice, err = gt.NewMouseEncoder(); return },
		func() (err error) { t.mev, err = gt.NewMouseEvent(); return },
		func() (err error) { t.gesture, err = gt.NewSelectionGesture(); return },
		func() (err error) {
			t.gPress, err = gt.NewSelectionGestureEvent(gt.SelectionGestureEventTypePress)
			return
		},
		func() (err error) {
			t.gDrag, err = gt.NewSelectionGestureEvent(gt.SelectionGestureEventTypeDrag)
			return
		},
		func() (err error) {
			t.gRelease, err = gt.NewSelectionGestureEvent(gt.SelectionGestureEventTypeRelease)
			return
		},
		func() (err error) {
			t.gTick, err = gt.NewSelectionGestureEvent(gt.SelectionGestureEventTypeAutoscrollTick)
			return
		},
		t.enableKitty,
	} {
		if err = step(); err != nil {
			break
		}
	}
	if err != nil {
		t.free()
		return nil, err
	}

	if o.Source != nil {
		go t.launch()
		return t, nil
	}
	args := o.Command
	if len(args) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = defaultShell()
		}
		args = []string{shell}
	}
	t.cmd = exec.Command(args[0], args[1:]...)
	if len(o.Command) == 0 { // a login shell: "-zsh"
		t.cmd.Args = []string{"-" + filepath.Base(args[0])}
	}
	t.cmd.Dir = o.Dir
	term := o.Term
	if term == "" {
		term = "xterm-256color"
	}
	env := append(os.Environ(), "TERM="+term, "COLORTERM=truecolor", "TERM_PROGRAM=zeropoint")
	if !o.NoResume {
		env = append(env, zp.ResumeEnv+"="+t.opts.ResumeToken)
	}
	t.cmd.Env = append(env, o.Env...)
	if _, err := exec.LookPath(args[0]); err != nil {
		t.free()
		return nil, err
	}
	go t.launch()
	return t, nil
}

// launch starts the program once the terminal knows its size, cells and
// pixels both (programs that draw images ask at once), or after a moment
// if no Resize comes.
func (t *Terminal) launch() {
	select {
	case <-t.sized:
	case <-time.After(time.Second):
	}
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	cols, rows := max(t.cols, 1), max(t.rows, 1)
	if t.cols == 0 {
		cols, rows = 80, 24
	}
	if src := t.opts.Source; src != nil {
		src.Resize(cols, rows, int(float32(cols)*t.cellW), int(float32(rows)*t.cellH))
		t.started = true
		t.mu.Unlock()
		go t.in.run(src)
		t.read(src, func() int {
			if e, ok := src.(SourceExit); ok {
				return e.ExitCode()
			}
			return 0
		})
		return
	}
	p, err := pty.StartWithSize(t.cmd, &pty.Winsize{
		Cols: uint16(cols), Rows: uint16(rows),
		X: uint16(min(float32(cols)*t.cellW, 65535)), Y: uint16(min(float32(rows)*t.cellH, 65535)),
	})
	if err != nil {
		t.exited, t.code = true, 127
		wake := t.wake
		t.mu.Unlock()
		t.in.close()
		if wake != nil {
			wake()
		}
		return
	}
	t.pty, t.started = p, true
	t.mu.Unlock()
	go t.in.run(p)
	t.read(p, func() int {
		t.cmd.Wait()
		code := t.cmd.ProcessState.ExitCode()
		if ws, ok := t.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			code = 128 + int(ws.Signal())
		}
		return code
	})
}

// read feeds the program's output from r to the emulator until it ends,
// then records its exit status from wait.
func (t *Terminal) read(r io.Reader, wait func() int) {
	buf := make([]byte, 64<<10)
	for {
		n, err := r.Read(buf)
		if snap := (*Snapshot)(nil); errors.As(err, &snap) {
			if err = t.restore(snap.R); err == nil {
				continue
			}
		}
		if n > 0 {
			t.mu.Lock()
			if !t.closed {
				t.vt.VTWrite(t.titles.Filter(buf[:n]))
			}
			wake := t.wake
			t.mu.Unlock()
			if wake != nil {
				wake()
			}
		}
		if err != nil {
			break
		}
	}
	code := wait()
	t.mu.Lock()
	t.exited, t.code = true, code
	wake := t.wake
	t.mu.Unlock()
	t.in.close()
	if wake != nil {
		wake()
	}
}

// ExitCode is the program's exit status, once it has exited.
func (t *Terminal) ExitCode() (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.code, t.exited
}

// Close ends the program (SIGHUP, as closing a terminal window does) and
// frees the terminal.
func (t *Terminal) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	if src := t.opts.Source; src != nil {
		src.Close()
	} else if p := t.cmd.Process; p != nil && !t.exited {
		syscall.Kill(-p.Pid, syscall.SIGHUP)
	}
	if t.pty != nil {
		t.pty.Close()
	}
	t.free()
	t.mu.Unlock()
}

func (t *Terminal) free() {
	if t.find.s != nil {
		t.find.s.Close()
	}
	if t.imgs != nil {
		t.imgs.Close()
	}
	for _, e := range []*gt.SelectionGestureEvent{t.gPress, t.gDrag, t.gRelease, t.gTick} {
		if e != nil {
			e.Close()
		}
	}
	if t.gesture != nil {
		t.gesture.Close(t.vt)
	}
	if t.mev != nil {
		t.mev.Close()
	}
	if t.mice != nil {
		t.mice.Close()
	}
	if t.kev != nil {
		t.kev.Close()
	}
	if t.keys != nil {
		t.keys.Close()
	}
	if t.rc != nil {
		t.rc.Close()
	}
	if t.ri != nil {
		t.ri.Close()
	}
	if t.rs != nil {
		t.rs.Close()
	}
	if t.vt != nil {
		t.vt.Close()
	}
}

// Notify implements zeropoint.TermEngine.
func (t *Terminal) Notify(wake func()) {
	t.mu.Lock()
	t.wake = wake
	t.mu.Unlock()
}

func color(c gt.ColorRGB) zp.Color { return zp.RGB(c.R, c.G, c.B) }

func rgb(c zp.Color) *gt.ColorRGB {
	b := func(v float32) uint8 { return uint8(max(0, min(255, v*255+0.5))) }
	return &gt.ColorRGB{R: b(c.R), G: b(c.G), B: b(c.B)}
}

// syncMax is how long a frame drawn with synchronized output (mode 2026)
// is waited for before the screen is shown as it is.
const syncMax = time.Second

// syncHold says whether the screen should stay as last shown, the program
// being mid-frame, and until when at most.
func (t *Terminal) syncHold() (until time.Time, held bool) {
	if on, err := t.vt.Mode(gt.ModeSynchronizedOutput); err != nil || !on {
		t.syncSince = time.Time{}
		return time.Time{}, false
	}
	if t.syncSince.IsZero() {
		t.syncSince = time.Now()
	}
	until = t.syncSince.Add(syncMax)
	return until, time.Now().Before(until)
}

// Update implements zeropoint.TermEngine: it copies the rows Ghostty
// marks dirty.
func (t *Terminal) Update(s *zp.TermScreen) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s.Exited = t.exited
	if t.closed {
		return
	}
	s.Effects = append(s.Effects, t.effects...)
	clear(t.effects)
	t.effects = t.effects[:0]
	s.Wake = t.advanceAnimations()
	if until, held := t.syncHold(); held {
		// The program is drawing a frame (synchronized output): the
		// last one stays until it's done.
		if s.Wake.IsZero() || until.Before(s.Wake) {
			s.Wake = until
		}
		return
	}
	if err := t.rs.Update(t.vt); err != nil {
		return
	}
	if title, err := t.vt.Title(); err == nil {
		s.Title = title
	}
	dirty, _ := t.rs.Dirty()
	cols, _ := t.rs.Cols()
	rows, _ := t.rs.Rows()
	full := dirty == gt.RenderStateDirtyFull
	if s.Cols != int(cols) || s.Rows != int(rows) {
		s.SetSize(int(cols), int(rows))
		full = true
	}
	colors, err := t.rs.Colors()
	if err != nil {
		return
	}
	s.Fg, s.Bg = color(colors.Foreground), color(colors.Background)
	if s.Fg != t.fg || s.Bg != t.bg {
		t.fg, t.bg = s.Fg, s.Bg
		full = true
	}
	if cur, err := t.rs.Cursor(); err == nil {
		s.Cursor = zp.TermCursor{
			X: int(cur.ViewportX), Y: int(cur.ViewportY),
			Visible: cur.Visible && cur.ViewportHasValue,
			Blink:   cur.Blinking,
		}
		if cur.WideTail && s.Cursor.X > 0 {
			s.Cursor.X--
		}
		switch cur.VisualStyle {
		case gt.CursorStyleBar:
			s.Cursor.Style = zp.TermCursorBar
		case gt.CursorStyleUnderline:
			s.Cursor.Style = zp.TermCursorUnderline
		}
		if colors.CursorHasValue {
			s.Cursor.Color = color(colors.Cursor)
		}
	}
	if sb, err := t.vt.Scrollbar(); err == nil {
		s.Scroll = zp.TermScroll{Total: int(sb.Total), Offset: int(sb.Offset), Len: int(sb.Len)}
	}
	t.copyImages(s)
	defer func() {
		if at := t.updateFind(s); !at.IsZero() && (s.Wake.IsZero() || at.Before(s.Wake)) {
			s.Wake = at
		}
	}()
	if dirty == gt.RenderStateDirtyFalse && !full {
		return
	}
	if err := t.rs.RowIterator(t.ri); err != nil {
		return
	}
	for y := 0; t.ri.Next() && y < s.Rows; y++ {
		if rowDirty, _ := t.ri.Dirty(); !full && !rowDirty {
			continue
		}
		t.copyRow(s.Row(y), colors)
		s.Dirty[y] = true
		t.ri.SetDirty(false)
	}
	t.rs.SetDirty(gt.RenderStateDirtyFalse)
}

// ascii holds one-character strings, so most cells don't allocate.
var ascii [128]string

func init() {
	for i := range ascii {
		ascii[i] = string(rune(i))
	}
}

func (t *Terminal) copyRow(row []zp.TermCell, colors *gt.RenderStateColors) {
	if err := t.ri.Cells(t.rc); err != nil {
		return
	}
	raw, rawErr := t.ri.CellsRaw()
	for x := 0; x < len(row) && t.rc.Next(); x++ {
		var c zp.TermCell
		g, err := t.rc.GraphemesInto(t.gbuf[:0])
		if err == nil {
			t.gbuf = g
		}
		switch {
		case len(g) == 0:
		case len(g) == 1 && g[0] < 128:
			c.Text = ascii[g[0]]
		default:
			buf := make([]byte, 0, len(g)*3)
			for _, r := range g {
				buf = utf8.AppendRune(buf, rune(r))
			}
			c.Text = string(buf)
		}
		if err := t.rc.StyleInto(&t.style); err == nil {
			st := &t.style
			if st.HasForeground {
				c.Fg = color(st.Foreground)
			}
			if st.HasBackground {
				c.Bg = color(st.Background)
			}
			if st.Inverse {
				fg, bg := c.Fg, c.Bg
				if fg.A == 0 {
					fg = color(colors.Foreground)
				}
				if bg.A == 0 {
					bg = color(colors.Background)
				}
				c.Fg, c.Bg = bg, fg
			}
			if st.Bold {
				c.Attrs |= zp.TermBold
				if t.boldBright && st.HasForeground {
					if raw, err := t.rc.Style(); err == nil {
						if fc := raw.FgColor(); fc.Tag == gt.StyleColorPalette && fc.Palette < 8 {
							c.Fg = color(colors.Palette[fc.Palette+8])
						}
					}
				}
			}
			if st.Italic {
				c.Attrs |= zp.TermItalic
			}
			if st.Faint {
				c.Attrs |= zp.TermFaint
			}
			if st.Underline {
				c.Attrs |= zp.TermUnderline
			}
			if st.Strikethrough {
				c.Attrs |= zp.TermStrike
			}
		}
		if len(g) > 0 && rawErr == nil && x < raw.Len() {
			if w, err := raw.Cell(x).Wide(); err == nil && w == gt.CellWideWide {
				c.Attrs |= zp.TermWide
			}
		}
		if sel, err := t.rc.Selected(); err == nil && sel {
			c.Attrs |= zp.TermSelected
		}
		if rawErr == nil && x < raw.Len() {
			if l, err := raw.Cell(x).HasHyperlink(); err == nil && l {
				c.Attrs |= zp.TermLink
			}
		}
		row[x] = c
	}
}

// LinkAt implements zeropoint.TermEngine.
func (t *Terminal) LinkAt(col, row int) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ""
	}
	ref, err := t.vt.GridRef(gt.Point{Tag: gt.PointTagViewport, X: uint16(col), Y: uint32(row)})
	if err != nil {
		return ""
	}
	url, _ := ref.HyperlinkURI()
	return url
}

// Resize implements zeropoint.TermEngine.
func (t *Terminal) Resize(cols, rows int, cellW, cellH float32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.vt.Resize(uint16(cols), uint16(rows), uint32(cellW), uint32(cellH))
	t.cols, t.rows, t.cellW, t.cellH = cols, rows, cellW, cellH
	if !t.started {
		select {
		case <-t.sized:
		default:
			close(t.sized)
		}
		return
	}
	if src := t.opts.Source; src != nil {
		src.Resize(cols, rows, int(float32(cols)*cellW), int(float32(rows)*cellH))
		return
	}
	pty.Setsize(t.pty, &pty.Winsize{
		Cols: uint16(cols), Rows: uint16(rows),
		X: uint16(min(float32(cols)*cellW, 65535)), Y: uint16(min(float32(rows)*cellH, 65535)),
	})
}

// SetColors implements zeropoint.TermEngine.
func (t *Terminal) SetColors(c zp.TermColors) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	setColors(t.vt, c)
	t.boldBright = c.BoldBright
	t.colors = &c
	t.rs.SetDirty(gt.RenderStateDirtyFull)
}

// setColors gives vt c's default colours and palette.
func setColors(vt *gt.Terminal, c zp.TermColors) {
	vt.SetColorForeground(rgb(c.Fg))
	vt.SetColorBackground(rgb(c.Bg))
	if c.Cursor.A > 0 {
		vt.SetColorCursor(rgb(c.Cursor))
	} else {
		vt.SetColorCursor(nil)
	}
	p := gt.DefaultPalette()
	for i, col := range c.Palette {
		if col.A > 0 {
			p[i] = *rgb(col)
		}
	}
	vt.SetColorPalette(&p)
}

// SetCursorShape implements zeropoint.TermCursorShaper: the shape a
// reset (DECSCUSR 0) selects, applied now as a reset would.
func (t *Terminal) SetCursorShape(s zp.TermCursorStyle) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	style := map[zp.TermCursorStyle]gt.CursorStyle{
		zp.TermCursorBlock: gt.CursorStyleBlock, zp.TermCursorBar: gt.CursorStyleBar, zp.TermCursorUnderline: gt.CursorStyleUnderline,
	}[s]
	t.vt.SetDefaultCursorStyle(&style)
	t.cursor = &style
	t.vt.VTWrite([]byte("\x1b[0 q"))
	t.rs.SetDirty(gt.RenderStateDirtyFull)
}

// Key implements zeropoint.TermEngine, encoding the key as the program's
// modes ask (application cursor keys, the kitty keyboard protocol).
func (t *Terminal) Key(k zp.TermKey) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.exited {
		return
	}
	ev := t.kev
	switch k.Action {
	case zp.TermRepeat:
		ev.SetAction(gt.KeyActionRepeat)
	case zp.TermRelease:
		ev.SetAction(gt.KeyActionRelease)
	default:
		ev.SetAction(gt.KeyActionPress)
	}
	ev.SetKey(physicalKey(k.Code))
	mods := ghosttyMods(k.Mods)
	ev.SetMods(mods)
	// Text from Ctrl+key is a control character; the encoder wants the
	// key's own text and works out the rest.
	text := k.Text
	if r, _ := utf8.DecodeRuneInString(text); r < 0x20 || r == 0x7f {
		text = ""
	}
	ev.SetUTF8(text)
	var consumed gt.Mods
	if text != "" && mods&gt.ModShift != 0 {
		consumed |= gt.ModShift
	}
	ev.SetConsumedMods(consumed)
	ev.SetUnshiftedCodepoint(keysymRune(uint32(k.Unshifted)))
	t.keys.SetFromTerminal(t.vt)
	data, err := t.keys.Encode(ev)
	if err != nil || len(data) == 0 {
		return
	}
	if k.Action != zp.TermRelease {
		t.vt.ScrollViewportBottom()
	}
	t.in.write(data)
}

// Paste implements zeropoint.TermEngine: bracketed if the program asked.
func (t *Terminal) Paste(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.exited {
		return
	}
	bracketed, _ := t.vt.Mode(gt.ModeBracketedPaste)
	if data, err := gt.PasteEncode([]byte(text), bracketed); err == nil {
		t.vt.ScrollViewportBottom()
		t.in.write(data)
	}
}

// Focus implements zeropoint.TermEngine: it tells programs that asked.
func (t *Terminal) Focus(in bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.exited {
		return
	}
	if on, err := t.vt.Mode(gt.ModeFocusEvent); err != nil || !on {
		return
	}
	ev := gt.FocusLost
	if in {
		ev = gt.FocusGained
	}
	if data, err := gt.FocusEncode(ev); err == nil {
		t.in.write(data)
	}
}

// Scroll implements zeropoint.TermEngine: wheel reports to a program
// that tracks the mouse, arrow keys on the alternate screen (less, vim)
// as most terminals do, or else the scrollback.
func (t *Terminal) Scroll(lines int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if !t.exited && t.tracking() {
		b := gt.MouseButtonFive // down
		if lines < 0 {
			b, lines = gt.MouseButtonFour, -lines
		}
		ev := t.mev
		ev.SetAction(gt.MouseActionPress)
		ev.SetButton(b)
		ev.SetMods(0)
		ev.SetPosition(t.gridPos(t.mouseX, t.mouseY))
		for range lines {
			t.encodeMouse(false)
		}
		return
	}
	if screen, err := t.vt.ActiveScreen(); err == nil && screen == gt.ScreenAlternate {
		if t.exited {
			return
		}
		key := gt.KeyArrowDown
		if lines < 0 {
			key, lines = gt.KeyArrowUp, -lines
		}
		ev := t.kev
		ev.SetAction(gt.KeyActionPress)
		ev.SetKey(key)
		ev.SetMods(0)
		ev.SetConsumedMods(0)
		ev.SetUTF8("")
		ev.SetUnshiftedCodepoint(0)
		t.keys.SetFromTerminal(t.vt)
		if data, err := t.keys.Encode(ev); err == nil {
			for range lines {
				t.in.write(data)
			}
		}
		return
	}
	t.vt.ScrollViewportDelta(lines)
}

// tracking reports whether the program asked for mouse reports.
func (t *Terminal) tracking() bool {
	for _, m := range []gt.Mode{gt.ModeMouseEventX10, gt.ModeMouseEventNormal, gt.ModeMouseEventButton, gt.ModeMouseEventAny} {
		if on, err := t.vt.Mode(m); err == nil && on {
			return true
		}
	}
	return false
}

// gridCell is the cell size the program is told (whole pixels, as
// Resize gives it): what its pixel positions (SGR-Pixels) count in.
func (t *Terminal) gridCell() (w, h float32) {
	return float32(uint32(max(1, t.cellW))), float32(uint32(max(1, t.cellH)))
}

// gridPos is a position in the grid's pixels (x, y from its top left) as
// the program counts them: scaled to its whole-pixel cells, so pixel
// reports and the cells found from them agree with the screen when
// cells are fractional (x at column 100 of 8.4px cells is 800, not 840).
func (t *Terminal) gridPos(x, y float32) gt.MousePosition {
	w, h := t.gridCell()
	return gt.MousePosition{X: x * w / max(1, t.cellW), Y: y * h / max(1, t.cellH)}
}

// encodeMouse sends t.mev to the program, as its modes ask.
func (t *Terminal) encodeMouse(held bool) {
	t.mice.SetFromTerminal(t.vt)
	w, h := t.gridCell()
	t.mice.SetSize(gt.MouseEncoderSize{
		ScreenWidth: uint32(float32(t.cols) * w), ScreenHeight: uint32(float32(t.rows) * h),
		CellWidth: uint32(w), CellHeight: uint32(h),
	})
	t.mice.SetAnyButtonPressed(held)
	if data, err := t.mice.Encode(t.mev); err == nil && len(data) > 0 {
		t.in.write(data)
	}
}

// epoch is when gesture timestamps count from.
var epoch = time.Now()

// Mouse implements zeropoint.TermEngine: reports to a program that asked
// for them (unless Shift is held), else text selection with Ghostty's
// gesture rules (double click: a word, triple: the line; Alt: a
// rectangle), autoscrolling past the top and bottom.
func (t *Terminal) Mouse(m zp.TermMouse) zp.TermMouseResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed || t.cols == 0 {
		return zp.TermMouseResult{}
	}
	t.mouseX, t.mouseY = m.X, m.Y
	if !t.selecting && m.Action != zp.TermMouseTick && !t.exited && t.tracking() && m.Mods&zp.ModShift == 0 {
		t.report(m)
		return zp.TermMouseResult{Reported: true}
	}
	if m.Button != zp.ButtonLeft || m.Action == zp.TermMouseMove && !m.Held {
		return zp.TermMouseResult{}
	}
	ref, err := t.vt.GridRef(gt.Point{Tag: gt.PointTagViewport, X: uint16(m.Col), Y: uint32(m.Row)})
	if err != nil {
		return zp.TermMouseResult{}
	}
	pos := gt.SurfacePosition{X: float64(m.X), Y: float64(m.Y)}
	geom := gt.SelectionGestureGeometry{
		Columns: uint32(t.cols), CellWidth: uint32(max(1, t.cellW)),
		ScreenHeight: uint32(max(1, float32(t.rows)*t.cellH)),
	}
	var ev *gt.SelectionGestureEvent
	switch m.Action {
	case zp.TermMousePress:
		ev = t.gPress
		ev.SetRef(ref)
		ev.SetPosition(pos)
		ev.SetTimeNS(uint64(m.Time.Sub(epoch)))
		ev.SetRepeatDistance(float64(t.cellW))
		ev.SetRepeatIntervalNS(uint64(500 * time.Millisecond))
		t.selecting = true
	case zp.TermMouseMove:
		ev = t.gDrag
		ev.SetRef(ref)
		ev.SetPosition(pos)
		ev.SetGeometry(geom)
		ev.SetRectangle(m.Mods&zp.ModAlt != 0)
	case zp.TermMouseTick:
		ev = t.gTick
		ev.SetViewport(gt.PointCoordinate{X: uint16(m.Col), Y: uint32(m.Row)})
		ev.SetPosition(pos)
		ev.SetGeometry(geom)
		ev.SetRectangle(m.Mods&zp.ModAlt != 0)
	case zp.TermMouseRelease:
		ev = t.gRelease
		ev.SetRef(ref)
		ev.SetPosition(pos)
		t.selecting = false
	}
	sel, err := t.gesture.Event(t.vt, ev)
	switch {
	case err != nil:
	case sel != nil:
		t.vt.SetSelection(sel)
	case m.Action == zp.TermMousePress:
		t.vt.SetSelection(nil) // a single click clears
	}
	var r zp.TermMouseResult
	if t.selecting {
		switch dir, _ := t.gesture.Autoscroll(t.vt); dir {
		case gt.SelectionGestureAutoscrollUp:
			r.Autoscroll = -1
		case gt.SelectionGestureAutoscrollDown:
			r.Autoscroll = 1
		}
	}
	return r
}

// report sends a mouse event to the program.
func (t *Terminal) report(m zp.TermMouse) {
	ev := t.mev
	b := gt.MouseButtonLeft
	switch m.Button {
	case zp.ButtonRight:
		b = gt.MouseButtonRight
	case zp.ButtonMiddle:
		b = gt.MouseButtonMiddle
	}
	held := false
	switch m.Action {
	case zp.TermMousePress:
		ev.SetAction(gt.MouseActionPress)
		ev.SetButton(b)
		held = true
	case zp.TermMouseRelease:
		ev.SetAction(gt.MouseActionRelease)
		ev.SetButton(b)
	default:
		ev.SetAction(gt.MouseActionMotion)
		if m.Held {
			ev.SetButton(b)
			held = true
		} else {
			ev.ClearButton()
		}
	}
	ev.SetMods(ghosttyMods(m.Mods))
	ev.SetPosition(t.gridPos(m.X, m.Y))
	t.encodeMouse(held)
}

// Selection implements zeropoint.TermEngine: the selected text, soft
// wrapped lines joined.
func (t *Terminal) Selection() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ""
	}
	sel, err := t.vt.Selection()
	if err != nil || sel == nil {
		return ""
	}
	f, err := gt.NewFormatter(t.vt, gt.WithFormatterSelection(sel), gt.WithFormatterTrim(true), gt.WithFormatterUnwrap(true))
	if err != nil {
		return ""
	}
	defer f.Close()
	text, _ := f.FormatString()
	return text
}

func ghosttyMods(m zp.Mods) gt.Mods {
	var g gt.Mods
	if m&zp.ModShift != 0 {
		g |= gt.ModShift
	}
	if m&zp.ModCtrl != 0 {
		g |= gt.ModCtrl
	}
	if m&zp.ModAlt != 0 {
		g |= gt.ModAlt
	}
	if m&zp.ModSuper != 0 {
		g |= gt.ModSuper
	}
	return g
}

// keysymRune is the character an XKB keysym stands for, or 0.
func keysymRune(sym uint32) rune {
	switch {
	case sym >= 0x20 && sym <= 0x7e, sym >= 0xa0 && sym <= 0xff:
		return rune(sym)
	case sym >= 0x01000100 && sym <= 0x0110ffff:
		return rune(sym - 0x01000000)
	}
	return 0
}

// --------------------------------------------------------------- writer --

// writer queues input for the PTY, so the emulator (which writes replies
// while parsing output) never blocks on a program that isn't reading.
type writer struct {
	mu     sync.Mutex
	cond   *sync.Cond
	queue  [][]byte
	closed bool
}

func newWriter() *writer {
	w := &writer{}
	w.cond = sync.NewCond(&w.mu)
	return w
}

func (w *writer) write(b []byte) {
	w.mu.Lock()
	if !w.closed {
		w.queue = append(w.queue, append([]byte(nil), b...))
		w.cond.Signal()
	}
	w.mu.Unlock()
}

func (w *writer) close() {
	w.mu.Lock()
	w.closed = true
	w.cond.Signal()
	w.mu.Unlock()
}

func (w *writer) run(out io.Writer) {
	for {
		w.mu.Lock()
		for len(w.queue) == 0 && !w.closed {
			w.cond.Wait()
		}
		if w.closed {
			w.mu.Unlock()
			return
		}
		q := w.queue
		w.queue = nil
		w.mu.Unlock()
		for _, b := range q {
			if _, err := out.Write(b); err != nil && !errors.Is(err, syscall.EINTR) {
				return
			}
		}
	}
}

// ResumeToken is the token program resume reports (OSC 7577) are signed
// with, to save with a session, or "" with Options.NoResume.
func (t *Terminal) ResumeToken() string { return t.opts.ResumeToken }

// Pid is the program's process ID (the shell's, for a shell), or 0 before
// it has started.
func (t *Terminal) Pid() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cmd == nil || t.cmd.Process == nil {
		return 0
	}
	return t.cmd.Process.Pid
}

// ForegroundPid is the process group in the terminal's foreground (the
// job the shell is running, or the shell), or 0 if it can't be told: to
// warn before closing a terminal with something running.
func (t *Terminal) ForegroundPid() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pty == nil || t.exited {
		return 0
	}
	pgrp, err := unix.IoctlGetInt(int(t.pty.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return 0
	}
	return pgrp
}

// Clear clears the history, and the screen above the cursor's line,
// which moves to the top so a prompt stays where it can be seen, as
// Ghostty's Clear Screen. Only the terminal changes: the program isn't
// told. The alternate screen (a full-screen program's) is left alone.
func (t *Terminal) Clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	if screen, err := t.vt.ActiveScreen(); err != nil || screen == gt.ScreenAlternate {
		return
	}
	var b []byte
	if y, err := t.vt.CursorY(); err == nil && y > 0 {
		// Save the cursor, delete the rows above it from the top, and put
		// it back as many rows up.
		b = fmt.Appendf(b, "\x1b7\x1b[H\x1b[%dM\x1b8\x1b[%dA", y, y)
	}
	b = append(b, "\x1b[3J"...) // the history
	t.vt.VTWrite(b)
	t.rs.SetDirty(gt.RenderStateDirtyFull)
	t.wakeLocked()
}

// Text is the screen's text with its history, soft-wrapped lines joined
// and trailing spaces trimmed: to save a terminal's output.
func (t *Terminal) Text() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ""
	}
	f, err := gt.NewFormatter(t.vt, gt.WithFormatterUnwrap(true), gt.WithFormatterTrim(true))
	if err != nil {
		return ""
	}
	defer f.Close()
	text, _ := f.FormatString()
	return text
}

// Cwd is the working directory of the job in the terminal's foreground
// (or the shell), as the system says (/proc on Linux, proc_pidinfo on
// macOS): for shells that don't report it with OSC 7 (TerminalCwd), to
// open a new terminal where this one is. "" if it can't be told (it has
// exited, or it's a Source).
func (t *Terminal) Cwd() string {
	pid := t.ForegroundPid()
	if pid == 0 {
		pid = t.Pid()
	}
	if pid == 0 {
		return ""
	}
	return processCwd(pid)
}

// defaultShell is the shell with no $SHELL: the system's own.
func defaultShell() string {
	if runtime.GOOS == "darwin" {
		return "/bin/zsh"
	}
	return "/bin/sh"
}

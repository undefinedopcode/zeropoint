//go:build ghostty

package ghostty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"unicode/utf8"

	"github.com/creack/pty"
	gt "go.mitchellh.com/libghostty"

	zp "github.com/undefinedopcode/zeropoint"
)

// Options start a terminal.
type Options struct {
	// Command is the program and its arguments; empty runs the user's
	// shell ($SHELL, or /bin/sh) as a login shell.
	Command    []string
	Dir        string   // the working directory; empty: the current one
	Env        []string // added to the environment
	Scrollback int      // lines of history; 0: 10000
}

// Terminal is a program on a PTY, emulated by libghostty-vt. It is a
// zeropoint.TermEngine.
type Terminal struct {
	mu     sync.Mutex
	vt     *gt.Terminal
	rs     *gt.RenderState
	ri     *gt.RenderStateRowIterator
	rc     *gt.RenderStateRowCells
	keys   *gt.KeyEncoder
	kev    *gt.KeyEvent
	pty    *os.File
	cmd    *exec.Cmd
	in     *writer
	wake   func()
	exited bool
	closed bool
	code   int

	fg, bg zp.Color // defaults from the last Update, to notice changes
	gbuf   []uint32
	style  gt.RenderCellStyle
}

var _ zp.TermEngine = (*Terminal)(nil)

// Start runs a program on a new terminal.
func Start(o Options) (*Terminal, error) {
	t := &Terminal{in: newWriter()}
	scroll := o.Scrollback
	if scroll == 0 {
		scroll = 10000
	}
	var err error
	t.vt, err = gt.NewTerminal(
		gt.WithSize(80, 24),
		gt.WithMaxScrollbackLines(uint(scroll)),
		gt.WithWritePty(func(_ *gt.Terminal, data []byte) { t.in.write(data) }),
	)
	if err != nil {
		return nil, err
	}
	if t.rs, err = gt.NewRenderState(); err == nil {
		if t.ri, err = gt.NewRenderStateRowIterator(); err == nil {
			if t.rc, err = gt.NewRenderStateRowCells(); err == nil {
				if t.keys, err = gt.NewKeyEncoder(); err == nil {
					t.kev, err = gt.NewKeyEvent()
				}
			}
		}
	}
	if err != nil {
		t.free()
		return nil, err
	}

	args := o.Command
	if len(args) == 0 {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		args = []string{shell}
	}
	t.cmd = exec.Command(args[0], args[1:]...)
	if len(o.Command) == 0 { // a login shell: "-zsh"
		t.cmd.Args = []string{"-" + filepath.Base(args[0])}
	}
	t.cmd.Dir = o.Dir
	t.cmd.Env = append(append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=zeropoint"), o.Env...)
	t.pty, err = pty.StartWithSize(t.cmd, &pty.Winsize{Cols: 80, Rows: 24})
	if err != nil {
		t.free()
		return nil, err
	}
	go t.in.run(t.pty)
	go t.read()
	return t, nil
}

// read feeds the program's output to the emulator until it ends.
func (t *Terminal) read() {
	buf := make([]byte, 64<<10)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			t.mu.Lock()
			if !t.closed {
				t.vt.VTWrite(buf[:n])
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
	t.cmd.Wait()
	code := t.cmd.ProcessState.ExitCode()
	if ws, ok := t.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		code = 128 + int(ws.Signal())
	}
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
	if p := t.cmd.Process; p != nil && !t.exited {
		syscall.Kill(-p.Pid, syscall.SIGHUP)
	}
	t.pty.Close()
	t.free()
	t.mu.Unlock()
}

func (t *Terminal) free() {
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

// Update implements zeropoint.TermEngine: it copies the rows Ghostty
// marks dirty.
func (t *Terminal) Update(s *zp.TermScreen) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s.Exited = t.exited
	if t.closed {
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
		row[x] = c
	}
}

// Resize implements zeropoint.TermEngine.
func (t *Terminal) Resize(cols, rows int, cellW, cellH float32) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.vt.Resize(uint16(cols), uint16(rows), uint32(cellW), uint32(cellH))
	pty.Setsize(t.pty, &pty.Winsize{
		Cols: uint16(cols), Rows: uint16(rows),
		X: uint16(min(float32(cols)*cellW, 65535)), Y: uint16(min(float32(rows)*cellH, 65535)),
	})
}

// SetColors implements zeropoint.TermEngine.
func (t *Terminal) SetColors(fg, bg zp.Color) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.vt.SetColorForeground(rgb(fg))
	t.vt.SetColorBackground(rgb(bg))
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

// Scroll implements zeropoint.TermEngine: the scrollback, or on the
// alternate screen (less, vim), arrow keys, as most terminals do.
func (t *Terminal) Scroll(lines int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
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

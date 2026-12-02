package zeropoint

import (
	"strings"
	"time"
)

// Things programs do in a terminal for the app to act on: ring the bell,
// post a notification, change directory, report progress or status
// (OSC 7501) or how to resume them (OSC 7577, termresume.go), mark their
// prompts, write the clipboard, reset the terminal, or send an OSC the
// terminal doesn't know. An engine queues them in
// TermScreen.Effects; the toolkit sends each as an event carrying the
// terminal's ID (Terminal elements without an ID drop them).

// TermEffect is one of the Terminal* events below, without its ID.
type TermEffect interface {
	Event
	withID(id string) Event
}

// TerminalBell reports the bell (BEL).
type TerminalBell struct{ ID string }

// TerminalNotify reports a program asking for a desktop notification
// (OSC 9, OSC 777). Title is empty for OSC 9.
type TerminalNotify struct {
	ID          string
	Title, Body string
}

// TerminalCwd reports the program's working directory (OSC 7).
type TerminalCwd struct {
	ID  string
	Dir string
}

// TermProgressState is a progress report's state (OSC 9;4).
type TermProgressState uint8

const (
	TermProgressRemove TermProgressState = iota // none to show any more
	TermProgressSet                             // Percent done
	TermProgressError
	TermProgressIndeterminate // busy, no percentage
	TermProgressPause
)

// TerminalProgress reports a program's progress (ConEmu's OSC 9;4), for
// a bar on its tab or the taskbar. Percent is -1 when not given.
type TerminalProgress struct {
	ID      string
	State   TermProgressState
	Percent int
}

// TermStatusState is what a program says it's doing (OSC 7501).
type TermStatusState uint8

const (
	TermStatusIdle    TermStatusState = iota // at its own prompt
	TermStatusWorking                        // busy, not needing the user
	TermStatusDone                           // finished: something to look at
	TermStatusBlocked                        // needs the user: see Kind
	TermStatusError                          // failed and stopped
	TermStatusClear                          // forget Record and those under it
)

// TermStatusKind is what a blocked program needs.
type TermStatusKind uint8

const (
	TermNeedsNothing TermStatusKind = iota
	TermNeedsPermission
	TermNeedsAnswer
	TermNeedsAuth
)

// TerminalStatus is a program status report (OSC 7501, the program
// status protocol): long-running work such as builds and coding agents
// saying what they're doing, so the app can show when one finishes or
// needs the user. Record names what it's about ("" for the program
// itself; "a/b" nests under "a"); a report replaces its record whole.
// Progress is a percentage, or -1. See
// https://www.superlogical.com/rex/docs/build/program-status for the
// rules on keeping records.
type TerminalStatus struct {
	ID       string
	Record   string
	State    TermStatusState
	Kind     TermStatusKind
	Progress int
	App      string // for grouping and icons, not display
	Title    string
	Message  string
}

// TerminalReset reports a program resetting the terminal (RIS, ESC c).
// Program status records from it should go (a TerminalStatus clearing
// them all comes first).
type TerminalReset struct{ ID string }

// TerminalOSC is an operating system command the terminal doesn't handle
// itself, for apps with their own: Number, and Body after its ";"
// (Truncated if longer than the engine keeps).
type TerminalOSC struct {
	ID        string
	Number    int
	Body      string
	Truncated bool
}

// TermPromptStep is a step of a shell command (OSC 133).
type TermPromptStep uint8

const (
	TermPromptShown   TermPromptStep = iota // the shell drew its prompt
	TermPromptInput                         // the user can type
	TermPromptRunning                       // a command started
	TermPromptEnded                         // it ended: ExitCode, if HasExit
)

// TerminalPrompt reports the shell's integration marking its prompt and
// commands (OSC 133).
type TerminalPrompt struct {
	ID       string
	Step     TermPromptStep
	ExitCode int
	HasExit  bool
}

// TerminalClipboard reports a program writing the clipboard (OSC 52).
// The toolkit sets it, unless the Terminal has ClipboardWrite(false), in
// which case Set is false and the app may ask first.
type TerminalClipboard struct {
	ID      string
	Text    string
	Primary bool // the primary selection, not the clipboard
	Set     bool
}

func (TerminalBell) isEvent()      {}
func (TerminalNotify) isEvent()    {}
func (TerminalCwd) isEvent()       {}
func (TerminalProgress) isEvent()  {}
func (TerminalStatus) isEvent()    {}
func (TerminalPrompt) isEvent()    {}
func (TerminalClipboard) isEvent() {}
func (TerminalReset) isEvent()     {}
func (TerminalOSC) isEvent()       {}

func (e TerminalBell) withID(id string) Event      { e.ID = id; return e }
func (e TerminalNotify) withID(id string) Event    { e.ID = id; return e }
func (e TerminalCwd) withID(id string) Event       { e.ID = id; return e }
func (e TerminalProgress) withID(id string) Event  { e.ID = id; return e }
func (e TerminalStatus) withID(id string) Event    { e.ID = id; return e }
func (e TerminalPrompt) withID(id string) Event    { e.ID = id; return e }
func (e TerminalClipboard) withID(id string) Event { e.ID = id; return e }
func (e TerminalReset) withID(id string) Event     { e.ID = id; return e }
func (e TerminalOSC) withID(id string) Event       { e.ID = id; return e }

// VisualBell flashes the terminal when the bell rings.
func (e *El) VisualBell(on bool) *El {
	e.termFlash = on
	return e
}

// ClipboardWrite sets whether programs may write the clipboard (OSC 52)
// without the app (on by default; reads are always refused).
func (e *El) ClipboardWrite(on bool) *El {
	e.termNoClip = !on
	return e
}

const bellFlash = 250 * time.Millisecond

// termEffects sends the screen's effects as events, and acts on the
// bell and clipboard writes.
func (n *node) termEffects(c *frameCtx) {
	ts := n.term
	sc := &ts.screen
	for _, ef := range sc.Effects {
		switch e := ef.(type) {
		case TerminalBell:
			if n.el.termFlash {
				ts.bellAt = c.now
			}
		case TerminalClipboard:
			if !n.el.termNoClip && c.win != nil {
				c.win.app.sys.SetClipboard(e.Text, e.Primary)
				if e.Primary {
					c.win.primary = e.Text
				}
				e.Set = true
				ef = e
			}
		}
		if c.win != nil && n.el.id != "" {
			c.win.emit(ef.withID(n.el.id))
		}
	}
	clear(sc.Effects)
	sc.Effects = sc.Effects[:0]
}

// TerminalPaste reports a paste held back for the app to confirm (with
// PasteConfirm): it pastes Text itself (the engine's Paste) if the user
// agrees.
type TerminalPaste struct {
	ID   string
	Text string
}

func (TerminalPaste) isEvent() {}

// PasteTrim drops trailing newlines from what's pasted into a terminal,
// so a pasted command waits for Enter.
func (e *El) PasteTrim(on bool) *El {
	e.termPasteTrim = on
	return e
}

// PasteConfirm holds back pastes of more than one line, sending
// TerminalPaste for the app to confirm (a Terminal without an ID pastes
// them).
func (e *El) PasteConfirm(on bool) *El {
	e.termPasteAsk = on
	return e
}

// termPaste pastes s into terminal n, as its options say.
func (w *Window) termPaste(n *node, s string) {
	if n.el.termPasteTrim {
		s = strings.TrimRight(s, "\r\n")
	}
	if s == "" {
		return
	}
	if n.el.termPasteAsk && n.el.id != "" && strings.ContainsAny(s, "\r\n") {
		w.emit(TerminalPaste{ID: n.el.id, Text: s})
		return
	}
	n.el.term.Paste(s)
}

// A copy or paste asked for by the app (a toolbar's buttons).
type termOp struct {
	id    string
	paste bool
	links bool        // ListLinks
	key   *KeyPressed // TerminalKey
}

// Copy copies the selection in the terminal with this ID to the
// clipboard, as Ctrl+Shift+C does there. Safe from any goroutine.
func (w *Window) Copy(id string) { w.queueTermOp(termOp{id: id}) }

// Paste pastes the clipboard into the terminal with this ID, as
// Ctrl+Shift+V does there (trimmed, and confirmed with TerminalPaste, as
// its options say). Safe from any goroutine.
func (w *Window) Paste(id string) { w.queueTermOp(termOp{id: id, paste: true}) }

func (w *Window) queueTermOp(op termOp) {
	w.mu.Lock()
	w.termOps = append(w.termOps, op)
	w.mu.Unlock()
	w.app.sys.Wake()
}

func (w *Window) runTermOp(op termOp) {
	n := w.byID(op.id)
	if n == nil || n.el.term == nil {
		if op.links { // no terminal: no links, but an answer
			w.emit(TerminalLinks{ID: op.id, Pointer: -1})
		}
		return
	}
	if op.key != nil {
		w.forwardKey(n, *op.key)
		return
	}
	if op.links {
		w.listLinks(n)
		return
	}
	if !op.paste {
		if s := n.el.term.Selection(); s != "" {
			w.app.sys.SetClipboard(s, false)
		}
		return
	}
	if s, ok := w.app.sys.Clipboard(false); ok && s != "" {
		w.termPaste(n, s)
		w.dirty = true
	}
}

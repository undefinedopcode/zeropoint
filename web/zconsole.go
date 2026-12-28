package web

// The console as devtools show it: each tab's lines (its frames' too)
// kept across navigations, with when and where each came from, and the
// console's own evaluation in the page.

import (
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// ConsoleEntry is one line of a page's console.
type ConsoleEntry struct {
	Seq  uint64
	Time time.Time
	// Level is the console method's (log, info, warn, error, debug,
	// trace), or net (a request), alert/confirm/prompt (dialogs, which
	// don't block), nav (a new page), input and result (the console's
	// own evaluation).
	Level string
	Text  string
	// Source is where it came from, short ("app.js:12:5"); SourceURL in
	// full.
	Source, SourceURL string
	Frame             string // a frame's URL, for a line from a frame
}

// consoleKeep is how many lines a tab's console keeps.
const consoleKeep = 1000

type consoleBuf struct {
	mu    sync.Mutex
	lines []ConsoleEntry
	seq   uint64
}

// addConsole records a line in z's console: a frame's goes to its top
// page's, marked as the frame's.
func (z *Zero) addConsole(en ConsoleEntry) {
	if z.workerOf != nil {
		if en.Frame == "" {
			en.Frame = z.workerSrc
		}
		z.workerOf.addConsole(en)
		return
	}
	if z.host != nil {
		if en.Frame == "" {
			if u := z.pageURL(); u != nil {
				en.Frame = u.String()
			} else {
				en.Frame = "about:blank"
			}
		}
		z.host.parent.addConsole(en)
		return
	}
	if en.Time.IsZero() {
		en.Time = time.Now()
	}
	c := &z.con
	c.mu.Lock()
	c.seq++
	en.Seq = c.seq
	if len(c.lines) >= consoleKeep {
		c.lines = append(c.lines[:0], c.lines[len(c.lines)-consoleKeep+1:]...)
	}
	c.lines = append(c.lines, en)
	c.mu.Unlock()
}

// ConsoleSince is the console's lines after seq (0: all it keeps).
func (z *Zero) ConsoleSince(seq uint64) []ConsoleEntry {
	c := &z.con
	c.mu.Lock()
	defer c.mu.Unlock()
	i := len(c.lines)
	for i > 0 && c.lines[i-1].Seq > seq {
		i--
	}
	return append([]ConsoleEntry(nil), c.lines[i:]...)
}

// ConsoleSeq is the last line's number (it changes when a line comes).
func (z *Zero) ConsoleSeq() uint64 {
	z.con.mu.Lock()
	defer z.con.mu.Unlock()
	return z.con.seq
}

// ClearConsole forgets the console's lines.
func (z *Zero) ClearConsole() {
	z.con.mu.Lock()
	z.con.lines = nil
	z.con.mu.Unlock()
}

// ConsoleEval runs src in the shown page as the console's prompt does:
// the input and its result (summarised as a browser's console would, or
// the error it threw) become console lines. UI thread.
func (z *Zero) doConsoleEval(src string) {
	e := z.scriptsOn()
	if e == nil {
		z.addConsole(ConsoleEntry{Level: "error", Text: "The page has no scripts running."})
		return
	}
	var v js.Value
	if at, ok := z.ins.nodes[z.ins.selected()]; ok && strings.Contains(src, "$0") && at.z == z && at.n.Connected() {
		// (the element picked in the devtools; the page's own $0, if it
		// has one, is back after)
		g := e.vm.Global()
		had := g.Get("$0")
		g.Set("$0", e.wrap(at.n))
		defer func() {
			if had.IsUndefined() {
				g.Delete("$0")
			} else {
				g.Set("$0", had)
			}
		}()
	}
	err := e.guardErr(scriptTaskLimit, func() (err error) {
		v, err = e.vm.RunScript("console", src)
		return
	})
	if err != nil {
		msg := err.Error()
		if ex, ok := err.(*js.Exception); ok {
			msg = consoleString(ex.Value())
		}
		z.addConsole(ConsoleEntry{Level: "error", Text: "Uncaught " + msg})
		return
	}
	z.addConsole(ConsoleEntry{Level: "result", Text: e.inspect(v, 0, true)})
	z.restyled() // what it changed
}

// callerSource is where the running script called from: its innermost
// frame that's a script's, short and in full.
func (e *scriptEnv) callerSource() (short, full string) {
	return frameSource(e.vm.CaptureStack(8))
}

// frameSource is where the innermost script frame of a stack is.
func frameSource(frames []js.StackFrame) (short, full string) {
	for _, f := range frames {
		name := f.File
		if name == "" || name == "<native>" || name == "prelude" {
			continue
		}
		at := ":" + strconv.Itoa(f.Line) + ":" + strconv.Itoa(f.Col)
		return shortSource(name) + at, name + at
	}
	return "", ""
}

// shortSource is a script's name as the console shows it: its file's
// name ("app.js"), or the page's for its inline scripts.
func shortSource(name string) string {
	inline := ""
	if s, ok := strings.CutSuffix(name, " (inline)"); ok {
		name, inline = s, " (inline)"
	}
	if id, ok := strings.CutPrefix(name, "blob:"); ok {
		// A blob's URL is its page's origin and a UUID: the UUID's start
		// tells them apart.
		id = id[strings.LastIndexByte(id, '/')+1:]
		if len(id) > 8 {
			id = id[:8] + "…"
		}
		return "blob:" + id + inline
	}
	if strings.HasPrefix(name, "data:") && len(name) > 32 {
		return name[:30] + "…" + inline
	}
	u, err := url.Parse(name)
	if err != nil || u.Host == "" {
		return name + inline
	}
	base := u.Path[strings.LastIndexByte(u.Path, '/')+1:]
	if base == "" {
		base = u.Host
	}
	// Bundlers' names can be hundreds of characters (Google's
	// "m=UHlNBe,PkZyff,…"): the start says enough.
	if r := []rune(base); len(r) > 32 {
		base = string(r[:30]) + "…"
	}
	return base + inline
}

// inspect is v as a console shows it: strings quoted, objects
// summarised a level or two deep.
func (e *scriptEnv) inspect(v js.Value, depth int, top bool) string {
	_ = top
	switch {
	case v.IsUndefined():
		return "undefined"
	case v.IsNull():
		return "null"
	}
	o := v.Object()
	ok := o != nil
	if !ok {
		if s, isStr := v.Export().(string); isStr {
			return strconv.Quote(s)
		}
		return v.String()
	}
	if fn, isFn := assertFunction(o.Value()); isFn && fn != nil {
		name := ""
		if n := peek(o, "name"); n.IsString() {
			name = n.String()
		}
		if e.isClass(o) {
			return "class " + name
		}
		return "ƒ " + name + "()"
	}
	if o == e.window {
		return "Window"
	}
	if o.IsProxy() {
		return "Proxy(Object)" // (its traps aren't run to show it)
	}
	if n := e.nodeOf(o.Value()); n != nil {
		return nodeSummary(n)
	}
	if isErrorObject(o) {
		return consoleString(o.Value())
	}
	if depth >= 2 {
		if o.Class() == "Array" {
			return "Array(" + o.Get("length").String() + ")"
		}
		return "{…}"
	}
	switch o.Class() {
	case "Array":
		n := int(o.Get("length").ToInteger())
		var parts []string
		for i := 0; i < n && i < 20; i++ {
			x, _ := o.OwnData(strconv.Itoa(i))
			parts = append(parts, e.inspect(x, depth+1, false))
		}
		if n > 20 {
			parts = append(parts, "…")
		}
		return "(" + strconv.Itoa(n) + ") [" + strings.Join(parts, ", ") + "]"
	case "Date", "RegExp":
		return e.intrinsicText(o)
	case "Promise":
		return "Promise {…}"
	}
	name := ""
	if c := peek(o, "constructor").Object(); c != nil {
		if n := peek(c, "name"); n.IsString() && n.String() != "Object" {
			name = n.String() + " "
		}
	}
	keys := o.Keys()
	var parts []string
	for i, k := range keys {
		if i == 12 {
			parts = append(parts, "…")
			break
		}
		x, ok := o.OwnData(k)
		if !ok {
			parts = append(parts, k+": (...)") // an accessor, not run
			continue
		}
		parts = append(parts, k+": "+e.inspect(x, depth+1, false))
	}
	return name + "{" + strings.Join(parts, ", ") + "}"
}

// isErrorObject says whether o is an Error (or a DOMException): it has
// a message and a stack, or is named like one.
func isErrorObject(o *js.Object) bool {
	if o.IsError() {
		return true
	}
	st, msg := peek(o, "stack"), peek(o, "message") // (a page's getter isn't run to show it)
	return !st.IsUndefined() && !msg.IsUndefined()
}

// nodeSummary is a node as a console names it: <div id=x class="a b">.
func nodeSummary(n *dom.Node) string {
	switch n.Type {
	case dom.DocumentNode:
		return "#document"
	case dom.TextNode:
		s := n.Data
		if len(s) > 40 {
			s = s[:40] + "…"
		}
		return "#text " + strconv.Quote(s)
	case dom.CommentNode:
		return "<!--" + n.Data + "-->"
	case dom.ProcessingInstructionNode:
		return "<?" + n.Tag + " " + n.Data + "?>"
	case dom.FragmentNode:
		return "#document-fragment"
	}
	var sb strings.Builder
	sb.WriteString("<" + n.Tag)
	if id := n.ID(); id != "" {
		sb.WriteString(" id=\"" + id + "\"")
	}
	if c := n.Attr("class"); c != "" {
		sb.WriteString(" class=\"" + c + "\"")
	}
	sb.WriteString(">")
	return sb.String()
}

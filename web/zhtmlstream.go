package web

// Markup streamed into a page (streamHTML, streamAppendHTML and their
// kind): parsed as it's written, straight into the live tree, its scripts
// run where the parser comes to their ends, if they're to be.
// (zscript_sanitizer.js has the streams.)

import (
	"cmp"
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// htmlStream is one being written.
type htmlStream struct {
	e    *scriptEnv // its target's window
	f    *dom.FragmentStream
	doc  *dom.Document // which its scripts run in, if live
	live bool
	run  bool // they do
	pend string
	// waits is the script the parser waits for; ending: the stream's been
	// closed, and done is to be told once all's parsed.
	waits  *dom.Node
	ending bool
	done   func()
	busy   bool // it's parsing
	stop   bool // it's to be stopped
	over   bool
	later  []*dom.Node // scripts that run after the end
}

// streamPlace is where markup of a method's goes: in what, before what,
// and parsed as if in what. err is what's wrong with it, not one of the
// DOM's names for errors (name).
func (e *scriptEnv) streamPlace(n *dom.Node, where string) (into, ref, ctx *dom.Node, name, err string) {
	const noHTML = "Cannot insert HTML into or around a child of an html element. Use setHTML() or setHTMLUnsafe() to replace its children."
	isHTML := func(n *dom.Node) bool { return n.Is(atom.Html) && n.Namespace == "" }
	switch where {
	case "before", "after", "replace":
		into = n.Parent
		if into == nil {
			return nil, nil, nil, "HierarchyRequestError", "Cannot stream before/after a node with a null parent"
		}
		if ctx = into; into.Type == dom.FragmentNode {
			if ctx = into.Host(); ctx == nil {
				ctx = into.ContentOf()
			}
		}
		switch {
		case ctx == nil || ctx.Type != dom.ElementNode || into == ctx && into.Is(atom.Template) && into.Namespace == "":
			return nil, nil, nil, "HierarchyRequestError", "Cannot stream before/after a node that is not an element or shadow root"
		case isHTML(into):
			return nil, nil, nil, "HierarchyRequestError", noHTML
		}
		if ref = n; where != "before" {
			ref = n.Next
		}
	default:
		into, ctx = n, n
		if h := n.Host(); h != nil && n.Type == dom.FragmentNode {
			ctx = h
		}
		if where != "set" && isHTML(n) {
			return nil, nil, nil, "HierarchyRequestError", noHTML
		}
		if n.Is(atom.Template) && n.Namespace == "" {
			into = e.templateContent(n)
		}
		if where == "prepend" {
			ref = into.FirstChild
		}
	}
	if into.IsScript() {
		return into, ref, ctx, "NotSupportedError", "Cannot stream into a script element"
	}
	return into, ref, ctx, "", ""
}

// streamHTML begins a stream: what it replaces goes now.
func (e *scriptEnv) streamHTML(n *dom.Node, where, conf string, run bool) *htmlStream {
	into, ref, ctx, name, _ := e.streamPlace(n, where)
	if name != "" {
		return nil
	}
	o := e.envOf(into)
	h := &htmlStream{e: o, doc: o.docOf(into), run: run}
	h.live = h.doc == o.d.dom
	opt := dom.FragmentOptions{Scripting: h.live && !o.z.ownScriptsOff.Load(), Made: h.made}
	if conf != "" {
		opt.Keep = o.keeping(conf)
	}
	switch where {
	case "set":
		for into.FirstChild != nil {
			into.RemoveChild(into.FirstChild)
		}
	case "replace":
		into.RemoveChild(n)
	}
	h.f = dom.StreamFragment(ctx, into, ref, opt)
	return h
}

// keeps says whether c has n, just parsed, stay (without what of its
// attributes it refuses), and else whether what's in it does.
func (e *scriptEnv) keeps(n *dom.Node, c *sanitizeConfig) (keep, unwrap bool) {
	switch n.Type {
	case dom.CommentNode:
		return c.Comments, false
	case dom.ProcessingInstructionNode:
		in := contains(c.PIs, n.Tag)
		return !(c.KeepPIs && !in || !c.KeepPIs && contains(c.RemovePIs, n.Tag)), false
	case dom.ElementNode:
	default:
		return true, false
	}
	name := sanitizeName{n.NamespaceURI(), n.Tag}
	if c.Unwrap[name] {
		return false, true
	}
	i, listed := c.elems[name]
	if c.KeepElements && !listed || !c.KeepElements && c.Remove[name] {
		return false, false
	}
	if !listed {
		i = -1
	}
	e.sanitizeAttrs(n, c, i)
	return true, false
}

// made is told of each element put in: a custom one is made what it is,
// with nothing in it yet.
func (h *htmlStream) made(n *dom.Node) {
	if strings.Contains(n.Tag, "-") || n.HasAttr("is") {
		if h.live {
			h.f.Aside(func() { h.e.upgradeAll(n) })
		}
	}
}

// write has s parsed, or wait for the script the parser does. It says
// whether it could.
func (h *htmlStream) write(s string) bool {
	if h.over {
		return true
	}
	if h.f.Lost() {
		return false
	}
	h.pend += s
	h.parse()
	return true
}

// close ends it, done being told once that's so.
func (h *htmlStream) close(done func()) {
	h.ending, h.done = true, done
	h.parse()
}

// abort stops it where it is.
func (h *htmlStream) abort() {
	if h.busy {
		h.stop = true
		return
	}
	if !h.over {
		h.over, h.pend, h.waits = true, "", nil
		h.f.Stop()
		h.in()
	}
}

// parse goes on with what's pending, as far as a script to wait for.
func (h *htmlStream) parse() {
	if h.busy || h.waits != nil || h.over {
		return
	}
	h.busy = true
	for !h.stop && h.waits == nil && (h.pend != "" || h.ending) {
		script, rest, err := h.f.Write(h.pend, h.ending)
		h.pend = rest
		if err != nil {
			h.e.log("error", "can't parse what's streamed: "+err.Error())
			h.pend, h.over = "", true
			break
		}
		h.in()
		if script != nil {
			h.script(script)
		} else if h.ending {
			h.over = true
			break
		}
	}
	h.busy = false
	switch {
	case h.stop && !h.over:
		h.abort()
	case !h.over:
		return
	}
	if later := h.later; len(later) > 0 {
		h.later = nil
		h.e.post(func() {
			for _, n := range later {
				n.Started = false
				h.e.inserted(n)
			}
		})
	}
	if h.done != nil {
		h.done()
		h.done = nil
	}
}

// in does what putting in what's just been parsed does: images, frames and
// sheets are asked for.
func (h *htmlStream) in() {
	made := h.f.Made()
	new := map[*dom.Node]bool{}
	for _, n := range made {
		new[n] = true
	}
	was := h.e.holdScripts
	h.e.holdScripts = true
	for _, n := range made {
		if !new[n.Parent] {
			h.e.inserted(n)
		}
	}
	h.e.holdScripts = was
}

// script is the end of n, a script: it runs, if they do, or is waited for.
func (h *htmlStream) script(n *dom.Node) {
	e := h.e
	if !h.run || n.Doc() == nil {
		return
	}
	if !n.Connected() || !h.live {
		if n.Doc() == h.doc {
			n.Started, n.ForceAsync = false, true // (once it's put in the page)
		}
		return
	}
	if n.Doc() != h.doc {
		return // (it's been moved to another document: it runs in neither)
	}
	n.Started = false
	e.trustsScript(n, n.ChildText())
	src := strings.TrimSpace(scriptSrc(n))
	switch k := scriptKind(n); {
	case k == scriptNone:
	case k == scriptModule && !n.HasAttr("async"), k == scriptClassic && givesSrc(n) && n.HasAttr("defer") && !n.HasAttr("async"):
		n.Started = true
		h.later = append(h.later, n)
	case k == scriptClassic && src != "" && !n.HasAttr("async") && !e.z.ownScriptsOff.Load():
		h.wait(n, src)
	case k == scriptClassic, k == scriptModule:
		e.inserted(n)
	default:
		e.scriptMet(n)
	}
}

// wait has the parser wait for n, an external script.
func (h *htmlStream) wait(n *dom.Node, src string) {
	e := h.e
	e.ran[n], n.Started = true, true
	if !e.cspScriptOK(n, e.resolveIf(src), "") {
		e.post(func() { e.fireOn(n, "error", false) })
		return
	}
	s := &scriptSource{n: n, fetchOpts: scriptOpts(n), url: e.resolve(src), done: make(chan struct{}), prio: scriptPriority(true, false, n.Attr("fetchpriority"))}
	h.waits = n
	e.scriptsComing++
	go func() {
		e.fetchScript(s)
		e.post(func() {
			defer func() { e.scriptsComing-- }()
			if h.waits != n {
				return // (it's been stopped)
			}
			h.busy = true
			switch {
			case n.Doc() != h.doc:
			case s.err != nil:
				e.fireOn(n, "error", false)
			default:
				was, noWrite := e.running, e.noWrite
				e.running, e.noWrite = n, true
				e.mute(s)
				e.runParsed(s.url, s.src, [2]int{}, s.parsed, s.ref())
				e.running, e.noWrite = was, noWrite
				e.fireOn(n, "load", false)
			}
			h.busy, h.waits = false, nil
			if h.stop {
				h.abort()
				return
			}
			h.parse()
		})
	}()
}

// streamOps gives host what the streams are made with.
func (e *scriptEnv) streamOps(host *js.Object) {
	// streamCheck(node, where): "" if it can be, or an error's name and
	// what's wrong, a tab between.
	host.SetOperation("streamCheck", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Str("")
		}
		_, _, _, name, err := e.streamPlace(n, c.Arg(1).String())
		return js.Str(cmp.Or(strings.TrimSpace(name+"\t"+err), ""))
	})
	// htmlCheck(node, where) is that for markup given whole.
	host.SetOperation("htmlCheck", 2, func(c js.Call) js.Value {
		n, where := e.nodeOf(c.Arg(0)), c.Arg(1).String()
		if n == nil || n.Parent == nil && (where == "before" || where == "after" || where == "replace") {
			return js.Str("") // (nothing's done)
		}
		switch _, _, _, name, err := e.streamPlace(n, where); {
		case name != "HierarchyRequestError":
			return js.Str("")
		case strings.HasPrefix(err, "Cannot stream"):
			return js.Str(name + "\tInvalid parent for HTML insertion")
		default:
			return js.Str(name + "\t" + err)
		}
	})
	// htmlStream(node, where, sanitizer's configuration, run scripts): what
	// it's written to: {write, close, abort}.
	host.SetOperation("htmlStream", 4, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Undefined
		}
		defer e.react()()
		h := e.streamHTML(n, c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).Truthy())
		if h == nil {
			return js.Undefined
		}
		o := e.vm.NewObject()
		o.SetOperation("write", 1, func(c js.Call) js.Value { return js.Bool(h.write(c.Arg(0).String())) })
		o.SetOperation("close", 1, func(c js.Call) js.Value {
			f, _ := assertFunction(c.Arg(0))
			h.close(func() {
				if f != nil {
					f(js.Undefined)
				}
			})
			return js.Undefined
		})
		o.SetOperation("abort", 0, func(c js.Call) js.Value { h.abort(); return js.Undefined })
		return o.Value()
	})
}

package web

import (
	"cmp"
	"errors"
	"runtime"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// scriptSlice is how long the page's scripts run one after another
// before other tasks (input, timers, a frame) have a turn.
const scriptSlice = 50 * time.Millisecond

// framesSlice is as long as iframes and the script after them have.
const framesSlice = 4 * scriptSlice

// scriptWait is how long a script that hasn't come holds up those after
// it.
const scriptWait = 15 * time.Second

// parseAside is how long an inline script is parsed off the page's
// thread, as those fetched are.
const parseAside = 16 << 10

var errScriptLate = errors.New("took too long")

// parsers is as many scripts as are parsed at once.
var parsers = make(chan bool, max(runtime.NumCPU()/2, 1))

// parseScript parses a script, on a goroutine other than the page's.
func parseScript(name, src string) *js.ParsedScript {
	parsers <- true
	defer func() { <-parsers }()
	return js.ParseScript(name, src)
}

// scriptName is what one of the page's scripts is called: its URL; an
// inline one's code is the page's, where it is in it, as a browser says.
func (e *scriptEnv) scriptName(s *scriptSource) string {
	if s.url != "" {
		return s.url
	}
	if s.at[0] == 0 {
		return e.d.url.String() + " (inline)"
	}
	return e.d.url.String()
}

// asyncScript runs s, an async script the parser has got to, when it's
// come: no other waits for it, only the window's load.
func (e *scriptEnv) asyncScript(s *scriptSource) {
	e.scriptsComing++
	go func() {
		select {
		case <-s.done:
		case <-e.ctx.Done():
			return
		}
		e.post(func() {
			defer func() { e.scriptsComing-- }()
			e.runScript(s)
		})
	}()
}

// runScripts runs the page's scripts (e.scripts) in turn, the parser
// going on after them to the next (parseOn): as far as one that hasn't
// come, or till they've had their time, and goes on from there in a task
// of its own. Then, the page being parsed, come deferred ones and
// modules, then DOMContentLoaded and load.
//
// Its going on goes before the tasks waiting (all but a few, having had
// its time): there may be many, an ad's say, and the rest of the page waits
// for it.
func (e *scriptEnv) runScripts() {
	start := time.Now()
	if !e.sizingSeen { // (before a script takes the <meta> out)
		e.sizingSeen = true
		e.z.maySizeHost(e.d)
	}
	met := false // the parser's just come to the next script
	for {
		if e.abandoned {
			return
		}
		if len(e.scripts) == 0 {
			e.scriptsAhead()
			if e.parseWritten() {
				if time.Since(start) > scriptSlice {
					e.postTurn(e.runScripts)
					return
				}
				continue
			}
			if time.Since(start) > scriptSlice && e.d.feed != nil {
				e.postTurn(e.runScripts)
				return
			}
			more := func() { e.postAs(e.runScripts, true) }
			var p *dom.Parsed
			var wait bool
			if w := e.pageWrite; w != nil && w.apart {
				p, wait = w.next(e, more)
			} else {
				p, wait = e.d.feed.next(more)
			}
			if wait {
				return // (till more of the page comes)
			}
			if p != nil {
				e.parseOn(p)
				met = true
				continue
			}
			e.parsed()
			if len(e.deferred) == 0 {
				break
			}
			e.scripts, e.deferred = e.deferred, nil
			continue // (what was told of that may have gone elsewhere)
		}
		s := e.scripts[0]
		if s.async && s.done != nil {
			e.scripts = e.scripts[1:]
			e.asyncScript(s)
			continue
		}
		if !s.link && !s.blank && s.note == nil && e.sheetsBlocking > 0 && time.Now().Before(e.sheetsTill) {
			e.awaitSheets()
			return
		}
		e.heldUp = e.heldUp || e.parsing && s.done != nil
		if s.done != nil && !s.waited {
			select {
			case <-s.done:
			default:
				e.awaitScript(s)
				return
			}
		}
		// (an inline one goes with the iframes it follows, queued as blank ones:
		// they mustn't have loaded before it's run)
		if d := time.Since(start); d > scriptSlice && !(met && s.done == nil && d < framesSlice) {
			e.postTurn(e.runScripts)
			return
		}
		met = met && s.blank
		e.scripts = e.scripts[1:]
		e.runScript(s)
	}
	if e.abandoned {
		return
	}
	e.z.mark("DOMContentLoaded")
	e.milestone("domContentLoadedEventStart")
	e.fire(e.d.dom.Root, newEvent("DOMContentLoaded", true, false))
	e.milestone("domContentLoadedEventEnd")
	e.z.sizeHost()
	if e.abandoned {
		return
	}
	// With nothing more to come it's loaded now, before the tasks its
	// scripts queued: what a frame posts as it's parsed comes to a parent
	// that only listens once the frame's loaded.
	if e.heldUp {
		e.post(e.loadWhenFramesLoaded) // (after a script of its own file, it's a task of its own)
		return
	}
	e.loadWhenFramesLoaded()
}

// awaitScript has runScripts go on once s has come (or taken too long).
func (e *scriptEnv) awaitScript(s *scriptSource) {
	from := time.Now()
	go func() {
		t := time.NewTimer(scriptWait)
		defer t.Stop()
		late := false
		select {
		case <-s.done:
		case <-t.C:
			late = true
		case <-e.ctx.Done():
			return
		}
		e.z.tl.span("script wait", cmp.Or(s.url, "inline"), from)
		e.postAs(func() {
			s.waited, s.late = true, late
			e.runScripts()
		}, true)
	}()
}

// parsed is the end of the page's parsing, as scripts see it: its own
// scripts have run, deferred ones haven't.
func (e *scriptEnv) parsed() {
	if !e.parsing {
		return
	}
	e.parsing = false
	e.mods.mapMet(true)
	if b := e.d.body; b != nil {
		b.arrived(e.d.timing)
	}
	e.fed()
	e.imgStart(e.d.dom.Root)
	e.mediaParsed()
	e.ready = "interactive"
	e.milestone("domInteractive")
	e.fireOn(e.d.dom.Root, "readystatechange", false)
}

// scriptsLeft notes that n went to another document: the page's scripts
// in it that haven't run never do, there or (should they come back) here.
func (e *scriptEnv) scriptsLeft(n *dom.Node) {
	for _, l := range [][]*scriptSource{e.scripts, e.deferred} {
		for _, s := range l {
			if runnable(s.n) && !e.ran[s.n] && n.Contains(s.n) {
				e.ran[s.n], s.n.Started = true, true
			}
		}
	}
}

// runScript runs one of the page's scripts, or does what's in its place
// in their order.
func (e *scriptEnv) runScript(s *scriptSource) {
	defer e.z.holdArrivals()()
	if s.note != nil {
		s.note()
		return
	}
	if w := e.pageWrite; w != nil && w.waits == s.n {
		w.waits, w.at = nil, 0
	}
	if !s.link && !s.blank {
		defer e.holdOver(s.n)
	}
	if e.ran[s.n] {
		return
	}
	if !s.link && !s.blank && scriptKind(s.n) == scriptClassic && !givesSrc(s.n) && s.n.ChildText() == "" && s.src == "" && s.n.Doc() == e.d.dom {
		return // (nothing in it: it may be given something yet)
	}
	e.ran[s.n], s.n.Started = true, true
	if s.n.Doc() != e.d.dom {
		return // (moved to another document: it runs in neither)
	}
	if s.report != nil {
		s.report()
	}
	if s.refused != nil {
		// (refused by the page's Content Security Policy)
		s.refused()
		if s.url != "" {
			e.fireOn(s.n, "error", false)
		}
		return
	}
	if s.link {
		e.meeting = true
		e.linkSheet(s.n)
		e.meeting = false
		return
	}
	if s.blank {
		if s.n.Connected() && e.z.ensureFrame(s.n) != nil {
			e.z.framesUpdate(true)
		}
		if blankIframe(s.n) && s.n.Connected() {
			e.blankLoaded(s.n)
		}
		return
	}
	e.noWrite = s.later
	defer func() { e.noWrite = false }()
	err := errScriptLate
	if !s.late {
		err = s.err
	}
	if err != nil {
		e.log("error", "can't load "+cmp.Or(s.url, "a module")+": "+err.Error())
		if s.unasked {
			e.post(func() { e.fireOn(s.n, "error", false) })
			return
		}
		// (what its onerror writes is parsed here)
		e.running, e.runFailed = s.n, true
		e.fireOn(s.n, "error", false)
		e.running, e.runFailed = nil, false
		return
	}
	if s.module {
		e.timeScript("module-script", func() string { return s.modURL }, js.Undefined, func() { e.mods.run(s.modURL) })
		if s.url != "" {
			e.fireOn(s.n, "load", false)
		}
		return
	}
	e.running = s.n
	e.mute(s)
	e.timeScript("classic-script", func() string { return cmp.Or(s.url, e.d.url.String()) }, js.Undefined, func() {
		e.runParsed(e.scriptName(s), s.src, s.at, s.parsed, s.ref())
	})
	s.parsed = nil
	if s.url != "" { // (what its onload writes is parsed here too)
		e.runFailed = true
		e.fireOn(s.n, "load", false)
		e.runFailed = false
	}
	e.running = nil
}

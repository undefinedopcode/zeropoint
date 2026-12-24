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
			e.runScript(s, nil)
		})
	}()
}

// runScripts runs the page's scripts (e.scripts) in turn, from the first that hasn't run: as far as one that hasn't come,
// or till they've had their time, and goes on from there in a task of
// its own. The parser's are first, then (the page being parsed)
// deferred ones and modules; then come DOMContentLoaded and load.
func (e *scriptEnv) runScripts() {
	start := time.Now()
	for len(e.scripts) > 0 {
		s := e.scripts[0]
		if s.async && s.done != nil {
			e.scripts = e.scripts[1:]
			e.asyncScript(s)
			continue
		}
		if s.later && !s.async {
			e.parsed()
		}
		if s.done != nil && !s.waited {
			select {
			case <-s.done:
			default:
				e.awaitScript(s)
				return
			}
		}
		if time.Since(start) > scriptSlice {
			e.post(e.runScripts)
			return
		}
		e.scripts = e.scripts[1:]
		e.runScript(s, e.scripts)
	}
	e.parsed()
	e.z.mark("DOMContentLoaded")
	e.milestones["domContentLoadedEventStart"] = e.now()
	e.fire(e.d.dom.Root, newEvent("DOMContentLoaded", true, false))
	e.milestones["domContentLoadedEventEnd"] = e.now()
	e.post(e.loadWhenFramesLoaded)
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
		e.post(func() {
			s.waited, s.late = true, late
			e.runScripts()
		})
	}()
}

// parsed is the end of the page's parsing, as scripts see it: its own
// scripts have run, deferred ones haven't.
func (e *scriptEnv) parsed() {
	if !e.parsing {
		return
	}
	e.parsing = false
	e.imgStart(e.d.dom.Root)
	e.mediaParsed()
	e.ready = "interactive"
	e.milestones["domInteractive"] = e.now()
	e.fireOn(e.d.dom.Root, "readystatechange", false)
}

// scriptsLeft notes that n went to another document: the page's scripts
// in it that haven't run never do, there or (should they come back) here.
func (e *scriptEnv) scriptsLeft(n *dom.Node) {
	for _, s := range e.scripts {
		if runnable(s.n) && !e.ran[s.n] && n.Contains(s.n) {
			e.ran[s.n], s.n.Started = true, true
		}
	}
}

// runScript runs one of the page's scripts, or does what's in its place
// in their order; rest are those to come.
func (e *scriptEnv) runScript(s *scriptSource, rest []*scriptSource) {
	if s.note != nil {
		s.note()
		return
	}
	if e.ran[s.n] {
		return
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
		e.linkSheet(s.n)
		return
	}
	if s.blank {
		if s.n.Connected() && e.z.ensureFrame(s.n) != nil {
			e.z.framesUpdate(true)
		}
		if blankIframe(s.n) && s.n.Connected() {
			e.fireOn(s.n, "load", false)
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
		// (what its onerror writes is parsed here)
		e.running = s.n
		restore := func(func(*dom.Node)) {}
		if !s.later {
			restore = s.n.HoldAfter()
		}
		e.fireOn(s.n, "error", false)
		e.running = nil
		restore(func(*dom.Node) {})
		return
	}
	if s.module {
		e.mods.run(s.modURL)
		if s.url != "" {
			e.fireOn(s.n, "load", false)
		}
		return
	}
	e.running = s.n
	// A parser-blocking script runs where the parser is: what
	// follows it isn't made yet. (Deferred ones run after.)
	restore := func(func(*dom.Node)) {}
	if !s.later {
		restore = s.n.HoldAfter()
	}
	e.mute(s)
	e.runParsed(e.scriptName(s), s.src, s.at, s.parsed)
	s.parsed = nil
	e.running = nil
	if s.url != "" {
		e.fireOn(s.n, "load", false)
	}
	// What the parser makes from here to the next blocking
	// script is new to observers then (records as it inserts
	// each node); what's after that comes with that script's.
	var next *dom.Node
	for _, t := range rest {
		if !t.later && !t.module && !t.blank && !t.link && !e.ran[t.n] {
			next = t.n
			break
		}
	}
	parsedTo := e.mutRegs == 0 // (no observers: nothing to tell)
	restore(func(n *dom.Node) {
		if e.agent.ceOn {
			e.upgradeAll(n) // (as the parser makes them)
		}
		if !parsedTo {
			parsedTo = e.parsedRecords(n, next)
		}
	})
}

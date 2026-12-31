package web

import (
	"slices"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/htmlstream"
)

// document.open, write and close. While the page's parser runs its
// scripts, what they write goes in where it is (pageWriting). Into a
// document that's open (or one that has loaded, which writing opens, and
// empties), what's written is parsed as it comes, as a browser's parser
// does it: as far as a script's end; the script runs, what it writes going
// in after it; and then the rest, once the script has come if it's a file.
// Ads and their loaders are made of this.

// docWriting is a document open for writing.
type docWriting struct {
	w    *dom.Writer
	rest string // what's written and not parsed yet: it's after a script
	// running: a script of the document's is running, and what's written
	// goes in before rest; waiting: one's being fetched.
	running, waiting bool
	at               int  // how much of rest the script running wrote: what it writes next goes after
	nested           int  // in a write from a script of its own
	closing          bool // document.close was called
}

// writeTarget is the window whose document d is, for a script of e's that
// writes in it (e's caller, if none's).
func (e *scriptEnv) writeTarget(d *dom.Document) (from, o *scriptEnv) {
	from = e.caller()
	if o = from.docOwner(d); o == nil {
		o = from
	}
	return from, o
}

// docOpen is document.open on d: it's emptied, and what's written goes in
// until it's closed. One being parsed, or written by a script of its own,
// is left as it is.
func (e *scriptEnv) docOpen(d *dom.Document) {
	from, o := e.writeTarget(d)
	if wr := o.writeBufs[d]; d == o.d.dom && (o.parsing || o.aborted) || wr != nil && wr.running {
		return
	}
	if o.writeBufs == nil {
		o.writeBufs = map[*dom.Document]*docWriting{}
	}
	if d != o.d.dom {
		o.writeBufs[d] = &docWriting{w: d.NewWriter()}
		return
	}
	// It's rid of what listens to it, and of who waited for it to load.
	o.opened, o.loadMuted, o.loadTold = true, o.z.muteLoad, false
	o.stay()
	o.takeURL(from.entry())
	o.pageGone()
	o.writeBufs[d] = &docWriting{w: d.NewWriter()} // (emptied)
	o.z.framesUpdate(true)
	o.d.needs.add(dueSheets | dueTree)
	o.z.restyled()
}

// stay calls off the window's going elsewhere: a navigation its scripts
// asked for or that's on its way, with what the page is fetching, and a
// refresh.
func (e *scriptEnv) stay() {
	e.z.stays++
	e.z.mu.Lock()
	r := e.d.refresh
	soon := r != nil && r.secs == 0 // (as good as on its way)
	e.z.noRefresh()
	e.z.mu.Unlock()
	going := e.callOff() || soon
	e.kept = e.kept || going
	if going {
		for _, cancel := range e.fetches {
			cancel()
		}
	}
}

// goingAway says whether a page is on its way to e's window in place of
// its own.
func (e *scriptEnv) goingAway() bool {
	z := e.z
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.js == e && z.doc != nil && z.doc != e.d || z.loading && z.doc == e.d && z.gen != e.d.nav
}

// callOff drops the page on its way to e's window in place of its own,
// if there's one; it says whether there was.
func (e *scriptEnv) callOff() bool {
	z := e.z
	z.mu.Lock()
	defer z.mu.Unlock()
	come := z.js == e && z.doc != nil && z.doc != e.d // (there, but not the one shown yet)
	going := come || z.loading && z.doc == e.d && z.gen != e.d.nav
	if going {
		if z.cancel != nil {
			z.cancel()
			z.cancel = nil
		}
		z.gen++ // (what comes of it isn't wanted)
		if come {
			z.setDoc(e.d)
			z.hist.Unarrive(e.d.histDoc)
			z.dropLoads()
		}
		z.loading = false
		z.hist.Stay()
		z.notify()
	}
	return going
}

// dropLoads forgets the loads the app, or the page z's a frame of, hasn't
// been told of yet (z.mu held).
func (z *Zero) dropLoads() {
	z.effects = slices.DeleteFunc(z.effects, func(e zp.WebEffect) bool { _, is := e.(zp.WebLoaded); return is })
}

// takeURL gives e's document the URL of x's, whose script opens it.
func (e *scriptEnv) takeURL(x *scriptEnv) {
	if x == e || e.gone() {
		return
	}
	u := *x.docURL()
	u.Fragment, u.RawFragment = "", ""
	e.openedAt = &u
	clear(e.bases)
	e.z.mu.Lock()
	if h, ok := e.z.hist.Current(); ok {
		h.URL = u.String()
	}
	e.z.mu.Unlock()
}

// pageGone drops the page's listeners and handlers, at its window and all
// that's in its document.
func (e *scriptEnv) pageGone() {
	var at []any
	if !e.keepWindow {
		at = append(at, windowKey{})
	}
	e.walkShadow(e.d.dom.Root, func(n *dom.Node) bool {
		at = append(at, n)
		return true
	})
	for _, t := range at {
		for typ, ls := range e.listeners[t] {
			var keep []*listener // (the engine's own)
			for _, l := range ls {
				if e.vm.IsBuiltinFunction(l.fn) {
					keep = append(keep, l)
					continue
				}
				l.removed = true
				e.types[typ]--
			}
			e.listeners[t][typ] = keep
		}
		delete(e.handlers, t)
		delete(e.handlerSeq, t)
	}
	e.winAttrs = nil // (<body onload>)
}

// docWrite is document.write on d.
func (e *scriptEnv) docWrite(d *dom.Document, s string) {
	from, o := e.writeTarget(d)
	if o.writeBufs[d] == nil {
		if d == o.d.dom {
			if o.noWrite {
				o.log("warn", "Failed to execute 'write' on 'Document': It isn't possible to write into a document from an asynchronously-loaded external script unless it is explicitly opened.")
				return
			}
			if o.parsing {
				o.pageWriteIn(s)
				return
			}
		}
		e.docOpen(d)
	}
	wr := o.writeBufs[d]
	if wr == nil {
		return
	}
	if d != o.d.dom {
		// a document no window shows: its scripts don't run, not even
		// once moved into one that does (they were "already started")
		from.parsedInert(o, wr.w.Write(s))
		return
	}
	if !wr.running {
		wr.rest += s
		o.writeOn(wr)
		return
	}
	// In after the script that's running, before what follows it.
	after := wr.rest[wr.at:]
	wr.rest, wr.running = wr.rest[:wr.at]+s, false
	wr.nested++
	o.writeOn(wr)
	wr.nested--
	wr.at, wr.running = len(wr.rest), true
	wr.rest += after
}

// docClose is document.close: what was written is all there is.
func (e *scriptEnv) docClose(d *dom.Document) {
	from, o := e.writeTarget(d)
	wr := o.writeBufs[d]
	if wr == nil {
		return
	}
	if d != o.d.dom {
		made := wr.w.Close()
		delete(o.writeBufs, d)
		from.parsedInert(o, made)
		return
	}
	wr.closing = true
	if !wr.running {
		o.writeOn(wr)
	}
}

// writeOn parses what's written in e's document as far as it can: to a
// script that has to come first, or the end.
func (e *scriptEnv) writeOn(wr *docWriting) {
	d := e.d.dom
	live := func() bool { return !e.closed && e.writeBufs[d] == wr }
	for live() && !wr.waiting && wr.rest != "" {
		n := scriptEnd(wr.rest)
		piece := wr.rest
		if n > 0 {
			piece = piece[:n]
		} else if !wr.closing {
			piece = piece[:whole(piece)]
		}
		if piece == "" {
			break
		}
		wr.rest = wr.rest[len(piece):]
		e.writtenIn(wr.w.Write(piece))
		if n > 0 && live() {
			if x := unrun(e, d.Root); x != nil {
				e.runWritten(wr, x)
			}
		}
	}
	if !live() || wr.waiting || wr.running || wr.nested > 0 || !wr.closing || wr.rest != "" {
		return
	}
	e.writtenIn(wr.w.Close())
	for x := unrun(e, d.Root); x != nil; x = unrun(e, d.Root) {
		e.ran[x], x.Started = true, true // (without its end tag it's no script)
	}
	if !live() {
		return
	}
	delete(e.writeBufs, d)
	if (e.ready == "complete" || e.kept) && !e.loadMuted && !e.goingAway() { // (nor if it's going elsewhere: that page's is told)
		e.kept, e.toldClose, e.frameTold = false, true, false
		e.z.mu.Lock()
		e.z.dropLoads()                                                        // (the page's that was there)
		e.z.effects = append(e.z.effects, zp.WebLoaded{URL: e.d.url.String()}) // (once its window's load has been)
		e.z.mu.Unlock()
	}
	if e.ready != "complete" {
		return // (its load's still to come)
	}
	// What was written loads, as a page of its own does.
	e.ready, e.loadAsked = "interactive", time.Time{}
	e.fireOn(d.Root, "readystatechange", false)
	load := func() {
		if e.writeBufs[d] != nil {
			return // (opened again)
		}
		e.milestone("domContentLoadedEventStart") // (if it had none)
		e.fire(d.Root, newEvent("DOMContentLoaded", true, false))
		e.milestone("domContentLoadedEventEnd")
		e.loadWhenFramesLoaded()
	}
	if e.loadsNow {
		load()
		return
	}
	e.post(load)
}

// writtenIn takes in what the writer made, but for its scripts.
func (e *scriptEnv) writtenIn(made []*dom.Node) {
	was := e.holdScripts
	e.holdScripts = true
	e.trustWritten(made)
	for _, n := range made {
		if n.Connected() {
			e.inserted(n)
		}
	}
	e.holdScripts = was
	if t := e.d.dom.Title(); t != "" && t != e.d.title {
		e.z.scriptTitle(t)
	}
	e.d.needs.add(dueSheets | dueTree) // its head is new
	e.z.restyled()
}

// runWritten runs x, a script that was written and has its end. One the
// parser waits for that's a file holds up the rest.
func (e *scriptEnv) runWritten(wr *docWriting, x *dom.Node) {
	run := func(f func()) {
		running, noWrite := e.running, e.noWrite
		e.running, e.noWrite, wr.running, wr.at = x, false, true, 0
		f()
		e.running, e.noWrite, wr.running, wr.at = running, noWrite, false, 0
	}
	src := strings.TrimSpace(scriptSrc(x))
	if !holdsParser(x) || !givesSrc(x) {
		run(func() { e.inserted(x) }) // (as one a script puts in: at once, or when it's come)
		return
	}
	e.ran[x], x.Started = true, true
	if src == "" || !e.cspScriptOK(x, e.resolveIf(src), "") {
		e.post(func() { e.fireOn(x, "error", false) })
		return
	}
	s := &scriptSource{n: x, fetchOpts: scriptOpts(x), url: e.resolve(src), done: make(chan struct{}), prio: scriptPriority(false, false, x.Attr("fetchpriority"))}
	wr.waiting = true
	e.scriptsComing++
	go func() {
		e.fetchScript(s)
		e.post(func() {
			e.scriptsComing--
			wr.waiting = false
			if e.writeBufs[e.d.dom] != wr {
				return // (opened again since: it's gone)
			}
			run(func() {
				if s.err != nil {
					e.log("error", "can't load "+s.url+": "+s.err.Error())
					e.fireOn(x, "error", false)
					return
				}
				e.mute(s)
				e.runParsed(s.url, s.src, [2]int{}, s.parsed)
				e.fireOn(x, "load", false)
			})
			e.writeOn(wr)
		})
	}()
}

// unrun is the first script in n that would run and hasn't.
func unrun(e *scriptEnv, n *dom.Node) *dom.Node {
	if e.z.ownScriptsOff.Load() {
		return nil
	}
	return n.Find(func(x *dom.Node) bool { return x.IsScript() && runnable(x) && !e.ran[x] && !x.Started })
}

// whole is how much of s, which has no script's end tag in it, is to be
// parsed before more's written: as far as a script that has none yet, or a
// tag that's begun (it may be one's).
func whole(s string) int {
	const tag = "<script"
	for i := 0; i+len(tag) <= len(s); i++ {
		if s[i] == '<' && strings.EqualFold(s[i:i+len(tag)], tag) && (i+len(tag) == len(s) || strings.IndexByte(" \t\n\f\r/>", s[i+len(tag)]) >= 0) {
			return i
		}
	}
	if lt := strings.LastIndexByte(s, '<'); lt >= 0 && strings.IndexByte(s[lt:], '>') < 0 {
		return lt
	}
	return len(s)
}

// scriptEnd is where the first script end tag in s ends, 0 for none.
func scriptEnd(s string) int {
	const tag = "</script"
	for at := 0; ; {
		i := strings.IndexByte(s[at:], '<')
		if i < 0 || at+i+len(tag) >= len(s) {
			return 0
		}
		at += i
		if strings.EqualFold(s[at:at+len(tag)], tag) && strings.IndexByte(" \t\n\f\r/>", s[at+len(tag)]) >= 0 {
			if j := strings.IndexByte(s[at:], '>'); j >= 0 {
				return at + j + 1
			}
			return 0
		}
		at++
	}
}

// pageWriting is what the page's scripts write in it as it's parsed: it's
// parsed there and then, as if it were in the page's source after the
// script. The page's own parser is ahead by then (docFeed). If what's
// written ends as it began, as most does, what that made of the rest holds;
// if not (it left a tag open, or half of one), the rest is parsed again,
// after what was written.
type pageWriting struct {
	fd   *dom.Feeder
	off  int    // how much of the source fd has had
	pend string // written, not parsed yet: it's after a script
	at   int    // how much of pend the script running wrote
	// waits is the script written that the parser waits for: it hasn't
	// come.
	waits *dom.Node
	// began is where the parser was before what's been written since the
	// source's last script; nil: nothing has.
	began *htmlstream.State
	apart bool   // the rest is fd's to parse
	src   string // of the source, taken and not parsed
	ended bool
}

// pageWriteIn is document.write by a script of the page's, being parsed.
func (e *scriptEnv) pageWriteIn(s string) {
	f := e.d.feed
	if e.running == nil || f == nil {
		e.log("warn", "document.write while the page is still loading, from no script of its, is ignored")
		return
	}
	w := e.pageWrite
	if w == nil {
		w = &pageWriting{fd: f.build.Feeder(true)}
		e.pageWrite = w
	}
	if w.waits != nil {
		w.pend = w.pend[:w.at] + s + w.pend[w.at:]
		w.at += len(s)
		return
	}
	if w.began == nil && !w.apart {
		end := f.build.End
		if err := w.fd.Skip(string(f.text(w.off, end))); err != nil {
			e.log("error", "document.write: "+err.Error())
			return
		}
		w.off = end
		st := w.fd.State()
		w.began = &st
	}
	e.parseIn(w, s, w.pend[w.at:])
}

// text is the source from one place to another.
func (f *docFeed) text(from, to int) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.src[from:to]
}

// parseIn parses s, written, and runs its scripts, what they write going in
// after them. rest is what's to be parsed after it, later.
func (e *scriptEnv) parseIn(w *pageWriting, s, rest string) {
	for s != "" && !e.closed {
		p, more, err := w.fd.Write(s, true, false)
		if err != nil {
			e.log("error", "document.write: "+err.Error())
			break
		}
		w.pend, w.at = more+rest, 0
		if p != nil {
			e.putIn(p)
			if p.Script != nil {
				e.runPut(w, p.Script)
			}
		}
		n := len(w.pend) - len(rest)
		if w.waits != nil {
			w.at = n
			return
		}
		s = w.pend[:n]
	}
	w.pend, w.at = rest, 0
}

// putIn puts what p has, written, in the document, but doesn't run its
// scripts.
func (e *scriptEnv) putIn(p *dom.Parsed) {
	b := e.d.feed.build
	b.Live = true
	b.Add(p)
	was := e.holdScripts
	e.holdScripts = true
	made := slices.Clone(b.Made)
	new := map[*dom.Node]bool{}
	for _, n := range made {
		new[n] = true
	}
	for _, n := range made {
		if n.Doc() != e.d.dom || !n.Connected() {
			continue
		}
		e.headMet(n)
		if !new[n.Parent] {
			e.inserted(n)
		}
	}
	e.holdScripts = was
}

// runPut runs n, a script that was written, or has the parser wait for it.
func (e *scriptEnv) runPut(w *pageWriting, n *dom.Node) {
	if n.Doc() != e.d.dom || !n.Connected() {
		e.ran[n], n.Started = true, true
		return
	}
	had := len(e.scripts)
	e.scriptMet(n)
	if len(e.scripts) == had {
		return
	}
	s := e.scripts[had]
	if s.async {
		return
	}
	if s.url != "" || e.sheetsBlocking > 0 && time.Now().Before(e.sheetsTill) {
		w.waits = n
		return
	}
	e.scripts = e.scripts[:had]
	if s.done != nil {
		<-s.done // (being parsed)
	}
	running, noWrite := e.running, e.noWrite
	e.runScript(s)
	e.running, e.noWrite = running, noWrite
}

// parseWritten has the parser go on with what's been written, if any's
// left: it says whether there was. With none, it's back in the source.
func (e *scriptEnv) parseWritten() bool {
	w := e.pageWrite
	if w == nil || w.waits != nil {
		return false
	}
	if s := w.pend; s != "" {
		w.pend, w.at = "", 0
		e.parseIn(w, s, "")
		return true
	}
	if w.began != nil {
		w.apart = w.apart || !w.began.Same(w.fd.State())
		w.began = nil
	}
	return false
}

// next is docFeed.next, of what w's parser makes of the source.
func (w *pageWriting) next(e *scriptEnv, wake func()) (p *dom.Parsed, wait bool) {
	f := e.d.feed
	for p == nil && !w.ended {
		last := false
		if w.src == "" {
			f.mu.Lock()
			w.src, last = string(f.src[w.off:]), f.ended
			w.off = len(f.src)
			if w.src == "" && !last {
				f.wake = wake
			}
			f.mu.Unlock()
			if w.src == "" && !last {
				return nil, true
			}
			last = last && w.src == ""
		}
		var err error
		if p, w.src, err = w.fd.Write(w.src, false, last); err != nil {
			e.log("error", "can't parse the rest: "+err.Error())
			w.ended = true
		}
		w.ended = w.ended || last && (p == nil || p.Script == nil)
	}
	return p, false
}

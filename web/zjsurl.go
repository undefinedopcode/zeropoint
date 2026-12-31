package web

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// javascript: URLs: a script run in the window they're gone to in. If it
// comes to a string, that's the window's page then, as HTML.

// isJSURL says whether link is one.
func isJSURL(link string) bool {
	link = strings.TrimSpace(link)
	return len(link) >= 11 && strings.EqualFold(link[:11], "javascript:")
}

// runJSURL runs the javascript: URL link in e's window; it reports
// whether that has another page for it.
func (e *scriptEnv) runJSURL(link string) bool {
	src := jsURLSource(link)
	html, is := "", false
	forms := e.z.formTurn
	e.guardFor(e.runLimit, "a javascript: URL", func() error {
		p, err := e.vm.Compile("a javascript: URL", src)
		if err != nil {
			return err
		}
		v, err := e.vm.RunProgram(p)
		if err == nil && v.IsString() {
			html, is = v.String(), true
		}
		return err
	})
	if !is || e.closed || e.z.formTurn != forms { // (it sent a form: that's where it goes)
		return false
	}
	if !e.d.initial {
		// (another window, at the same address)
		u := *e.z.cur.hereURL()
		e.z.toldLeave = true // (it's not left: no beforeunload)
		e.z.mu.Lock()
		at := ""
		if h, ok := e.z.hist.Current(); ok {
			at = h.URL
		}
		e.z.mu.Unlock()
		if at != "" {
			e.z.planFor(at, true)
		}
		e.z.navigate(&u, html, true, navOpts{csp: e.z.policies(e.d), from: e.z.refURL(), referrer: e.d.referrer})
		return true
	}
	d := e.d.dom
	d.Charset = "UTF-8"
	e.keepWindow = true // (its first document's window is the new one's: what listens to it stays)
	e.docOpen(d)
	e.keepWindow = false
	e.docWrite(d, html)
	e.loadsNow = true // (in the same task, as Chrome)
	e.docClose(d)
	e.loadsNow = false
	return true
}

// jsURLOver notes that one of the javascript: URLs e was to run has been:
// the page it's a frame of may have waited to load for it.
func (e *scriptEnv) jsURLOver() {
	e.jsURLs--
	if h := e.z.host; h != nil && h.parent != nil {
		if p := h.parent.scriptsOn(); p != nil && p.loadWait {
			p.post(p.loadWhenFramesLoaded)
		}
	}
}

// frameJS runs the javascript: URL f's iframe says to load; first: it's
// what the frame begins with, so it has its load event whatever comes of it.
func (e *scriptEnv) frameJS(f *zframe, link string, first bool) {
	if f.source != link || !f.el.Connected() || e.z.frames[f.el] != f {
		return
	}
	went := false
	if x := f.child.reached(); x != nil && !f.child.ownScriptsOff.Load() && e.sameOrigin(f.child) {
		if s, ok := e.jsURLOK(link); ok && f.el.Connected() && e.z.frames[f.el] == f {
			went = x.runJSURL(s)
		}
	}
	if e.z.frames[f.el] != f || !f.el.Connected() {
		return // (it took itself out)
	}
	if went && !f.loaded {
		return // (what came of it is yet to load, and holds the page's load)
	}
	f.loaded = true
	if first && !went {
		e.fireOn(f.el, "load", false)
	}
	if e.loadWait {
		e.post(e.loadWhenFramesLoaded)
	}
}

// jsURLSource is the script a javascript: URL is.
func jsURLSource(link string) string {
	return string(percentDecodeBytes(strings.TrimSpace(link)[len("javascript:"):]))
}

// frameJSURL is the javascript: URL iframe n says to load, or "".
func frameJSURL(n *dom.Node) string {
	if s := strings.TrimSpace(n.Attr("src")); isJSURL(s) {
		return lineEnds.Replace(s)
	}
	return ""
}

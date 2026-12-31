package web

// A window begins with a blank page, which others may reach into at once:
// w = open(url), or an iframe's contentWindow, then w.onload = f. The
// page it goes to has the same window if it's of the same origin, so what
// was put on it stays. (Not one that began with nowhere to go: Chrome has
// the blank page it's at be a page like any other.)

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// firstWindow is what was put on a window while it had its first page.
type firstWindow struct {
	from  *scriptEnv
	props []keptProp
	heard []keptListener
}

type keptProp struct {
	name string
	v    js.Value
}

type keptListener struct {
	typ     string
	l       *listener // nil: the on<type> handler
	handler js.Value
	seq     int
}

// firstWindow is e's, if d's page is to have the same window: nil if not.
// (Its document.open()ed one is a page like any other.)
func (e *scriptEnv) firstWindow(d *zeroDoc) *firstWindow {
	if e.closed || e.z.nowhere || !e.d.initial || e.opened || d.initial || !scriptable(d) ||
		d.timing != nil && d.timing.kind == "reload" { // (reloaded, it's another's)
		return nil
	}
	if o := windowOrigin(e.z, d.url); o == "null" || o != windowOrigin(e.z, e.d.url) {
		return nil
	}
	k := &firstWindow{from: e}
	g := e.vm.Global()
	for _, name := range g.Keys() {
		if v, ok := g.OwnData(name); ok {
			k.props = append(k.props, keptProp{name, v})
		}
	}
	for typ, ls := range e.listeners[windowKey{}] {
		for _, l := range ls {
			if !l.removed {
				k.heard = append(k.heard, keptListener{typ: typ, l: l, seq: l.seq})
			}
		}
	}
	for typ, h := range e.handlers[windowKey{}] {
		if h.Object() != nil {
			k.heard = append(k.heard, keptListener{typ: typ, handler: h, seq: e.handlerSeq[windowKey{}][typ]})
		}
	}
	slices.SortFunc(k.heard, func(a, b keptListener) int { return a.seq - b.seq })
	return k
}

// keep puts them on e's window, before its page's scripts run.
func (k *firstWindow) keep(e *scriptEnv) {
	if k == nil || e.agent != k.from.agent {
		return // (nothing shares its runtime: nothing reached it)
	}
	g := e.vm.Global()
	for _, p := range k.props {
		if !g.HasOwn(p.name) { // (its own are the browser's)
			g.Set(p.name, p.v)
		}
	}
	was, now := k.from.vm.Global().Get("navigation").Object(), g.Get("navigation").Object()
	for _, on := range []string{"onnavigate", "onnavigatesuccess", "onnavigateerror", "oncurrententrychange"} {
		if was != nil && now != nil {
			if f := was.Get(on); f.Object() != nil {
				now.Set(on, f)
			}
		}
	}
	for _, h := range k.heard {
		if h.l != nil {
			e.addListener(windowKey{}, h.typ, h.l.fn, h.l.capture, h.l.once, h.l.passive)
		} else {
			e.setHandler(windowKey{}, h.typ, h.handler)
		}
	}
}

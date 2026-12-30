package web

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Web APIs' bindings behave as Blink's generated ones do: each method's
// and constructor's length its IDL operation's required arguments (as
// Chrome has them: idllengths.txt), a call with fewer refused with a
// TypeError, and their errors saying what failed ("Failed to execute
// 'appendChild' on 'Node': ...").

//go:embed idllengths.txt
var idlLengthsText string

// idlMember is a table entry: a method's name ("" for the constructor)
// and its required arguments.
type idlMember struct {
	name    string
	n       int
	promise bool // it returns a promise
	illegal bool // a constructor that only throws
	length  bool // only its length's told (its errors are its own: a promise's, made later)
}

// idlTable is idllengths.txt by interface ("window" for the window's
// functions).
var idlTable = sync.OnceValue(func() map[string][]idlMember {
	t := map[string][]idlMember{}
	for _, l := range strings.Split(idlLengthsText, "\n") {
		f := strings.Fields(l)
		if len(f) < 2 || f[0][0] == '#' {
			continue
		}
		m, rest := idlMember{}, f[1:]
		iface, name, ok := strings.Cut(f[0], ".")
		if !ok {
			if rest[0] != "ctor" || len(rest) < 2 {
				continue
			}
			rest = rest[1:]
		} else {
			m.name = name
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil {
			continue
		}
		m.n, m.promise = n, len(rest) > 1 && rest[1] == "promise"
		m.length = len(rest) > 1 && rest[1] == "length"
		m.illegal = len(rest) > 1 && rest[1] == "illegal"
		t[iface] = append(t[iface], m)
	}
	return t
})

// applyIDL makes the window's web API functions bindings (js SetIDL), as
// the table has them. A function two interfaces share (or two names)
// is made two, as Chrome's are.
// In a worker its scope's own come after (scope), once they're made.
func (e *scriptEnv) applyIDL(scope bool) {
	g := e.vm.Global()
	type site struct {
		fn      *js.Object
		method  string
		ctor    string
		n       int
		promise bool
		illegal bool
		holder  *js.Object // where it is (nil: a constructor)
		key     string
	}
	var sites []site
	uses := map[*js.Object]int{}
	add := func(holder *js.Object, fn *js.Object, method, ctor string, m idlMember) {
		if fn == nil || !fn.IsFunction() {
			return
		}
		sites = append(sites, site{fn, method, ctor, m.n, m.promise, m.illegal, holder, m.name})
		uses[fn]++
	}
	for iface, list := range idlTable() {
		if ofScope := strings.HasSuffix(iface, "GlobalScope"); ofScope != scope || iface == "window" && e.worker != nil {
			continue
		}
		if iface == "window" {
			for _, m := range list {
				if v, ok := g.OwnData(m.name); ok {
					add(g, v.Object(), "Failed to execute '"+m.name+"' on 'Window': ", "", m)
				}
			}
			continue
		}
		if iface == "DOMException" {
			continue // (its messages are what it's given)
		}
		cv, ok := g.OwnData(iface)
		c := cv.Object()
		if !ok || c == nil || !c.IsFunction() {
			continue
		}
		pv, _ := c.OwnData("prototype")
		p := pv.Object()
		if p != nil {
			c.Define("prototype", pv, 0)
		}
		for _, m := range list {
			if m.name == "" {
				add(nil, c, "", "Failed to construct '"+iface+"': ", m)
			} else if p != nil && m.length {
				if v, ok := p.OwnData(m.name); ok && v.Object() != nil {
					v.Object().Define("length", e.vm.ToValue(m.n), js.Configurable)
				}
			} else if p != nil {
				h := p
				v, ok := p.OwnData(m.name)
				if !ok && scope { // (the kind of worker's: the global's own)
					h = g
					v, ok = g.OwnData(m.name)
				}
				if ok {
					add(h, v.Object(), "Failed to execute '"+m.name+"' on '"+iface+"': ", "", m)
				}
			}
		}
	}
	es := map[*js.Object]bool{} // (ECMAScript's own, as Array.prototype.forEach: theirs, not bindings)
	if ap := g.Get("Array").Object(); ap != nil {
		if p := ap.Get("prototype").Object(); p != nil {
			for _, k := range []string{"values", "keys", "entries", "forEach"} {
				if f := p.Get(k).Object(); f != nil {
					es[f] = true
				}
			}
		}
	}
	target0, _ := g.Get("EventTarget").Object().OwnData("prototype")
	target := target0.Object()
	for _, s := range sites {
		fn := s.fn
		if es[fn] {
			continue
		}
		if uses[fn] > 1 {
			// (one two interfaces share, or two names: each its own,
			// as Chrome's are)
			if s.holder == nil && s.ctor != "Failed to construct '"+fn.Get("name").String()+"': " {
				continue // (FeaturePolicy is PermissionsPolicy)
			}
		}
		if uses[fn] > 1 && s.holder != nil {
			if fn = e.vm.CloneFunction(fn); fn == nil {
				continue
			}
			s.holder.Define(s.key, fn.Value(), js.Writable|js.Enumerable|js.Configurable)
		}
		recv := js.PlatformReceiver
		switch {
		case s.holder == nil:
			recv = js.AnyReceiver
		case s.holder == g, scope:
			recv = js.WindowReceiver
		case s.holder == target:
			recv = js.TargetReceiver
		}
		e.vm.SetIDL(fn, s.method, s.ctor, s.n, s.promise, recv)
		if s.holder == nil {
			msg := s.ctor + "Please use the 'new' operator, this DOM object constructor cannot be called as a function."
			if s.illegal {
				msg = "Illegal constructor"
			}
			e.vm.OnlyNew(fn, msg)
		}
	}
}

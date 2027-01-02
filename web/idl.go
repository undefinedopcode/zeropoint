package web

import (
	_ "embed"
	"slices"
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
	promise bool   // it returns a promise
	illegal bool   // a constructor that only throws
	length  bool   // only its length's told (its errors are its own: a promise's, made later)
	failed  string // what its errors say first
	refused string // (a constructor's) what a call without new says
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
		switch {
		case iface == "window":
			m.failed = "Failed to execute '" + m.name + "' on 'Window': "
		case m.name == "":
			m.failed = "Failed to construct '" + iface + "': "
			m.refused = m.failed + "Please use the 'new' operator, this DOM object constructor cannot be called as a function."
			if m.illegal {
				m.refused = "Illegal constructor"
			}
		default:
			m.failed = "Failed to execute '" + m.name + "' on '" + iface + "': "
		}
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
		fn     *js.Object
		holder *js.Object // where it is (nil: a constructor)
		m      *idlMember
	}
	most := 2048
	if scope {
		most = 32
	}
	sites, uses := make([]site, 0, most), make(map[*js.Object]int, most)
	add := func(holder *js.Object, fn *js.Object, m *idlMember) {
		if fn == nil || !fn.IsFunction() {
			return
		}
		sites = append(sites, site{fn, holder, m})
		uses[fn]++
	}
	for iface, list := range idlTable() {
		if ofScope := strings.HasSuffix(iface, "GlobalScope"); ofScope != scope || iface == "window" && e.worker != nil {
			continue
		}
		if iface == "window" {
			for i := range list {
				m := &list[i]
				if v, ok := g.OwnData(m.name); ok {
					add(g, v.Object(), m)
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
		for i := range list {
			m := &list[i]
			if m.name == "" {
				add(nil, c, m)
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
					add(h, v.Object(), m)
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
	// (Constructors first, the table's order being any: once it's a
	// binding, webkitURL is seen to be URL, not a method to have its own.)
	slices.SortStableFunc(sites, func(a, b site) int {
		switch {
		case (a.holder == nil) == (b.holder == nil):
			return 0
		case a.holder == nil:
			return -1
		}
		return 1
	})
	for _, s := range sites {
		fn := s.fn
		if es[fn] {
			continue
		}
		if uses[fn] > 1 {
			// (one two interfaces share, or two names: each its own,
			// as Chrome's are)
			if s.holder == nil && s.m.failed != "Failed to construct '"+fn.Get("name").String()+"': " {
				continue // (FeaturePolicy is PermissionsPolicy)
			}
		}
		if uses[fn] > 1 && s.holder != nil {
			if fn = e.vm.CloneFunction(fn); fn == nil {
				continue
			}
			s.holder.Define(s.m.name, fn.Value(), js.Writable|js.Enumerable|js.Configurable)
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
		if s.holder == nil {
			e.vm.SetIDL(fn, "", s.m.failed, s.m.n, s.m.promise, recv)
			e.vm.OnlyNew(fn, s.m.refused)
		} else {
			e.vm.SetIDL(fn, s.m.failed, "", s.m.n, s.m.promise, recv)
		}
	}
}

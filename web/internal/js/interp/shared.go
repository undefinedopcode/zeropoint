package interp

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
)

// A script every realm runs (an embedder's own setup, say) is compiled
// once for the runtime: each realm runs a copy of its functions tagged
// as that realm's, with what the copies cache per realm left out (an
// object literal's shape is rooted at a realm's Object.prototype; inline
// caches are left fresh). A script whose top level touches the global
// lexical environment (a let or const, or a name one declared) compiles
// against the realm's, so it isn't kept.
type sharedScript struct {
	src string
	f   *compiler.Func // untagged
}

// lexWatch is the realm's Globals, noting whether the compiler used them.
type lexWatch struct {
	g    compiler.Globals
	used bool
}

func (w *lexWatch) Lexical(name atom.Atom) (int, bool) {
	c, ok := w.g.Lexical(name)
	w.used = w.used || ok
	return c, ok
}

func (w *lexWatch) DeclareLexical(name atom.Atom, isConst bool) (int, error) {
	w.used = true
	return w.g.DeclareLexical(name, isConst)
}

func (w *lexWatch) CanDeclareLexical(name atom.Atom) error {
	w.used = true
	return w.g.CanDeclareLexical(name)
}

// CompileShared is Compile for a script that's the same in every realm,
// kept by key: the realms after the first get a copy of what it compiled
// to.
func (rt *Runtime) CompileShared(key, name, src string) (*compiler.Func, error) {
	if rt.base != nil {
		if f := rt.base.scripts[baseKey{name, src}]; f != nil {
			return rt.realmCopy(f), nil
		}
	}
	if s, ok := rt.shared[key]; ok && s.src == src {
		return rt.realmCopy(s.f), nil
	}
	w := &lexWatch{g: rt}
	f, err := compiler.CompileScript(rt.Atoms, w, name, src, false)
	if err != nil {
		return nil, err
	}
	if w.used {
		rt.tagRealm(f)
		return f, nil
	}
	if rt.shared == nil {
		rt.shared = map[string]sharedScript{}
	}
	markShared(f)
	rt.shared[key] = sharedScript{src, f}
	return rt.realmCopy(f), nil
}

// realmCopy is f for the current realm (the functions in it are copied
// by inner).
func (rt *Runtime) realmCopy(f *compiler.Func) *compiler.Func {
	g := *f
	if rt.realmID != 0 {
		g.Realm, g.RealmRef = rt.realmID, rt.cur
	}
	g.ICs = nil
	if len(f.ObjSites) > 0 {
		g.ObjSites = make([]compiler.ObjSite, len(f.ObjSites))
		for i, s := range f.ObjSites {
			g.ObjSites[i] = compiler.ObjSite{Keys: s.Keys}
		}
	}
	g.Inner, g.Shared = slices.Clone(f.Inner), false
	return &g
}

func markShared(f *compiler.Func) {
	f.Shared = true
	for _, in := range f.Inner {
		markShared(in)
	}
}

// inner is f's i'th inner function, to make a closure of: this realm's
// own copy, if f is one (most of a shared script's functions are never
// made in most realms).
func (rt *Runtime) inner(f *compiler.Func, i int) *compiler.Func {
	in := f.Inner[i]
	if in.Shared {
		in = rt.realmCopy(in)
		f.Inner[i] = in
	}
	return in
}

// CompiledShared is the names of the shared scripts rt compiled itself.
func (rt *Runtime) CompiledShared() []string {
	var out []string
	for _, s := range rt.shared {
		out = append(out, s.f.File.Name())
	}
	return out
}

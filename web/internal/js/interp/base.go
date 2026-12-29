package interp

import (
	"runtime"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
)

// Base is scripts compiled once for all the runtimes made over it (an
// embedder's own setup, which each would otherwise compile as it
// starts): each runs its own copies of their functions, as realms do of
// a sharedScript's. What's compiled holds atoms, so the runtimes' atom
// tables all start with the base's.
//
// Nothing in it changes once it's made: runtimes on any goroutines have
// it at once.
type Base struct {
	atoms   *atom.Table
	scripts map[baseKey]*compiler.Func
}

type baseKey struct{ name, src string }

// BaseScript is a script by name and source.
type BaseScript struct{ Name, Src string }

// NewBase compiles scripts. One that doesn't compile, that touches the
// global lexical environment, or with a direct eval (compiling whose code
// notes things in the script's scopes) is left out.
func NewBase(scripts []BaseScript) *Base {
	b := &Base{atoms: atom.NewTable(), scripts: map[baseKey]*compiler.Func{}}
	parsed := make([]*compiler.Parsed, len(scripts))
	var wg sync.WaitGroup
	turn := make(chan struct{}, max(1, min(4, runtime.GOMAXPROCS(0))))
	for i, s := range scripts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			defer func() { _ = recover() }() // (compiling it in a runtime says so)
			parsed[i], _ = compiler.ParseScript(s.Name, s.Src)
		}()
	}
	wg.Wait()
	for i, s := range scripts {
		if parsed[i] == nil {
			continue
		}
		w := &lexWatch{g: noLexicals{}}
		f, err := parsed[i].Compile(b.atoms, w)
		if err != nil || w.used || !b.settle(f) {
			continue
		}
		markShared(f)
		b.scripts[baseKey{s.Name, s.Src}] = f
	}
	b.atoms.SettleAll()
	return b
}

// Has says whether b has a script.
func (b *Base) Has(name, src string) bool { return b.scripts[baseKey{name, src}] != nil }

// settle has f's strings work out what they'd work out as they're used
// (runtimes share them). False if f can't be shared.
func (b *Base) settle(f *compiler.Func) bool {
	if len(f.EvalSites) > 0 || f.Mod != nil {
		return false
	}
	str := func(s *atom.String) {
		if s != nil {
			b.atoms.Settle(s)
		}
	}
	str(f.Name)
	for _, v := range f.Consts {
		str(atom.StringOf(v))
	}
	for _, x := range f.Templates {
		for _, v := range x.Cooked {
			str(atom.StringOf(v))
		}
		for _, v := range x.Raw {
			str(atom.StringOf(v))
		}
	}
	for _, x := range f.RegExps {
		str(x.Source)
	}
	for _, in := range f.Inner {
		if !b.settle(in) {
			return false
		}
	}
	return true
}

// noLexicals is the global lexical environment of no realm: empty.
type noLexicals struct{}

func (noLexicals) Lexical(atom.Atom) (int, bool)               { return 0, false }
func (noLexicals) DeclareLexical(atom.Atom, bool) (int, error) { return 0, nil }
func (noLexicals) CanDeclareLexical(atom.Atom) error           { return nil }

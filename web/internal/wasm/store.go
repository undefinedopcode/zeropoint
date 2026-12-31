package wasm

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/experimental/exception"
	"github.com/tetratelabs/wazero/experimental/table"
	"github.com/tetratelabs/wazero/sys"
)

// Features are the proposals modules may use: WebAssembly 2.0 and the
// ones wazero has of those Chrome ships.
const Features = api.CoreFeaturesV2 | experimental.CoreFeaturesThreads | experimental.CoreFeaturesTailCall |
	experimental.CoreFeaturesExtendedConst | experimental.CoreFeaturesExceptionHandling

// compileWorkers is how many goroutines compile a module's functions: as
// many as there are CPUs, up to 8 (each holds a function's compilation;
// a 65MB module peaks at ~2GB with 16).
var compileWorkers = min(runtime.NumCPU(), 8)

var (
	cachesMu sync.Mutex
	caches   = map[string]wazero.CompilationCache{}
)

// cacheFor is the process's compilation cache in dir ("": in memory
// only). Stores share it, and so compiled code: what one realm compiled
// another needn't, and (with a dir) what a run compiled the next needn't.
func cacheFor(dir string) wazero.CompilationCache {
	cachesMu.Lock()
	defer cachesMu.Unlock()
	if c, ok := caches[dir]; ok {
		return c
	}
	var c wazero.CompilationCache
	if dir != "" {
		var err error
		if c, err = wazero.NewCompilationCacheWithDir(dir); err != nil {
			c = nil
		}
	}
	if c == nil {
		c = wazero.NewCompilationCache()
	}
	caches[dir] = c
	return c
}

// Store is a script realm's WebAssembly: the modules it compiled and
// instantiated, and the memories, globals and tables it made. Its
// methods are for the realm's thread, except Compile.
type Store struct {
	rt   wazero.Runtime
	base context.Context
	n    atomic.Int64

	// The calls' context (from the realm), and how to stop the one in
	// progress.
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	depth  int

	mems map[api.Memory]*Memory
}

// NewStore makes a store whose compiled code is cached in cacheDir ("":
// in memory only).
func NewStore(cacheDir string) *Store {
	cfg := wazero.NewRuntimeConfig().WithCoreFeatures(Features).WithCloseOnContextDone(true).
		WithCompilationCache(cacheFor(cacheDir))
	base := experimental.WithCompilationWorkers(context.Background(), compileWorkers)
	return &Store{rt: wazero.NewRuntimeWithConfig(base, cfg), base: base, mems: map[api.Memory]*Memory{}}
}

// Close frees what the store holds.
func (s *Store) Close() {
	s.Interrupt()
	s.rt.Close(context.Background())
}

func (s *Store) name(kind string) string {
	return "zp$" + kind + strconv.FormatInt(s.n.Add(1), 10)
}

// Interrupt stops the call in progress, from any goroutine: the modules
// it was running in are closed (they can't be called again).
func (s *Store) Interrupt() {
	s.mu.Lock()
	if s.depth > 0 {
		s.cancel()
	}
	s.mu.Unlock()
}

// enter is the context for a call from the realm, made by the outermost
// call (one from a script, not from a script a module called); leave
// ends it.
func (s *Store) enter() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil { // (one does for all the calls till one's stopped)
		s.ctx, s.cancel = context.WithCancel(s.base)
	}
	s.depth++
	return s.ctx
}

func (s *Store) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.depth--; s.depth == 0 && s.ctx.Err() != nil {
		s.ctx, s.cancel = nil, nil
	}
}

// CompileError is a module that doesn't compile.
type CompileError struct{ Msg string }

func (e *CompileError) Error() string { return e.Msg }

// LinkError is a module that can't be instantiated with what it was
// given.
type LinkError struct{ Msg string }

func (e *LinkError) Error() string { return e.Msg }

// Trap is a call that trapped: Msg is the trap's, as V8 words it.
type Trap struct {
	Msg      string
	Overflow bool // the stack overflowed (a RangeError in browsers)
}

func (e *Trap) Error() string { return e.Msg }

// Module is a compiled module.
type Module struct {
	Info *Info
	// Source is what it was compiled from, for another realm to.
	Source []byte
	cm     wazero.CompiledModule
}

// Validate says whether b is a module that compiles (if not, why).
func (s *Store) Validate(b []byte) error {
	m, err := s.Compile(b)
	if err == nil {
		m.Close()
	}
	return err
}

// Compile compiles b, from any goroutine.
func (s *Store) Compile(b []byte) (m *Module, err error) {
	src := b
	in, err := Parse(b)
	if err != nil {
		return nil, &CompileError{Msg: err.Error()}
	}
	defer func() {
		if r := recover(); r != nil { // (wazero's own bugs: a module it can't take)
			m, err = nil, &CompileError{Msg: fmt.Sprint(r)}
		}
	}()
	b = forWazero(b)
	cm, err := s.rt.CompileModule(s.base, b)
	if err != nil && strings.Contains(err.Error(), legacyError) {
		if b, err = fromLegacy(b); err == nil {
			cm, err = s.rt.CompileModule(s.base, b)
		}
	}
	if err != nil {
		return nil, &CompileError{Msg: err.Error()}
	}
	return &Module{Info: in, Source: src, cm: cm}, nil
}

// Close frees a module no longer needed (its instances go on).
func (m *Module) Close() { m.cm.Close(context.Background()) }

// ------------------------------------------------------------- externs --

// HostFunc is a function a module imports from a script: f is called
// with the arguments on stack, and puts its results there.
type HostFunc func(ctx context.Context, stack []uint64)

// Extern is what one of a module's imports is given: a HostFunc, a
// *Memory, a *Global or a *Table.
type Extern any

// exported is a memory, global or table where a module can import it
// from: an instance's export.
type exported struct {
	mod  api.Module
	name string
}

// Memory is a memory scripts can see.
type Memory struct {
	at  exported
	Mem api.Memory
	lin *linMem
	// Moved is called when the memory's bytes move or grow (the
	// script's ArrayBuffer for it is out of date).
	Moved  func(now []byte)
	Limits Limits
}

// Bytes are the memory's bytes, now.
func (m *Memory) Bytes() []byte {
	b, _ := m.Mem.Read(0, m.Mem.Size())
	return b
}

// Grow grows the memory by delta pages, giving the size it had (false:
// it can't).
func (m *Memory) Grow(delta uint32) (uint32, bool) {
	return m.Mem.Grow(delta)
}

// Global is a global scripts can see.
type Global struct {
	at   exported
	G    api.Global
	Type GlobalType
}

// Get is the global's value (as kept: see F32Bits).
func (g *Global) Get() uint64 { return g.G.Get() }

// Set sets a mutable global.
func (g *Global) Set(v uint64) { g.G.(api.MutableGlobal).Set(v) }

// Table is a table scripts can see.
type Table struct {
	at     exported
	Elem   ValType
	Limits Limits // as it was made (its length is Len's)
	s      *Store
	help   api.Module // its size and get functions (helper)
	// callers are functions calling one of its functions, by type
	// (Caller); setters, modules whose functions it may hold (SetFunc).
	callers map[string]*Func
	setters []api.Module
}

// linMem is a memory's bytes (wazero's experimental.LinearMemory), told
// when they change.
type linMem struct {
	buf   []byte
	max   uint64
	moved func(now []byte)
}

func (l *linMem) Reallocate(size uint64) []byte {
	if size > l.max {
		return nil
	}
	if size <= uint64(cap(l.buf)) {
		l.buf = l.buf[:size]
	} else {
		nc := max(size, min(uint64(cap(l.buf))*2, l.max))
		nb := make([]byte, size, nc)
		copy(nb, l.buf)
		l.buf = nb
	}
	if l.moved != nil {
		l.moved(l.buf)
	}
	return l.buf
}

func (l *linMem) Free() { l.buf = nil }

// allocator gives an instantiation's memories linMems, noting the last.
type allocator struct{ last *linMem }

func (a *allocator) Allocate(c, mx uint64) experimental.LinearMemory {
	l := &linMem{max: mx}
	if c == mx { // (shared: its bytes can't move)
		l.buf = make([]byte, 0, mx)
	} else {
		l.buf = make([]byte, 0, c)
	}
	a.last = l
	return l
}

// memoryOf is the Memory scripts see for m (made the first time).
func (s *Store) memoryOf(m api.Memory, at exported, lin *linMem, lim Limits) *Memory {
	if mm, ok := s.mems[m]; ok {
		return mm
	}
	mm := &Memory{at: at, Mem: m, lin: lin, Limits: lim}
	if lin != nil {
		lin.moved = func(now []byte) {
			if mm.Moved != nil {
				mm.Moved(now)
			}
		}
	}
	s.mems[m] = mm
	return mm
}

// NewMemory makes a memory (WebAssembly.Memory).
func (s *Store) NewMemory(l Limits) (*Memory, error) {
	m := &module{mems: []Limits{l}, exports: []Export{{Name: "m", Kind: KindMemory}}}
	a := &allocator{}
	ctx := experimental.WithMemoryAllocator(s.base, a)
	mod, err := s.instantiateBytes(ctx, m.bytes(), s.name("m"))
	if err != nil {
		return nil, err
	}
	return s.memoryOf(mod.ExportedMemory("m"), exported{mod, "m"}, a.last, l), nil
}

// NewGlobal makes a global (WebAssembly.Global) holding bits.
func (s *Store) NewGlobal(t GlobalType, bits uint64) (*Global, error) {
	m := &module{globals: []globalDef{{t: t, init: constInit(t.Type, bits)}}, exports: []Export{{Name: "g", Kind: KindGlobal}}}
	mod, err := s.instantiateBytes(s.base, m.bytes(), s.name("g"))
	if err != nil {
		return nil, err
	}
	g := &Global{at: exported{mod, "g"}, G: mod.ExportedGlobal("g"), Type: t}
	if bits != 0 && (t.Type == ExternRef || t.Type == FuncRef) {
		if !t.Mutable {
			return nil, errors.New("an immutable reference global holding a value isn't supported")
		}
		g.Set(bits)
	}
	return g, nil
}

// Tag is an exception tag, which T is, whoever has it.
type Tag struct {
	at   exported
	T    *exception.Tag
	Type FuncType
}

// NewTag makes a tag (WebAssembly.Tag).
func (s *Store) NewTag(t FuncType) (*Tag, error) {
	m := &module{tags: []FuncType{t}, exports: []Export{{Name: "e", Kind: KindTag}}}
	mod, err := s.instantiateBytes(s.base, m.bytes(), s.name("e"))
	if err != nil {
		return nil, err
	}
	return &Tag{at: exported{mod, "e"}, T: exception.ExportedTag(mod, "e"), Type: t}, nil
}

// NewTable makes a table (WebAssembly.Table).
func (s *Store) NewTable(t TableType) (*Table, error) {
	m := &module{tables: []TableType{t}, exports: []Export{{Name: "t", Kind: KindTable}}}
	mod, err := s.instantiateBytes(s.base, m.bytes(), s.name("t"))
	if err != nil {
		return nil, err
	}
	return &Table{at: exported{mod, "t"}, Elem: t.Elem, Limits: t.Limits, s: s}, nil
}

func (s *Store) instantiateBytes(ctx context.Context, b []byte, name string) (api.Module, error) {
	cm, err := s.rt.CompileModule(ctx, b)
	if err != nil {
		return nil, err
	}
	return s.rt.InstantiateModule(ctx, cm, wazero.NewModuleConfig().WithName(name).WithStartFunctions())
}

// helper is t's helper module: size() and isnull(i), on the table.
func (t *Table) helper() (api.Module, error) {
	if t.help != nil {
		return t.help, nil
	}
	m := &module{
		imports: []Import{{Module: t.at.mod.Name(), Name: t.at.name, Kind: KindTable, Elem: t.Elem}},
		exports: []Export{{Name: "size", Kind: KindFunc, Index: 0}, {Name: "isnull", Kind: KindFunc, Index: 1},
			{Name: "grow", Kind: KindFunc, Index: 2}, {Name: "setnull", Kind: KindFunc, Index: 3}},
	}
	e := byte(t.Elem)
	m.funcs = []uint32{m.typeIndex(FuncType{Results: []ValType{I32}}), m.typeIndex(FuncType{Params: []ValType{I32}, Results: []ValType{I32}}),
		m.typeIndex(FuncType{Params: []ValType{I32}, Results: []ValType{I32}}), m.typeIndex(FuncType{Params: []ValType{I32}})}
	m.code = [][]byte{
		{0, 0xfc, 16, 0, 0x0b},                   // table.size 0
		{0, 0x20, 0, 0x25, 0, 0xd1, 0x0b},        // local.get 0; table.get 0; ref.is_null
		{0, 0xd0, e, 0x20, 0, 0xfc, 15, 0, 0x0b}, // ref.null; local.get 0; table.grow 0
		{0, 0x20, 0, 0xd0, e, 0x26, 0, 0x0b},     // local.get 0; ref.null; table.set 0
	}
	if t.Elem == ExternRef {
		m.exports = append(m.exports, Export{Name: "get", Kind: KindFunc, Index: 4}, Export{Name: "set", Kind: KindFunc, Index: 5})
		m.funcs = append(m.funcs, m.typeIndex(FuncType{Params: []ValType{I32}, Results: []ValType{ExternRef}}),
			m.typeIndex(FuncType{Params: []ValType{I32, ExternRef}}))
		m.code = append(m.code,
			[]byte{0, 0x20, 0, 0x25, 0, 0x0b},          // local.get 0; table.get 0
			[]byte{0, 0x20, 0, 0x20, 1, 0x26, 0, 0x0b}, // local.get 0; local.get 1; table.set 0
		)
	}
	mod, err := t.s.instantiateBytes(t.s.base, m.bytes(), t.s.name("th"))
	if err != nil {
		return nil, err
	}
	t.help = mod
	return mod, nil
}

// Grow adds n null elements to the table: the length it had (false: it
// can't grow so).
func (t *Table) Grow(n uint32) (uint32, bool, error) {
	h, err := t.helper()
	if err != nil {
		return 0, false, err
	}
	r, err := h.ExportedFunction("grow").Call(t.s.base, uint64(n))
	if err != nil {
		return 0, false, err
	}
	if int32(r[0]) == -1 {
		return 0, false, nil
	}
	return uint32(r[0]), true, nil
}

// SetNull empties element i (which must be in bounds).
func (t *Table) SetNull(i uint32) error {
	h, err := t.helper()
	if err != nil {
		return err
	}
	_, err = h.ExportedFunction("setnull").Call(t.s.base, uint64(i))
	return err
}

// Ref is element i of a table of externrefs (0: null).
func (t *Table) Ref(i uint32) (uint64, error) {
	h, err := t.helper()
	if err != nil {
		return 0, err
	}
	r, err := h.ExportedFunction("get").Call(t.s.base, uint64(i))
	if err != nil {
		return 0, err
	}
	return r[0], nil
}

// SetRef sets element i of a table of externrefs.
func (t *Table) SetRef(i uint32, ref uint64) error {
	h, err := t.helper()
	if err != nil {
		return err
	}
	_, err = h.ExportedFunction("set").Call(t.s.base, uint64(i), ref)
	return err
}

// SetFunc sets element i of a table of functions to the function of
// type ft that mod exports as name.
func (t *Table) SetFunc(i uint32, mod api.Module, name string, ft FuncType) error {
	from := mod.Name()
	m := &module{
		imports: []Import{{Module: from, Name: name, Kind: KindFunc, Func: ft},
			{Module: t.at.mod.Name(), Name: t.at.name, Kind: KindTable, Elem: FuncRef}},
		exports: []Export{{Name: "set", Kind: KindFunc, Index: 1}},
		declare: []uint32{0},
	}
	m.funcs = []uint32{m.typeIndex(FuncType{Params: []ValType{I32}})}
	m.code = [][]byte{{0, 0x20, 0, 0xd2, 0, 0x26, 0, 0x0b}} // local.get 0; ref.func 0; table.set 0
	setter, err := t.s.instantiateBytes(t.s.base, m.bytes(), t.s.name("ts"))
	if err != nil {
		return err
	}
	// (kept: the reference set may be to its import of the function)
	t.setters = append(t.setters, setter)
	_, err = setter.ExportedFunction("set").Call(t.s.base, uint64(i))
	return err
}

// Caller is a function of ft's parameters and an i32, an index in the
// table, that calls the function there (of type ft) with them: a
// table's function, as call_indirect has it.
func (t *Table) Caller(ft FuncType) (*Func, error) {
	key := fmt.Sprint(ft)
	if f, ok := t.callers[key]; ok {
		return f, nil
	}
	m := &module{
		imports: []Import{{Module: t.at.mod.Name(), Name: t.at.name, Kind: KindTable, Elem: FuncRef}},
		exports: []Export{{Name: "call", Kind: KindFunc, Index: 0}},
	}
	ti := m.typeIndex(ft)
	n := len(ft.Params)
	m.funcs = []uint32{m.typeIndex(FuncType{Params: append(append([]ValType(nil), ft.Params...), I32), Results: ft.Results})}
	body := &enc{b: []byte{0}}
	for p := 0; p <= n; p++ {
		body.b = append(body.b, 0x20)
		body.u32(uint32(p))
	}
	body.b = append(body.b, 0x11)
	body.u32(ti)
	body.b = append(body.b, 0, 0x0b)
	m.code = [][]byte{body.b}
	mod, err := t.s.instantiateBytes(t.s.base, m.bytes(), t.s.name("tc"))
	if err != nil {
		return nil, err
	}
	if t.callers == nil {
		t.callers = map[string]*Func{}
	}
	f := NewFunc(mod, "call")
	t.callers[key] = f
	return f, nil
}

// Len is the table's length.
func (t *Table) Len() (uint32, error) {
	h, err := t.helper()
	if err != nil {
		return 0, err
	}
	r, err := h.ExportedFunction("size").Call(t.s.base)
	if err != nil {
		return 0, err
	}
	return uint32(r[0]), nil
}

// Func is the type of the function at i in a table of functions, which
// is one of types (Caller calls it): false for none, or if i is out of
// bounds (in, false).
func (t *Table) Func(i uint32, types []FuncType) (ft FuncType, ok, in bool, err error) {
	n, err := t.Len()
	if err != nil {
		return FuncType{}, false, false, err
	}
	if i >= n {
		return FuncType{}, false, false, nil
	}
	h := t.help
	r, err := h.ExportedFunction("isnull").Call(t.s.base, uint64(i))
	if err != nil {
		return FuncType{}, false, true, err
	}
	if r[0] != 0 || t.Elem != FuncRef {
		return FuncType{}, false, true, nil
	}
	// (the function's type isn't to be had but by trying them)
	for _, ft := range types {
		if _, ok := lookup(h, i, ft); ok {
			return ft, true, true, nil
		}
	}
	return FuncType{}, false, true, errors.New("a table's function of an unknown type")
}

// ------------------------------------------------------------- instances --

// Instance is an instantiated module.
type Instance struct {
	Mod  api.Module
	Info *Info
	s    *Store
}

// Instantiate instantiates m with imports, one for each of its imports,
// in order, running its start function.
func (s *Store) Instantiate(m *Module, imports []Extern) (inst *Instance, err error) {
	in := m.Info
	if len(imports) != len(in.Imports) {
		return nil, &LinkError{Msg: "imports missing"}
	}
	// Each import name's module: the script's functions (a host module),
	// with, if it has more than functions or two imports of a name, glue
	// that re-exports them and the rest under the names imported.
	byName := map[string][]int{}
	var order []string
	for i, im := range in.Imports {
		if _, ok := byName[im.Module]; !ok {
			order = append(order, im.Module)
		}
		byName[im.Module] = append(byName[im.Module], i)
	}
	resolved := map[string]api.Module{}
	for _, name := range order {
		idx := byName[name]
		mod, err := s.provide(in, idx, imports)
		if err != nil {
			return nil, err
		}
		resolved[name] = mod
	}
	a := &allocator{}
	ctx := s.enter()
	defer s.leave()
	ctx = experimental.WithMemoryAllocator(ctx, a)
	ctx = experimental.WithImportResolver(ctx, func(name string) api.Module {
		if name == emptyModule {
			name = ""
		}
		return resolved[name]
	})
	defer func() {
		if r := recover(); r != nil {
			inst, err = nil, s.callError(fmt.Errorf("%v", r))
		}
	}()
	mod, err := s.rt.InstantiateModule(ctx, m.cm, wazero.NewModuleConfig().WithName(s.name("i")))
	if err != nil {
		if strings.Contains(err.Error(), "start function") || isTrap(err) {
			return nil, s.callError(err)
		}
		return nil, &LinkError{Msg: linkMsg(err)}
	}
	inst = &Instance{Mod: mod, Info: in, s: s}
	if len(in.Memories) > 0 && a.last != nil {
		s.memoryOf(mod.Memory(), exported{}, a.last, in.Memories[0])
	}
	return inst, nil
}

func linkMsg(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, "\n"); i >= 0 {
		msg = msg[:i]
	}
	return msg
}

// provide is the module that gives in's imports idx (all of one name).
func (s *Store) provide(in *Info, idx []int, imports []Extern) (api.Module, error) {
	// (the module's always glue: what the import resolver gives must be
	// a module of wazero's own making, which a host module isn't)
	const onlyFuncs = false
	hb := s.rt.NewHostModuleBuilder(s.name("h"))
	glue := &module{}
	nfuncs := 0
	for k, i := range idx {
		im := in.Imports[i]
		x := imports[i]
		field := im.Name
		if !onlyFuncs {
			field = "f" + strconv.Itoa(k)
		}
		switch im.Kind {
		case KindFunc:
			f, ok := x.(HostFunc)
			if !ok {
				return nil, &LinkError{Msg: fmt.Sprintf("function import %q.%q requires a callable", im.Module, im.Name)}
			}
			hb.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, _ api.Module, stack []uint64) {
				f(ctx, stack)
			}), apiTypes(im.Func.Params), apiTypes(im.Func.Results)).Export(field)
			glue.imports = append(glue.imports, Import{Name: field, Kind: KindFunc, Func: im.Func})
			glue.exports = append(glue.exports, Export{Name: im.Name, Kind: KindFunc, Index: uint32(nfuncs)})
			nfuncs++
		default:
			var at exported
			switch v := x.(type) {
			case *Memory:
				if im.Kind != KindMemory {
					return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q requires a WebAssembly.%s", im.Kind, im.Module, im.Name, kindClass(im.Kind))}
				}
				at = v.at
			case *Global:
				if im.Kind != KindGlobal {
					return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q requires a WebAssembly.%s", im.Kind, im.Module, im.Name, kindClass(im.Kind))}
				}
				at = v.at
			case *Tag:
				if im.Kind != KindTag {
					return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q requires a WebAssembly.%s", im.Kind, im.Module, im.Name, kindClass(im.Kind))}
				}
				at = v.at
			case *Table:
				if im.Kind != KindTable {
					return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q requires a WebAssembly.%s", im.Kind, im.Module, im.Name, kindClass(im.Kind))}
				}
				at = v.at
			default:
				return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q requires a WebAssembly.%s", im.Kind, im.Module, im.Name, kindClass(im.Kind))}
			}
			if at.mod == nil {
				return nil, &LinkError{Msg: fmt.Sprintf("%s import %q.%q can't be given", im.Kind, im.Module, im.Name)}
			}
			gi := im
			gi.Module, gi.Name = at.mod.Name(), at.name
			if gi.Kind == KindMemory || gi.Kind == KindTable {
				gi.Limits = Limits{Shared: im.Limits.Shared, Is64: im.Limits.Is64}
			}
			glue.imports = append(glue.imports, gi)
			var n uint32
			for _, g := range glue.imports[:len(glue.imports)-1] {
				if g.Kind == gi.Kind {
					n++
				}
			}
			glue.exports = append(glue.exports, Export{Name: im.Name, Kind: im.Kind, Index: n})
		}
	}
	host, err := hb.Instantiate(s.base)
	if err != nil {
		return nil, &LinkError{Msg: linkMsg(err)}
	}
	for i := range glue.imports {
		if glue.imports[i].Kind == KindFunc {
			glue.imports[i].Module = host.Name()
		}
	}
	// (two imports of a name: the module gets the first)
	var exps []Export
	dup := map[string]bool{}
	for _, x := range glue.exports {
		if !dup[x.Name] {
			dup[x.Name] = true
			exps = append(exps, x)
		}
	}
	glue.exports = exps
	mod, err := s.instantiateBytes(s.base, glue.bytes(), s.name("g"))
	if err != nil {
		return nil, &LinkError{Msg: linkMsg(err)}
	}
	return mod, nil
}

func kindClass(k Kind) string {
	switch k {
	case KindMemory:
		return "Memory"
	case KindGlobal:
		return "Global"
	case KindTable:
		return "Table"
	case KindTag:
		return "Tag"
	}
	return "Function"
}

func apiTypes(ts []ValType) []api.ValueType {
	out := make([]api.ValueType, len(ts))
	for i, t := range ts {
		out[i] = api.ValueType(t)
	}
	return out
}

// Memory is the instance's exported memory name.
func (inst *Instance) Memory(name string) *Memory {
	m := inst.Mod.ExportedMemory(name)
	if m == nil {
		return nil
	}
	if mm, ok := inst.s.mems[m]; ok {
		if mm.at.mod == nil {
			mm.at = exported{inst.Mod, name}
		}
		return mm
	}
	var lim Limits
	for _, im := range inst.Info.Imports {
		if im.Kind == KindMemory {
			lim = im.Limits
		}
	}
	return inst.s.memoryOf(m, exported{inst.Mod, name}, nil, lim)
}

// Global is the instance's exported global name.
func (inst *Instance) Global(name string, t GlobalType) *Global {
	g := inst.Mod.ExportedGlobal(name)
	if g == nil {
		return nil
	}
	return &Global{at: exported{inst.Mod, name}, G: g, Type: t}
}

// Table is the instance's exported table name.
func (inst *Instance) Table(name string, t TableType) *Table {
	return &Table{at: exported{inst.Mod, name}, Elem: t.Elem, Limits: t.Limits, s: inst.s}
}

// Tag is the instance's exported tag name.
func (inst *Instance) Tag(name string, t FuncType) *Tag {
	return &Tag{at: exported{inst.Mod, name}, T: exception.ExportedTag(inst.Mod, name), Type: t}
}

// Func is the instance's exported function name.
func (inst *Instance) Func(name string) api.Function { return inst.Mod.ExportedFunction(name) }

// Func is a module's function as scripts call it: re-entrantly, as a
// module calling a script calling the module does (one wazero Function
// can't be: its calls share a stack), with a Function for each call
// under way. Its realm's thread only.
type Func struct {
	mod  api.Module
	name string
	def  api.Function // (its definition's)
	idle []api.Function
}

// NewFunc is the function mod exports as name.
func NewFunc(mod api.Module, name string) *Func {
	f := mod.ExportedFunction(name)
	if f == nil {
		return nil
	}
	return &Func{mod: mod, name: name, def: f, idle: []api.Function{f}}
}

// Function is one of its wazero Functions (for its definition).
func (fn *Func) Function() api.Function { return fn.def }

// Module and Name are where it's exported from, and as what.
func (fn *Func) Module() api.Module { return fn.mod }
func (fn *Func) Name() string       { return fn.name }

// CallWithStack calls it in ctx (from a module's call: a host
// function's).
func (fn *Func) CallWithStack(ctx context.Context, stack []uint64) error {
	var f api.Function
	if n := len(fn.idle); n > 0 {
		f, fn.idle = fn.idle[n-1], fn.idle[:n-1]
	} else {
		f = fn.mod.ExportedFunction(fn.name)
	}
	defer func() { fn.idle = append(fn.idle, f) }()
	return f.CallWithStack(ctx, stack)
}

// CallFunc is Call of fn.
func (s *Store) CallFunc(fn *Func, stack []uint64) error {
	ctx := s.enter()
	defer s.leave()
	if err := fn.CallWithStack(ctx, stack); err != nil {
		return s.callError(err)
	}
	return nil
}

// Call calls f with the arguments on stack (as long as f's parameters
// and results both), leaving its results there.
func (s *Store) Call(f api.Function, stack []uint64) error {
	ctx := s.enter()
	defer s.leave()
	err := f.CallWithStack(ctx, stack)
	if err != nil {
		return s.callError(err)
	}
	return nil
}

// Thrown is a script's exception, thrown from a host function through
// the module's frames, which can't catch it (as they can an *Exception);
// Call gives it back.
type Thrown struct{ V any }

func (t *Thrown) Error() string { return "a script's exception" }

// Throw throws v (from a HostFunc), out through the module.
func Throw(v any) { panic(&Thrown{V: v}) }

// Exception is a WebAssembly exception: a HostFunc throws one by panicking
// with it, and Call gives back one the module didn't catch.
type Exception = exception.Exception

// NewException is an exception of the tag t, with params as its type has
// them (a v128 taking two), which goes back to a script as host.
func NewException(t *exception.Tag, params []uint64, host any) *Exception {
	x := exception.New(t, params...)
	x.Host = host
	return x
}

// ParamAt is where param i of an exception of type t is in its Params.
func (t FuncType) ParamAt(i int) int {
	at := 0
	for _, p := range t.Params[:i] {
		if at++; p == V128 {
			at++
		}
	}
	return at
}

func isTrap(err error) bool {
	return strings.Contains(err.Error(), "wasm error:")
}

// traps are wazero's traps' words and V8's.
var traps = []struct{ wz, v8 string }{
	{"unreachable", "unreachable"},
	{"out of bounds memory access", "memory access out of bounds"},
	{"integer divide by zero", "divide by zero"},
	{"integer overflow", "integer overflow"},
	{"invalid conversion to integer", "float unrepresentable in integer range"},
	{"invalid table access", "table index is out of bounds"},
	{"indirect call type mismatch", "null function or function signature mismatch"},
	{"unaligned atomic", "operation does not support unaligned accesses"},
	{"null reference", "dereferencing a null pointer"},
}

// callError is a call's error as the realm should see it.
func (s *Store) callError(err error) error {
	var th *Thrown
	if errors.As(err, &th) {
		return th
	}
	var x *Exception
	if errors.As(err, &x) {
		return x
	}
	var exit *sys.ExitError
	if errors.As(err, &exit) {
		return &Trap{Msg: "execution stopped"}
	}
	msg := err.Error()
	if strings.Contains(msg, "stack overflow") {
		return &Trap{Msg: "Maximum call stack size exceeded", Overflow: true}
	}
	for _, t := range traps {
		if strings.Contains(msg, "wasm error: "+t.wz) {
			return &Trap{Msg: t.v8}
		}
	}
	if i := strings.Index(msg, "\n"); i >= 0 {
		msg = msg[:i]
	}
	return &Trap{Msg: msg}
}

// FuncType is f's type.
func FuncTypeOf(f api.Function) FuncType {
	d := f.Definition()
	var t FuncType
	for _, p := range d.ParamTypes() {
		t.Params = append(t.Params, ValType(p))
	}
	for _, p := range d.ResultTypes() {
		t.Results = append(t.Results, ValType(p))
	}
	return t
}

// FuncKey is what identifies an instance's function (the same one
// exported twice is the same function to scripts).
func FuncKey(mod api.Module, f api.Function) any {
	type key struct {
		mod api.Module
		idx uint32
	}
	return key{mod, f.Definition().Index()}
}

// lookup is h's table's function at i, if it's of type t.
func lookup(h api.Module, i uint32, t FuncType) (f api.Function, ok bool) {
	defer func() {
		if recover() != nil {
			f, ok = nil, false
		}
	}()
	return table.LookupFunction(h, 0, i, apiTypes(t.Params), apiTypes(t.Results)), true
}

// NewTagType is a tag no module has: only a catch_all takes its exceptions.
func NewTagType() *exception.Tag { return exception.NewTag() }

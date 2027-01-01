package interp

import (
	"errors"
	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"slices"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Modules. A Module is a Source Text Module Record: CompileModule makes
// one, the host's ModuleResolver finds the ones it imports (synchronously,
// as the host has fetched them), LinkModule links it and those, and
// EvaluateModule runs them (as the spec's Link and Evaluate, cycles and
// top-level await included). A module's top-level bindings are slots of
// its context; an import reads the exporter's slot through a cell.

// ModuleResolver gives the module that referrer (nil: a script) imports
// as specifier (and a type, if it asks for one: compiler.SplitRequest): the
// same Module for the same module each time.
type ModuleResolver func(referrer *Module, specifier string) (*Module, error)

// DynamicImporter is the host's half of import(): it loads specifier
// (imported by referrer, nil for a script; host is what the host keeps
// with the code: file.File's) and calls done with the
// module, later, on the runtime's goroutine (then running its jobs).
type DynamicImporter func(referrer *Module, host any, specifier string, done func(*Module, error))

type modStatus uint8

const (
	modNew modStatus = iota // (unlinked)
	modLinking
	modLinked
	modEvaluating
	modEvaluatingAsync
	modEvaluated
)

// Module is a module record.
type Module struct {
	Name     string
	HostData any // the host's, as it likes

	info      *compiler.ModuleInfo
	f         *compiler.Func
	realm     uint16
	realmRef  *realmState // (keeps it, so its id isn\'t reused)
	status    modStatus
	requested []*Module // by request (filled as linking needs them)
	ctx       *Context
	body      *Function
	cells     []importCell
	ns        *object.Object
	meta      *object.Object
	evalErr   *Throw

	dfsIndex, dfsAncestor int
	cycleRoot             *Module
	asyncEval             bool // [[AsyncEvaluation]]
	asyncOrder            int
	pendingDeps           int
	asyncParents          []*Module
	top                   *object.Object // [[TopLevelCapability]]'s promise
	topP                  *promise
}

// importCell is an imported binding: slot of mod's context, or (mod nil)
// a namespace.
type importCell struct {
	mod  *Module
	slot int
	val  value.Value
}

// SetModuleResolver sets how imported modules are found.
func (rt *Runtime) SetModuleResolver(r ModuleResolver) { rt.modResolver = r }

// SetDynamicImporter sets the host's import(); without one, import()
// uses the ModuleResolver.
func (rt *Runtime) SetDynamicImporter(d DynamicImporter) { rt.modImporter = d }

// SetImportMeta sets the hook that fills a module's import.meta object
// (made when first used).
func (rt *Runtime) SetImportMeta(f func(m *Module, meta *object.Object)) { rt.modMeta = f }

// CompileModule compiles src as a module of the current realm.
func (rt *Runtime) CompileModule(name, src string) (*Module, error) {
	prg, err := compiler.ParseModule(name, src)
	if err != nil {
		return nil, err
	}
	return rt.CompileParsedModule(name, prg)
}

// CompileParsedModule compiles a module compiler.ParseModule parsed, as a
// module of the current realm.
func (rt *Runtime) CompileParsedModule(name string, prg *ast.Program) (*Module, error) {
	f, err := compiler.CompileModuleProgram(rt.Atoms, rt, name, prg)
	if err != nil {
		return nil, err
	}
	rt.tagRealm(f)
	m := &Module{Name: name, info: f.Mod, f: f, realm: rt.realmID, realmRef: rt.cur}
	m.requested = make([]*Module, len(f.Mod.Requests))
	f.Mod.Rec = m
	return m, nil
}

// SetHost sets what the host keeps with m's code (given its importer).
func (m *Module) SetHost(h any) {
	if m.f.File != nil {
		m.f.File.Host = h
	}
}

// SetStart says m's source starts at line and col of another's.
func (m *Module) SetStart(line, col int) {
	if m.f.File != nil {
		m.f.File.SetStart(line, col)
	}
}

// ActiveHost is what the host keeps with the code running.
func (rt *Runtime) ActiveHost() any {
	if n := len(rt.frames); n > 0 {
		if f := rt.frames[n-1].f; f != nil && f.File != nil {
			return f.File.Host
		}
	}
	return nil
}

// OnSettled has f told, as a job, once promise p is settled (its rejection
// is handled, then).
func (rt *Runtime) OnSettled(p value.Value, f func(v value.Value, rejected bool)) {
	o := object.Of(p)
	rt.performThen(o, promiseOf(p), value.Undefined, value.Undefined, nil, func(_ *Runtime, v value.Value, rejected bool) { f(v, rejected) })
}

// Realm is the id of the realm the module is of.
func (m *Module) Realm() int { return int(m.realm) }

// Requests are the specifiers m imports, in source order.
func (m *Module) Requests() []string { return m.info.Requests }

// SetRequested gives the module m imports as request i (a host that
// resolves a graph itself, ahead of linking).
func (m *Module) SetRequested(i int, r *Module) { m.requested[i] = r }

// LinkModule links m and the modules it imports.
func (rt *Runtime) LinkModule(m *Module) error {
	if th := rt.link(m); th != nil {
		return rt.errorOf(th)
	}
	return nil
}

// EvaluateModule evaluates m (linked): its promise, settled when it and
// the modules it imports have run (a rejection's reason is its error).
// The job queue is run.
func (rt *Runtime) EvaluateModule(m *Module) (value.Value, error) {
	p := rt.evaluate(m)
	if len(rt.frames) == 0 {
		if th := rt.runJobs(); th != nil {
			return p, rt.errorOf(th)
		}
	}
	return p, nil
}

// RunModule links and evaluates m, returning its evaluation's error (a
// rejected promise's reason) once the job queue has run.
func (rt *Runtime) RunModule(m *Module) error {
	if err := rt.LinkModule(m); err != nil {
		return err
	}
	p, err := rt.EvaluateModule(m)
	if err != nil {
		return err
	}
	if st, v := rt.PromiseState(p); st == "rejected" {
		return rt.errorOf(&Throw{Value: v})
	}
	return nil
}

// Namespace is m's module namespace object (m linked).
func (rt *Runtime) Namespace(m *Module) value.Value { return rt.namespace(m).Value() }

// ---- loading

func (rt *Runtime) requested(m *Module, i int) (*Module, *Throw) {
	if r := m.requested[i]; r != nil {
		return r, nil
	}
	if rt.modResolver == nil {
		return nil, rt.typeError("Cannot import '%s': no module loader", m.info.Requests[i])
	}
	r, err := rt.modResolver(m, m.info.Requests[i])
	if err != nil {
		return nil, rt.loadError(err)
	}
	m.requested[i] = r
	return r, nil
}

// loadError is a host's error loading a module as a throw: a syntax
// error's a SyntaxError, the rest TypeErrors.
func (rt *Runtime) loadError(err error) *Throw {
	var e *Error
	if errors.As(err, &e) {
		return &Throw{Value: e.Value}
	}
	if IsSyntaxError(err) || strings.HasPrefix(err.Error(), "SyntaxError") {
		return rt.compileError(err)
	}
	return rt.typeError("%s", err.Error())
}

// IsSyntaxError says whether err is of source that didn't parse.
func IsSyntaxError(err error) bool {
	var se *compiler.SyntaxError
	var pl parser.ErrorList
	var pe *parser.Error
	return errors.As(err, &se) || errors.As(err, &pl) || errors.As(err, &pe)
}

// ---- linking

func (rt *Runtime) link(m *Module) *Throw {
	var stack []*Module
	if _, th := rt.innerLink(m, &stack, 0); th != nil {
		for _, x := range stack {
			x.status = modNew
		}
		return th
	}
	return nil
}

func (rt *Runtime) innerLink(m *Module, stack *[]*Module, index int) (int, *Throw) {
	if m.status != modNew {
		return index, nil
	}
	m.status, m.dfsIndex, m.dfsAncestor = modLinking, index, index
	index++
	*stack = append(*stack, m)
	for i := range m.info.Requests {
		r, th := rt.requested(m, i)
		if th != nil {
			return index, th
		}
		if index, th = rt.innerLink(r, stack, index); th != nil {
			return index, th
		}
		if r.status == modLinking {
			m.dfsAncestor = min(m.dfsAncestor, r.dfsAncestor)
		}
	}
	if th := rt.initEnvironment(m); th != nil {
		return index, th
	}
	if m.dfsAncestor == m.dfsIndex {
		for {
			x := (*stack)[len(*stack)-1]
			*stack = (*stack)[:len(*stack)-1]
			x.status = modLinked
			if x == m {
				break
			}
		}
	}
	return index, nil
}

// initEnvironment is InitializeEnvironment: m's imports resolved, and its
// context made with its functions.
func (rt *Runtime) initEnvironment(m *Module) *Throw {
	defer rt.switchRealm(rt.switchRealm(m.realm))
	info := m.info
	for _, e := range info.IndirectExports {
		if r := rt.resolveExport(m, e.Name, nil); r.mod == nil || r.ambiguous {
			return rt.resolveError(m, e.Request, e.ImportName, r.ambiguous)
		}
	}
	ctx := newContext(nil, info.NSlots)
	for i := range ctx.vals {
		ctx.vals[i] = value.Hole
	}
	for _, s := range info.Vars {
		ctx.vals[s] = value.Undefined
	}
	if info.ThisSlot >= 0 {
		ctx.vals[info.ThisSlot] = value.Undefined
	}
	m.ctx = ctx
	m.cells = make([]importCell, len(info.Imports))
	for i, ie := range info.Imports {
		r := rt.resolveExport(m.requested[ie.Request], ie.Name, nil)
		if r.mod == nil || r.ambiguous {
			return rt.resolveError(m, ie.Request, ie.Name, r.ambiguous)
		}
		if r.ns {
			m.cells[i] = importCell{val: rt.namespace(r.mod).Value()}
		} else {
			m.cells[i] = importCell{mod: r.mod, slot: r.slot}
		}
	}
	for _, ni := range info.NSImports {
		ctx.vals[ni.Slot] = rt.namespace(m.requested[ni.Request]).Value()
	}
	for _, h := range info.Hoisted {
		ctx.vals[h.Slot] = rt.newClosure(m.f.Inner[h.Inner], ctx).Value()
	}
	m.body = rt.newClosure(m.f, ctx)
	return nil
}

func (rt *Runtime) resolveError(m *Module, req int, name string, ambiguous bool) *Throw {
	spec, _ := compiler.SplitRequest(m.info.Requests[req])
	if ambiguous {
		return rt.syntaxError("The requested module '%s' contains conflicting star exports for name '%s'", spec, name)
	}
	return rt.syntaxError("The requested module '%s' does not provide an export named '%s'", spec, name)
}

// resolved is ResolveExport's result: a binding (slot of mod's context),
// mod's namespace (ns), nothing (mod nil) or ambiguous.
type resolved struct {
	mod       *Module
	slot      int
	ns        bool
	ambiguous bool
}

type resolving struct {
	m    *Module
	name string
}

// resolveExport is m.ResolveExport(name, set). (m's requests are
// resolved: linking resolves a module's before it resolves its exports.)
func (rt *Runtime) resolveExport(m *Module, name string, set *[]resolving) resolved {
	if set == nil {
		set = &[]resolving{}
	}
	for _, r := range *set {
		if r.m == m && r.name == name {
			return resolved{} // (a circular import request)
		}
	}
	*set = append(*set, resolving{m, name})
	for _, e := range m.info.LocalExports {
		if e.Name == name {
			return resolved{mod: m, slot: e.Slot}
		}
	}
	for _, e := range m.info.IndirectExports {
		if e.Name == name {
			im := m.requested[e.Request]
			if im == nil {
				return resolved{}
			}
			if e.ImportName == "*" {
				return resolved{mod: im, ns: true}
			}
			return rt.resolveExport(im, e.ImportName, set)
		}
	}
	if name == "default" {
		return resolved{}
	}
	var star resolved
	for _, req := range m.info.StarExports {
		im := m.requested[req]
		if im == nil {
			continue
		}
		r := rt.resolveExport(im, name, set)
		switch {
		case r.ambiguous:
			return r
		case r.mod == nil:
		case star.mod == nil:
			star = r
		case star.mod != r.mod || star.ns != r.ns || star.slot != r.slot:
			return resolved{ambiguous: true}
		}
	}
	return star
}

// exportedNames is m.GetExportedNames(set).
func (rt *Runtime) exportedNames(m *Module, set *[]*Module) []string {
	if slices.Contains(*set, m) {
		return nil
	}
	*set = append(*set, m)
	var names []string
	for _, e := range m.info.LocalExports {
		names = append(names, e.Name)
	}
	for _, e := range m.info.IndirectExports {
		names = append(names, e.Name)
	}
	for _, req := range m.info.StarExports {
		im := m.requested[req]
		if im == nil {
			continue
		}
		for _, n := range rt.exportedNames(im, set) {
			if n != "default" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// ---- bindings

// getImport is OpGetImport: the imported binding in cell i.
func (rt *Runtime) getImport(mi *compiler.ModuleInfo, i int) (value.Value, int32, *Throw) {
	c := &mi.Rec.(*Module).cells[i]
	if c.mod == nil {
		return c.val, -1, nil
	}
	v := c.mod.ctx.vals[c.slot]
	if v.IsHole() {
		name := mi.Imports[i].Name
		return value.Hole, -1, rt.referenceError("Cannot access '%s' before initialization", name)
	}
	return v, -1, nil
}

// importMeta is OpImportMeta: the module's import.meta object.
func (rt *Runtime) importMeta(mi *compiler.ModuleInfo) value.Value {
	m := mi.Rec.(*Module)
	if m.meta == nil {
		m.meta = object.New(rt.Realm, nil)
		if rt.modMeta != nil {
			rt.modMeta(m, m.meta)
		}
	}
	return m.meta.Value()
}

// ---- namespaces

// namespace is GetModuleNamespace(m): a module namespace exotic object,
// made as a proxy (its target has the exports' names, non-configurable)
// whose traps read the bindings.
func (rt *Runtime) namespace(m *Module) *object.Object {
	if m.ns != nil {
		return m.ns
	}
	var names []string
	for _, n := range rt.exportedNames(m, &[]*Module{}) {
		if r := rt.resolveExport(m, n, nil); r.mod != nil && !r.ambiguous {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool { return atom.Compare(atom.New(names[i]), atom.New(names[j])) < 0 })
	target := object.New(rt.Realm, nil)
	exports := map[atom.Atom]bool{}
	for _, n := range names {
		k := rt.Atoms.InternString(n)
		exports[k] = true
		target.DefineOwnProperty(k, object.Property{Value: value.Undefined, Flags: object.Writable | object.Enumerable})
	}
	target.DefineOwnProperty(rt.sym.toStringTag.Atom(), object.Property{Value: atom.New("Module").Value()})
	target.PreventExtensions()
	get := func(key atom.Atom) (value.Value, *Throw) {
		r := rt.resolveExport(m, rt.Atoms.Name(key).String(), nil)
		if r.ns {
			return rt.namespace(r.mod).Value(), nil
		}
		v := r.mod.ctx.vals[r.slot]
		if v.IsHole() {
			return value.Undefined, rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(key))
		}
		return v, nil
	}
	h := object.New(rt.Realm, nil)
	trap := func(name string, n int, fn Native) {
		f := rt.NewNative(name, n, fn)
		h.DefineOwnProperty(rt.key(name), object.Property{Value: f.Value()})
	}
	keyOf := func(args []value.Value) (atom.Atom, bool, *Throw) {
		k, th := rt.ToPropertyKey(arg(args, 1))
		return k, th == nil && exports[k], th
	}
	trap("get", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		k, ok, th := keyOf(args)
		if th != nil || !ok {
			if th == nil && !rt.Atoms.IsSymbol(k) {
				return value.Undefined, nil
			}
			return rt.Get(target.Value(), k)
		}
		return get(k)
	})
	trap("getOwnPropertyDescriptor", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		k, ok, th := keyOf(args)
		if th != nil {
			return value.Undefined, th
		}
		if !ok {
			p, has := target.GetOwnProperty(k)
			if !has {
				return value.Undefined, nil
			}
			return rt.fromPropertyDescriptor(p).Value(), nil
		}
		v, th := get(k)
		if th != nil {
			return value.Undefined, th
		}
		return rt.fromPropertyDescriptor(object.Property{Value: v, Flags: object.Writable | object.Enumerable}).Value(), nil
	})
	trap("defineProperty", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		k, ok, th := keyOf(args)
		if th != nil {
			return value.Undefined, th
		}
		d, th := rt.toPropertyDescriptor(arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		if !ok {
			r, th := rt.defineOwn(target, k, d)
			return value.Bool(r), th
		}
		v, th := get(k)
		if th != nil {
			return value.Undefined, th
		}
		return value.Bool(namespaceDefineOK(d, v)), nil
	})
	trap("set", 4, func(*Runtime, value.Value, []value.Value) (value.Value, *Throw) {
		return value.Bool(false), nil
	})
	o, _ := rt.proxyCreate(target.Value(), h.Value())
	m.ns = o
	return o
}

// ---- evaluation

func (rt *Runtime) evaluate(m *Module) value.Value {
	if m.status == modEvaluatingAsync || m.status == modEvaluated {
		if m.cycleRoot != nil {
			m = m.cycleRoot
		}
	}
	if m.top != nil {
		return m.top.Value()
	}
	m.top, m.topP = rt.newPromise(rt.promiseProto)
	var stack []*Module
	if _, th := rt.innerEval(m, &stack, 0); th != nil {
		for _, x := range stack {
			x.status, x.evalErr = modEvaluated, th
		}
		rt.settle(m.topP, pRejected, th.Value)
		return m.top.Value()
	}
	if !m.asyncEval {
		rt.settle(m.topP, pFulfilled, value.Undefined)
	}
	return m.top.Value()
}

func (rt *Runtime) innerEval(m *Module, stack *[]*Module, index int) (int, *Throw) {
	switch m.status {
	case modEvaluatingAsync, modEvaluated:
		return index, m.evalErr
	case modEvaluating:
		return index, nil
	}
	m.status, m.dfsIndex, m.dfsAncestor, m.pendingDeps = modEvaluating, index, index, 0
	index++
	*stack = append(*stack, m)
	for _, r := range m.requested {
		var th *Throw
		if index, th = rt.innerEval(r, stack, index); th != nil {
			return index, th
		}
		if r.status == modEvaluating {
			m.dfsAncestor = min(m.dfsAncestor, r.dfsAncestor)
		} else {
			r = r.cycleRoot
			if r.evalErr != nil {
				return index, r.evalErr
			}
		}
		if r.asyncEval {
			m.pendingDeps++
			r.asyncParents = append(r.asyncParents, m)
		}
	}
	if m.pendingDeps > 0 || m.info.HasTLA {
		m.asyncEval = true
		rt.asyncOrder++
		m.asyncOrder = rt.asyncOrder
		if m.pendingDeps == 0 {
			rt.executeAsync(m)
		}
	} else if _, th := rt.callFn(m.body, value.Undefined, nil); th != nil {
		return index, th
	}
	if m.dfsAncestor == m.dfsIndex {
		for {
			x := (*stack)[len(*stack)-1]
			*stack = (*stack)[:len(*stack)-1]
			if x.asyncEval {
				x.status = modEvaluatingAsync
			} else {
				x.status = modEvaluated
			}
			x.cycleRoot = m
			if x == m {
				break
			}
		}
	}
	return index, nil
}

// executeAsync is ExecuteAsyncModule: m's body (an async function) run,
// its promise's settling going on with the modules waiting for it.
func (rt *Runtime) executeAsync(m *Module) {
	pv, th := rt.callFn(m.body, value.Undefined, nil)
	if th != nil {
		rt.asyncRejected(m, th.Value)
		return
	}
	po := object.Of(pv)
	p, _ := po.Host().(*promise)
	rt.performThen(po, p, value.Undefined, value.Undefined, nil, func(rt *Runtime, v value.Value, rejected bool) {
		if rejected {
			rt.asyncRejected(m, v)
		} else {
			rt.asyncFulfilled(m)
		}
	})
}

func (rt *Runtime) asyncFulfilled(m *Module) {
	if m.status == modEvaluated {
		return // (it failed already)
	}
	m.asyncEval, m.status = false, modEvaluated
	if m.top != nil {
		rt.settle(m.topP, pFulfilled, value.Undefined)
	}
	var list []*Module
	rt.gatherAncestors(m, &list)
	sort.SliceStable(list, func(i, j int) bool { return list[i].asyncOrder < list[j].asyncOrder })
	for _, x := range list {
		if x.status == modEvaluated {
			continue
		}
		if x.info.HasTLA {
			rt.executeAsync(x)
			continue
		}
		if _, th := rt.callFn(x.body, value.Undefined, nil); th != nil {
			rt.asyncRejected(x, th.Value)
			continue
		}
		x.asyncEval, x.status = false, modEvaluated
		if x.top != nil {
			rt.settle(x.topP, pFulfilled, value.Undefined)
		}
	}
}

func (rt *Runtime) gatherAncestors(m *Module, list *[]*Module) {
	for _, p := range m.asyncParents {
		if slices.Contains(*list, p) || p.cycleRoot.evalErr != nil {
			continue
		}
		p.pendingDeps--
		if p.pendingDeps == 0 {
			*list = append(*list, p)
			if !p.info.HasTLA {
				rt.gatherAncestors(p, list)
			}
		}
	}
}

func (rt *Runtime) asyncRejected(m *Module, err value.Value) {
	if m.status == modEvaluated {
		return
	}
	m.evalErr, m.status = &Throw{Value: err}, modEvaluated
	m.asyncEval = false
	if m.top != nil {
		rt.settle(m.topP, pRejected, err) // (before its parents')
	}
	for _, p := range m.asyncParents {
		rt.asyncRejected(p, err)
	}
}

// ---- import()

// importModule settles the promise o of import(spec) in from's
// code with the module's namespace, once loaded,
// linked and evaluated.
func (rt *Runtime) importModule(from *compiler.Func, spec string, o *object.Object, p *promise) {
	var ref *Module
	if from.Mod != nil {
		ref, _ = from.Mod.Rec.(*Module)
	}
	var host any
	if from.File != nil {
		host = from.File.Host
	}
	id := rt.realmID
	done := func(m *Module, err error) {
		if id != rt.realmID && rt.realmAt(id) != nil {
			defer rt.switchRealm(rt.switchRealm(id))
		}
		if err != nil {
			rt.settle(p, pRejected, rt.loadError(err).Value)
			return
		}
		if th := rt.link(m); th != nil {
			rt.settle(p, pRejected, th.Value)
			return
		}
		ev := object.Of(rt.evaluate(m))
		ep := ev.Host().(*promise)
		rt.performThen(ev, ep, value.Undefined, value.Undefined, nil, func(rt *Runtime, v value.Value, rejected bool) {
			if rejected {
				rt.settle(p, pRejected, v)
				return
			}
			rt.resolveWith(o, p, rt.namespace(m).Value())
		})
	}
	if rt.modImporter != nil {
		rt.modImporter(ref, host, spec, done)
		return
	}
	rt.enqueue(func() {
		if rt.modResolver == nil {
			done(nil, errors.New("Cannot import '"+spec+"': no module loader"))
			return
		}
		done(rt.modResolver(ref, spec))
	})
}

// namespaceDefineOK is a module namespace's [[DefineOwnProperty]] of an
// export whose value is v: only a descriptor that changes nothing.
func namespaceDefineOK(d descriptor, v value.Value) bool {
	switch {
	case d.has&hasConfigurable != 0 && d.Flags&object.Configurable != 0,
		d.has&hasEnumerable != 0 && d.Flags&object.Enumerable == 0,
		d.has&(hasGet|hasSet) != 0,
		d.has&hasWritable != 0 && d.Flags&object.Writable == 0:
		return false
	case d.has&hasValue != 0:
		return atom.SameValue(d.Value, v)
	}
	return true
}

// PromiseState is v's state as a promise ("pending", "fulfilled",
// "rejected"; "" if it isn't one) and its result.
func (rt *Runtime) PromiseState(v value.Value) (string, value.Value) {
	o := object.Of(v)
	if o == nil {
		return "", value.Undefined
	}
	p, ok := o.Host().(*promise)
	if !ok {
		return "", value.Undefined
	}
	return [...]string{pPending: "pending", pFulfilled: "fulfilled", pRejected: "rejected"}[p.state], p.result
}

// Awaits says whether the module's own code has a top-level await.
func (m *Module) Awaits() bool { return m.info != nil && m.info.HasTLA }

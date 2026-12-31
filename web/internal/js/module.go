package js

import (
	"errors"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Module is a module (a Source Text Module Record). Its Name and
// HostData are the host's.
type Module = interp.Module

// ModuleResolver loads the module specifier names, imported by referrer
// (nil: by a script), synchronously.
type ModuleResolver = interp.ModuleResolver

// DynamicImporter is import()'s loader: it calls done later, on the
// runtime's goroutine, with the module.
type DynamicImporter = interp.DynamicImporter

// CompileModule compiles a module (a syntax error is an *Exception).
func (r *Runtime) CompileModule(name, src string) (*Module, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Module, error) { return r.CompileModule(name, src) })
	}
	m, err := r.rt.CompileModule(name, src)
	if err != nil {
		return nil, r.compileError(err)
	}
	return m, nil
}

// ParsedModule is a module's source, parsed (on any goroutine) and not
// yet compiled.
type ParsedModule struct {
	name string
	prg  *ast.Program
}

// ParseModule parses a module, on any goroutine: it needs no runtime.
// A syntax error is an error (not an *Exception: there's no runtime to
// make the SyntaxError in).
func ParseModule(name, src string) (*ParsedModule, error) {
	prg, err := compiler.ParseModule(name, src)
	if err != nil {
		return nil, err
	}
	return &ParsedModule{name, prg}, nil
}

// SplitRequest is a module request's specifier and the type its import
// asks for ("" for a script's): what Requests has, and what resolvers and
// importers are given.
func SplitRequest(req string) (spec, typ string) { return compiler.SplitRequest(req) }

// IsSyntaxError says whether err is of a module that didn't parse.
func IsSyntaxError(err error) bool { return interp.IsSyntaxError(err) }

// Requests are the modules' requests the module makes, in source order,
// each once.
func (p *ParsedModule) Requests() []string { return compiler.ModuleRequests(p.prg) }

// CompileParsed compiles a parsed module in r (a syntax error the parser
// let through is an *Exception).
func (r *Runtime) CompileParsed(p *ParsedModule) (*Module, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Module, error) { return r.CompileParsed(p) })
	}
	m, err := r.rt.CompileParsedModule(p.name, p.prg)
	if err != nil {
		return nil, r.compileError(err)
	}
	return m, nil
}

// SetModuleResolver sets how imports load (static ones, and import()'s
// when there's no DynamicImporter).
func (r *Runtime) SetModuleResolver(f ModuleResolver) {
	r.hooks().resolve = f
	r.rt.SetModuleResolver(func(ref *Module, spec string) (*Module, error) {
		if h := r.sh.pick(r.moduleRealm(ref), func(h *realmHooks) bool { return h.resolve != nil }); h != nil {
			return h.resolve(ref, spec)
		}
		return nil, fmt.Errorf("Cannot find module '%s'", spec)
	})
}

// moduleRealm is the realm of ref's code (the current realm's, for a
// script's).
func (r *Runtime) moduleRealm(ref *Module) int {
	if ref != nil {
		return ref.Realm()
	}
	return r.rt.RealmID()
}

// SetDynamicImporter sets how import() loads.
func (r *Runtime) SetDynamicImporter(f DynamicImporter) {
	r.hooks().importer = f
	r.rt.SetDynamicImporter(func(ref *Module, host any, spec string, done func(*Module, error)) {
		if h := r.sh.pick(r.moduleRealm(ref), func(h *realmHooks) bool { return h.importer != nil }); h != nil {
			h.importer(ref, host, spec, done)
			return
		}
		done(nil, fmt.Errorf("Cannot find module '%s'", spec))
	})
}

// SetImportMeta sets how import.meta's object is filled, for a module.
func (r *Runtime) SetImportMeta(f func(m *Module, meta *Object)) {
	r.hooks().meta = f
	r.rt.SetImportMeta(func(m *Module, meta *object.Object) {
		if h := r.sh.pick(m.Realm(), func(h *realmHooks) bool { return h.meta != nil }); h != nil {
			h.meta(m, (*Object)(meta))
		}
	})
}

// LinkModule links a module and what it imports (loading them through
// the resolver).
func (r *Runtime) LinkModule(m *Module) error {
	if r.foreign() {
		return inRealm(r, func() error { return r.LinkModule(m) })
	}
	if err := r.rt.LinkModule(m); err != nil {
		return r.exception(err)
	}
	return nil
}

// EvaluateModule evaluates a linked module: its promise, which settles
// when it (and its imports' top-level awaits) finish.
func (r *Runtime) EvaluateModule(m *Module) (*Object, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Object, error) { return r.EvaluateModule(m) })
	}
	p, err := r.rt.EvaluateModule(m)
	if err != nil {
		return nil, r.exception(err)
	}
	return (*Object)(object.Of(p)), nil
}

// RunModule links and evaluates a module and runs the jobs; its error is
// the module's (if it's settled by then).
func (r *Runtime) RunModule(m *Module) error {
	if r.foreign() {
		return inRealm(r, func() error { return r.RunModule(m) })
	}
	if err := r.rt.RunModule(m); err != nil {
		return r.exception(err)
	}
	return nil
}

// OnSettled has f told, as a job, once p is settled: how, it's handled.
func (r *Runtime) OnSettled(p *Object, f func(v Value, rejected bool)) {
	r.rt.OnSettled(p.raw().Value(), func(v value.Value, rejected bool) { f(Value(v), rejected) })
}

// ActiveHost is what the host keeps with the code running (SetHost's).
func (r *Runtime) ActiveHost() any { return r.rt.ActiveHost() }

// SetHost sets what the host keeps with p's code, given to import() in it
// and in what it makes (eval, Function).
func (p *Program) SetHost(h any) {
	if p.f.File != nil {
		p.f.File.Host = h
	}
}

// ModuleError is err, why a module couldn't be made, as an exception: a
// SyntaxError if it's its source's (which starts at line and col of
// another, if line isn't 0), else a TypeError.
func (r *Runtime) ModuleError(err error, line, col int) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.ModuleError(err, line, col) })
	}
	var ex *Exception
	switch {
	case errors.As(err, &ex):
		return ex
	case IsSyntaxError(err):
		_, err = r.placed(nil, err, line, col)
		errors.As(err, &ex)
		return ex
	}
	return r.Error("TypeError", "%s", err.Error())
}

// Namespace is a module's namespace object.
func (r *Runtime) Namespace(m *Module) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.Namespace(m) })
	}
	return (*Object)(object.Of(r.rt.Namespace(m)))
}

var _ = value.Undefined

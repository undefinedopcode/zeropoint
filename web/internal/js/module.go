package js

import (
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

// Requests are the specifiers the module imports from, in source order,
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
func (r *Runtime) SetModuleResolver(f ModuleResolver) { r.rt.SetModuleResolver(f) }

// SetDynamicImporter sets how import() loads.
func (r *Runtime) SetDynamicImporter(f DynamicImporter) { r.rt.SetDynamicImporter(f) }

// SetImportMeta sets how import.meta's object is filled, for a module.
func (r *Runtime) SetImportMeta(f func(m *Module, meta *Object)) {
	r.rt.SetImportMeta(func(m *Module, meta *object.Object) { f(m, (*Object)(meta)) })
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

// Namespace is a module's namespace object.
func (r *Runtime) Namespace(m *Module) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.Namespace(m) })
	}
	return (*Object)(object.Of(r.rt.Namespace(m)))
}

var _ = value.Undefined

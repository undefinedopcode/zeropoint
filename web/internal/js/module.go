package js

import (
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
	m, err := r.rt.CompileModule(name, src)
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
	if err := r.rt.LinkModule(m); err != nil {
		return r.exception(err)
	}
	return nil
}

// EvaluateModule evaluates a linked module: its promise, which settles
// when it (and its imports' top-level awaits) finish.
func (r *Runtime) EvaluateModule(m *Module) (*Object, error) {
	p, err := r.rt.EvaluateModule(m)
	if err != nil {
		return nil, r.exception(err)
	}
	return (*Object)(object.Of(p)), nil
}

// RunModule links and evaluates a module and runs the jobs; its error is
// the module's (if it's settled by then).
func (r *Runtime) RunModule(m *Module) error {
	if err := r.rt.RunModule(m); err != nil {
		return r.exception(err)
	}
	return nil
}

// Namespace is a module's namespace object.
func (r *Runtime) Namespace(m *Module) *Object {
	return (*Object)(object.Of(r.rt.Namespace(m)))
}

var _ = value.Undefined

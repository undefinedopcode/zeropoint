package compiler

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/ast"
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/file"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/token"
	"github.com/undefinedopcode/zeropoint/web/internal/js/unistring"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ModuleInfo is a module's static part (its Source Text Module Record's
// fields): what it imports and exports, and its environment's layout.
// Its top-level bindings live in its context (NSlots slots), made when
// it's linked, which its body's closure runs in.
type ModuleInfo struct {
	Requests        []string         // the modules it imports from (as Request makes them), in source order
	Imports         []ImportEntry    // its imported bindings, by cell (OpGetImport's B)
	NSImports       []NSImport       // its namespace imports (import * as)
	LocalExports    []LocalExport    // its exports of its own bindings
	IndirectExports []IndirectExport // its re-exports (export {x} from, and exports of imports)
	StarExports     []int            // export * from: requests
	Hoisted         []Hoisted        // its function declarations, made when it's linked
	Vars            []int            // its vars' slots (undefined when it's linked)
	NSlots          int
	ThisSlot        int32 // its this's slot, kept for arrows (-1: none)
	HasTLA          bool  // its body awaits (it's an async function)
	Rec             any   // the runtime's module record
}

type (
	// ImportEntry is an imported binding: Name of the module Request
	// ("default", or a name).
	ImportEntry struct {
		Request int
		Name    string
	}
	// NSImport is a namespace import: a const in Slot.
	NSImport struct {
		Request int
		Slot    int
	}
	// LocalExport exports the binding in Slot as Name.
	LocalExport struct {
		Name string
		Slot int
	}
	// IndirectExport exports ImportName of the module Request as Name
	// (ImportName "*": its namespace).
	IndirectExport struct {
		Name       string
		Request    int
		ImportName string
	}
	// Hoisted is a function declaration: Inner made into Slot.
	Hoisted struct {
		Inner int
		Slot  int
	}
)

// defaultName is the binding of export default's value.
const defaultName = "*default*"

// CompileModule compiles src as a module. The compiled function is its
// body; its Mod says what it imports and exports.
func CompileModule(tab *atom.Table, g Globals, name, src string) (f *Func, err error) {
	prg, err := ParseModule(name, src)
	if err != nil {
		return nil, err
	}
	return CompileModuleProgram(tab, g, name, prg)
}

// ParseModule parses src as a module (on any goroutine: it needs no
// runtime).
func ParseModule(name, src string) (*ast.Program, error) {
	return parser.ParseFile(nil, name, src, 0, parser.WithDisableSourceMaps, parser.IsModule)
}

// Request is a module request: a specifier, and the type its import asks
// for (with {type: "json"}), if it does. SplitRequest takes it apart.
func Request(spec, typ string) string {
	if typ == "" {
		return spec
	}
	return spec + "\x00" + typ
}

// NoType is the type of with {type: ""}: one, though of no name.
const NoType = "\x01"

func SplitRequest(req string) (spec, typ string) {
	if i := strings.LastIndexByte(req, 0); i >= 0 {
		return req[:i], req[i+1:]
	}
	return req, ""
}

// ModuleRequests are the requests of a parsed module, in source order,
// each once.
func ModuleRequests(prg *ast.Program) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s unistring.String, typ string) {
		if x := Request(s.String(), typ); !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	for _, st := range prg.Body {
		switch st := st.(type) {
		case *ast.ImportDeclaration:
			if st.FromClause != nil {
				add(st.FromClause.ModuleSpecifier, st.FromClause.Type)
			} else {
				add(st.ModuleSpecifier, st.Type)
			}
		case *ast.ExportDeclaration:
			if st.FromClause != nil && (st.ExportFromClause != nil || st.NamedExports != nil) {
				add(st.FromClause.ModuleSpecifier, st.FromClause.Type)
			}
		}
	}
	return out
}

// CompileModuleProgram compiles a parsed module (ParseModule's).
func CompileModuleProgram(tab *atom.Table, g Globals, name string, prg *ast.Program) (f *Func, err error) {
	src := prg.File.Source()
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *SyntaxError:
				err = e
			case *Unsupported:
				err = e
			default:
				panic(r)
			}
			f = nil
		}
	}()
	info := &ModuleInfo{ThisSlot: -1, HasTLA: prg.HasTLA}
	reqs := map[string]int{}
	req := func(spec unistring.String, typ string) int {
		s := Request(spec.String(), typ)
		if i, ok := reqs[s]; ok {
			return i
		}
		reqs[s] = len(info.Requests)
		info.Requests = append(info.Requests, s)
		return reqs[s]
	}
	type imp struct {
		name, local string
		request     int
		ns          bool
		at          file.Idx
	}
	type exp struct {
		name, local string
		at          file.Idx
	}
	var imps []imp
	var exps []exp
	seen := map[string]bool{}
	exported := func(n string, at file.Idx) {
		if seen[n] {
			syntaxError(at, "Duplicate export of '%s'", n)
		}
		seen[n] = true
	}
	var anonDefault *ast.FunctionLiteral
	defaultLet := func(e ast.Expression, at file.Idx) ast.Statement {
		return &ast.LexicalDeclaration{Idx: at, Token: token.LET, List: []*ast.Binding{{
			Target: &ast.Identifier{Name: defaultName, Idx: at}, Initializer: e}}}
	}
	var body []ast.Statement
	for _, st := range prg.Body {
		switch st := st.(type) {
		case *ast.ImportDeclaration:
			spec, typ := st.ModuleSpecifier, st.Type
			if st.FromClause != nil {
				spec, typ = st.FromClause.ModuleSpecifier, st.FromClause.Type
			}
			r := req(spec, typ)
			cl := st.ImportClause
			if cl == nil {
				continue
			}
			if d := cl.ImportedDefaultBinding; d != nil {
				imps = append(imps, imp{"default", d.Name.String(), r, false, d.Idx})
			}
			if ns := cl.NameSpaceImport; ns != nil {
				imps = append(imps, imp{"*", ns.ImportedBinding.String(), r, true, st.Idx})
			}
			if ni := cl.NamedImports; ni != nil {
				for _, s := range ni.ImportsList {
					local := s.Alias
					if local == "" {
						local = s.IdentifierName
					}
					imps = append(imps, imp{s.IdentifierName.String(), local.String(), r, false, st.Idx})
				}
			}
		case *ast.ExportDeclaration:
			switch {
			case st.ExportFromClause != nil:
				r := req(st.FromClause.ModuleSpecifier, st.FromClause.Type)
				efc := st.ExportFromClause
				switch {
				case efc.IsWildcard && efc.Alias == "":
					info.StarExports = append(info.StarExports, r)
				case efc.IsWildcard:
					exported(efc.Alias.String(), st.Idx)
					info.IndirectExports = append(info.IndirectExports, IndirectExport{efc.Alias.String(), r, "*"})
				case efc.NamedExports != nil:
					for _, s := range efc.NamedExports.ExportsList {
						n := s.Alias
						if n == "" {
							n = s.IdentifierName
						}
						exported(n.String(), st.Idx)
						info.IndirectExports = append(info.IndirectExports, IndirectExport{n.String(), r, s.IdentifierName.String()})
					}
				}
			case st.NamedExports != nil && st.FromClause != nil:
				r := req(st.FromClause.ModuleSpecifier, st.FromClause.Type)
				for _, s := range st.NamedExports.ExportsList {
					n := s.Alias
					if n == "" {
						n = s.IdentifierName
					}
					exported(n.String(), st.Idx)
					info.IndirectExports = append(info.IndirectExports, IndirectExport{n.String(), r, s.IdentifierName.String()})
				}
			case st.NamedExports != nil:
				for _, s := range st.NamedExports.ExportsList {
					n := s.Alias
					if n == "" {
						n = s.IdentifierName
					}
					exps = append(exps, exp{n.String(), s.IdentifierName.String(), st.Idx})
				}
			case st.Variable != nil:
				body = append(body, st.Variable)
				for _, b := range st.Variable.List {
					for _, id := range boundNames(b.Target) {
						exps = append(exps, exp{id.Name.String(), id.Name.String(), id.Idx})
					}
				}
			case st.LexicalDeclaration != nil:
				body = append(body, st.LexicalDeclaration)
				for _, b := range st.LexicalDeclaration.List {
					for _, id := range boundNames(b.Target) {
						exps = append(exps, exp{id.Name.String(), id.Name.String(), id.Idx})
					}
				}
			case st.ClassDeclaration != nil:
				cls := st.ClassDeclaration.Class
				if cls.Name == nil {
					body = append(body, defaultLet(cls, st.Idx))
					exps = append(exps, exp{"default", defaultName, st.Idx})
					continue
				}
				body = append(body, st.ClassDeclaration)
				n := cls.Name.Name.String()
				if st.IsDefault {
					exps = append(exps, exp{"default", n, st.Idx})
				} else {
					exps = append(exps, exp{n, n, st.Idx})
				}
			case st.HoistableDeclaration != nil:
				fd := st.HoistableDeclaration.FunctionDeclaration
				if fd.Function.Name == nil {
					fd.Function.Name = &ast.Identifier{Name: defaultName, Idx: st.Idx}
					anonDefault = fd.Function
				}
				body = append(body, fd)
				n := fd.Function.Name.Name.String()
				if st.IsDefault {
					exps = append(exps, exp{"default", n, st.Idx})
				} else {
					exps = append(exps, exp{n, n, st.Idx})
				}
			case st.AssignExpression != nil:
				body = append(body, defaultLet(st.AssignExpression, st.Idx))
				exps = append(exps, exp{"default", defaultName, st.Idx})
			}
		default:
			body = append(body, st)
		}
	}
	prg.Body = body

	a := newAnalyzer()
	a.file = prg.File
	fi := a.newFunc(prg, nil)
	fi.module, fi.strict, fi.async = true, true, prg.HasTLA
	s := fi.scope
	// Early errors: its lexical names (imports, functions, let, const,
	// class) are unique and aren't its vars' (VarDeclaredNames, found
	// as hoisting finds them).
	va := newAnalyzer()
	vs := va.newFunc(prg, nil)
	vs.module, vs.strict = true, true
	var nonFn []ast.Statement
	for _, st := range body {
		if _, ok := st.(*ast.FunctionDeclaration); !ok {
			nonFn = append(nonFn, st)
		}
	}
	va.hoistList(vs.scope, nonFn)
	lex := map[string]bool{}
	declared := func(name string, at file.Idx) {
		if b := vs.scope.vars[name]; lex[name] || b != nil && b.kind == vkVar {
			syntaxError(at, "Identifier '%s' has already been declared", name)
		}
		lex[name] = true
	}
	for _, im := range imps {
		if im.local == "eval" || im.local == "arguments" {
			syntaxError(im.at, "Unexpected eval or arguments in strict mode")
		}
		declared(im.local, im.at)
	}
	for _, st := range body {
		switch st := st.(type) {
		case *ast.LexicalDeclaration:
			for _, b := range st.List {
				for _, id := range boundNames(b.Target) {
					declared(id.Name.String(), id.Idx)
				}
			}
		case *ast.FunctionDeclaration:
			declared(st.Function.Name.Name.String(), st.Function.Idx0())
		case *ast.ClassDeclaration:
			declared(st.Class.Name.Name.String(), st.Class.Class)
		}
	}
	for _, im := range imps {
		b := s.declare(im.local, vkImport, 0)
		if im.ns {
			b.kind = vkConst
			b.imp = -1 - im.request // (till its slot's known)
			continue
		}
		b.imp = len(info.Imports)
		info.Imports = append(info.Imports, ImportEntry{im.request, im.name})
	}
	a.hoistList(s, body)
	a.lexical(s, body)
	a.stmts(s, body)
	for _, b := range s.order {
		if b.kind != vkImport {
			b.captured = true
		}
	}
	s.hasCtx = true

	c := newFC(a, fi, tab, g, &src)
	f = c.f
	f.SourceEnd = len(src)
	info.NSlots, info.ThisSlot = f.NCap, f.CapThis
	f.NCap, f.CapThis = 0, -1
	for _, b := range s.order {
		switch {
		case b.kind == vkVar:
			info.Vars = append(info.Vars, b.slot)
		case b.kind == vkConst && b.imp < 0:
			b.tdz = false
			info.NSImports = append(info.NSImports, NSImport{-1 - b.imp, b.slot})
		}
	}
	for _, st := range body {
		if fd, ok := st.(*ast.FunctionDeclaration); ok {
			i := c.inner(fd.Function, "")
			if fd.Function == anonDefault {
				f.Inner[i].Name = atom.New("default")
			}
			info.Hoisted = append(info.Hoisted, Hoisted{int(i), s.vars[fd.Function.Name.Name.String()].slot})
		}
	}
	for _, e := range exps {
		exported(e.name, e.at)
		b := s.vars[e.local]
		if b == nil {
			syntaxError(e.at, "Export '%s' is not defined in module", e.local)
		}
		if b.kind == vkImport {
			im := info.Imports[b.imp]
			info.IndirectExports = append(info.IndirectExports, IndirectExport{e.name, im.Request, im.Name})
			continue
		}
		info.LocalExports = append(info.LocalExports, LocalExport{e.name, b.slot})
	}

	if fi.async {
		c.emitOp(OpAsyncInit, c.genReg)
		c.emitOp(OpRet, c.genReg)
	}
	c.body(body)
	c.ret(c.konst(value.Undefined))
	c.finish()
	setMod(f, info)
	return f, nil
}

// setMod gives f and the functions in it their module's info.
func setMod(f *Func, m *ModuleInfo) {
	f.Mod = m
	for _, s := range f.EvalSites {
		s.mod = m
	}
	for _, g := range f.Inner {
		setMod(g, m)
	}
}

// SetModule gives direct eval code f compiled for site the module of
// site's code, if it's a module's.
func SetModule(f *Func, site *EvalSite) {
	if site != nil && site.mod != nil {
		setMod(f, site.mod)
	}
}

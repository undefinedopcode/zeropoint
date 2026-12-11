package sobek

import (
	"reflect"
	"strings"
)

// A function's arguments object that's only read (zeropoint):
// arguments.length and arguments[i], i a variable or constant, and not
// passed anywhere, stored or captured, isn't made. Those reads are of
// the call's arguments (a mapped one's parameter, in the stash, as its
// property would be; or the ones past them), and anything else
// (arguments["callee"], an index past the end) makes it there and
// then: as nothing could have changed it, it's what it'd have been.
//
// Only in a function whose stash is its own throughout (no block's,
// with's or catch's): vm.stash is where its arguments are. And only for
// a mapped one, or an unmapped one without parameters (an unmapped
// one's are a copy: assigning a parameter doesn't change it).

// argsNone is createArgs* (create), not making it: the variable's
// undefined.
type argsNone struct{ create instruction }

func (argsNone) exec(vm *vm) {
	vm.push(_undefined)
	vm.pc++
}

// argsLen is arguments.length: the load, and getProp(length).
type argsLen struct{}

func (argsLen) exec(vm *vm) {
	vm.push(intToValue(int64(vm.args)))
	vm.pc += 2
}

// argsElem is arguments[idx]: the load, idx (a load), and _getElem.
type argsElem struct {
	idx    instruction
	formal int
	create instruction // to make it, for anything else
	stack  bool        // its function's stashless: they're on the stack (argsStack)
}

// argAt is the call's argument i (< vm.args), as arguments[i]'d be.
func argAt(vm *vm, formal, i int, stack bool) Value {
	if stack {
		return vm.stack[vm.sb+1+i]
	}
	c := min(formal, vm.args)
	if i < c {
		return nilSafe(vm.stash.values[i])
	}
	return nilSafe(vm.stash.extraArgs[i-c])
}

func (a *argsElem) exec(vm *vm) {
	pc := vm.pc
	a.idx.exec(vm)
	if vm.pc != pc+1 {
		return // (it threw, and a catch here took it)
	}
	iv := vm.stack[vm.sp-1]
	if n, ok := iv.(valueInt); ok && n >= 0 && int64(n) < int64(vm.args) {
		vm.stack[vm.sp-1] = argAt(vm, a.formal, int(n), a.stack)
		vm.pc = pc + 3
		return
	}
	// Made now, and read as _getElem would.
	vm.sp--
	a.create.exec(vm)
	obj := vm.stack[vm.sp-1].(*Object)
	vm.stack[vm.sp-1] = iv
	vm.pc = pc + 2
	vm.stack[vm.sp-1] = nilSafe(obj.get(toPropertyKey(iv), obj))
	vm.pc++
}

// argsRead is arguments' leaf for a numExpr (an argsLen or argsElem),
// or nil.
func argsRead(vm *vm, ins instruction) Value {
	switch a := ins.(type) {
	case argsLen:
		return intToValue(int64(vm.args))
	case *argsElem:
		l := numLeaf{load: a.idx}
		if n, ok := l.read(vm).(valueInt); ok && n >= 0 && int64(n) < int64(vm.args) {
			return argAt(vm, a.formal, int(n), a.stack)
		}
	}
	return nil
}

// stackSlot is the variable a stack instruction loads, or stores (or
// inits), and which.
func stackSlot(ins instruction) (n int, load, ok bool) {
	switch s := ins.(type) {
	case loadStack:
		return int(s), true, true
	case loadStack1:
		return int(s), true, true
	case loadStackLex:
		return int(s), true, true
	case loadStack1Lex:
		return int(s), true, true
	case storeStack:
		return int(s), false, true
	case storeStackP:
		return int(s), false, true
	case storeStack1:
		return int(s), false, true
	case storeStack1P:
		return int(s), false, true
	case storeStackLex:
		return int(s), false, true
	case storeStackLexP:
		return int(s), false, true
	case storeStack1Lex:
		return int(s), false, true
	case storeStack1LexP:
		return int(s), false, true
	case initStack:
		return int(s), false, true
	case initStackP:
		return int(s), false, true
	case initStack1:
		return int(s), false, true
	case initStack1P:
		return int(s), false, true
	}
	return 0, false, false
}

// fuseArgs puts argsNone, argsLen and argsElem in code, if its arguments
// are only read so.
func fuseArgs(code []instruction) {
	if len(code) == 0 {
		return
	}
	if e, ok := code[0].(*enterFunc); !ok || e.names != nil {
		return
	}
	k, formal := -1, 0
	for i, ins := range code {
		switch c := ins.(type) {
		case createArgsMapped:
			if k >= 0 {
				return
			}
			k, formal = i, int(c)
		case createArgsUnmapped:
			if k >= 0 || c != 0 {
				return
			}
			k = i
		case *enterBlock:
			if c.stashSize > 0 {
				return
			}
		case *leaveBlock:
			if c.popStash {
				return
			}
		case copyStash, *enterCatchBlock, *enterFunc1, *enterFuncBody, _enterWith, _leaveWith:
			return
		}
	}
	if k < 0 || k+1 >= len(code) {
		return
	}
	slot, load, ok := stackSlot(code[k+1])
	if !ok || load || slot <= 0 {
		return
	}
	type use struct {
		at   int
		elem bool
	}
	var uses []use
	for i, ins := range code {
		if i == k+1 {
			continue
		}
		n, load, ok := stackSlot(ins)
		if !ok || n != slot {
			continue
		}
		if !load || i+1 >= len(code) {
			return
		}
		if g, ok := code[i+1].(*getProp); ok && g.name == "length" {
			uses = append(uses, use{at: i})
			continue
		}
		if i+2 < len(code) && numLoad(code[i+1]) && code[i+2] == getElem {
			uses = append(uses, use{at: i, elem: true})
			continue
		}
		return
	}
	create := code[k]
	stack := formal == 0 && stashless(code)
	if stack {
		create = argsStack{create}
	}
	code[k] = argsNone{create: create}
	for _, u := range uses {
		if u.elem {
			code[u.at] = &argsElem{idx: code[u.at+1], formal: formal, create: create, stack: stack}
		} else {
			code[u.at] = argsLen{}
		}
	}
}

// stashless makes code's function (its arguments object unmade, and no
// parameters) stashless, if its stash is only for its arguments: none
// of its own variables in it, nothing that reads one by its level (an
// outer one's level would be one less), or makes a closure (whose
// outer stash it'd be) or a scope, or does anything but run ordinarily.
// Its arguments then stay on the stack, where enterFuncStashless leaves
// them, and its variables are after them (loadStack, not loadStack1).
func stashless(code []instruction) bool {
	e := code[0].(*enterFunc)
	if e.stashSize != 0 || e.numArgs != 0 || len(e.names) != 0 || e.extensible || !e.argsToStash || e.funcType != funcRegular {
		return false
	}
	for _, ins := range code[1:] {
		name := reflect.TypeOf(ins).String()
		for _, bad := range stashBound {
			if strings.Contains(name, bad) {
				return false
			}
		}
	}
	code[0] = &enterFuncStashless{stackSize: e.stackSize}
	for i, ins := range code {
		switch s := ins.(type) {
		case loadStack1:
			code[i] = loadStack(s)
		case loadStack1Lex:
			code[i] = loadStackLex(s)
		case storeStack1:
			code[i] = storeStack(s)
		case storeStack1P:
			code[i] = storeStackP(s)
		case storeStack1Lex:
			code[i] = storeStackLex(s)
		case storeStack1LexP:
			code[i] = storeStackLexP(s)
		case initStack1:
			code[i] = initStack(s)
		case initStack1P:
			code[i] = initStackP(s)
		}
	}
	return true
}

// stashBound are (parts of) the names of instructions that need their
// function's stash, or its level: stashless won't do without it.
var stashBound = []string{
	"Stash", "Mixed", "Func", "Method", "Class", "Block", "With", "Eval",
	"Super", "Private", "private", "yield", "Yield", "await", "Await",
	"Async", "Generator", "ThisDynamic", "StaticField", "bindVars",
	"ArgsRest", "Module",
}

// argsStack is a stashless function's create (createArgsMapped(0) or
// createArgsUnmapped(0)): run with a stash of the stack's arguments,
// for them to be where it reads them.
type argsStack struct{ create instruction }

func (a argsStack) exec(vm *vm) {
	saved := vm.stash
	st := &stash{outer: saved}
	st.extraArgs = append([]Value(nil), vm.stack[vm.sb+1:vm.sb+1+vm.args]...)
	vm.stash = st
	a.create.exec(vm)
	vm.stash = saved
}

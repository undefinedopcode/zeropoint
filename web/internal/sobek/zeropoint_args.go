package sobek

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
}

// argAt is the call's argument i (< vm.args), as arguments[i]'d be.
func argAt(vm *vm, formal, i int) Value {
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
		vm.stack[vm.sp-1] = argAt(vm, a.formal, int(n))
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
			return argAt(vm, a.formal, int(n))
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
	code[k] = argsNone{create: create}
	for _, u := range uses {
		if u.elem {
			code[u.at] = &argsElem{idx: code[u.at+1], formal: formal, create: create}
		} else {
			code[u.at] = argsLen{}
		}
	}
}

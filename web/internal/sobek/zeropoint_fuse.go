package sobek

// Fused instructions (zeropoint): a few sequences the compiler makes in
// every loop are done by their first instruction, in one step of the
// interpreter rather than two or three, for numbers:
//
//   - loadVal(c); op            x << 13, i & 255, h >>> 0, x * 2…
//   - loadStack(v); _inc; storeStackP(v)     i++ (or i--) as a statement
//   - _op_lt (<=, >, >=); jneP  a loop's or an if's comparison
//
// The instructions fused stay where they were, after the first: a jump
// to one of them (none's made, but it'd be right) does them as before.
// For anything else (strings, objects, BigInts) the fused instruction
// does the originals, one after the other, so what's thrown and where
// is as it was.

// fuse fuses p's code's sequences in place.
func (p *Program) fuse() {
	code := p.code
	for _, ins := range code {
		switch f := ins.(type) {
		case *newFunc:
			f.nameV = stringValueFromRaw(f.name)
		case *newArrowFunc:
			f.nameV = stringValueFromRaw(f.name)
		}
	}
	fuseArgs(code)     // (first: what the others see as a variable's load)
	fuseNumExprs(code) // (first: whole expressions, zeropoint_numexpr.go)
	for i := 0; i+1 < len(code); i++ {
		switch a := code[i].(type) {
		case loadVal:
			if op := binOpOf(code[i+1]); op != 0 && isNumber(a.v) {
				code[i] = binConst{op: op, c: a.v, next: code[i+1]}
			}
		case loadStack:
			if a > 0 && i+2 < len(code) && code[i+2] == storeStackP(a) {
				switch code[i+1].(type) {
				case _inc:
					code[i] = incStack{v: int(a), d: 1}
				case _dec:
					code[i] = incStack{v: int(a), d: -1}
				}
			}
		case loadStackLex:
			if a > 0 && i+2 < len(code) && code[i+2] == storeStackLexP(a) {
				switch code[i+1].(type) {
				case _inc:
					code[i] = incStack{v: int(a), d: 1, lex: true}
				case _dec:
					code[i] = incStack{v: int(a), d: -1, lex: true}
				}
			}
		case _op_lt, _op_lte, _op_gt, _op_gte:
			if j, ok := code[i+1].(jneP); ok {
				code[i] = cmpJump{op: cmpOpOf(a), cmp: a, off: int(j)}
			}
		}
	}
	fuseNumLoops(code) // (last: of the numExprs and incStacks)
}

func isNumber(v Value) bool {
	switch v.(type) {
	case valueInt, valueFloat:
		return true
	}
	return false
}

const (
	opAdd = iota + 1
	opSub
	opMul
	opDiv
	opSal
	opSar
	opShr
	opAnd
	opOr
	opXor
)

func binOpOf(ins instruction) int {
	switch ins.(type) {
	case _add:
		return opAdd
	case _sub:
		return opSub
	case _mul:
		return opMul
	case _div:
		return opDiv
	case _sal:
		return opSal
	case _sar:
		return opSar
	case _shr:
		return opShr
	case _and:
		return opAnd
	case _or:
		return opOr
	case _xor:
		return opXor
	}
	return 0
}

// binConst is loadVal(c) and then op (next): the value on the stack op
// c.
type binConst struct {
	op   int
	c    Value
	next instruction
}

func (b binConst) exec(vm *vm) {
	if r := numOp(b.op, vm.stack[vm.sp-1], b.c); r != nil {
		vm.stack[vm.sp-1] = r
		vm.pc += 2
		return
	}
	vm.push(b.c)
	vm.pc++
	b.next.exec(vm)
}

// numOp is l op r for numbers (ints, floats), or nil for others, or
// where the operation's own instruction had best do it.
func numOp(op int, l, r Value) Value {
	if a, ok := l.(valueInt); ok {
		if b, ok := r.(valueInt); ok {
			switch op {
			case opAdd:
				return intToValue(int64(a) + int64(b)) // (both within ±2^53)
			case opSub:
				return intToValue(int64(a) - int64(b))
			case opMul:
				if a != 0 && b != 0 {
					if res := a * b; res/a == b {
						return intToValue(int64(res))
					}
				}
				return nil // (-0, overflow)
			case opDiv:
				return floatToValue(float64(a) / float64(b))
			case opSal:
				return intToValue(int64(int32(a) << (uint32(b) & 0x1F)))
			case opSar:
				return intToValue(int64(int32(a) >> (uint32(b) & 0x1F)))
			case opShr:
				return intToValue(int64(uint32(a) >> (uint32(b) & 0x1F)))
			case opAnd:
				return intToValue(int64(int32(a) & int32(b)))
			case opOr:
				return intToValue(int64(int32(a) | int32(b)))
			case opXor:
				return intToValue(int64(int32(a) ^ int32(b)))
			}
			return nil
		}
	}
	if a, b, ok := floatPair(l, r); ok {
		switch op {
		case opAdd:
			return floatToValue(a + b)
		case opSub:
			return floatToValue(a - b)
		case opMul:
			return floatToValue(a * b)
		case opDiv:
			return floatToValue(a / b)
		}
	}
	return nil
}

// incStack is loadStack(v), _inc (d 1) or _dec (-1), storeStackP(v): a
// variable on the stack plus d.
type incStack struct {
	v, d int
	lex  bool // (loadStackLex and storeStackLexP: a let's)
}

func (s incStack) exec(vm *vm) {
	p := &vm.stack[vm.sb+vm.args+s.v]
	if n, ok := (*p).(valueInt); ok {
		*p = intToValue(int64(n) + int64(s.d))
		vm.pc += 3
		return
	}
	if s.lex {
		// (Its load, and the instructions after it: it throws before
		// the let's set, and a catch here goes on from there.)
		loadStackLex(s.v).exec(vm)
		return
	}
	loadStack(s.v).exec(vm)
	if s.d > 0 {
		_inc{}.exec(vm)
	} else {
		_dec{}.exec(vm)
	}
	storeStackP(s.v).exec(vm)
}

const (
	cmpLt = iota
	cmpLte
	cmpGt
	cmpGte
)

func cmpOpOf(ins instruction) int {
	switch ins.(type) {
	case _op_lte:
		return cmpLte
	case _op_gt:
		return cmpGt
	case _op_gte:
		return cmpGte
	}
	return cmpLt
}

// cmpJump is a comparison (cmp) and then jneP(off): on to the next but
// one if it's true, else off from the jump.
type cmpJump struct {
	op  int
	cmp instruction
	off int
}

func (c cmpJump) exec(vm *vm) {
	l, r := vm.stack[vm.sp-2], vm.stack[vm.sp-1]
	var a, b float64
	x, xi := l.(valueInt)
	y, yi := r.(valueInt)
	if xi && yi {
		a, b = float64(x), float64(y)
	} else {
		var ok bool
		if a, b, ok = floatPair(l, r); !ok {
			c.slow(vm)
			return
		}
	}
	var t bool // (NaN: false, each way)
	switch c.op {
	case cmpLt:
		t = a < b
	case cmpLte:
		t = a <= b
	case cmpGt:
		t = a > b
	default:
		t = a >= b
	}
	vm.sp -= 2
	if t {
		vm.pc += 2
	} else {
		vm.pc += 1 + c.off
	}
}

func (c cmpJump) slow(vm *vm) {
	c.cmp.exec(vm)
	jneP(c.off).exec(vm)
}

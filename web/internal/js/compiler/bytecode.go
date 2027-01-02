// Package compiler compiles the parser's AST to the new engine's
// register bytecode, which web/internal/js/interp runs.
//
// Code is a []uint32 stream. An instruction's first word is its opcode
// (low 8 bits) and its A operand (the high 24, signed); the words after
// it are its other operands, a fixed number per opcode (see opLen).
// A is a destination register, a source, or a jump target (an absolute
// position in the stream). The other operands are registers (>= 0) or
// constants (-1-k: Consts[k]) unless the opcode says otherwise.
//
// Every variable not captured by an inner function lives in a register
// of its function's frame; captured ones live in a Context, one per
// scope that has any, chained to the enclosing scope's.
package compiler

import (
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/js/file"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/regexp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Op is an opcode.
type Op uint8

// The opcodes. "A, B, C" are the operands in order; "name" operands
// index Names, "ic" ones ICs, and the rest are plain numbers.
const (
	OpMov         Op = iota // A = B
	OpAdd                   // A = B + C
	OpSub                   // A = B - C
	OpMul                   // A = B * C
	OpDiv                   // A = B / C
	OpMod                   // A = B % C
	OpExp                   // A = B ** C
	OpBitAnd                // A = B & C
	OpBitOr                 // A = B | C
	OpBitXor                // A = B ^ C
	OpShl                   // A = B << C
	OpSar                   // A = B >> C
	OpShr                   // A = B >>> C
	OpLt                    // A = B < C
	OpLe                    // A = B <= C
	OpGt                    // A = B > C
	OpGe                    // A = B >= C
	OpEq                    // A = B == C
	OpNe                    // A = B != C
	OpSeq                   // A = B === C
	OpSne                   // A = B !== C
	OpNot                   // A = !B
	OpNeg                   // A = -B
	OpPlus                  // A = +B (ToNumber)
	OpBitNot                // A = ~B
	OpInc                   // A = B + 1 (ToNumeric first)
	OpDec                   // A = B - 1
	OpJmp                   // goto A
	OpLoop                  // goto A: a loop's back edge, where interrupts are seen
	OpJf                    // if !B goto A
	OpJt                    // if B goto A
	OpJnlt                  // if !(B < C) goto A
	OpJnle                  // if !(B <= C) goto A
	OpJngt                  // if !(B > C) goto A
	OpJnge                  // if !(B >= C) goto A
	OpLoopLt                // if B < C goto A: a loop's back edge (as OpLoop)
	OpLoopLe                // if B <= C goto A: a back edge
	OpLoopGt                // if B > C goto A: a back edge
	OpLoopGe                // if B >= C goto A: a back edge
	OpJnseq                 // if B !== C goto A
	OpJseq                  // if B === C goto A
	OpJnullish              // if B is null or undefined goto A
	OpJnotNullish           // if B is neither goto A
	OpGetCtx                // A = the context C up's slot B
	OpSetCtx                // the context C up's slot B = A
	OpCheck                 // if A is the hole: ReferenceError (name B, not initialized)
	OpGetG                  // A = global name B (ic C); ReferenceError if absent
	OpSetG                  // global name B = A (ic C)
	OpGetGL                 // A = global lexical cell B (TDZ checked: name C)
	OpSetGL                 // global lexical cell B = A (TDZ checked: name C)
	OpGetP                  // A = B.name C (ic D)
	OpSetP                  // B.name C = A (ic D)
	OpGetE                  // A = B[C]
	OpSetE                  // B[C] = A
	OpCall                  // A = B(this: reg C-1, args: regs C..C+D)
	OpNew                   // A = new B(args: regs C..C+D)
	OpRet                   // return A
	OpClosure               // A = a closure of Inner[B]
	OpObjLit                // A = an object of ObjSites[B], values regs C..
	OpArrLit                // A = [regs B..B+C] (holes for value.Hole)
	OpThis                  // A = this
	OpThrow                 // throw A
	// Superinstructions: pairs the compiler fuses where it knows the
	// first's result goes only to the second.
	OpMulAdd    // A = B*C + D
	OpAddMul    // A = D + B*C
	OpThisP     // A = this.name B (ic C): this and getp
	OpGetCtxC   // A = the context C up's slot B, TDZ checked (name D): getctx and check
	OpIncLoopLt // B = B + 1; if B < C goto A (a back edge): inc and looplt
	OpIncLoopLe // B = B + 1; if B <= C goto A

	// A template's pieces, joined at once.
	OpToPiece // A = ToString(B), but a number is left one
	OpJoin    // A = the string of the strings and numbers in B..B+C

	// The rare ones, run outside the interpreter's main switch.
	opRare
	OpTypeof         // A = typeof B
	OpTypeofG        // A = typeof global name B (no ReferenceError)
	OpInstanceOf     // A = B instanceof C
	OpIn             // A = B in C
	OpDelP           // A = delete B.name C
	OpDelE           // A = delete B[C]
	OpDelG           // A = delete global name B (sloppy)
	OpPushCtx        // a block's context, of A slots
	OpPopCtx         // back to the context before it
	OpCopyCtx        // the context a copy of itself (a loop's next iteration)
	OpArgs           // A = the arguments object
	OpForIn          // A = a for-in iterator over B
	OpForInNext      // A = B's next key; goto C when done
	OpThrowConst     // TypeError: assignment to const name A (B=1: a using declaration's)
	OpThrowRef       // ReferenceError: name A is not defined
	OpDefine         // define B.name C = A (an own data property, as a literal does)
	OpDefineE        // define B[C] = A
	OpAccessor       // B.name C's getter (D=1) or setter (D=2) = A
	OpAccessorE      // B[C]'s getter (D=1) or setter (D=2) = A
	OpToKey          // A = ToPropertyKey(B)
	OpToNumeric      // A = ToNumeric(B)
	OpToObject       // A = ToObject(B) (TypeError for null and undefined)
	OpNewTarget      // A = new.target
	OpDebugger       // debugger
	OpCallee         // A = the function running (a named function expression's own name)
	OpInitGL         // global lexical cell B = A (its declaration: no checks)
	OpDeclareG       // a script's var or function (B&1, value A) name C on the global object; B&2: an eval's (deletable); B&4: only checked (CanDeclareGlobalFunction/Var)
	OpSetProto       // B's prototype = A, if A is an object or null (an object literal's __proto__)
	OpPushWith       // a with's context, its object A in slot 0
	OpDynHas         // A = the object in slot D of the context C up, if it has name B; else undefined
	OpWithBase       // A = undefined if it's a function's eval var object (a call's this)
	OpEval           // a direct eval, if B (the callee) is eval: A = it of args C..C+D (D -1: the array C's), this E, site F, then go to G
	OpDeclareDyn     // a sloppy eval's var B (D: a function, A) in the var object in slot E of the context C up
	OpGetIter        // A = B's iterator, A+1 its next method
	OpIterNext       // A = the next value of the iterator in B (next in B+1); goto C when done
	OpIterClose      // close the iterator in A (B = 1: a throw's, its errors ignored)
	OpClass          // A = a class (its constructor Inner[B], -1 for none; D=1: it extends C; named E; its source text F to G), A+1 its prototype
	OpMethod         // B.name C = method A (D: 0 a method, 1 a getter, 2 a setter), its home object B
	OpMethodE        // B[C] = method A (D as for OpMethod)
	OpSuperCall      // A = this = super(regs B..B+C)
	OpThisD          // A = this in a derived class's constructor (ReferenceError before super())
	OpSuperGet       // A = super.name B
	OpSuperGetE      // A = super[B]
	OpIterRest       // A = an array of the rest of the iterator in B (then it's done)
	OpObjRest        // A = a copy of B's own enumerable properties but the D keys in C..C+D
	OpRestArgs       // A = an array of the arguments from B on
	OpArrAppend      // append B to array A (C: 0 the value, 1 a hole, 2 B's elements, spread)
	OpCallArr        // A = B(...array C) with this in B+1 (D=1: new B(...C))
	OpSuperCallA     // A = this = super(...array B)
	OpCopyData       // copy B's own enumerable properties to A (an object literal's ...B)
	OpSetName        // name function A for key B (C: 1 a getter, 2 a setter)
	OpSuperGetA      // A = super[B] with this C (in an arrow or eval code)
	OpInheritHome    // the closure A gets this frame's function's home object
	OpPrivName       // A = a new private name, described by B; C says what it names (string: "" a field, "m" a method or accessor, "s" a static one, then ":" and its class's name)
	OpPrivGet        // A = B.#C (C: a private name)
	OpPrivSet        // B.#C = A
	OpPrivIn         // A = #C in B
	OpPrivAdd        // add to A private element B: E 0 a field C, 1 a method C, 2 an accessor (getter C, setter D)
	OpDefField       // A[B] = C, as a field (CreateDataPropertyOrThrow)
	OpClassInit      // the class A's initializer B, its home object C: D 0 its instances', 1 its own (called now)
	OpInitFields     // initialize this with this frame's class's instance elements
	OpGetAsyncIter   // A = B's async iterator (A+1: its next method)
	OpAsyncNext      // A = the result of calling the iterator B's next (B+1)
	OpIterResult     // A = the value of iterator result A (a TypeError if it's not an object); done: B = undefined, goto C (D=1: A = its value)
	OpAsyncClose     // A = the result of calling the async iterator B's return (C=1: quietly); none (or quietly an error): goto D
	OpCheckObj       // a TypeError if A isn't an object (an iterator result)
	OpDelegateA      // async yield*: A = the inner iterator B's raw result for mode C and value D; no return method: A = D, goto E; no throw method: A = its return()'s, goto F
	OpTypeError      // throw a TypeError (B=1: a SyntaxError), message A
	OpTemplate       // A = the template object of tagged template B (the same one each time)
	OpSuperCallArrow // A = super(...array B) in an arrow in the constructor C, its new.target D: binds C's this
	OpSuperSet       // super[B] = A, this C
	OpRegExp         // A = a new RegExp for the regexp literal B
	OpAsyncInit      // A = an async function's promise, its code run to its first await (it resumes after the OpRet A next)
	OpGenInit        // A (the generator register) = a new generator, suspended here (after the OpRet A next)
	OpYield          // suspend the generator in C, yielding A (B=1: A is an iterator result already), to resume after the OpRet next
	OpResume         // A = the value the generator in C was resumed with, B its mode (0 next, 1 throw, 2 return)
	OpDelegate       // yield*: A = the result of the iterator in B (next in B+1) for mode C and value D; done: A = its value, goto E
	OpDerivedRet     // A = what a derived class's constructor returning B gives (its this for undefined); an error is thrown at the new
	OpToKeyOf        // A = ToPropertyKey(B), a key of C (a TypeError first if C is null or undefined)
	OpImport         // A = import(B, options C): a promise
	OpTailCall       // OpCall in tail position: B's frame replaces this one's if it can (then the OpRet A next isn't reached)
	OpCheckG         // A = whether global name B exists (strict assignment resolves it before the right side, and throws after it)
	OpGetImport      // A = the module's imported binding in cell B (a ReferenceError before it's initialized)
	OpImportMeta     // A = import.meta
	OpUsing          // add A to what's disposed of when its scope ends, in register B (C=1: an await using's)
	OpDispose        // dispose of what's in B (B+1: how its scope ended, 1 a throw, of B+2: a disposal's throw becomes it): goto C when there's no more, or A = a value to await first
	OpDisposeErr     // an awaited disposal of B's threw A
	opCount
)

// opLen is each opcode's length in words.
var opLen = [opCount]uint8{
	OpMov: 2, OpAdd: 3, OpSub: 3, OpMul: 3, OpDiv: 3, OpMod: 3, OpExp: 3,
	OpBitAnd: 3, OpBitOr: 3, OpBitXor: 3, OpShl: 3, OpSar: 3, OpShr: 3,
	OpLt: 3, OpLe: 3, OpGt: 3, OpGe: 3, OpEq: 3, OpNe: 3, OpSeq: 3, OpSne: 3,
	OpNot: 2, OpNeg: 2, OpPlus: 2, OpBitNot: 2, OpInc: 2, OpDec: 2,
	OpJmp: 1, OpLoop: 1, OpJf: 2, OpJt: 2,
	OpJnlt: 3, OpJnle: 3, OpJngt: 3, OpJnge: 3, OpLoopLt: 3, OpLoopLe: 3, OpLoopGt: 3, OpLoopGe: 3, OpJnseq: 3, OpJseq: 3,
	OpJnullish: 2, OpJnotNullish: 2,
	OpGetCtx: 3, OpSetCtx: 3, OpCheck: 2,
	OpGetG: 3, OpSetG: 3, OpGetGL: 3, OpSetGL: 3,
	OpGetP: 4, OpSetP: 4, OpGetE: 3, OpSetE: 3,
	OpCall: 4, OpNew: 4, OpRet: 1, OpClosure: 2, OpObjLit: 3, OpArrLit: 3,
	OpThis: 1, OpThrow: 1,
	OpMulAdd: 4, OpAddMul: 4, OpThisP: 3, OpGetCtxC: 4, OpIncLoopLt: 3, OpIncLoopLe: 3,
	OpToPiece: 2, OpJoin: 3,

	OpTypeof: 2, OpTypeofG: 2, OpInstanceOf: 3, OpIn: 3,
	OpDelP: 3, OpDelE: 3, OpDelG: 2,
	OpPushCtx: 1, OpPopCtx: 1, OpCopyCtx: 1, OpArgs: 1,
	OpForIn: 2, OpForInNext: 3,
	OpThrowConst: 2, OpThrowRef: 1,
	OpDefine: 3, OpDefineE: 3, OpAccessor: 4, OpAccessorE: 4,
	OpToKey: 2, OpToNumeric: 2, OpToObject: 2,
	OpNewTarget: 1, OpDebugger: 1, OpCallee: 1, OpInitGL: 2, OpDeclareG: 3, OpSetProto: 2,
	OpPushWith: 1, OpDynHas: 4, OpWithBase: 1, OpEval: 7, OpDeclareDyn: 5, OpGetIter: 2, OpIterNext: 3, OpIterClose: 2,
	OpClass: 7, OpMethod: 4, OpMethodE: 4, OpSuperCall: 3, OpThisD: 1, OpSuperGet: 2, OpSuperGetE: 2, OpDerivedRet: 2, OpToKeyOf: 3, OpImport: 3, OpTailCall: 4, OpCheckG: 2, OpGetImport: 2, OpImportMeta: 1, OpUsing: 3, OpDispose: 3, OpDisposeErr: 2,
	OpIterRest: 2, OpObjRest: 4, OpRestArgs: 2, OpArrAppend: 3, OpCallArr: 4, OpSuperCallA: 2, OpCopyData: 2, OpSetName: 3, OpGetAsyncIter: 2, OpAsyncNext: 2, OpIterResult: 4, OpAsyncClose: 4, OpCheckObj: 1, OpDelegateA: 6, OpTypeError: 2, OpTemplate: 2, OpSuperCallArrow: 4, OpSuperSet: 3, OpRegExp: 2, OpAsyncInit: 1, OpGenInit: 1, OpYield: 3, OpSuperGetA: 3, OpInheritHome: 1, OpPrivName: 3, OpPrivGet: 3, OpPrivSet: 3, OpPrivIn: 3, OpPrivAdd: 5, OpDefField: 3, OpClassInit: 4, OpInitFields: 1, OpResume: 3, OpDelegate: 5,
}

// IsRare reports whether op runs outside the main switch.
func (op Op) IsRare() bool { return op > opRare }

// Len is op's length in words.
func (op Op) Len() int { return int(opLen[op]) }

var opNames = [opCount]string{
	"mov", "add", "sub", "mul", "div", "mod", "exp", "bitand", "bitor", "bitxor", "shl", "sar", "shr",
	"lt", "le", "gt", "ge", "eq", "ne", "seq", "sne", "not", "neg", "plus", "bitnot", "inc", "dec",
	"jmp", "loop", "jf", "jt", "jnlt", "jnle", "jngt", "jnge", "looplt", "loople", "loopgt", "loopge", "jnseq", "jseq", "jnullish", "jnotnullish",
	"getctx", "setctx", "check", "getg", "setg", "getgl", "setgl", "getp", "setp", "gete", "sete",
	"call", "new", "ret", "closure", "objlit", "arrlit", "this", "throw",
	"muladd", "addmul", "thisp", "getctxc", "incloop_lt", "incloop_le", "topiece", "join", "",
	"typeof", "typeofg", "instanceof", "in", "delp", "dele", "delg", "pushctx", "popctx", "copyctx",
	"args", "forin", "forinnext", "throwconst", "throwref", "define", "definee", "accessor", "accessore",
	"tokey", "tonumeric", "toobject", "newtarget", "debugger",
	"callee", "initgl", "declareg", "setproto", "pushwith", "dynhas", "withbase", "eval", "declaredyn", "getiter", "iternext", "iterclose", "class", "method", "methode", "supercall", "thisd", "superget", "supergete", "iterrest", "objrest", "restargs", "arrappend", "callarr", "supercalla", "copydata", "setname", "supergeta", "inherithome", "privname", "privget", "privset", "privin", "privadd", "deffield", "classinit", "initfields", "getasynciter", "asyncnext", "iterresult", "asyncclose", "checkobj", "delegatea", "typeerror", "template", "supercallarrow", "superset", "regexp", "asyncinit", "geninit", "yield", "resume", "delegate", "derivedret", "tokeyof", "import", "tailcall", "checkg", "getimport", "importmeta", "using", "dispose", "disposeerr",
}

func (op Op) String() string {
	if int(op) < len(opNames) && opNames[op] != "" {
		return opNames[op]
	}
	return fmt.Sprintf("op%d", op)
}

// Decode splits the instruction at code[pc] into its opcode and A.
func Decode(w uint32) (Op, int32) { return Op(w), int32(w) >> 8 }

// Func is a compiled function (or script).
type Func struct {
	Name *atom.String
	// Inferred is an anonymous function's name as V8 infers it from where
	// it's put (var a = [function () {}]: "a"; o.p.q = function …:
	// "o.p.q"), for stacks.
	Inferred  string
	Code      []uint32
	Consts    []value.Value
	Names     []atom.Atom
	NICs      int         // how many inline caches it has
	ICs       []object.IC // those, made when it first runs: most functions never do
	ObjSites  []ObjSite
	EvalSites []*EvalSite
	Templates []*Template
	RegExps   []*RegExpSite
	Inner     []*Func
	Shared    bool // the original of the realms' copies: one's made as its closure first is (interp's inner)
	Handlers  []Handler
	Rethrows  []int32    // where a finally throws again what it interrupted (its throws keep their place)
	NParams   int        // its parameters' registers: 0..NParams-1
	Length    int        // its length property
	NRegs     int        // registers in its frame
	NCap      int        // its context's slots (0: it makes none)
	CapParams [][2]int32 // parameters kept in its context: {register, slot}
	CapThis   int32      // its this kept in its context's slot (-1: not)
	ArgMap    []int32    // a sloppy function's: each parameter's context slot, for a mapped arguments object (-1: a repeated name's earlier one)

	Strict      bool
	Arrow       bool // an arrow function: this, arguments and new.target are its enclosing function's
	Method      bool // a method, getter or setter: not a constructor
	Generator   bool
	Async       bool
	Realm       uint16 // the id of the realm it was compiled for
	RealmRef    any    // that realm's state: it lives while its code does
	NewTarget   int32  // 1 + the register a [[Construct]] puts its new.target in (0: none)
	SuperHome   bool   // eval code with super in it
	Class       uint8  // a class's constructor (not callable): 1 a base class's, 2 a derived class's
	UsesArgs    bool   // its frames keep their arguments (for an arguments object)
	Script      bool   // a script's top level
	SourceStart int    // its source's offsets, for Function.prototype.toString
	SourceEnd   int
	Source      *string
	Mod         *ModuleInfo // a module's code's: its module
	// File is its source file (name and line table), and Pos where its
	// code came from: each entry's source offset holds from its pc to
	// the next entry's.
	File *file.File
	Pos  []PosEntry
	// Callees are its call ops' callees' source spans, by pc (and the
	// iterables' of its ops that get iterators).
	Callees []CalleeSpan
}

// CalleeSpan is the source span (offsets) of the callee of the call op
// at PC (or what the op there iterates).
type CalleeSpan struct{ PC, Start, End int32 }

// Callee is the source span of the callee of the call op at pc (or
// what the op there iterates), ok false if not known.
func (f *Func) Callee(pc int) (start, end int, ok bool) {
	c := f.Callees
	i := sort.Search(len(c), func(i int) bool { return int(c[i].PC) >= pc })
	if i == len(c) || int(c[i].PC) != pc {
		return 0, 0, false
	}
	return int(c[i].Start), int(c[i].End), true
}

// PosEntry is a pc and the source offset its code came from.
type PosEntry struct{ PC, Off int32 }

// Position is the source position of the code at pc (line and column
// from 1; 0 if not known).
func (f *Func) Position(pc int) file.Position {
	if f.File == nil || len(f.Pos) == 0 {
		return file.Position{}
	}
	return f.File.Position(f.Offset(pc))
}

// Offset is the source offset of the code at pc (-1 if not known).
func (f *Func) Offset(pc int) int {
	if len(f.Pos) == 0 {
		return -1
	}
	lo, hi := 0, len(f.Pos)
	for lo+1 < hi {
		m := (lo + hi) / 2
		if int(f.Pos[m].PC) <= pc {
			lo = m
		} else {
			hi = m
		}
	}
	return int(f.Pos[lo].Off)
}

// ObjSite is an object literal's static part: the shape its
// properties make, built on first use.
type ObjSite struct {
	Keys  []atom.Atom
	Shape *object.Shape // the runtime's, made on first use
}

// EvalSite is a direct eval call's place: the scopes its code sees.
// RegExpSite is a regexp literal: its pattern (compiled), source text
// and flags.
type RegExpSite struct {
	Pattern *regexp.Pattern
	Source  *atom.String
	Flags   string
}

// Template is a tagged template's strings: cooked (undefined where an
// escape is invalid) and raw.
type Template struct {
	Cooked, Raw []value.Value
}

type EvalSite struct {
	mod    *ModuleInfo // (a module's code's)
	scope  *scope
	strict bool
	params bool // in its function's parameters (their initializers)
}

// Strict reports whether the eval code is strict before its own
// directives.
func (e *EvalSite) Strict() bool { return e.strict }

// Handler is a try's: a throw from Code[Start:End] stores the
// exception in register Reg and goes on at Target, with the block
// contexts pushed past Depth popped.
type Handler struct {
	Start, End, Target, Reg int32
	Depth                   int32
}

// Disassemble is f's code, an instruction a line.
func (f *Func) Disassemble() string {
	var b strings.Builder
	for pc := 0; pc < len(f.Code); {
		op, a := Decode(f.Code[pc])
		fmt.Fprintf(&b, "%4d %-10s %d", pc, op, a)
		for i := 1; i < op.Len(); i++ {
			fmt.Fprintf(&b, " %d", int32(f.Code[pc+i]))
		}
		b.WriteByte('\n')
		pc += op.Len()
	}
	return b.String()
}

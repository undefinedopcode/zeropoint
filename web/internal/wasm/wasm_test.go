package wasm

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// testModule imports env.log (i32), env.mem (a memory) and env.g (an
// immutable i32 global), and exports:
//   - fib(i32) i32, which logs its argument first;
//   - load(i32) i32: the i32 at an address in env.mem, plus env.g;
//   - trap(): unreachable;
//   - grow(i32) i32: memory.grow.
func testModule() []byte {
	m := &module{}
	tLog := m.typeIndex(FuncType{Params: []ValType{I32}})
	tII := m.typeIndex(FuncType{Params: []ValType{I32}, Results: []ValType{I32}})
	tV := m.typeIndex(FuncType{})
	_ = tLog
	m.imports = []Import{
		{Module: "env", Name: "log", Kind: KindFunc, Func: FuncType{Params: []ValType{I32}}},
		{Module: "env", Name: "mem", Kind: KindMemory, Limits: Limits{Min: 1}},
		{Module: "env", Name: "g", Kind: KindGlobal, Global: I32},
	}
	m.funcs = []uint32{tII, tII, tV, tII, tII}
	m.code = [][]byte{
		// fib: log(n); fib2(n)
		{0, 0x20, 0, 0x10, 0, 0x20, 0, 0x10, 5, 0x0b},
		// load: i32.load(addr) + g
		{0, 0x20, 0, 0x28, 2, 0, 0x23, 0, 0x6a, 0x0b},
		// trap
		{0, 0x00, 0x0b},
		// grow
		{0, 0x20, 0, 0x40, 0, 0x0b},
		// fib2: n < 2 ? n : fib2(n-1) + fib2(n-2)
		{0, 0x20, 0, 0x41, 2, 0x48, 0x04, 0x7f, 0x20, 0, 0x05,
			0x20, 0, 0x41, 1, 0x6b, 0x10, 5, 0x20, 0, 0x41, 2, 0x6b, 0x10, 5, 0x6a, 0x0b, 0x0b},
	}
	m.exports = []Export{{Name: "fib", Kind: KindFunc, Index: 1}, {Name: "load", Kind: KindFunc, Index: 2},
		{Name: "trap", Kind: KindFunc, Index: 3}, {Name: "grow", Kind: KindFunc, Index: 4}, {Name: "mem", Kind: KindMemory}}
	return m.bytes()
}

func TestStore(t *testing.T) {
	s := NewStore("")
	defer s.Close()
	b := testModule()
	in, err := Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(in.Imports) != 3 || len(in.Exports) != 5 || len(in.Funcs) != 6 {
		t.Fatalf("parsed %d imports, %d exports, %d funcs", len(in.Imports), len(in.Exports), len(in.Funcs))
	}
	m, err := s.Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	mem, err := s.NewMemory(Limits{Min: 1, Max: 4, HasMax: true})
	if err != nil {
		t.Fatal(err)
	}
	moved := 0
	mem.Moved = func([]byte) { moved++ }
	g, err := s.NewGlobal(GlobalType{Type: I32}, 100)
	if err != nil {
		t.Fatal(err)
	}
	var logged []uint64
	logf := HostFunc(func(ctx context.Context, stack []uint64) {
		logged = append(logged, stack[0])
		if stack[0] == 99 {
			Throw("boom")
		}
	})
	inst, err := s.Instantiate(m, []Extern{logf, mem, g})
	if err != nil {
		t.Fatal(err)
	}
	stack := []uint64{20}
	if err := s.Call(inst.Func("fib"), stack); err != nil || stack[0] != 6765 || len(logged) != 1 || logged[0] != 20 {
		t.Fatalf("fib(20) = %v (%v), logged %v", stack, err, logged)
	}
	mem.Bytes()[8] = 7
	stack = []uint64{8}
	if err := s.Call(inst.Func("load"), stack); err != nil || stack[0] != 107 {
		t.Fatalf("load = %v (%v)", stack, err)
	}
	var trap *Trap
	if err := s.Call(inst.Func("trap"), make([]uint64, 1)); !errors.As(err, &trap) || trap.Msg != "unreachable" {
		t.Errorf("trap: %v", err)
	}
	stack = []uint64{99}
	var th *Thrown
	if err := s.Call(inst.Func("fib"), stack); !errors.As(err, &th) || th.V != "boom" {
		t.Errorf("a host function's throw: %v", err)
	}
	stack = []uint64{1}
	if err := s.Call(inst.Func("grow"), stack); err != nil || stack[0] != 1 || moved != 1 || len(mem.Bytes()) != 2*65536 {
		t.Errorf("grow: %v (%v), moved %d, %d bytes", stack, err, moved, len(mem.Bytes()))
	}
	if inst.Memory("mem") != mem {
		t.Error("the memory re-exported isn't the one given")
	}
	// Linking: a global where a memory's wanted.
	var le *LinkError
	if _, err := s.Instantiate(m, []Extern{logf, g, g}); !errors.As(err, &le) {
		t.Errorf("a global as a memory: %v", err)
	}
	// Not a module.
	var ce *CompileError
	if _, err := s.Compile([]byte("\x00asm\x01\x00\x00\x00\x01")); !errors.As(err, &ce) {
		t.Errorf("a broken module: %v", err)
	}
	// A table, and its length.
	tb, err := s.NewTable(TableType{Elem: FuncRef, Limits: Limits{Min: 3}})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := tb.Len(); err != nil || n != 3 {
		t.Errorf("table length %d (%v)", n, err)
	}
	if _, ok, in, err := tb.Func(1, nil); ok || !in || err != nil {
		t.Errorf("an empty table slot: %v %v %v", ok, in, err)
	}
}

// Tables grow, and take functions, externrefs and nulls.
func TestTables(t *testing.T) {
	s := NewStore("")
	defer s.Close()
	m, err := s.Compile(testModule())
	if err != nil {
		t.Fatal(err)
	}
	mem, _ := s.NewMemory(Limits{Min: 1})
	g, _ := s.NewGlobal(GlobalType{Type: I32}, 0)
	inst, err := s.Instantiate(m, []Extern{HostFunc(func(context.Context, []uint64) {}), mem, g})
	if err != nil {
		t.Fatal(err)
	}
	ft, err := s.NewTable(TableType{Elem: FuncRef, Limits: Limits{Min: 1, Max: 3, HasMax: true}})
	if err != nil {
		t.Fatal(err)
	}
	if old, ok, err := ft.Grow(2); old != 1 || !ok || err != nil {
		t.Errorf("grow: %d %v %v", old, ok, err)
	}
	if _, ok, err := ft.Grow(1); ok || err != nil {
		t.Errorf("grow past the maximum: %v %v", ok, err)
	}
	tII := FuncType{Params: []ValType{I32}, Results: []ValType{I32}}
	if err := ft.SetFunc(2, inst.Mod, "fib", tII); err != nil {
		t.Fatal(err)
	}
	got, ok, in, err := ft.Func(2, []FuncType{{}, tII})
	if err != nil || !ok || !in || !got.equal(tII) {
		t.Fatalf("the function set: %v %v %v %v", got, ok, in, err)
	}
	call, err := ft.Caller(tII)
	if err != nil {
		t.Fatal(err)
	}
	if st := []uint64{10, 2}; s.CallFunc(call, st) != nil || st[0] != 55 {
		t.Errorf("calling it: %v", st)
	}
	if err := ft.SetNull(2); err != nil {
		t.Fatal(err)
	}
	if _, ok, _, _ := ft.Func(2, []FuncType{tII}); ok {
		t.Error("the slot emptied isn't")
	}
	xt, err := s.NewTable(TableType{Elem: ExternRef, Limits: Limits{Min: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if err := xt.SetRef(1, 42); err != nil {
		t.Fatal(err)
	}
	if r, err := xt.Ref(1); r != 42 || err != nil {
		t.Errorf("the ref set: %d %v", r, err)
	}
	if r, err := xt.Ref(0); r != 0 || err != nil {
		t.Errorf("a null ref: %d %v", r, err)
	}
	// An import from the module "", and custom sections wazero would
	// refuse (an empty name; a broken "name").
	e := &module{imports: []Import{{Module: "", Name: "f", Kind: KindFunc, Func: FuncType{}}}}
	b := append(e.bytes(), 0, 1, 0, 0, 5, 4, 'n', 'a', 'm', 'e')
	em, err := s.Compile(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(em.Info.Customs) != 2 || em.Info.Imports[0].Module != "" {
		t.Errorf("customs %v, imports %v", em.Info.Customs, em.Info.Imports)
	}
	if _, err := s.Instantiate(em, []Extern{HostFunc(func(context.Context, []uint64) {})}); err != nil {
		t.Errorf("instantiating with an import from \"\": %v", err)
	}
}

// A module's function called again while it's running (a script it
// calls calling it, as Go's syscall/js does): each call its own.
func TestReentry(t *testing.T) {
	s := NewStore("")
	defer s.Close()
	m, err := s.Compile(testModule())
	if err != nil {
		t.Fatal(err)
	}
	mem, _ := s.NewMemory(Limits{Min: 1})
	g, _ := s.NewGlobal(GlobalType{Type: I32}, 0)
	var fib *Func
	var bad []string
	fibOf := func(n uint64) uint64 {
		a, b := uint64(0), uint64(1)
		for ; n > 0; n-- {
			a, b = b, a+b
		}
		return a
	}
	logf := HostFunc(func(ctx context.Context, stack []uint64) {
		n := stack[0]
		if n <= 10 {
			return
		}
		st := []uint64{n - 1}
		if err := fib.CallWithStack(ctx, st); err != nil || st[0] != fibOf(n-1) {
			bad = append(bad, fmt.Sprintf("fib(%d) = %d (%v)", n-1, st[0], err))
		}
	})
	inst, err := s.Instantiate(m, []Extern{logf, mem, g})
	if err != nil {
		t.Fatal(err)
	}
	fib = NewFunc(inst.Mod, "fib")
	st := []uint64{22}
	if err := s.CallFunc(fib, st); err != nil || st[0] != fibOf(22) {
		t.Errorf("fib(22) = %d (%v)", st[0], err)
	}
	if bad != nil {
		t.Errorf("nested calls: %v", bad)
	}
}

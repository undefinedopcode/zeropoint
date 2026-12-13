package js

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/pprof/profile"
)

// run runs src on r, failing the test on an error, and returns its
// result as a string.
func run(t *testing.T, r *Runtime, src string) string {
	t.Helper()
	v, err := r.RunScript("test.js", src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return r.ToString(v)
}

func TestNatives(t *testing.T) {
	r := New()
	g := r.Global()
	g.SetMethod("add", 2, func(c Call) Value {
		return Float(r.ToNumber(c.Arg(0)) + r.ToNumber(c.Arg(1)))
	})
	g.SetMethod("fail", 0, func(c Call) Value { panic(r.TypeError("no %s", "way")) })
	g.SetMethod("callBack", 1, func(c Call) Value {
		// (a throw from script code called by a native goes through it)
		v, err := c.Arg(0).Object().Call(Undefined, Int(1))
		if err != nil {
			panic(err)
		}
		return v
	})
	if got := run(t, r, "add(2, '3')"); got != "5" {
		t.Errorf("add: %s", got)
	}
	if got := run(t, r, "try { fail() } catch (e) { e instanceof TypeError && e.message }"); got != "no way" {
		t.Errorf("fail: %s", got)
	}
	if got := run(t, r, "try { callBack(x => { throw x + 1 }) } catch (e) { e }"); got != "2" {
		t.Errorf("callBack: %s", got)
	}
	if got := run(t, r, "add.name + add.length + Object.getOwnPropertyDescriptor(globalThis, 'add').enumerable"); got != "add2false" {
		t.Errorf("method: %s", got)
	}
	// a getter's throw panics out of Get as an *Exception
	run(t, r, "var o = { get x() { throw new RangeError('r') } }")
	e := r.Try(func() { g.Get("o").Object().Get("x") })
	if e == nil || e.Error() != "RangeError: r" {
		t.Errorf("Try: %v", e)
	}
	if !strings.Contains(e.Stack(), "at get x (test.js:1:") {
		t.Errorf("stack: %q", e.Stack())
	}
}

func TestInterfaces(t *testing.T) {
	r := New()
	node := r.NewInterface("Node", 0, nil, nil)
	elem := r.NewInterface("Element", 0, node, nil)
	ev := r.NewInterface("Event", 1, nil, func(c Call) Value {
		c.This.Object().Embed(r.ToString(c.Arg(0)))
		return c.This
	})
	node.Proto.SetAccessor("nodeName", func(c Call) Value {
		n, ok := c.This.Object().Embedded().(*nodeT)
		if !ok {
			panic(r.TypeError("Illegal invocation"))
		}
		return Str(n.name)
	}, nil, Enumerable|Configurable)
	ev.Proto.SetAccessor("type", func(c Call) Value { return Str(c.This.Object().Embedded().(string)) }, nil, Enumerable|Configurable)
	for _, i := range []*Interface{node, elem, ev} {
		r.Global().Define(r.ToString(i.Ctor.Get("name")), i.Ctor.Value(), Method)
	}
	r.Global().Define("div", elem.New(&nodeT{"DIV"}).Value(), Method)
	checks := map[string]string{
		"div.nodeName": "DIV",
		"div instanceof Node && div instanceof Element":                                               "true",
		"Object.prototype.toString.call(div)":                                                         "[object Element]",
		"Object.getPrototypeOf(Element) === Node":                                                     "true",
		"try { new Node } catch (e) { e.message }":                                                    "Illegal constructor",
		"try { Event('x') } catch (e) { e instanceof TypeError }":                                     "true",
		"new Event('click').type":                                                                     "click",
		"class MyEvent extends Event {}; const m = new MyEvent('k'); m.type + (m instanceof MyEvent)": "ktrue",
		"try { Node.prototype.nodeName } catch (e) { e.message }":                                     "Illegal invocation",
	}
	for src, want := range checks {
		if got := run(t, r, src); got != want {
			t.Errorf("%s: got %q, want %q", src, got, want)
		}
	}
}

type nodeT struct{ name string }

type dataset map[string]string

func (d dataset) Get(k string) (Value, bool) {
	v, ok := d[k]
	return Str(v), ok
}
func (d dataset) Set(k string, v Value) bool { s, _ := v.AsString(); d[k] = "set:" + s; return true }
func (d dataset) Has(k string) bool          { _, ok := d[k]; return ok }
func (d dataset) Delete(k string) bool       { delete(d, k); return true }
func (d dataset) Keys() []string             { return []string{"a", "b"} }

func TestDynamicAndIndexed(t *testing.T) {
	r := New()
	d := dataset{"a": "1", "b": "2"}
	r.Global().Define("ds", r.NewDynamicObject(d, nil).Value(), Method)
	made := 0
	r.Global().Define("list", r.NewIndexed(nil, 3, func(i int) Value { made++; return Int(i * 10) }).Value(), Method)
	if got := run(t, r, "ds.c = '3'; delete ds.a; [ds.b, ds.c, 'a' in ds, Object.keys(ds)].join()"); got != "2,set:3,false,b" {
		t.Errorf("dataset: %s", got)
	}
	if got := run(t, r, "list[1] + list[1] + ',' + (3 in list)"); got != "20,false" {
		t.Errorf("indexed: %s", got)
	}
	if made != 1 {
		t.Errorf("made %d items", made)
	}
	if got := run(t, r, "Object.keys(list).join()"); got != "0,1,2" {
		t.Errorf("indexed keys: %s", got)
	}
}

func TestPrivateKeys(t *testing.T) {
	r := New()
	k := r.NewPrivateKey("node")
	o := r.NewObject()
	o.SetPrivate(k, Int(7))
	r.Global().Define("o", o.Value(), Method)
	if got := run(t, r, "Reflect.ownKeys(o).length + Object.getOwnPropertySymbols(o).length"); got != "0" {
		t.Errorf("visible: %s", got)
	}
	if v, ok := o.GetPrivate(k); !ok || r.ToNumber(v) != 7 {
		t.Errorf("GetPrivate: %v %v", v, ok)
	}
	p := r.NewProxy(o, r.NewObject())
	if _, ok := p.GetPrivate(k); ok {
		t.Error("a proxy has its target's private value")
	}
}

func TestPromisesAndJobs(t *testing.T) {
	r := New()
	p, resolve, _ := r.NewPromise()
	var got []string
	r.Global().SetMethod("log", 1, func(c Call) Value { got = append(got, r.ToString(c.Arg(0))); return Undefined })
	r.Global().Define("p", p.Value(), Method)
	run(t, r, "p.then(v => log('then ' + v))")
	resolve(Str("x"))
	if err := r.RunJobs(); err != nil {
		t.Fatal(err)
	}
	// a call from the host runs the jobs it queued
	f := r.NewFunction("f", 0, func(c Call) Value {
		_, err := r.RunScript("q.js", "Promise.resolve().then(() => log('job'))")
		if err != nil {
			panic(err)
		}
		return Undefined
	})
	if _, err := r.Call(f.Value(), Undefined); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "then x|job" {
		t.Errorf("log: %q", got)
	}
	if s, v := r.PromiseState(p); s != "fulfilled" || r.ToString(v) != "x" {
		t.Errorf("state %s %v", s, v)
	}
}

func TestBuffers(t *testing.T) {
	r := New()
	data := []byte{1, 2, 3, 4}
	r.Global().Define("buf", r.NewArrayBuffer(data).Value(), Method)
	run(t, r, "new Uint8Array(buf)[0] = 9; var v = new Uint16Array(buf, 2)")
	if data[0] != 9 {
		t.Error("the buffer's bytes aren't shared")
	}
	b, kind, ok := r.Global().Get("v").Object().ViewData()
	if !ok || kind != Uint16Array || !reflect.DeepEqual(b, []byte{3, 4}) {
		t.Errorf("ViewData: %v %v %v", b, kind, ok)
	}
	ta := r.NewTypedArray(Float32Array, make([]byte, 8))
	r.Global().Define("ta", ta.Value(), Method)
	if got := run(t, r, "ta.length + ta.constructor.name"); got != "2Float32Array" {
		t.Errorf("typed array: %s", got)
	}
}

func TestConversions(t *testing.T) {
	r := New()
	type opts struct {
		Name  string   `json:"name"`
		Count int      `json:"count"`
		Tags  []string `json:"tags"`
		Deep  *struct {
			On bool `json:"on"`
		} `json:"deep"`
		Skip string `json:"-"`
	}
	v, err := r.RunScript("x.js", "({name: 'n', count: '4', tags: ['a', 'b'], deep: {on: 1}, Skip: 'x'})")
	if err != nil {
		t.Fatal(err)
	}
	var o opts
	if err := r.ExportTo(v, &o); err != nil {
		t.Fatal(err)
	}
	if o.Name != "n" || o.Count != 4 || len(o.Tags) != 2 || o.Deep == nil || !o.Deep.On || o.Skip != "" {
		t.Errorf("ExportTo: %+v", o)
	}
	if got := r.Export(v).(map[string]any)["tags"]; !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Errorf("Export: %v", got)
	}
	r.Global().Define("x", r.ToValue(map[string]any{"a": []int{1, 2}, "b": opts{Name: "s"}}), Method)
	if got := run(t, r, "x.a[1] + x.b.name + x.b.count"); got != "2s0" {
		t.Errorf("ToValue: %s", got)
	}
	err = r.ExportTo(Str("x"), &o)
	if err == nil {
		t.Error("ExportTo a string to a struct")
	}
}

func TestExceptions(t *testing.T) {
	r := New()
	_, err := r.RunScript("bad.js", "function f() { null.x }\nf()")
	var e *Exception
	if !errors.As(err, &e) || e.Error() != "TypeError: Cannot read properties of null (reading 'x')" {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(e.Stack(), "at f (bad.js:1:21)") {
		t.Errorf("stack %q", e.Stack())
	}
	_, err = r.RunScript("syntax.js", "var = 1")
	if !errors.As(err, &e) || !strings.HasPrefix(e.Error(), "SyntaxError") {
		t.Errorf("syntax error: %v", err)
	}
	r.Interrupt()
	_, err = r.RunScript("loop.js", "for (;;) {}")
	if !errors.As(err, &e) || !e.Interrupted() {
		t.Errorf("interrupt: %v", err)
	}
	r.ClearInterrupt()
}

// A native call from script code allocates nothing of the API's own.
func TestNativeCallAllocs(t *testing.T) {
	r := New()
	r.Global().SetMethod("id", 1, func(c Call) Value { return c.Arg(0) })
	p, err := r.Compile("x.js", "for (var i = 0; i < 1000; i++) id(i)")
	if err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(10, func() { r.RunProgram(p) }); n > 2 {
		t.Errorf("%v allocations a run", n)
	}
}

func TestStructuredClone(t *testing.T) {
	r := New()
	v, err := r.RunScript("x.js", `
		const o = {a: 1, d: new Date(5), re: /x/gi, m: new Map([[1, {k: 2}]]), s: new Set(['q']),
			ta: new Uint8Array([1, 2, 3]).subarray(1), e: new RangeError('bad', {cause: 7}), arr: [1, , 3], big: 10n};
		o.self = o; o.arr2 = o.arr; o`)
	if err != nil {
		t.Fatal(err)
	}
	r2 := New()
	c, err := r.StructuredCloneTo(r2, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	r2.Global().Define("c", c, Method)
	got := run(t, r2, `[c.a, +c.d, c.re.flags, c.m.get(1).k, c.s.has('q'), c.ta.join(), c.ta.byteOffset, c.e instanceof RangeError,
		c.e.message, c.e.cause, 1 in c.arr, c.arr.length, c.self === c, c.arr2 === c.arr, typeof c.big].join()`)
	if got != "1,5,gi,2,true,2,3,1,true,bad,7,false,3,true,true,bigint" {
		t.Errorf("clone: %s", got)
	}
	for _, src := range []string{"(() => {})", "Symbol()", "new Proxy({}, {})", "new WeakMap"} {
		v, _ := r.RunScript("x.js", src)
		if _, err := r.StructuredClone(v, nil); err == nil {
			t.Errorf("%s cloned", src)
		} else if _, ok := err.(*CloneError); !ok {
			t.Errorf("%s: %T %v", src, err, err)
		}
	}
	v, _ = r.RunScript("x.js", "({get x() { throw new Error('getter') }})")
	if _, err := r.StructuredClone(v, nil); err == nil || err.Error() != "Error: getter" {
		t.Errorf("getter: %v", err)
	}
}

func TestProfile(t *testing.T) {
	r := New()
	var buf strings.Builder
	if err := StartProfile(&buf); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunScript("hot.js", "function spin() { const end = Date.now() + 60; let n = 0; while (Date.now() < end) n++; return n }\nspin()"); err != nil {
		t.Fatal(err)
	}
	StopProfile()
	if buf.Len() == 0 {
		t.Fatal("no profile")
	}
	p, err := profile.Parse(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatal(err)
	}
	spin := false
	for _, f := range p.Function {
		spin = spin || f.Name == "spin" && f.Filename == "hot.js"
	}
	if len(p.Sample) == 0 || !spin {
		t.Errorf("profile: %d samples, functions %v", len(p.Sample), p.Function)
	}
}

func TestPrivateSymbolsAndSlots(t *testing.T) {
	r := New()
	s := r.NewPrivateSymbol("hidden")
	o := r.NewObject()
	o.DefineKey(s.Key(), Str("x"), Default)
	o.Set("a", Int(1))
	r.Global().Set("o", o.Value())
	r.Global().Set("s", s.Value())
	v, err := r.RunScript("t.js", `[Reflect.ownKeys(o).length, Object.getOwnPropertySymbols(o).length, o[s], {...o}[s], new Proxy(o, {})[s]].join()`)
	if err != nil || r.ToString(v) != "1,0,x,,x" {
		t.Errorf("%v %v", r.ToString(v), err)
	}
	k := NewSlotKey("thing")
	o.SetSlot(k, 42)
	p := r.NewProxy(o, r.NewObject())
	if o.Slot(k) != 42 || p.Slot(k) != 42 || r.NewObject().Slot(k) != nil {
		t.Errorf("slots %v %v", o.Slot(k), p.Slot(k))
	}
	f := o.SetOperation("op", 0, func(c Call) Value { return Undefined })
	if !f.IsFunction() || o.Keys()[1] != "op" {
		t.Errorf("keys %v", o.Keys())
	}
}

func TestGoFuncs(t *testing.T) {
	r := New()
	g := r.Global()
	g.Set("add", r.ToValue(func(a, b int) int { return a + b }))
	g.Set("join", r.ToValue(func(sep string, s ...string) string { return strings.Join(s, sep) }))
	g.Set("fail", r.ToValue(func(s string) (string, error) { return "", fmt.Errorf("bad %s", s) }))
	g.Set("two", r.ToValue(func() (int, string) { return 1, "x" }))
	v, err := r.RunScript("t.js", `var e; try { fail("q") } catch (x) { e = x.message } [add(2, 3), join("-", "a", 1), e, two(), add.length].join("|")`)
	if err != nil || r.ToString(v) != "5|a-1|bad q|1,x|2" {
		t.Errorf("%v %v", r.ToString(v), err)
	}
}

func TestGoPointerRoundTrip(t *testing.T) {
	type handle struct {
		Name   string
		secret int
	}
	r := New()
	h := &handle{Name: "k", secret: 7}
	o := r.NewObject()
	o.Set("h", r.ToValue(h))
	r.Global().Set("o", o.Value())
	v, err := r.RunScript("", "o.h.Name")
	if err != nil || v.String() != "k" {
		t.Fatalf("field: %v %v", v, err)
	}
	v, err = r.RunScript("", "o.h")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := v.Export().(*handle); got != h {
		t.Fatalf("export: %#v", v.Export())
	}
}

// Functions written in Go are named by the properties they're put in.
func TestNameAnon(t *testing.T) {
	r := New()
	o := r.NewObject()
	o.Set("foo", r.ToValue(func(c Call) Value { return Undefined }))
	o.DefineAccessor("bar", r.ToValue(func(c Call) Value { return Undefined }).Object(), nil, Default)
	o.Set("named", r.NewFunction("own", 0, func(c Call) Value { return Undefined }).Value())
	r.Global().Set("o", o.Value())
	v, err := r.RunScript("", `[String(o.foo), Object.getOwnPropertyDescriptor(o, "bar").get.name, o.named.name].join("|")`)
	if want := "function foo() { [native code] }|get bar|own"; err != nil || v.String() != want {
		t.Errorf("got %v %v, want %s", v, err, want)
	}
}

// An interrupted script's exception says where it was stopped.
func TestInterruptFrames(t *testing.T) {
	r := New()
	go func() {
		time.Sleep(30 * time.Millisecond)
		r.Interrupt()
	}()
	_, err := r.RunScript("spin.js", "function spin() {\n  for (;;) {}\n}\nspin()")
	var e *Exception
	if !errors.As(err, &e) || !e.Interrupted() {
		t.Fatalf("err %v", err)
	}
	fs := e.Frames()
	if len(fs) != 2 || fs[0].Func != "spin" || fs[0].File != "spin.js" || fs[0].Line != 2 || fs[1].Line != 4 {
		t.Errorf("frames %+v", fs)
	}
}

// A script stopped while in a native (a long layout) stops when it
// returns, with where it was, though no loop follows.
func TestInterruptInNative(t *testing.T) {
	r := New()
	r.Global().Set("slow", r.NewFunction("slow", 0, func(c Call) Value {
		r.Interrupt()
		time.Sleep(10 * time.Millisecond)
		return Undefined
	}).Value())
	_, err := r.RunScript("n.js", "var after = 0;\nfunction f() {\n  slow();\n  after = 1;\n}\nf()")
	var e *Exception
	if !errors.As(err, &e) || !e.Interrupted() {
		t.Fatalf("err %v", err)
	}
	if fs := e.Frames(); len(fs) == 0 || fs[0].Func != "f" || fs[0].Line != 3 {
		t.Errorf("frames %+v", fs)
	}
	r.ClearInterrupt()
	if v, _ := r.RunScript("", "after"); v.String() != "0" {
		t.Errorf("after the stop: %s", v.String())
	}
}

// A thrown object that isn't an Error reads as its name (or its
// constructor's) and message, as consoles show one; others as before.
func TestThrownObjects(t *testing.T) {
	r := New()
	for src, want := range map[string]string{
		`throw {message: "m"}`: "Object: m",
		`class AssertionError { constructor(m) { this.message = m } }; throw new AssertionError("nope")`: "AssertionError: nope",
		`throw {name: "Bad", message: "x"}`: "Bad: x",
		`throw {get message() { throw 1 }}`: "[object Object]",
		`throw {a: 1}`:                      "[object Object]",
		`throw "s"`:                         "s",
	} {
		_, err := r.RunScript("t.js", src)
		var e *Exception
		if !errors.As(err, &e) || e.Error() != want {
			t.Errorf("%s: got %v, want %s", src, err, want)
		}
	}
}

package web

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// wasmFib is a module importing env.log (i32), exporting fib(i32) i32,
// run(i32) i32 (which logs its argument, then gives fib of it) and mem (a
// page of memory).
const wasmFib = `new Uint8Array([0,97,115,109,1,0,0,0, 1,10,2,96,1,127,0,96,1,127,1,127, 2,11,1,3,101,110,118,3,108,111,103,0,0,
  3,3,2,1,1, 5,3,1,0,1, 7,19,3,3,102,105,98,0,1,3,114,117,110,0,2,3,109,101,109,2,0,
  10,41,2, 28,0, 32,0,65,2,72,4,127,32,0,5, 32,0,65,1,107,16,1,32,0,65,2,107,16,1,106,11,11,
  10,0,32,0,16,0,32,0,16,1,11])`

// wasmProbe runs WebAssembly's API, as wasmChrome has Chrome answer.
const wasmProbe = `
var fibBytes = ` + wasmFib + `;
var out = [], ps = [];
function p(n, f) {
  try {
    var v = f();
    if (v && typeof v.then === "function") ps.push(v.then(function (r) { out.push(n + " => " + r); }, function (e) { out.push(n + " => rejected " + e.name + ": " + e.message); }));
    else out.push(n + " => " + v);
  } catch (e) { out.push(n + " => " + e.name + ": " + e.message); }
}
p("validate", function () { return WebAssembly.validate(fibBytes) + " " + WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1])); });
var logged = [];
var m = new WebAssembly.Module(fibBytes);
p("module", function () { return String(m) + " " + JSON.stringify(WebAssembly.Module.imports(m)) + " " + JSON.stringify(WebAssembly.Module.exports(m)); });
var inst = new WebAssembly.Instance(m, { env: { log: function (x) { logged.push(x); } } });
p("instance", function () { return String(inst) + " " + Object.keys(inst.exports) + " " + Object.isFrozen(inst.exports) + " " + Object.getPrototypeOf(inst.exports); });
p("call", function () { return inst.exports.run(20) + " logged " + logged + " name " + inst.exports.fib.name + " len " + inst.exports.fib.length + " same " + (inst.exports.fib === inst.exports.fib); });
p("args", function () { return inst.exports.fib("10") + " " + inst.exports.fib() + " " + inst.exports.fib(10.9); });
p("memory", function () { var mem = inst.exports.mem; var b = mem.buffer; return String(mem) + " " + b.byteLength + " " + (b === mem.buffer) + " grow " + mem.grow(1) + " old " + b.byteLength + " new " + mem.buffer.byteLength; });
p("no imports", function () { return new WebAssembly.Instance(m); });
p("bad import", function () { return new WebAssembly.Instance(m, { env: { log: 5 } }); });
p("bad module", function () { return new WebAssembly.Module(new Uint8Array([0,97,115,109,1,0,0,0,1])); });
p("throw through", function () { var i2 = new WebAssembly.Instance(m, { env: { log: function () { throw new Error("from js"); } } }); return i2.exports.run(1); });
p("Memory", function () { var mm = new WebAssembly.Memory({ initial: 1, maximum: 3 }); var r = [mm.buffer.byteLength, mm.grow(2), mm.buffer.byteLength]; try { mm.grow(1); } catch (e) { r.push(e.name + ": " + e.message); } return r.join(" "); });
p("Global", function () { var gl = new WebAssembly.Global({ value: "i32", mutable: true }, 42); gl.value = 7; var g64 = new WebAssembly.Global({ value: "i64" }, 5n); return gl.value + " " + gl.valueOf() + " " + typeof g64.value + " " + g64.value + " " + String(gl); });
p("Global immut", function () { var gl = new WebAssembly.Global({ value: "f32" }, 1.1); gl.value = 2; return gl.value; });
p("Table", function () { var t = new WebAssembly.Table({ element: "anyfunc", initial: 2 }); return t.length + " " + t.get(0) + " " + String(t); });
p("errors", function () { var e = new WebAssembly.RuntimeError("x"); return [e instanceof Error, e.name, e.message, Object.getPrototypeOf(WebAssembly.LinkError) === Error, WebAssembly.CompileError.name].join(); });
p("compile", function () { return WebAssembly.compile(fibBytes).then(function (mm) { return String(mm) + " " + (mm instanceof WebAssembly.Module); }); });
p("instantiate bytes", function () { return WebAssembly.instantiate(fibBytes, { env: { log: function () {} } }).then(function (r) { return Object.keys(r) + " " + r.instance.exports.fib(10); }); });
p("instantiate module", function () { return WebAssembly.instantiate(m, { env: { log: function () {} } }).then(function (r) { return String(r) + " " + r.exports.fib(11); }); });
p("compile bad", function () { return WebAssembly.compile(new Uint8Array([1,2,3,4])); });
p("streaming", function () { return WebAssembly.instantiateStreaming(fetch("fib.wasm"), { env: { log: function () {} } }).then(function (r) { return r.instance.exports.fib(12); }); });
p("streaming mime", function () { return WebAssembly.compileStreaming(new Response(fibBytes)); });
p("deep", function () { return inst.exports.fib(-1); });
`

// wasmChrome is what Chrome says to wasmProbe (bar its own error text
// for a truncated module, "reached end while decoding section length").
var wasmChrome = []string{
	"validate => true false",
	`module => [object WebAssembly.Module] [{"module":"env","name":"log","kind":"function"}] [{"name":"fib","kind":"function"},{"name":"run","kind":"function"},{"name":"mem","kind":"memory"}]`,
	"instance => [object WebAssembly.Instance] fib,run,mem true null",
	"call => 6765 logged 20 name 1 len 1 same true",
	"args => 55 0 55",
	"memory => [object WebAssembly.Memory] 65536 true grow 1 old 0 new 131072",
	"no imports => TypeError: WebAssembly.Instance(): Imports argument must be present and must be an object",
	`bad import => LinkError: WebAssembly.Instance(): Import #0 "env" "log": function import requires a callable`,
	"bad module => CompileError: WebAssembly.Module(): reached end",
	"throw through => Error: from js",
	"Memory => 65536 1 196608 RangeError: WebAssembly.Memory.grow(): Maximum memory size exceeded",
	"Global => 7 7 bigint 5 [object WebAssembly.Global]",
	"Global immut => TypeError: set WebAssembly.Global.value): Can't set the value of an immutable global.",
	"Table => 2 null [object WebAssembly.Table]",
	"errors => true,RuntimeError,x,true,CompileError",
	"deep => -1",
	"instantiate module => [object WebAssembly.Instance] 89",
	"streaming mime => rejected TypeError: Failed to execute 'compile' on 'WebAssembly': Incorrect response MIME type. Expected 'application/wasm'.",
	"compile => [object WebAssembly.Module] true",
	"instantiate bytes => module,instance 55",
	"compile bad => rejected CompileError: WebAssembly.compile(): expected magic word 00 61 73 6d, found 01 02 03 04 @+0",
	"streaming => 144",
}

func wasmSite(page string) *site {
	s := &site{pages: map[string]string{"https://e.com/": page,
		"https://e.com/probe.js": wasmProbe,
		"https://e.com/w.js": `importScripts("probe.js");
			setTimeout(function () { Promise.all(ps).then(function () { postMessage(out.join("\n")); }); }, 50);`,
	}}
	return s
}

// WebAssembly in a window and in a worker, as Chrome has it.
func TestWasm(t *testing.T) {
	s := wasmSite(`<script src="probe.js"></script><script>
		var done = false, workerSays = "";
		setTimeout(function () { Promise.all(ps).then(function () { done = true; }); }, 50);
		var w = new Worker("w.js");
		w.onmessage = function (e) { workerSays = e.data; };
		w.onerror = function (e) { workerSays = "error " + e.message; };
	</script>`)
	// (the module fetched, for instantiateStreaming)
	s.pages["https://e.com/fib.wasm"] = string(wasmBytes(t))
	z := scripted(t, s, "https://e.com/")
	for end := time.Now().Add(20 * time.Second); eval(t, z, `done && workerSays !== ""`) != "true"; {
		if time.Now().After(end) {
			t.Fatalf("not done: %s", strings.Join(z.Console(), "\n"))
		}
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	for _, where := range []string{"out.join('\\n')", "workerSays"} {
		got := eval(t, z, where)
		for _, w := range wasmChrome {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no %q in\n%s", where, w, got)
			}
		}
	}
}

// wasmBytes is wasmFib's bytes.
func wasmBytes(t *testing.T) []byte {
	var b []byte
	src := strings.TrimSuffix(strings.TrimPrefix(wasmFib, "new Uint8Array(["), "])")
	for _, f := range strings.FieldsFunc(src, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		n := 0
		for _, c := range f {
			n = n*10 + int(c-'0')
		}
		b = append(b, byte(n))
	}
	return b
}

// A module's loop is stopped as a script's is, when it runs too long.
func TestWasmStopped(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 200 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	// (func (export "spin") (loop br 0))
	z := scripted(t, onePage(`<script>
		var spin = new WebAssembly.Instance(new WebAssembly.Module(new Uint8Array([0,97,115,109,1,0,0,0,
			1,4,1,96,0,0, 3,2,1,0, 7,8,1,4,115,112,105,110,0,0, 10,9,1,7,0,3,64,12,0,11,11]))).exports.spin;
		var after = false;
		setTimeout(function () { spin(); }, 0);
		setTimeout(function () { after = true; }, 20);
	</script>`), "https://e.com/")
	waitJS(t, z, `after`)
	if all := strings.Join(z.Console(), "\n"); !strings.Contains(all, "too long") {
		t.Errorf("the spinning module wasn't stopped:\n%s", all)
	}
}

// A Go program built for js/wasm runs with Go's own wasm_exec.js: in a
// window (with its DOM) and in a worker.
func TestWasmGo(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a Go program")
	}
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go")
	execJS, err := os.ReadFile(filepath.Join(runtime.GOROOT(), "lib", "wasm", "wasm_exec.js"))
	if err != nil {
		t.Skip(err)
	}
	out := filepath.Join(t.TempDir(), "main.wasm")
	cmd := exec.Command(goTool, "build", "-o", out, "./testdata/gowasm")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "GOWORK=off", "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, b)
	}
	bin, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	run := `
		var go = new Go();
		WebAssembly.instantiateStreaming(fetch("main.wasm"), go.importObject).then(function (r) { go.run(r.instance); })
			.catch(function (e) { goDone("error " + e); });`
	s := &site{pages: map[string]string{
		"https://e.com/main.wasm":    string(bin),
		"https://e.com/wasm_exec.js": string(execJS),
		"https://e.com/": `<body><script src="wasm_exec.js"></script><script>
			var said = "", workerSaid = "";
			function goDone(s) { said = s; }
			` + run + `
			var w = new Worker("w.js");
			w.onmessage = function (e) { workerSaid = e.data; };
			w.onerror = function (e) { workerSaid = "error " + e.message; };
		</script>`,
		"https://e.com/w.js": `importScripts("wasm_exec.js");
			function goDone(s) { postMessage(s); }
			` + run,
	}}
	z := scripted(t, s, "https://e.com/")
	for end := time.Now().Add(60 * time.Second); eval(t, z, `said !== "" && workerSaid !== ""`) != "true"; {
		if time.Now().After(end) {
			t.Fatalf("no word from Go: %q, %q\n%s", eval(t, z, `said`), eval(t, z, `workerSaid`), strings.Join(z.Console(), "\n"))
		}
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		time.Sleep(20 * time.Millisecond)
	}
	if got, want := eval(t, z, `said`), "hello WASM,callback 42,slept,big 7,dom made in Go"; got != want {
		t.Errorf("in the window: %q, want %q", got, want)
	}
	if got, want := eval(t, z, `workerSaid`), "hello WASM,callback 42,slept,big 7"; got != want {
		t.Errorf("in the worker: %q, want %q", got, want)
	}
}

// TestWasmExceptions has scripts and modules throw to each other, against
// what Chrome makes of it.
func TestWasmExceptions(t *testing.T) {
	page, err := os.ReadFile("testdata/wasm/exceptions.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/wasm/exceptions.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, &site{pages: map[string]string{"https://example.com/": string(page)}}, "https://example.com/")
	waitJS(t, z, `o.textContent.includes("unhandled")`)
	got, w := strings.Split(eval(t, z, `o.textContent`), "\n"), strings.Split(strings.TrimSpace(string(want)), "\n")
	if len(got) != len(w) {
		t.Errorf("%d lines, not %d", len(got), len(w))
	}
	for i := range min(len(got), len(w)) {
		if got[i] != w[i] {
			t.Errorf("%s\nnot %s", got[i], w[i])
		}
	}
}

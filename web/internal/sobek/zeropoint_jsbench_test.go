package sobek

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The interpreter's own workloads (zeropoint), after what pages' scripts
// do most: objects made by constructors with many fields (a framework's
// tree nodes), methods called through prototypes, object literals and
// spread props, closures over arrays, maps and sets, strings and JSON.
var jsWorkloads = []struct{ name, src string }{
	{"fields", `
function Node(tag, key, props, mode) {
	this.tag = tag; this.key = key; this.elementType = null; this.type = null; this.stateNode = null;
	this.return = null; this.child = null; this.sibling = null; this.index = 0; this.ref = null;
	this.pendingProps = props; this.memoizedProps = null; this.updateQueue = null; this.memoizedState = null;
	this.dependencies = null; this.mode = mode; this.flags = 0; this.subtreeFlags = 0; this.deletions = null;
	this.lanes = 0; this.childLanes = 0; this.alternate = null;
}
var sum = 0;
for (var r = 0; r < 6; r++) {
	var prev = null;
	for (var i = 0; i < 60000; i++) {
		var n = new Node(i & 7, "k" + (i & 15), prev, 1);
		n.sibling = prev; n.index = i; n.flags |= 4;
		if (prev !== null) sum += prev.index + prev.tag + n.mode + (n.sibling === prev ? 1 : 0);
		prev = n;
	}
}
sum`},
	{"methods", `
class Shape { constructor(x, y) { this.x = x; this.y = y; } move(dx, dy) { this.x += dx; this.y += dy; return this; } area() { return 0; } }
class Rect extends Shape { constructor(x, y, w, h) { super(x, y); this.w = w; this.h = h; } area() { return this.w * this.h; } }
class Circle extends Shape { constructor(x, y, r) { super(x, y); this.r = r; } area() { return 3 * this.r * this.r; } }
class Tri extends Shape { constructor(x, y, b, h) { super(x, y); this.b = b; this.h = h; } area() { return this.b * this.h / 2; } }
var shapes = [];
for (var i = 0; i < 300; i++) shapes.push(i % 3 === 0 ? new Rect(i, i, 2, 3) : i % 3 === 1 ? new Circle(i, i, 2) : new Tri(i, i, 4, 2));
var t = 0;
for (var r = 0; r < 1500; r++) for (var j = 0; j < shapes.length; j++) t += shapes[j].move(1, -1).area() + shapes[j].x;
t`},
	{"literals", `
function props(i, extra) { return Object.assign({}, extra, {id: i, className: "c" + (i & 3), onClick: null, style: {color: "red", width: i}}); }
var out = 0;
for (var i = 0; i < 120000; i++) {
	var p = props(i, {title: "t", hidden: false});
	var q = {...p, key: i, children: [p.id, p.title]};
	out += q.style.width + q.children.length + (q.hidden ? 1 : 0) + Object.keys(q).length;
}
out`},
	{"closures", `
var data = [];
for (var i = 0; i < 2000; i++) data.push({v: i, label: "x" + i, on: i % 2 === 0});
var total = 0;
for (var r = 0; r < 150; r++) {
	total += data.filter(function (d) { return d.on; }).map(function (d) { return d.v * 2; }).reduce(function (a, b) { return a + b; }, 0);
	data.forEach(function (d, i) { if (i % 100 === 0) total += d.label.length; });
	total += data.findIndex(d => d.v === 1999 - r);
}
total`},
	{"collections", `
var m = new Map(), s = new Set(), hits = 0;
for (var r = 0; r < 30; r++) {
	for (var i = 0; i < 10000; i++) { m.set("k" + i, i); s.add(i * r); }
	for (var i = 0; i < 10000; i++) { if (m.get("k" + i) === i) hits++; if (s.has(i)) hits++; }
	m.clear();
}
hits`},
	{"charts", `
function linear(d0, d1, r0, r1) { var k = (r1 - r0) / (d1 - d0); var f = function (x) { return r0 + (x - d0) * k }; f.invert = function (y) { return d0 + (y - r0) / k }; return f }
function line(points, x, y) {
	var p = "";
	for (var i = 0; i < points.length; i++) { var q = points[i]; p += (i ? "L" : "M") + x(q.t).toFixed(2) + "," + y(q.v).toFixed(2) }
	return p
}
var series = [];
for (var s = 0; s < 6; s++) { var pts = []; for (var i = 0; i < 2000; i++) pts.push({t: i, v: Math.sin(i / 50 + s) * 100 + s * 10}); series.push(pts) }
var total = 0;
for (var r = 0; r < 5; r++) {
	series.forEach(function (pts) {
		var lo = Infinity, hi = -Infinity;
		for (var i = 0; i < pts.length; i++) { lo = Math.min(lo, pts[i].v); hi = Math.max(hi, pts[i].v) }
		var x = linear(0, pts.length - 1, 0, 800), y = linear(lo, hi, 400, 0);
		var ticks = []; for (var t = Math.ceil(lo / 20) * 20; t <= hi; t += 20) ticks.push({value: t, y: y(t), label: t.toLocaleString()});
		total += line(pts, x, y).length + ticks.length;
	});
}
total`},
	{"strings", `
var parts = [], json = 0;
for (var i = 0; i < 40000; i++) {
	var o = {id: i, name: "item" + i, tags: ["a", "b"], nested: {x: i / 2}};
	var str = JSON.stringify(o);
	json += JSON.parse(str).nested.x;
	parts.push(str.slice(1, 6).toUpperCase() + "-" + i.toString(16));
}
json + parts.join(",").length`},
}

// TestJSBench times the interpreter (zeropoint) on its own workloads
// (jsWorkloads), and with $ZEROPOINT_JSBENCH a directory holding Octane's
// base.js, richards.js, deltablue.js, raytrace.js, navier-stokes.js,
// splay.js and crypto.js and React 18's react.js and react-dom-server.js
// (UMD builds), those too: each in a runtime of its own, the best of
// three. Run with -run TestJSBench -v and $ZEROPOINT_JSBENCH_RUN=1
// ($ZEROPOINT_JSBENCH_ONLY the name of one of its own, to run just it).
func TestJSBench(t *testing.T) {
	if os.Getenv("ZEROPOINT_JSBENCH_RUN") == "" {
		t.Skip("$ZEROPOINT_JSBENCH_RUN not set")
	}
	dir := os.Getenv("ZEROPOINT_JSBENCH")
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	octane := func(file string, n int) (string, []string, string) {
		return file, []string{read("base.js"), read(file + ".js")}, `
var s = BenchmarkSuite.suites[BenchmarkSuite.suites.length - 1];
s.benchmarks.forEach(function (b) {
	if (b.Setup) b.Setup();
	for (var i = 0; i < ` + itoa(n) + `; i++) b.run();
	if (b.TearDown) b.TearDown();
});`
	}
	react := `
var e = React.createElement;
function Item(p) { return e("li", {className: "item" + (p.i % 3), title: "t" + p.i}, e("span", null, p.label), " ", e("b", null, p.i * 2)); }
function List(p) { var kids = []; for (var i = 0; i < p.n; i++) kids.push(e(Item, {key: i, i: i, label: "item " + i})); return e("ul", {id: "list"}, kids); }
var out = 0;
for (var r = 0; r < 8; r++) out += ReactDOMServer.renderToString(e("div", null, e("h1", null, "Results"), e(List, {n: 1500}))).length;
out`
	type work struct {
		name  string
		setup []string
		run   string
	}
	works := []work{}
	only := os.Getenv("ZEROPOINT_JSBENCH_ONLY")
	for _, w := range jsWorkloads {
		if only == "" || only == w.name {
			works = append(works, work{w.name, nil, w.src})
		}
	}
	if dir != "" {
		for _, o := range []struct {
			f string
			n int
		}{{"richards", 300}, {"deltablue", 300}, {"raytrace", 20}, {"navier-stokes", 8}, {"splay", 20}, {"crypto", 8}} {
			name, setup, run := octane(o.f, o.n)
			works = append(works, work{name, setup, run})
		}
		works = append(works, work{"react-ssr", []string{"var self = this, window = this;", read("react.js"), read("react-dom-server.js")}, react})
	}
	var total time.Duration
	for _, w := range works {
		best := time.Duration(1 << 62)
		for range 3 {
			r := New()
			r.Set("print", func(FunctionCall) Value { return Undefined() })
			for i, s := range w.setup {
				if _, err := r.RunString(s); err != nil {
					t.Fatalf("%s: setup %d: %v", w.name, i, err)
				}
			}
			start := time.Now()
			if _, err := r.RunString(w.run); err != nil {
				t.Fatalf("%s: %v", w.name, err)
			}
			best = min(best, time.Since(start))
		}
		total += best
		t.Logf("%-14s %8.1fms", w.name, float64(best.Microseconds())/1000)
	}
	t.Logf("%-14s %8.1fms", "total", float64(total.Microseconds())/1000)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

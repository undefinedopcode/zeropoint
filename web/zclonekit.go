package web

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Platform objects that builtin scripts make, in structured clones and
// messages: host.cloneKit(kind, C, out, in) has C's objects go as what
// out(object) gives (a list of plain values, buffers and host values),
// and come back, in whatever window or worker, as in(...it).

// cloneKit is one interface's.
type cloneKit struct{ out, in js.Value }

// kitRef is such an object on its way.
type kitRef struct {
	kind string
	vals []any
}

func (e *scriptEnv) setupCloneKits(host *js.Object) {
	host.Set("cloneKit", e.vm.ToValue(func(c js.Call) js.Value {
		if e.cloneKits == nil {
			e.cloneKits = map[string]*cloneKit{}
			e.kitProtos = map[*js.Object]string{}
		}
		if o := c.Arg(1).Object(); o != nil {
			kind, p := c.Arg(0).String(), o.Get("prototype").Object()
			e.cloneKits[kind], e.kitProtos[p] = &cloneKit{out: c.Arg(2), in: c.Arg(3)}, kind
		}
		return js.Undefined
	}))
}

// kitOut is o as a kit has it go; kitGoes is that, closed or not if it's
// moving.
func (e *scriptEnv) kitOut(o *js.Object) (kitRef, bool, error) { return e.kitGoes(o, false) }

func (e *scriptEnv) kitGoes(o *js.Object, moving bool) (kitRef, bool, error) {
	if d := imageDataOf(o); d != nil {
		return kitRef{kind: "ImageData", vals: []any{slices.Clone(e.imageBytes(d)), d.w, d.h, d.p3}}, true, nil
	}
	for p := o.Proto(); p != nil; p = p.Proto() {
		kind, ok := e.kitProtos[p]
		if !ok {
			continue
		}
		f, ok := assertFunction(e.cloneKits[kind].out)
		if !ok {
			break
		}
		v, err := f(js.Undefined, o.Value(), js.Bool(moving))
		l := v.Object()
		if err != nil || l == nil {
			return kitRef{}, false, err
		}
		r := kitRef{kind: kind}
		for i := range l.Len() {
			r.vals = append(r.vals, l.GetIndex(i).Export())
		}
		return r, true, nil
	}
	return kitRef{}, false, nil
}

func (e *scriptEnv) kitIn(r kitRef) (js.Value, error) {
	if r.kind == "ImageData" {
		if e.protos["ImageData"] == nil {
			return js.Undefined, &js.CloneError{What: "An ImageData"}
		}
		return e.newImageData(r.vals[1].(int), r.vals[2].(int), slices.Clone(r.vals[0].([]byte)), r.vals[3].(bool)).Value(), nil
	}
	k := e.cloneKits[r.kind]
	if k == nil {
		return js.Undefined, &js.CloneError{What: "A " + r.kind}
	}
	args := make([]js.Value, len(r.vals))
	for i, v := range r.vals {
		if b, ok := v.([]byte); ok {
			args[i] = e.vm.NewArrayBuffer(append([]byte(nil), b...)).Value()
		} else {
			args[i] = e.vm.ToValue(v)
		}
	}
	return e.call(k.in, js.Undefined, args...), nil
}

// scriptGeometryClones has the geometry interfaces' objects cloned: they
// go as their numbers.
const scriptGeometryClones = `(function (g) {
  "use strict";
  var host = g.__host;
  delete g.__host;
  if (!host || !host.cloneKit) return;
  var point = ["x", "y", "z", "w"], rect = ["x", "y", "width", "height"], m2 = ["a", "b", "c", "d", "e", "f"], m3 = [];
  for (var i = 1; i < 5; i++) for (var j = 1; j < 5; j++) m3.push("m" + i + j);
  function kit(name, out, back) { if (g[name]) host.cloneKit(name, g[name], out, back); }
  function of(keys) { return function (o) { return keys.map(function (k) { return o[k]; }); }; }
  function args(C) { return function () { return Reflect.construct(C, arguments); }; }
  ["DOMPoint", "DOMPointReadOnly"].forEach(function (n) { kit(n, of(point), args(g[n])); });
  ["DOMRect", "DOMRectReadOnly"].forEach(function (n) { kit(n, of(rect), args(g[n])); });
  ["DOMMatrix", "DOMMatrixReadOnly"].forEach(function (n) {
    var C = g[n];
    kit(n, function (m) { return of(m.is2D ? m2 : m3)(m); }, function () { return new C(Array.prototype.slice.call(arguments)); });
  });
  var Q = g.DOMQuad, P = g.DOMPoint;
  kit("DOMQuad", function (q) { return [q.p1, q.p2, q.p3, q.p4].reduce(function (l, p) { return l.concat(of(point)(p)); }, []); }, function () {
    var l = arguments, ps = [0, 4, 8, 12].map(function (i) { return new P(l[i], l[i + 1], l[i + 2], l[i + 3]); });
    return new Q(ps[0], ps[1], ps[2], ps[3]);
  });
})(globalThis);`

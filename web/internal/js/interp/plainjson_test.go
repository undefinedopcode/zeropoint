package interp

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// JSON and structured clones of plain objects, which go by their shapes,
// where that isn't all there is to it.
func TestPlainCopies(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`JSON.stringify({a:1,b:"x",c:[1,2.5,null,undefined],d:{},e:undefined,f(){},g:Symbol()})`, `{"a":1,"b":"x","c":[1,2.5,null,null],"d":{}}`},
		// (one that changes while it's written)
		{`{const o={a:{toJSON(){delete o.b;o.c=5;o.z=1;return 1}},b:2,c:3};JSON.stringify(o)}`, `{"a":1,"c":5}`},
		{`{const o={a:{toJSON(){o.c=9;return 1}},b:2,c:3};JSON.stringify(o)}`, `{"a":1,"b":2,"c":9}`},
		// (toJSON come and gone)
		{`{const r=[],o={a:1};r.push(JSON.stringify(o));Object.prototype.toJSON=()=>7;r.push(JSON.stringify(o));delete Object.prototype.toJSON;r.push(JSON.stringify(o));o.toJSON=()=>8;r.push(JSON.stringify(o));r.join()}`, `{"a":1},7,{"a":1},8`},
		{`{class A{toJSON(){return 3}};const r=[JSON.stringify([new A])];A.prototype.toJSON=null;r.push(JSON.stringify([new A]));r.join()}`, `[3],[{}]`},
		{`{const o={a:1};Object.defineProperty(o,"h",{value:2});Object.defineProperty(o,"g",{get(){return 3},enumerable:true});o[1]=4;JSON.stringify(o)}`, `{"1":4,"a":1,"g":3}`},
		// Reading.
		{`JSON.stringify(JSON.parse('{"a":1,"b":{"a":2,"b":[{"x":1},{"x":2},[]]},"a":3,"1":4,"__proto__":5,"\\u0061b":6,"":7}'))`, `{"1":4,"a":3,"b":{"a":2,"b":[{"x":1},{"x":2},[]]},"__proto__":5,"ab":6,"":7}`},
		{`{const o=JSON.parse('{"__proto__":{"x":1}}');Object.keys(o)+(Object.getPrototypeOf(o)===Object.prototype)}`, `__proto__true`},
		{`{let s='{';for(let i=0;i<300;i++)s+='"k'+i+'":'+i+',';const o=JSON.parse(s+'"k5":"x"}');Object.keys(o).length+" "+o.k5+" "+o.k299}`, `300 x 299`},
		{`JSON.stringify(JSON.parse('{"a":[1,{"b":2}],"c":"d"}',(k,v)=>k==="b"?v+1:v))`, `{"a":[1,{"b":3}],"c":"d"}`},
		{`{try{JSON.parse('{"a":1,"b"')}catch(e){e.name}}`, `SyntaxError`},
		// Clones.
		{`{const s={q:1},o={a:s,b:s,c:[s,,3],d:"x"};o.me=o;o.c.extra=o.c;const k=clone(o);[k!==o,k.a===k.b,k.c[0]===k.a,1 in k.c,k.c.length,k.me===k,k.c.extra===k.c,k.d].join()}`, `true,true,true,false,3,true,true,x`},
		{`{const a=[1,2,3];a.n=4;const k=clone([a,a]);k[0]===k[1]&&k[0].n===4&&JSON.stringify(k)}`, `[[1,2,3],[1,2,3]]`},
		{`{const k=clone([]);k.push(1);const z=clone(Array(3));JSON.stringify([k,z.length,0 in z])}`, `[[1],3,false]`},
		{`{const o={get a(){return 1},b:2};Object.defineProperty(o,"h",{value:2});o[3]=5;JSON.stringify(Object.getOwnPropertyDescriptors(clone(o)).a)+Object.keys(clone(o))}`, `{"value":1,"writable":true,"enumerable":true,"configurable":true}3,a,b`},
		// (changed by a getter in what's in it)
		{`{const o={x:{get y(){delete o.b;o.c=8;return 1}},b:2,c:3};const k=clone(o);JSON.stringify(k)}`, `{"x":{"y":1},"c":8}`},
		{`{const a=[{get y(){a.length=2;return 1}},2,3];const k=clone(a);k.length+JSON.stringify(k)+(2 in k)}`, `3[{"y":1},2,null]false`},
		{`{const a=Object.freeze([1,2]),k=clone(a);k.push(3);k.join()}`, `1,2,3`},
		{`{const k=clone([{a:1,b:2},{b:1,a:2},{a:3,b:4}]);k[0].c=1;JSON.stringify(k)}`, `[{"a":1,"b":2,"c":1},{"b":1,"a":2},{"a":3,"b":4}]`},
		{`{const m=new Map([[{a:1},"x"]]);m.set("self",m);const k=clone(m);k.get("self")===k&&[...k.keys()][0].a}`, `1`},
		{`{const e=new Error("x",{cause:5}),k=clone({e});k.e.message+k.e.cause}`, `x5`},
		{`{const b=new Uint8Array([1,2]),k=clone([b,b.buffer]);k[0].buffer===k[1]&&k[0].join()}`, `1,2`},
	} {
		if got := evalCloning(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func evalCloning(t *testing.T, src string) string {
	rt := New()
	rt.method(rt.Global, "clone", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v, err := rt.Clone(args[0], nil)
		if err != nil {
			t.Error(err)
		}
		return v, nil
	})
	v, err := rt.RunScript("test.js", src)
	if err != nil {
		return "throw: " + err.Error()
	}
	return show(rt, v)
}

package js

import (
	"fmt"
	"testing"
)

// opb are common operations, each n times: what a slow page is made of.
var opb = []struct{ name, body string }{
	{"plain", `function add(a,b){return a+b} for(let i=0;i<n;i++)add(1,2)`},
	{"arguments", `function f(){return arguments[0]+arguments.length}for(let i=0;i<n;i++)f(1,2)`},
	{"argumentsNamed", `function f(a,b){return arguments[0]+arguments.length}for(let i=0;i<n;i++)f(1,2)`},
	{"applyArguments", `function add(a,b){return a+b} function w(){return add.apply(this,arguments)}for(let i=0;i<n;i++)w(1,2)`},
	{"applyArray", `function add(a,b){return a+b} let a=[1,2];for(let i=0;i<n;i++)add.apply(null,a)`},
	{"spread", `function add(a,b){return a+b} let a=[1,2];for(let i=0;i<n;i++)add(...a)`},
	{"rest", `function f(...a){return a.length};for(let i=0;i<n;i++)f(1,2)`},
	{"closure", `for(let i=0;i<n;i++)(function(x){return x+i})(1)`},
	{"pushpop", `let a=[];for(let i=0;i<n;i++){a.push(i);a.pop()}`},
	{"shift", `let a=[1,2,3];for(let i=0;i<n;i++)a.push(a.shift())`},
	{"slice", `let a=[1,2,3,4,5,6];for(let i=0;i<n;i++)a.slice(1)`},
	{"concat", `let a=[1,2,3];for(let i=0;i<n;i++)a.concat([4])`},
	{"split", `for(let i=0;i<n;i++)'3|1|4|0|2'.split('|')`},
	{"newArray", `for(let i=0;i<n;i++)[i,2,3]`},
	{"newObj", `for(let i=0;i<n;i++)({a:i,b:2,c:3})`},
	{"charCodeAt", `let s='hello world abcdefgh',x=0;for(let i=0;i<n;i++)x^=s.charCodeAt(i%20)`},
	{"fromCharCode", `let s='';for(let i=0;i<n;i++)s+=String.fromCharCode(i&127)`},
	{"bigint", `let x=1n;for(let i=0;i<n;i++)x=BigInt.asUintN(64,x*6364136223846793005n+1n)`},
}

func BenchmarkOps(b *testing.B) {
	for _, o := range opb {
		b.Run(o.name, func(b *testing.B) {
			r := New()
			b.ReportAllocs()
			if _, err := r.RunScript("x", fmt.Sprintf(`(function(n){%s})(%d)`, o.body, b.N)); err != nil {
				b.Fatal(err)
			}
		})
	}
}

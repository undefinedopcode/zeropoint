package interp

import "testing"

// Arrays made by map, Array.from and join, whose loops read plain elements
// without asking the prototypes, and know how long they'll be.
func TestArraysFilled(t *testing.T) {
	for _, c := range [][2]string{
		// Cycles join as nothing, and a throw leaves nothing being joined.
		{`let a=[1,2]; a.push(a,3); a.join()+"|"+a.join("-")`, "1,2,,3|1-2--3"},
		{`let a=[1,{toString(){throw 1}}]; try{a.join()}catch(e){}; a[1]=2; a.join()`, "1,2"},
		{`let a=[1,{toLocaleString(){throw 1}}]; try{a.toLocaleString()}catch(e){}; a[1]=2; a.join()`, "1,2"},
		{`let b=[7]; let a=[{toString(){return b.join()+"!"}},b]; a.join()`, "7!,7"},
		{`["é","ÿ","z"].join("·")+["a","€"].join("-")+["x".repeat(300),"€"].join("").length`, "é·ÿ·za-€301"},
		// Holes, prototypes' elements, and arrays changed on the way.
		{`let n=0; [1,,3].map(x=>(n++,x)); let m=[1,,3].map(x=>x); n+" "+(1 in m)+" "+m.length`, "2 false 3"},
		{`let a=[1,2,3,4]; a.map((x,i)=>{if(i==0)a.length=2;return x}).length+" "+Object.keys(a.map(x=>x))`, "4 0,1"},
		{`let a=[1,2,3]; let s=""; a.forEach((x,i)=>{if(i==0){delete a[1];a[2]="z"} s+=x}); s`, "1z"},
		{`let a=[1,2]; Object.defineProperty(a,0,{get(){return "g"}}); a.map(x=>x).join()`, "g,2"},
		{`let p=[]; let x=new Proxy([1,2],{get(t,k){p.push("g"+String(k));return t[k]},has(t,k){p.push("h"+k);return k in t}}); [].forEach.call(x,()=>{}); p.join()`, "glength,h0,g0,h1,g1"},
		{`Array.prototype[1]="P"; let r=[1,,3].map(x=>x).join()+Array.from({length:3}).join(); delete Array.prototype[1]; r`, "1,P,3,,"},
		{`Object.prototype[1]="O"; let r=Array.from({length:3}).join(); delete Object.prototype[1]; r`, ",O,"},
		// Array.from of things with a length.
		{`let s={length:4,0:"a"}; Array.from(s,(x,i)=>{if(i==1)s[2]="late";return x}).join()`, "a,,late,"},
		{`let k=Array.from({length:100},(_,i)=>i<70?i:i<90?i+.5:"s"); k.length+" "+k[69]+" "+k[70]+" "+k[99]+" "+Object.keys(k).length`, "100 69 70.5 s 100"},
		{`let a; Array.from({length:3},function(x,i){if(i==0)a=arguments;}); a[0]+" "+a[1]+" "+a.length`, "undefined 0 2"},
		{`try{Array.from({length:2**32})}catch(e){e.name+": "+e.message}`, "RangeError: Invalid array length"},
		{`let a=new Array(200); for(let i=0;i<150;i++)a[i]=i; a[149]+" "+a.length+" "+(150 in a)+" "+a.indexOf(149)`, "149 200 false 149"},
		{`let a=new Array(5); a[0]=1; a.push(2); a.length+" "+a[5]+" "+(4 in a)`, "6 2 false"},
	} {
		if got := eval(t, c[0]); got != c[1] {
			t.Errorf("%s\n\tis %q, want %q", c[0], got, c[1])
		}
	}
}

package interp

import (
	"strings"
	"testing"
)

// Templates' pieces are joined at once: in order, converted one by one.
func TestTemplatesJoined(t *testing.T) {
	long := "`" + strings.Repeat("a${1}", 100) + "`"
	for _, c := range [][2]string{
		{"`${1}`+typeof `${1}`", "1string"},
		{"`${''}`.length+`${''}${''}`.length", "0"},
		{"`${-0} ${1.5} ${NaN} ${1e21} ${2**31} ${-7}|${null},${undefined},${true},${12n}`", "0 1.5 NaN 1e+21 2147483648 -7|null,undefined,true,12"},
		{"let l=[]; const o=n=>({toString(){l.push('s'+n);return n}}), f=n=>(l.push('f'+n),o(n)); `${f(1)}-${f(2)}`+l", "1-2f1,s1,f2,s2"},
		{"let l=''; try{`${l+='a'}${Symbol()}${l+='b'}`}catch(e){l+=e.message}; l", "aCannot convert a Symbol value to a string"},
		{"let x='q'; x=`${x}${x}${x='z'}${x}`; x", "qqzz"},
		{"let x=3; x=`<${x}>${x+1}`; x", "<3>4"},
		{"`é${'ÿ'}${1}€${2}é${'x'}`+`${'€'}a`.length", "éÿ1€2éx2"},
		{"`${'x'.repeat(2000)}${'y'}${3}${'z'.repeat(1020)}${'w'.repeat(10)}€${4}`.replace(/(.)\\1+/g,(m,c)=>c+m.length)", "x2000y3z1020w10€4"},
		{"let r='ab'; for(let i=0;i<40;i++)r+='c'; `${r}|${r}`.length", "85"},
		{"let s=''; for(let i=0;i<5000;i++)s=`${s}${i%10}`; s.length+s.slice(0,12)+s.slice(-3)", "5000012345678901789"},
		{long + ".length", "200"},
		{"function* g(){return `a${yield 1}b${yield 2}c`} let i=g(); i.next(); i.next('X'); i.next('Y').value", "aXbYc"},
		{"`a${`b${`c${1}`}d${2}`}e`", "abc1d2e"},
		{"`${[1,2].map(k=>`<${k}>`).join('')}${(a=>`(${a})`)(5)}`", "<1><2>(5)"},
		{"let s='x'.repeat(2**28); try{for(;;)s=`${s}${s}`}catch(e){e.name+e.message}", "RangeErrorInvalid string length"},
		{"let s='x'.repeat(2**20); try{for(;;)s+=s}catch(e){e.name+e.message+s.length}", "RangeErrorInvalid string length268435456"},
		{"let s='x'.repeat(2**28); try{s.concat(s)}catch(e){e.name+e.message}", "RangeErrorInvalid string length"},
		{"'x'.repeat(2**29-24).length", "536870888"},
		{"try{'x'.repeat(2**29-23)}catch(e){e.name+e.message}", "RangeErrorInvalid string length"},
		{"''.repeat(2**40).length+'é€'.repeat(3)+'ab'.repeat(0)+'ab'.repeat(1)", "0é€é€é€ab"},
		{"let b=0; for(const u of ['a','abc','é€','x'.repeat(700),'y'.repeat(1500)])for(const n of [1,2,3,7,341,342,343,1024,1025,2051]){let s=''; for(let i=0;i<n;i++)s+=u; if(s!==u.repeat(n)||u.repeat(n).length!=u.length*n)b++}; b", "0"},
		{"'7'.padStart(4,'abc')+'7'.padEnd(9,'é€')+'x'.padStart(5000,'abc').slice(-5)+'x'.padEnd(5000).length", "abc77é€é€é€é€abcax5000"},
		{"let o={}; o[`k${1}`]=7; o.k1+`${'k'}1`.length", "9"},
	} {
		if got := eval(t, c[0]); got != c[1] {
			t.Errorf("%.120s\n\tis %.200q, want %q", c[0], got, c[1])
		}
	}
}

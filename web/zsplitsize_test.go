package web

import (
	"testing"
	"time"
)

// What columns part is offset by its first piece, as large as what's round
// all of them, and as tall inside as they are together (as Chrome's).
func TestSizesAcrossColumns(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><style>body{margin:0}.c{columns:2;column-gap:10px;width:210px;height:100px;position:relative}i{display:block;height:20px}</style>
<div class=c><div id=a style="margin-top:14px;border:3px solid;padding:2px"><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i></i><i id=b></i></div><div id=w style="height:20px"></div></div>`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	if v := eval(t, z, `["a", "b", "w"].map(i => { const e = document.getElementById(i);
		return [e.offsetLeft, e.offsetTop, e.offsetWidth, e.offsetHeight, e.clientHeight, e.scrollHeight, [...e.getClientRects()].map(r => r.height).join("+")].join() }).join(" ")`); v != "0,14,320,100,204,204,86+100+24 115,99,200,100,20,20,1+19 220,24,100,20,20,20,20" {
		t.Error(v)
	}
}

package web

import (
	"strings"
	"testing"
	"time"
)

// setHTML and its kin keep what their sanitizer allows, and
// configurations read back as Chrome's do (all recorded there).
func TestSanitizer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=h></div>`), "https://e.com/")
	run := func(src, want string) {
		t.Helper()
		if got := eval(t, z, src); got != want {
			t.Errorf("%s\n got %s\nwant %s", src, got, want)
		}
	}
	set := func(html, opts string) string {
		return `(function(){var d=document.createElement("div");d.setHTML(` + "`" + html + "`" + opts + `);return d.innerHTML})()`
	}
	run(set(`<p onclick=x() id=a title=t>a<script>1<\/script>b<!--c--></p><iframe></iframe>`, ""), `<p title="t">ab</p>`)
	run(set(`<a href=" JaVa	script:x">a</a><a href=/b>b</a>`, ""), `<a>a</a><a href="/b">b</a>`)
	run(set(`<b>1<i data-x=1 onclick=y>2</i></b><script>3<\/script>`, `,{sanitizer:{replaceWithChildrenElements:["b"]}}`), `1<i data-x="1">2</i>`)
	run(set(`<b data-x=1 onclick=y>2</b>`, `,{sanitizer:{attributes:[],dataAttributes:true}}`), `<b data-x="1">2</b>`)
	run(set(`<svg><a href="javascript:1"><set attributeName=href to=x /></a></svg>`, `,{sanitizer:{}}`), `<svg><a><set to="x"></set></a></svg>`)
	run(`(function(){var d=document.createElement("div");d.innerHTML="<i>m</i>";var i=d.firstChild;i.beforeHTML("<b>1</b>");i.afterHTML("2");d.prependHTML("0");d.appendHTML("<script>z<\/script>3");i.replaceWithHTML("<u>m</u>");return d.innerHTML})()`, `0<b>1</b><u>m</u>23`)
	run(`(function(){var d=document.createElement("div");d.setHTMLUnsafe("<b onclick=x>1</b>",{sanitizer:{removeElements:["i"]}});return d.innerHTML})()`, `<b onclick="x">1</b>`)
	run(`Document.parseHTML("<title>t</title><p onclick=x>a<script>b<\/script>").documentElement.outerHTML`, `<html><head><title>t</title></head><body><p>a</p></body></html>`)
	run(`(function(){var s=new Sanitizer({elements:["p",{name:"a",attributes:["href"]}],attributes:["id"]});return s.allowElement("b")+" "+s.removeAttribute("id")+" "+s.removeElement("zz")+" "+s.setComments(true)+JSON.stringify(s.get())})()`,
		`true true false false{"attributes":[],"comments":true,"dataAttributes":true,"elements":[{"name":"a","namespace":"http://www.w3.org/1999/xhtml","attributes":[{"name":"href","namespace":null}]},{"name":"b","namespace":"http://www.w3.org/1999/xhtml","removeAttributes":[]},{"name":"p","namespace":"http://www.w3.org/1999/xhtml","removeAttributes":[]}],"javascriptURLs":true,"removeProcessingInstructions":[]}`)
	run(`(function(){try{h.setHTML("",{sanitizer:{elements:["a"],removeElements:["b"]}})}catch(e){return String(e)}})()`, `TypeError: Failed to execute 'setHTML' on 'Element': Invalid Sanitizer configuration.`)
}

// <?target data?> in markup is a processing instruction (but not <?xml).
func TestMarkupInstructions(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<?a b="c>d"?>e`, `7:a:b="c|<?a b="c?>d"?&gt;e`},
		{`<?A x>y`, `7:A:x|<?A x?>y`},
		{`<?a`, `-|`},
		{`<?xml version="1.0"?>a`, `8:undefined:?xml version="1.0"?|<!--?xml version="1.0"?-->a`},
		{`<?1a x?>y`, `8:undefined:?1a x?|<!--?1a x?-->y`},
	} {
		src := "(function(){var d=document.createElement('div');d.innerHTML=`" + c[0] + "`;var n=d.firstChild;return (n?n.nodeType+':'+n.target+':'+n.data:'-')+'|'+d.innerHTML})()"
		if got := eval(t, z, src); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}

// Images in markup, the page's or a script's, have their load and error
// events, and the window's load waits for them; copies load too, lazy
// ones no one shows don't.
func TestMarkupImageEvents(t *testing.T) {
	const px = `data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAACAkQBADs=`
	z := scripted(t, onePage(`<!doctype html><body><script>var out=[];function L(x){out.push(x)}addEventListener("load",function(){L("window")})</script>
<img src="`+px+`" onload="L('p-load'+this.offsetWidth)"><img src="data:image/png," onerror="L('p-err')"><div id=t></div>
<script>t.innerHTML='<img src="`+px+`" onload="L(1)"><img src="data:image/png," onerror="L(2)">';
var q=document.createElement("div");q.innerHTML='<img src="`+px+`" onload="L(3)">';q.firstChild.cloneNode().onload=function(){L("clone")};
var u=document.createElement("div");u.innerHTML='<img loading=lazy src="`+px+`#l" onload="L(4)"><template><img src="`+px+`" onload="L(5)"></template><img srcset="" onerror="L(6)">'</script>`), "https://e.com/")
	got := strings.Split(eval(t, z, `out.join()`), ",")
	if len(got) == 0 || got[len(got)-1] != "window" {
		t.Errorf("events: %q", got)
	}
	have := map[string]bool{}
	for _, x := range got {
		have[x] = true
	}
	for _, x := range []string{"p-load1", "p-err", "1", "2", "3"} {
		if !have[x] {
			t.Errorf("no %s in %q", x, got)
		}
	}
	if have["4"] || have["5"] || have["6"] {
		t.Errorf("too many: %q", got)
	}
}

// A selection's text has the line breaks its boxes do, as Chrome's.
func TestSelectionBreaks(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=h></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`<p>abc</p><p>def</p>`, "abc\n\ndef"},
		{`<div>a</div><div>b</div>`, "a\nb"},
		{`a<br>b`, "a\nb"},
		{`<table><tr><td>1<td>2<tr><td>3<td>4</table>`, "1\t2\n3\t4"},
		{`<pre>a  b` + "\n" + `c</pre>`, "a  b\nc"},
		{`<div>a<span style=display:none>no</span>b</div>`, "ab"},
		{`<div style=text-transform:uppercase>abc</div>`, "ABC"},
		{`<div style=user-select:none>zz</div><div>k</div>`, "k"},
		{`<div><div><p>a</p></div></div><p>b</p>`, "a\n\nb"},
	} {
		if got := eval(t, z, "(function(){h.innerHTML=`"+c[0]+"`;var s=getSelection();s.selectAllChildren(h);return s.toString()})()"); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}

func TestCustomHighlights(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>::highlight(foo){color:red;background-color:blue}</style><body style="margin:0;font:20px monospace"><div id=h>hello world</div>`), "https://e.com/")
	if got := eval(t, z, `(function(){var r=new Range;r.setStart(h.firstChild,0);r.setEnd(h.firstChild,5);var l=new Highlight(r);CSS.highlights.set("foo",l);
var p=CSS.highlights.highlightsFromPoint(5,10);
return [CSS.highlights.size,l.size,l.type,l.priority,l.has(r),getComputedStyle(h,"::highlight(foo)").color,p.length,p[0]&&p[0].highlight===l,CSS.highlights.highlightsFromPoint(100,10).length].join()})()`); got != "1,1,highlight,0,true,rgb(255, 0, 0),1,true,0" {
		t.Error(got)
	}
	if got := eval(t, z, `(function(){try{new Highlight(1)}catch(e){return String(e)}})()`); got != "TypeError: Failed to construct 'Highlight': parameter 1 is not of type 'AbstractRange'." {
		t.Error(got)
	}
}

// A setTimeout of nothing comes after what was queued before it.
func TestTimerAfterEvents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><input id=i value=abc><script>var out=[];
setTimeout(function(){out.push("t0");document.addEventListener("selectionchange",function(){out.push("sel")});i.addEventListener("select",function(){out.push("select")});i.setSelectionRange(0,2);setTimeout(function(){out.push("t1")},0)},0)</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 3e8)
	if got := eval(t, z, `out.join()`); !strings.HasSuffix(got, "t1") || !strings.Contains(got, "select") {
		t.Error(got)
	}
}

// The smallest GIFs, which image/gif refuses, load as in browsers.
func TestLooseGIFs(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `window.r=[];["R0lGODlhAQABAAAAACwAAAAAAQABAAACAkQBADs=","R0lGODlhAQABAAAAACw=","R0lGODlhAQABAAD/ACwAAAAAAQABAAACADs=","R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==","R0lGODlhAQABAAAAACwAAAAAAQABAAA=","R0lGODlhAgABAJEAAP8AAAD/AAAA/////ywAAAAAAgABAAACAgQ="].forEach(function(s,i){
var m=new Image;m.onload=function(){var x=document.createElement("canvas").getContext("2d");x.drawImage(m,0,0);r[i]=m.width+":"+[].join.call(x.getImageData(0,0,1,1).data)};m.onerror=function(){r[i]="error"};m.src="data:image/gif;base64,"+s});1`)
	for i := 0; i < 50 && eval(t, z, `r.filter(String).length`) != "6"; i++ {
		time.Sleep(10 * time.Millisecond)
		z.Settle(testText, 800, 600, 1e8)
	}
	if got := eval(t, z, `r.join(" ")`); got != "1:0,0,0,255 error 1:0,0,0,0 1:0,0,0,0 1:0,0,0,0 2:255,0,0,255" {
		t.Error(got)
	}
}

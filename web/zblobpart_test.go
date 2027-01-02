package web

import (
	"testing"
	"time"
)

// A blob: URL is its partition's: a frame on another site of the same
// origin's can't read it or revoke it, and one on its own site can.
func TestBlobPartitions(t *testing.T) {
	frame := `<script>function w(src){
var u=URL.createObjectURL(new Blob(["page's"])),k=new Worker(URL.createObjectURL(new Blob(["onmessage=async e=>{try{postMessage(['worker got '+await(await fetch(e.data)).text(),URL.createObjectURL(new Blob([\"worker's\"]))])}catch(x){postMessage(['worker '+x])}}"])));
k.onmessage=async e=>{src.postMessage(e.data[0],"*");try{src.postMessage("page got "+await(await fetch(e.data[1])).text(),"*")}catch(x){src.postMessage("page "+x,"*")}};k.postMessage(u)}
function b(src){var c=new BroadcastChannel("x");c.onmessage=e=>src.postMessage(e.data,"*");new Worker(URL.createObjectURL(new Blob(["navigator.locks.request('k',()=>{new BroadcastChannel('x').postMessage('heard');return new Promise(()=>{})})"])));setTimeout(()=>navigator.locks.query().then(q=>src.postMessage(q.held.length+" held","*")),400)}
onmessage=async e=>{if(e.data.startsWith("make ")){var k=new Worker(e.data.slice(5));k.onmessage=m=>e.source.postMessage(m.data,"*");k.onerror=()=>e.source.postMessage("no worker","*");return}if(e.data=="worker")return w(e.source);if(e.data=="channel")return b(e.source);var r;try{r=await(await fetch(e.data)).text()}catch(x){r=x.name}URL.revokeObjectURL(e.data);e.source.postMessage(r,"*")}</script>`
	s := &site{pages: map[string]string{
		"https://a.com/":    `<iframe id=f src="/in"></iframe><iframe id=g src="https://b.com/mid"></iframe><iframe id=h srcdoc="` + `<script>parent.made=URL.createObjectURL(new Blob(['from srcdoc']))</script>` + `"></iframe><script>var L=[];onmessage=e=>L.push(e.data)</script>`,
		"https://a.com/in":  frame,
		"https://b.com/mid": `<iframe src="https://a.com/in"></iframe><script>onmessage=e=>{if(e.source===parent)frames[0].postMessage(e.data,"*");else parent.postMessage(e.data,"*")}</script>`,
	}}
	z := scripted(t, s, "https://a.com/")
	wait := func(want string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 50*time.Millisecond)
			if eval(t, z, "L.join()") == want {
				return
			}
		}
		t.Fatalf("got %s, want %s", eval(t, z, "L.join()"), want)
	}
	eval(t, z, `var u=URL.createObjectURL(new Blob(["mine"]));g.contentWindow.postMessage(u,"*");1`)
	wait("TypeError")
	eval(t, z, `L.length=0;var wu=URL.createObjectURL(new Blob(["postMessage('ran')"]));g.contentWindow.postMessage("make "+wu,"*");1`)
	wait("no worker")
	eval(t, z, `L.length=0;f.contentWindow.postMessage("make "+wu,"*");1`)
	wait("ran")
	eval(t, z, `L.length=0;L.push("TypeError");1`)
	eval(t, z, `fetch(u).then(r=>r.text()).then(x=>{L.push(x);f.contentWindow.postMessage(u,"*")});1`)
	wait("TypeError,mine,mine")
	eval(t, z, `fetch(u).catch(()=>L.push("gone")).then(()=>fetch(made)).then(r=>r.text()).then(x=>L.push(x));1`)
	wait("TypeError,mine,mine,gone,from srcdoc")
	// (a worker's are its page's, in a frame of another site too)
	eval(t, z, `L.length=0;g.contentWindow.postMessage("worker","*");1`)
	wait("worker got page's,page got worker's")
	eval(t, z, `L.length=0;g.contentWindow.postMessage("channel","*");1`)
	wait("heard,1 held")
	if got := eval(t, z, `var d=new DataTransfer(),l=d.files;d.items.add(new File(["x"],"n"));l.length+l[0].name+(d.files===l)+(d.items.clear(),l.length+typeof l[0])`); got != "1ntrue0undefined" {
		t.Errorf("a list of files: %s", got)
	}
}

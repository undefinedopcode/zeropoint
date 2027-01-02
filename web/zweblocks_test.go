package web

import (
	"testing"
	"time"
)

// Locks are shared by an origin's windows, frames and workers, given out in
// the order they're asked for, and let go of when who has one goes.
func TestWebLocksShared(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<iframe id=f src="/b"></iframe><script>var L=[];
var w=new Worker(URL.createObjectURL(new Blob(["navigator.locks.request('a',()=>{postMessage('worker has it');return new Promise(()=>{})})"])));
w.onmessage=e=>L.push(e.data)</script>`,
		"https://e.com/b": `<script>function go(){navigator.locks.request("a",l=>{parent.L.push("frame has "+l.name);return new Promise(r=>self.done=r)}).then(()=>parent.L.push("frame done"))}</script>`,
	}}
	z := scripted(t, s, "https://e.com/")
	z2 := scripted(t, &site{pages: map[string]string{"https://e.com/": `<script>var L=[]</script>`}}, "https://e.com/")
	wait := func(z *Zero, want string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 50*time.Millisecond)
			if eval(t, z, "L.join()") == want {
				return
			}
		}
		t.Fatalf("got %s, want %s", eval(t, z, "L.join()"), want)
	}
	wait(z, "worker has it")
	eval(t, z, `f.contentWindow.go();navigator.locks.request("a",{ifAvailable:true},l=>{L.push("now "+l)});1`)
	wait(z, "worker has it,now null")
	eval(t, z2, `navigator.locks.request("a",()=>{L.push("other tab")});navigator.locks.query().then(q=>L.push(q.held.length+" held "+q.pending.length+" waiting "+new Set(q.held.concat(q.pending).map(l=>l.clientId)).size));1`)
	wait(z2, "1 held 2 waiting 3")
	eval(t, z, `w.terminate();1`)
	wait(z, "worker has it,now null,frame has a")
	eval(t, z, `var n=f.contentWindow.navigator,D=f.contentWindow.DOMException;f.remove();n.locks.request("b",()=>{}).catch(e=>L.push(e.name+(e instanceof D)));1`)
	wait(z, "worker has it,now null,frame has a,InvalidStateErrortrue")
	wait(z2, "1 held 2 waiting 3,other tab")
}

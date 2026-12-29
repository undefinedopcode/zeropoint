package web

import (
	"testing"
	"time"
)

// Frames with loading=lazy wait till they're within 2500px of what shows;
// what a frame shows, its load events and the history are as Chrome 159
// has them.
func TestLazyFrames(t *testing.T) {
	p := "<p>s"
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/one": p, "https://e.com/two": p, "https://e.com/three": p, "https://e.com/four": p, "https://e.com/five": p,
		"https://e.com/near": p, "https://e.com/shut": p, "https://e.com/none": p,
		"https://e.com/": `<!doctype html><body style="margin:0"><script>L=[];onload=()=>L.push('LOAD')</script>
<iframe loading=lazy src=/near onload="L.push('near')" style="position:absolute;top:2900px"></iframe>
<iframe loading=lazy srcdoc=x onload="L.push('doc')" style="position:absolute;top:9000px"></iframe>
<iframe loading=lazy src=/none onload="L.push('none')" style="display:none"></iframe>
<details><iframe loading=lazy src=/shut onload="L.push('shut')"></iframe></details>
<div style="height:9000px"></div><iframe id=f loading=lazy src=/one style="height:100px"></iframe>
<script>f.onload=()=>L.push('load '+f.contentWindow.location.pathname);
st=()=>{const r=L.join()+' h'+history.length+' '+f.contentWindow.location.href;L=[];return r}</script>`}}, "https://e.com/")
	step := func(what, do, want string) {
		t.Helper()
		if do != "" {
			eval(t, z, do+";0")
		}
		z.Settle(testText, 800, 600, 2*time.Second)
		if got := eval(t, z, `st()`); got != want {
			t.Errorf("%s: %s\nwant %s", what, got, want)
		}
	}
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `L.splice(0).sort().join()`); got != "LOAD,doc,near" {
		t.Errorf("loaded %s", got)
	}
	step("far", "", " h1 about:blank")
	step("set while it waits", `f.src='/two'`, " h1 about:blank")
	step("made eager", `f.loading='eager'`, "load /two h1 https://e.com/two")
	step("another, lazily", `f.loading='lazy';f.src='/three'`, " h1 https://e.com/two")
	step("scrolled to", `scrollTo(0,9000)`, "load /three h2 https://e.com/three")
	step("scrolled away", `scrollTo(0,0);f.src='/four'`, " h2 https://e.com/three")
	step("sent elsewhere", `f.contentWindow.location.href='/five'`, "load /five h3 https://e.com/five")
	step("(for good)", `scrollTo(0,9000)`, " h3 https://e.com/five")
	step("the same again", `f.contentWindow.location.href='/five'`, "load /five h3 https://e.com/five")
	step("blank", `f.src='about:blank'`, "load blank h4 about:blank")
	step("blank again", `f.src='about:blank'`, "load blank h4 about:blank")
}

// What's in a closed <details> isn't seen.
func TestObserveSkipped(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><details id=d><summary>s</summary><p id=p>text</details><script>
L=[];new IntersectionObserver(es=>es.forEach(e=>L.push([e.isIntersecting,e.boundingClientRect.width>0]))).observe(p)</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 2*time.Second)
	eval(t, z, `d.open=true;0`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, z, `L.join(' ')`); got != "false,false true,true" {
		t.Errorf("seen %s", got)
	}
}

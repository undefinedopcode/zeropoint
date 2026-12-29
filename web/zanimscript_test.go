package web

import "testing"

// animLog logs the events of animations and transitions, with how far
// they were in.
const animLog = `var log=[]; "animationstart animationiteration animationend animationcancel transitionrun transitionstart transitionend transitioncancel".split(" ").forEach(function(t){ document.addEventListener(t, function(e){ log.push(t.replace("animation","a-").replace("transition","t-")+e.elapsedTime.toFixed(1)) }) });
function frames(n, f){ requestAnimationFrame(function(){ n>1 ? frames(n-1, f) : f() }) }
`

// What a script does to animations is told of as Chrome does: by the
// phases gone through since the last frame, an animation nobody saw not at
// all, a transition nobody saw all the same.
func TestAnimEventsByPhase(t *testing.T) {
	const page = `<style>@keyframes k{from{left:0}to{left:9px}} div{position:relative;left:0}</style><div id=x></div><script>` + animLog + `var out; function run(f){ log=[]; out=undefined; x.style.cssText=""; frames(2, function(){ f(); getComputedStyle(x).left; frames(3, function(){ out=log.join() }) }) }</script>`
	z := scripted(t, onePage(page), "https://e.com/")
	for _, c := range []struct{ name, do, want string }{
		{"unseen animation", `x.style.animation="k 9s"; getComputedStyle(x).left; x.style.animation=""`, ""},
		{"unseen transition", `x.style.transition="left 9s"; getComputedStyle(x).left; x.style.left="9px"; getComputedStyle(x).left; x.style.left="0px"`, "t-run0.0,t-start0.0,t-cancel0.0"},
		{"negative delay", `x.style.transition="left 9s linear -1s"; getComputedStyle(x).left; x.style.left="9px"; getComputedStyle(x).left; x.style.transition="none"`, "t-run1.0,t-start1.0,t-cancel1.0"},
		{"finished at once", `x.style.animation="k 9s 2"; x.getAnimations()[0].finish()`, "a-start0.0,a-end18.0"},
		{"cancelled and played", `x.style.animation="k 9s"; var a=x.getAnimations()[0]; a.cancel(); a.play()`, "a-start0.0"},
	} {
		eval(t, z, `run(function(){`+c.do+`})`)
		waitJS(t, z, `out !== undefined`)
		if got := eval(t, z, `out`); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A page's animation begins at the frame that first shows it; until then
// it's pending.
func TestAnimBeginsPending(t *testing.T) {
	z := scripted(t, onePage(`<style>@keyframes k{from{left:0}to{left:9px}}</style><div id=x style="position:relative"></div><script>
var a, was; function go(){ x.style.animation="k 9s"; a=x.getAnimations()[0]; was=[a.pending, a.startTime, a.currentTime, a.playState].join(); a.ready.then(function(){ was+=" "+[a.pending, a.startTime>0, a.currentTime<1000].join() }) }</script>`), "https://e.com/")
	eval(t, z, `go()`)
	waitJS(t, z, `was.length > 25`)
	if got, want := eval(t, z, `was`), "true,,0,running false,true,true"; got != want {
		t.Errorf("pending: %q, want %q", got, want)
	}
}

// Moving an element ends its animations and starts them again; one on its
// way goes on when transition is taken back, if nothing changes.
func TestAnimMovedAndUnset(t *testing.T) {
	z := scripted(t, onePage(`<style>@keyframes k{from{left:0}to{left:9px}} div{position:relative}</style><div id=p></div><div id=x style="animation:k 9s"></div><div id=y style="left:0;transition:left 9s"></div><script>
var first, out; onload=function(){ frames(3, function(){ first=x.getAnimations()[0]; p.append(x); getComputedStyle(x).left;
 var now=x.getAnimations()[0]; y.style.left="90px"; getComputedStyle(y).left; y.style.transition=""; getComputedStyle(y).left; out=[now!==first, first.playState, y.getAnimations().length].join() }) };
function frames(n, f){ requestAnimationFrame(function(){ n>1 ? frames(n-1, f) : f() }) }</script>`), "https://e.com/")
	waitJS(t, z, `!!out`)
	if got, want := eval(t, z, `out`), "true,idle,1"; got != want {
		t.Errorf("moved: %q, want %q", got, want)
	}
}

// Off a scroll timeline an animation goes on from as far as that had it;
// one whose timeline is gone does nothing.
func TestAnimLeavesScrollTimeline(t *testing.T) {
	z := scripted(t, onePage(`<style>@keyframes k{from{width:100px}to{width:200px}} #s{height:100px;overflow:auto;scroll-timeline:--t} #s div{height:200px} body{timeline-scope:--t} #x{width:0;animation:k 600s steps(10,end)}</style><div id=s><div></div></div><div id=x></div><script>
var out=[]; function w(){ out.push(parseInt(getComputedStyle(x).width)) }
function frames(n, f){ requestAnimationFrame(function(){ n>1 ? frames(n-1, f) : f() }) }
onload=function(){ s.scrollTop=20; frames(3, function(){ w(); x.style.animationTimeline="--t"; frames(3, function(){ w(); x.style.animationTimeline=""; frames(3, function(){ w(); x.style.animationTimeline="--n"; frames(3, function(){ w(); out.push("end") }) }) }) }) }</script>`), "https://e.com/")
	waitJS(t, z, `out.length > 4`)
	if got, want := eval(t, z, `out.join()`), "100,120,120,0,end"; got != want {
		t.Errorf("widths: %q, want %q", got, want)
	}
}

// Text in a modal dialog can be selected, that outside not.
func TestModalDialogSelection(t *testing.T) {
	z := scripted(t, onePage(`<p id=p>out</p><dialog id=d>in it</dialog><script>d.showModal(); function sel(e){ getSelection().selectAllChildren(e); return getSelection().toString() }</script>`), "https://e.com/")
	if got := eval(t, z, `sel(d)+"|"+sel(p)`); got != "in it|" {
		t.Errorf("selected %q", got)
	}
}

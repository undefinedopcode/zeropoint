package web

import (
	"math"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// moving loads src and lays it out at t0 (frames' times are then set).
func moving(t *testing.T, src string, t0 time.Time) *Zero {
	t.Helper()
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{"file:///d/a.html": src})})
	z.Load("file:///d/a.html")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.frameNow = t0
	z.relayout()
	return z
}

func styleOf(z *Zero, id string) *style.Style {
	return z.cur.dom.ByID(id).Style.(*style.Computed).Style
}

func at(z *Zero, t time.Time) {
	z.frameNow = t
	z.relayout()
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 0.02 {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

func TestTransitions(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
#o { opacity: 0.2; transition: opacity 1s linear } #o.on { opacity: 1 }
#w { width: 100px; height: 10px; transition: width 1s linear } #w.on { width: 300px }
#c { color: rgb(0 0 0); transition: color 1s linear } #c.on { color: rgb(255 0 0) }
</style><p id=o>o</p><div id=w></div><p id=c>c <span id=cs>child</span></p>`, t0)
	page := z.page
	for _, id := range []string{"o", "w", "c"} {
		z.cur.dom.ByID(id).SetAttr("class", "on")
	}
	at(z, t0)
	at(z, t0.Add(500*time.Millisecond))
	near(t, "opacity halfway", float64(styleOf(z, "o").Opacity), 0.6)
	if w := z.page.Places()[z.cur.dom.ByID("w")].W; math.Abs(float64(w)-200) > 1 {
		t.Errorf("width halfway: %v", w)
	}
	near(t, "colour halfway", float64(styleOf(z, "c").Color.R), 0.5)
	if !z.moving {
		t.Error("not moving halfway")
	}
	at(z, t0.Add(600*time.Millisecond)) // the child inherits a frame on
	near(t, "the child's colour", float64(styleOf(z, "cs").Color.R), 0.6)
	if z.page == page {
		t.Error("the width's transition didn't lay out")
	}
	at(z, t0.Add(1100*time.Millisecond))
	at(z, t0.Add(1200*time.Millisecond))
	if o := styleOf(z, "o").Opacity; o != 1 || z.moving {
		t.Errorf("after: opacity %v, moving %v", o, z.moving)
	}
	if r := styleOf(z, "cs").Color.R; r != 1 {
		t.Errorf("the child after: %v", r)
	}
	// Back, from halfway: from what's shown.
	z.cur.dom.ByID("o").SetAttr("class", "")
	at(z, t0.Add(2*time.Second))
	at(z, t0.Add(2500*time.Millisecond))
	near(t, "opacity back", float64(styleOf(z, "o").Opacity), 0.6)
	z.cur.dom.ByID("o").SetAttr("class", "on")
	at(z, t0.Add(2500*time.Millisecond))
	// (as long as it had got: half a second)
	at(z, t0.Add(2750*time.Millisecond))
	near(t, "reversed halfway", float64(styleOf(z, "o").Opacity), 0.8)
	at(z, t0.Add(3010*time.Millisecond))
	near(t, "reversed", float64(styleOf(z, "o").Opacity), 1)
}

func TestAnimations(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes slide { from { transform: translateX(0) } 50% { transform: translateX(80px) } to { transform: translateX(100px) } }
@keyframes pulse { to { opacity: 0 } }
#k { animation: slide 1s linear forwards }
#p { animation: pulse 1s linear 0.5s infinite alternate }
#n { animation: nope 1s }
</style><p id=k>k</p><p id=p>p</p><p id=n>n</p>`, t0)
	at(z, t0.Add(250*time.Millisecond))
	near(t, "slide a quarter", float64(styleOf(z, "k").Transforms[0].L[0].Px), 40)
	near(t, "pulse in its delay", float64(styleOf(z, "p").Opacity), 1)
	at(z, t0.Add(1750*time.Millisecond))
	near(t, "slide held", float64(styleOf(z, "k").Transforms[0].L[0].Px), 100)
	near(t, "pulse coming back", float64(styleOf(z, "p").Opacity), 0.25)
	if !z.moving {
		t.Error("an infinite animation stopped")
	}
	// Taking the animation away goes back.
	z.cur.dom.ByID("k").SetAttr("style", "animation: none")
	at(z, t0.Add(2*time.Second))
	if len(styleOf(z, "k").Transforms) != 0 {
		t.Errorf("after animation: none: %v", styleOf(z, "k").Transforms)
	}
}

// An animated element styled again with nothing changed keeps its
// keyframes' styles (made again they're a cascade each: a page's scripts
// restyling as they go made them each frame); changed, it doesn't.
func TestKeyframesKept(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes pulse { from { opacity: 0.2 } to { opacity: 1 } }
#p { animation: pulse 1s linear infinite; width: 10px }
#p.wide { width: 20px }
</style><p id=p>p</p>`, t0)
	at(z, t0.Add(100*time.Millisecond))
	p := z.cur.dom.ByID("p")
	kf := func() []*style.Style {
		em := z.cur.motion.els[p]
		if em == nil || len(em.anims) == 0 {
			t.Fatal("no animation")
		}
		return em.anims[0].kf
	}
	k0 := kf()
	if len(k0) == 0 || k0[0] == nil {
		t.Fatal("no keyframe styles made")
	}
	p.SetAttr("data-x", "1") // restyled, the same
	at(z, t0.Add(200*time.Millisecond))
	if k1 := kf(); len(k1) == 0 || k1[0] != k0[0] {
		t.Error("the keyframes' styles were made again for a restyle that changed nothing")
	}
	near(t, "still pulsing", float64(styleOf(z, "p").Opacity), 0.36)
	p.SetAttr("class", "wide")
	at(z, t0.Add(300*time.Millisecond))
	if k2 := kf(); len(k2) > 0 && k2[0] == k0[0] {
		t.Error("the keyframes' styles were kept when the element's style changed")
	}
	if w := styleOf(z, "p").Width.Px; w != 20 {
		t.Errorf("width %v", w)
	}
	near(t, "pulsing on", float64(styleOf(z, "p").Opacity), 0.44)
}

func TestReducedMotion(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{"file:///d/a.html": `<!doctype html><style>
@keyframes in { from { opacity: 0 } to { opacity: 0.5 } }
#k { animation: in 5s forwards }
#o { opacity: 0.2; transition: opacity 1s } #o.on { opacity: 1 }
@media (prefers-reduced-motion: reduce) { #m { color: red } }
</style><p id=k>k</p><p id=o>o</p><p id=m>m</p>`})})
	z.Load("file:///d/a.html")
	z.WaitLoaded(2 * time.Second)
	z.reduced = true
	at(z, t0)
	near(t, "the animation's end", float64(styleOf(z, "k").Opacity), 0.5)
	z.cur.dom.ByID("o").SetAttr("class", "on")
	at(z, t0.Add(10*time.Millisecond))
	if o := styleOf(z, "o").Opacity; o != 1 || z.moving {
		t.Errorf("transition with reduced motion: %v moving %v", o, z.moving)
	}
	if styleOf(z, "m").Color.R != 1 {
		t.Error("prefers-reduced-motion didn't match")
	}
}

func TestMotionEvents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
#o { opacity: 0; transition: opacity 50ms linear } #o.on { opacity: 1 }
@keyframes k { to { color: red } } #a { animation: k 50ms }
</style><p id=o>o</p><p id=a>a</p><script>
var log = [];
document.addEventListener('transitionend', e => log.push(e.type + ':' + e.propertyName + ':' + e.target.id));
document.getElementById('a').onanimationend = e => log.push(e.type + ':' + e.animationName);
document.getElementById('a').addEventListener('animationstart', e => log.push('start:' + e.animationName));
requestAnimationFrame(() => document.getElementById('o').className = 'on');
</script>`), "https://e.com/")
	deadline := time.Now().Add(2 * time.Second)
	for eval(t, z, "log.length") != "3" && time.Now().Before(deadline) {
		z.relayout()
		time.Sleep(5 * time.Millisecond)
	}
	if got := eval(t, z, "log.sort().join(' ')"); got != "animationend:k start:k transitionend:opacity:o" {
		t.Errorf("events: %s", got)
	}
}

// A sheet a script adds keeps the keyframes' styles of the animations it
// doesn't change (pages add sheets as they go: each made them again, a
// cascade per keyframe, on each layout a script asked for); one that
// changes their @keyframes, or the element's style, doesn't.
func TestKeyframesKeptNewSheet(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
@keyframes pulse { from { opacity: 0.2 } to { opacity: 1 } }
#p { animation: pulse 1s linear infinite; width: 10px }
</style><p id=p>p</p><script>
window.add = function (css) {
  var s = document.createElement("style");
  s.textContent = css;
  document.head.appendChild(s);
  return document.getElementById("p").getBoundingClientRect().width;
};
</script>`), "https://e.com/")
	p := z.cur.dom.ByID("p")
	em := z.cur.motion.els[p]
	if em == nil || len(em.anims) == 0 {
		t.Fatal("no animation")
	}
	t0 := em.anims[0].start
	at(z, t0.Add(100*time.Millisecond))
	kf := func() *style.Style {
		em := z.cur.motion.els[p]
		if em == nil || len(em.anims) == 0 || len(em.anims[0].kf) == 0 {
			t.Fatal("no animation")
		}
		return em.anims[0].kf[0]
	}
	k0 := kf()
	if k0 == nil {
		t.Fatal("no keyframe styles made")
	}
	st := z.cur.styler
	eval(t, z, `add(".other { color: red }")`)
	at(z, t0.Add(200*time.Millisecond))
	if z.cur.styler == st {
		t.Fatal("no new styler for the sheet")
	}
	if kf() != k0 {
		t.Error("a sheet that changed nothing of the animation's made its keyframes again")
	}
	near(t, "still pulsing", float64(styleOf(z, "p").Opacity), 0.36)
	eval(t, z, `add("@keyframes pulse { from { opacity: 0.6 } to { opacity: 1 } }")`)
	at(z, t0.Add(300*time.Millisecond))
	if kf() == k0 {
		t.Error("new @keyframes kept the old ones' styles")
	}
	near(t, "the new keyframes", float64(styleOf(z, "p").Opacity), 0.72)
	k1 := kf()
	eval(t, z, `add("#p { width: 30px }")`)
	at(z, t0.Add(400*time.Millisecond))
	if kf() == k1 {
		t.Error("the element's new style kept the keyframes' styles made over its old one")
	}
}

// An animated element inside one that's animated too keeps its
// keyframes' styles when restyled: its parent's style changes each frame,
// but not in what it takes of it (what's inherited).
func TestKeyframesKeptAnimatedParent(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes spin { from { transform: rotate(0deg) } to { transform: rotate(360deg) } }
@keyframes pulse { from { opacity: 0.2 } to { opacity: 1 } }
#w { animation: spin 1s linear infinite }
#p { animation: pulse 1s linear infinite }
#w.red { color: red }
</style><div id=w><p id=p>p</p></div>`, t0)
	at(z, t0.Add(100*time.Millisecond))
	p := z.cur.dom.ByID("p")
	kf := func() *style.Style {
		em := z.cur.motion.els[p]
		if em == nil || len(em.anims) == 0 || len(em.anims[0].kf) == 0 {
			t.Fatal("no animation")
		}
		return em.anims[0].kf[0]
	}
	k0 := kf()
	if k0 == nil {
		t.Fatal("no keyframe styles made")
	}
	at(z, t0.Add(200*time.Millisecond))
	p.SetAttr("data-x", "1")
	at(z, t0.Add(300*time.Millisecond))
	if kf() != k0 {
		t.Error("the parent's spinning made the keyframes' styles again")
	}
	near(t, "still pulsing", float64(styleOf(z, "p").Opacity), 0.44)
	z.cur.dom.ByID("w").SetAttr("class", "red")
	at(z, t0.Add(400*time.Millisecond))
	if kf() == k0 {
		t.Error("a new inherited color kept the keyframes' styles")
	}
}

// What's inside a display: none element doesn't animate (there's nothing
// to draw), and doesn't keep frames coming; shown, it does.
func TestHiddenNotAnimated(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes pulse { from { opacity: 0.2 } to { opacity: 1 } }
#w { display: none } #w.on { display: block }
#p { animation: pulse 1s linear infinite }
</style><div id=w><p id=p>p</p></div>`, t0)
	at(z, t0.Add(100*time.Millisecond))
	at(z, t0.Add(300*time.Millisecond))
	if z.moving {
		t.Error("a hidden animation keeps frames coming")
	}
	z.cur.dom.ByID("w").SetAttr("class", "on")
	at(z, t0.Add(400*time.Millisecond))
	near(t, "shown, from its start", float64(styleOf(z, "p").Opacity), 0.2)
	at(z, t0.Add(500*time.Millisecond))
	near(t, "pulsing", float64(styleOf(z, "p").Opacity), 0.28)
	if !z.moving {
		t.Error("shown, the animation doesn't run")
	}
}

// An animation's steps reach the laid-out boxes: those painted only
// without a layout, those of sizes with one.
func TestAnimationStepsBoxes(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes fade { from { opacity: 0 } to { opacity: 1 } }
@keyframes grow { from { width: 0px } to { width: 100px } }
#f { animation: fade 1s linear infinite }
#g { animation: grow 1s linear infinite; height: 5px }
</style><div id=f>f</div><div id=g></div>`, t0)
	for _, ms := range []int{100, 250, 600} {
		at(z, t0.Add(time.Duration(ms)*time.Millisecond))
		f, g := z.cur.dom.ByID("f"), z.cur.dom.ByID("g")
		if b := z.page.BoxOf(f); b == nil || b.Style != styleOf(z, "f") {
			t.Errorf("%dms: fade's box hasn't its step", ms)
		}
		near(t, "fade", float64(styleOf(z, "f").Opacity), float64(ms)/1000)
		if b := z.page.BoxOf(g); b == nil || math.Abs(float64(b.W)-float64(ms)/10) > 0.5 {
			t.Errorf("%dms: grow's box %v", ms, b)
		}
	}
}

// A layout a script asks for (reading a box) doesn't step animations: they
// stand as the frame stepped them, as in browsers, where they're stepped
// once a frame. Those that hold their end stay held.
func TestForcedLayoutNoStep(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
@keyframes pulse { from { opacity: 0.2 } to { opacity: 1 } }
@keyframes once { from { opacity: 0 } to { opacity: 0.5 } }
#p { animation: pulse 1s linear infinite }
#h { animation: once 100ms linear forwards }
</style><p id=p>p</p><p id=h>h</p>`), "https://e.com/")
	p := z.cur.dom.ByID("p")
	em := z.cur.motion.els[p]
	if em == nil || len(em.anims) == 0 {
		t.Fatal("no animation")
	}
	t0 := em.anims[0].start
	at(z, t0.Add(500*time.Millisecond))
	near(t, "the frame's step", float64(styleOf(z, "p").Opacity), 0.6)
	near(t, "held", float64(styleOf(z, "h").Opacity), 0.5)
	z.frameNow = time.Time{} // a script's turn, not a frame
	eval(t, z, `document.body.appendChild(document.createElement("i")); document.getElementById("p").getBoundingClientRect().width`)
	near(t, "after a script's layout", float64(styleOf(z, "p").Opacity), 0.6)
	near(t, "still held", float64(styleOf(z, "h").Opacity), 0.5)
	at(z, t0.Add(750*time.Millisecond))
	near(t, "the next frame's step", float64(styleOf(z, "p").Opacity), 0.8)
	near(t, "held on", float64(styleOf(z, "h").Opacity), 0.5)
}

// Elements alike (the same rules, under the same parent), animated alike,
// share their keyframes' styles: a page's placeholders, all shimmering,
// cost one cascade a keyframe, not one each. Those not alike don't.
func TestKeyframesShared(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>
@keyframes shimmer { from { opacity: 0.2 } to { opacity: 1 } }
.ln { animation: shimmer 1s linear infinite; height: 10px }
.wide { width: 50px }
</style><div><div class=ln id=a></div><div class=ln id=b></div><div class="ln wide" id=c></div></div>`, t0)
	at(z, t0.Add(100*time.Millisecond))
	kf := func(id string) *style.Style {
		em := z.cur.motion.els[z.cur.dom.ByID(id)]
		if em == nil || len(em.anims) == 0 || len(em.anims[0].kf) == 0 || em.anims[0].kf[0] == nil {
			t.Fatalf("%s: no keyframes made", id)
		}
		return em.anims[0].kf[0]
	}
	if kf("a") != kf("b") {
		t.Error("alike elements made their keyframes each")
	}
	if kf("a") == kf("c") {
		t.Error("an element styled otherwise shares keyframes made for others")
	}
	if kf("c").Width.Px != 50 {
		t.Errorf("c's keyframe width %v", kf("c").Width)
	}
	near(t, "a pulsing", float64(styleOf(z, "a").Opacity), 0.28)
	near(t, "c pulsing", float64(styleOf(z, "c").Opacity), 0.28)
}

// A script reading styles between frames reads them as animated at the
// frame's time (as browsers give them): a paused animation, a transition
// begun with a negative delay. The last of a property's transitions is
// the one, none starts for what wasn't rendered or for currentcolor
// following color, and the frame after lays out the step read.
func TestMotionReadByScripts(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>@keyframes m { from { margin-left: 10px; opacity: 0 } to { margin-left: 20px; opacity: 1 } }
#z { color: red; transition-property: color, color; transition-duration: 1s, 0s }</style>
<body><div id=d></div><div id=e></div><div id=z></div><div id=n style="display: none; transition: background-color 100s; background-color: red"></div>
<div id=c style="color: red; background-color: currentcolor"></div>`), "https://e.com/")
	z.relayout()
	got := eval(t, z, `var $ = function (id) { return document.getElementById(id) }, o = [];
$("d").style.animation = "m 10s -5s linear paused";
o.push(getComputedStyle($("d")).marginLeft, getComputedStyle($("d")).opacity);
$("e").style.color = "rgb(0, 0, 0)"; getComputedStyle($("e")).color;
$("e").style.transition = "color 10s -5s linear"; $("e").style.color = "rgb(200, 100, 0)";
o.push(getComputedStyle($("e")).color);
$("z").style.color = "green"; o.push(getComputedStyle($("z")).color);
getComputedStyle($("n")).backgroundColor; $("n").style.display = "block"; $("n").style.backgroundColor = "green";
o.push(getComputedStyle($("n")).backgroundColor);
getComputedStyle($("c")).backgroundColor; $("c").style.transition = "background-color 50s -10s linear"; $("c").style.color = "blue";
o.push(getComputedStyle($("c")).backgroundColor);
o.join(" | ")`)
	if want := "15px | 0.5 | rgb(100, 50, 0) | rgb(0, 128, 0) | rgb(0, 128, 0) | rgb(0, 0, 255)"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// The frame lays out the transition as it was read (its colour is
	// painted, not laid out).
	z.frameNow = z.cur.motion.stepped
	z.relayout()
	if b := z.page.BoxOf(z.cur.dom.ByID("e")); b == nil || b.Style.Color.String() != "rgb(100, 50, 0)" {
		t.Errorf("laid out: %+v", b.Style.Color)
	}
}

// zoom transitions: halfway from 1 to 2, the element and what's in it are
// drawn at 1.5.
func TestZoomTransition(t *testing.T) {
	t0 := time.Unix(1000, 0)
	z := moving(t, `<!doctype html><style>body { margin: 0; font: 10px sans-serif }
#z { width: 100px; height: 10px; padding: 2px; transition: zoom 1s linear } #z.on { zoom: 2 }
</style><div id=z><div id=i style="width: 20px; height: 1em"></div></div>`, t0)
	z.cur.dom.ByID("z").SetAttr("class", "on")
	at(z, t0)
	at(z, t0.Add(500*time.Millisecond))
	at(z, t0.Add(600*time.Millisecond))
	at(z, t0.Add(600*time.Millisecond)) // (the child takes it a frame on)
	pl := z.page.Places()
	o, i := pl[z.cur.dom.ByID("z")], pl[z.cur.dom.ByID("i")]
	// At 1.6: 104 × 1.6, 20 × 1.6 by 10 × 1.6.
	if math.Abs(float64(o.W)-166.4) > 1 || math.Abs(float64(i.W)-32) > 1 || math.Abs(float64(i.H)-16) > 1 {
		t.Errorf("at 0.6: %v wide, its child %v × %v", o.W, i.W, i.H)
	}
	at(z, t0.Add(1100*time.Millisecond))
	at(z, t0.Add(1200*time.Millisecond))
	if w := z.page.Places()[z.cur.dom.ByID("z")].W; math.Abs(float64(w)-208) > 1 {
		t.Errorf("after: %v wide", w)
	}
}

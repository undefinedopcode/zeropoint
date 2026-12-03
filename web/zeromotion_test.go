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
	at(z, t0.Add(3*time.Second))
	near(t, "reversed halfway", float64(styleOf(z, "o").Opacity), 0.8)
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

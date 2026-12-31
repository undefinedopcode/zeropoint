package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

const carouselPage = `<!doctype html><style>body { margin: 0; font: 16px/20px sans-serif }
.s { overflow: auto; width: 200px; height: 100px; scroll-marker-group: after links } .s p { margin: 0; height: 90px }
.s p::scroll-marker { content: ""; display: inline-block; width: 40px; height: 20px } .s p::scroll-marker:target-current { color: green }
.s::scroll-marker-group { height: 30px } .s::scroll-button(*) { content: "x"; display: block; width: 30px; height: 20px }
.s p::scroll-marker:focus { color: red } .t { scroll-marker-group: before tabs }
</style><div id=x class=s><p id=a><p id=b><p id=c></div><div id=y class="s t"><p id=d><p id=e><p id=f></div>`

func press(z *Zero, x, y float32) {
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: x, Y: y, Button: zp.ButtonLeft})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: x, Y: y, Button: zp.ButtonLeft})
}

func TestCarousel(t *testing.T) {
	z := scripted(t, onePage(carouselPage), "https://e.com/")
	is := func(what, js, want string) {
		t.Helper()
		if got := eval(t, z, js); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	// The buttons come after the container, then the markers: 4×20, 30.
	is("places", `[x.offsetTop, y.offsetTop, y.offsetTop + 180 - 100].join()`, "0,240,320")
	is("hits", `[[5, 185], [45, 185], [85, 185], [5, 85], [5, 165], [5, 215]].map(p => document.elementFromPoint(...p).id).join()`, "a,b,c,a,x,d")
	is("styles", `getComputedStyle(b, "::scroll-marker").width + getComputedStyle(x, "::scroll-button(block-end)").height + getComputedStyle(x, "::scroll-marker-group").display`, "40px20pxblock")
	z.EvalScript(`var log = []; for (let t of ["click", "focusin", "focusout"]) addEventListener(t, e => log.push(t + " " + e.target.id + " " + (e.pseudoTarget ? e.pseudoTarget.type : "") + (document.activeElement.id || "-")))`)
	press(z, 45, 185)
	is("a marker's press", `x.scrollTop + " " + log.join()`, "90 focusin b ::scroll-markerx,click b ::scroll-markerx,focusout b ::scroll-marker-")
	z.nearTargets()
	is("current", `[a, b, c].map(e => getComputedStyle(e, "::scroll-marker").color).join("|")`, "rgb(0, 0, 238)|rgb(0, 128, 0)|rgb(0, 0, 238)")
	press(z, 5, 105) // up
	is("a button's press", `x.scrollTop + " " + document.activeElement.id`, "3 x")
	z.EvalScript(`log = []`)
	press(z, 45, 215)
	is("a tab's press", `y.scrollTop + " " + document.activeElement.id + getComputedStyle(e, "::scroll-marker").color`, "90 yrgb(255, 0, 0)")
	z.Key(zp.WebKey{Key: zp.KeyRight, Pressed: true})
	is("the next", `y.scrollTop + " " + document.activeElement.id + getComputedStyle(f, "::scroll-marker").color`, "170 yrgb(255, 0, 0)")
	z.Key(zp.WebKey{Key: zp.KeyRight, Pressed: true})
	is("round again", `y.scrollTop + " " + getComputedStyle(d, "::scroll-marker").color`, "0 rgb(255, 0, 0)")
	// (up can go no further)
	is("disabled", `CSS.supports("selector(::scroll-button(up):disabled)") + " " + getComputedStyle(y, "::scroll-button(up)").color`, "true rgba(16, 16, 16, 0.3)")
}

func TestScrollButtonSelectors(t *testing.T) {
	z := scripted(t, onePage(`x`), "https://e.com/")
	for sel, want := range map[string]string{"::scroll-button(*)": "true", "::scroll-button(LEFT)": "true", "::scroll-button()": "false", "::scroll-button(prev)": "false",
		"::scroll-button": "false", "::scroll-button('up')": "false", "::scroll-marker:focus": "true", "::scroll-marker::before": "false", "::scroll-marker-group:hover": "true"} {
		if got := eval(t, z, `CSS.supports("selector(`+sel+`)")`); got != want {
			t.Errorf("%s: %s, want %s", sel, got, want)
		}
	}
}

func TestColumnMarkers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body { margin: 0 } .m { overflow: auto; width: 300px; height: 100px; columns: 3; gap: 0; column-fill: auto; scroll-marker-group: before }
.m::scroll-marker-group { display: flex; height: 30px } .m::column { scroll-snap-align: start } .m::column::scroll-marker { content: ""; width: 20px; height: 20px }
.m::column::scroll-marker:target-current { color: green } .m p { margin: 0; height: 100px }</style>
<div class=m id=m><p id=a><p id=b tabindex=0><p id=c tabindex=0><p id=d><p id=e></div>`), "https://e.com/")
	marks := func(want int, current int) {
		t.Helper()
		z.nearTargets()
		ms := z.page.MarkGroups()[0]
		if len(ms) != want {
			t.Fatalf("%d markers, want %d", len(ms), want)
		}
		for i, m := range ms {
			if on := m.State&targetStates == dom.TargetCurrent; on != (i+1 == current) {
				t.Errorf("marker %d is current: %v, want %d", i+1, on, current)
			}
		}
	}
	is := func(js, want string) {
		t.Helper()
		if got := eval(t, z, js); got != want {
			t.Errorf("%s: %s, want %s", js, got, want)
		}
	}
	marks(5, 1)
	press(z, 45, 10)
	is(`m.scrollLeft + ""`, "200")
	marks(5, 3)
	z.Key(zp.WebKey{Key: zp.KeyTab, Pressed: true}) // (on from the column's start)
	is(`document.activeElement.id`, "c")
	z.EvalScript(`m.scrollLeft = 0; b.scrollIntoView({inline: "start"})`)
	is(`m.scrollLeft + ""`, "100")
	marks(5, 2)
	z.EvalScript(`m.append(document.createElement("p"), document.createElement("p"))`)
	z.Settle(testText, 800, 600, time.Second)
	marks(7, 2)
	z.EvalScript(`m.style.columns = "auto"; m.style.scrollMarkerGroup = "none"`)
	z.Settle(testText, 800, 600, time.Second)
	if n := len(z.page.MarkGroups()); n != 0 {
		t.Errorf("%d groups, want none", n)
	}
}

// A multi-column box scrolls to the end of its last column, whichever way
// its lines go (as Chrome has it).
func TestColumnReach(t *testing.T) {
	for wm, want := range map[string]string{"horizontal-tb": "1500 90", "vertical-rl": "300 150", "vertical-lr": "300 150"} {
		z := scripted(t, onePage(`<!doctype html><style>.m { overflow: auto; width: 300px; height: 90px; columns: 3; gap: 0; column-fill: auto; writing-mode: `+wm+` }
.m p { margin: 0; inline-size: 20px; block-size: 90px }</style><div class=m id=m>`+strings.Repeat("<p></p>", 15)+`</div>`), "https://e.com/")
		if got := eval(t, z, `m.scrollWidth + " " + m.scrollHeight`); got != want {
			t.Errorf("%s: %s, want %s", wm, got, want)
		}
	}
}

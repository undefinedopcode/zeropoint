package style

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func TestMotionProps(t *testing.T) {
	doc, _ := styled(t, `<style>
#a { transition: opacity .3s ease-in, transform 200ms 50ms linear allow-discrete; }
#b { transition-property: color, width; transition-duration: 1s; }
#c { animation: 2s ease-out .5s infinite alternate both spin, fade 1s; }
#d { -webkit-animation-name: x; animation-duration: 3s; animation-play-state: paused; }
#e { transition: none; }
</style><p id=a></p><p id=b></p><p id=c></p><p id=d></p><p id=e></p>`, testEnv)
	a := sel(t, doc, "#a").Transitions()
	if len(a) != 2 || a[0].Property != "opacity" || a[0].Duration != 0.3 || a[1].Property != "transform" ||
		math.Abs(a[1].Duration-0.2) > 1e-9 || math.Abs(a[1].Delay-0.05) > 1e-9 || a[1].Ease.At(0.3) != 0.3 {
		t.Errorf("a: %+v", a)
	}
	if b := sel(t, doc, "#b").Transitions(); len(b) != 2 || b[1].Property != "width" || b[1].Duration != 1 {
		t.Errorf("b: %+v", b)
	}
	c := sel(t, doc, "#c").Animations()
	if len(c) != 2 || c[0].Name != "spin" || c[0].Duration != 2 || c[0].Delay != 0.5 || !math.IsInf(c[0].Iterations, 1) ||
		c[0].Direction != "alternate" || c[0].Fill != "both" || c[1].Name != "fade" || c[1].Duration != 1 || c[1].Iterations != 1 {
		t.Errorf("c: %+v", c)
	}
	if d := sel(t, doc, "#d").Animations(); len(d) != 1 || d[0].Name != "x" || d[0].Duration != 3 || !d[0].Paused {
		t.Errorf("d: %+v", d)
	}
	if e := sel(t, doc, "#e").Transitions(); len(e) != 0 {
		t.Errorf("e: %+v", e)
	}
}

func TestEasing(t *testing.T) {
	ease := func(s string) Easing {
		e, ok := parseEasing(css.Tokenize(s))
		if !ok {
			t.Fatalf("%s didn't parse", s)
		}
		return e
	}
	near := func(name string, got, want float64) {
		if math.Abs(got-want) > 0.002 {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
	near("ease .5", ease("ease").At(0.5), 0.8024)
	near("ease-in .5", ease("ease-in").At(0.5), 0.3153)
	near("linear .3", ease("linear").At(0.3), 0.3)
	near("steps(4) .3", ease("steps(4)").At(0.3), 0.25)
	near("steps(4, start) .3", ease("steps(4, jump-start)").At(0.3), 0.5)
	near("step-end 1", ease("step-end").At(1), 1)
	near("linear(0, .25 75%, 1) .5", ease("linear(0, 0.25 75%, 1)").At(0.5), 0.5/0.75*0.25)
	near("overshoot", ease("cubic-bezier(.5, 1.5, .5, 1.5)").At(0.5), 1.25)
	for _, bad := range []string{"cubic-bezier(2, 0, 0, 1)", "steps(0)", "steps(1, jump-none)", "nope"} {
		if _, ok := parseEasing(css.Tokenize(bad)); ok {
			t.Errorf("%s parsed", bad)
		}
	}
}

func TestInterpolate(t *testing.T) {
	doc, st := styled(t, `<style>
#a { color: rgb(0 0 0); opacity: 0; width: 10px; transform: translate(0, 10px) rotate(0deg); background: transparent; visibility: hidden }
#b { color: rgb(200 100 0); opacity: 1; width: 50%; transform: translate(100px, 20px) rotate(90deg); background: rgb(255 0 0); visibility: visible }
@keyframes k { from { opacity: 0; margin-left: 2em } 50% { transform: scale(2) } }
</style><p id=a></p><p id=b></p>`, testEnv)
	a, b := sel(t, doc, "#a").Style, sel(t, doc, "#b").Style
	d := *a
	for _, p := range []string{"color", "opacity", "width", "transform", "background-color", "visibility"} {
		Interpolate(&d, a, b, p, 0.25)
	}
	if d.Color.R < 0.19 || d.Color.R > 0.2 || d.Opacity != 0.25 || d.Width.Px != 7.5 || d.Width.Pct != 12.5 ||
		d.Transforms[0].L[0].Px != 25 || math.Abs(d.Transforms[1].N[0]-math.Pi/8) > 1e-6 || d.Visibility != "visible" {
		t.Errorf("%+v %+v %v %v", d.Color, d.Width, d.Transforms, d.Visibility)
	}
	// From transparent, only the alpha changes: red all the way.
	if bg := d.Background.Color; bg.R != 1 || bg.G != 0 || bg.A != 0.25 {
		t.Errorf("background %+v", bg)
	}
	if !Same(a, a, "width") || Same(a, b, "width") || Interpolable(a, "display") {
		t.Error("Same / Interpolable")
	}
	if l := Longhands("border-color"); len(l) != 4 || l[0] != "border-top-color" {
		t.Errorf("border-color: %v", l)
	}
	f := st.Frames(st.Keyframes["k"])
	if len(f.Offsets) != 2 || len(f.Props[0]) != 2 || f.Props[1][0] != "transform" {
		t.Fatalf("frames %+v", f)
	}
	n := sel(t, doc, "#b")
	k := st.Keyframe(n.el, f, 0)
	if k.Opacity != 0 || k.Margin[3].Px != 32 || k.Width.Pct != 50 {
		t.Errorf("keyframe 0: opacity %v margin %v width %v", k.Opacity, k.Margin[3], k.Width)
	}
}

// Every property interpolates (or switches) without failing, those of
// its own and those that only inherit (with no copy of their own) alike.
func TestInterpolateEveryProperty(t *testing.T) {
	var a, b Style
	a.Font.Size, b.Font.Size = 16, 20
	for n := range props {
		for _, f := range []float64{0.2, 0.7} {
			dst := a
			Interpolate(&dst, &a, &b, n, f)
		}
	}
}

// Shorthands and lists of animations and transitions as Chrome writes and
// refuses them.
func TestMotionTexts(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"transition-property", "ALL, INVALID, Src", "all, INVALID, Src"},
		{"transition-property", "OPACITY, --Foo", "opacity, --Foo"},
		{"transition-timing-function", "steps( 2 , end )", "steps(2)"},
		{"transition-timing-function", "CUBIC-BEZIER(0,0,1,1)", "cubic-bezier(0, 0, 1, 1)"},
	} {
		if got := Normalize(c.name, css.Tokenize(c.in)); got != c.want {
			t.Errorf("%s: %s is %q, want %q", c.name, c.in, got, c.want)
		}
	}
}

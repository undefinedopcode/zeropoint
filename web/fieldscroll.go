package web

import (
	"math"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The text in a text field scrolls, by its user in its control, and by
// scripts (scrollTop, scrollTo). The page keeps where it is in z.scrolls;
// the control is told of a script's (El.ScrolledTo, by zvalue.scrolls), and
// tells of its user's (InputScrolled).

// fieldReach is how far field f's text scrolls across (below 0: to the
// left) and down.
func (z *Zero) fieldReach(f *zfield) (x, y float32) {
	e := z.scriptsOn()
	if e == nil || z.page == nil {
		return 0, 0
	}
	b := z.page.BoxOf(f.n)
	c := style.Of(f.n)
	if b == nil || c == nil {
		return 0, 0
	}
	tw, th, ok := e.fieldExtent(f.n, b)
	if !ok {
		return 0, 0
	}
	cw, ch := layout.ContentSize(b)
	if inputAxis(b) == 1 {
		return 0, max(0, ceil32(tw)-ch)
	}
	x = max(0, ceil32(tw)-cw)
	if f.n.Is(atom.Textarea) {
		x = max(0, ceil32(tw+b.P[3])-cw-b.P[1]-b.P[3]) // (its end padding isn't counted)
		if y = max(0, th-ch); b.Style.TextWrap != "nowrap" {
			x = 0
		}
		if b.Style.OverflowX == "clip" {
			x = 0
		}
		if b.Style.OverflowY == "clip" {
			y = 0
		}
	}
	if b.Style.Direction == "rtl" {
		x = -x
	}
	return x, y
}

// fieldScrolledTo is where field f's text is scrolled to, no further than
// it goes now.
func (z *Zero) fieldScrolledTo(f *zfield) [2]float32 {
	at := z.scrolls[f.n]
	if at == [2]float32{} {
		return at
	}
	if z.page == nil || z.page.BoxOf(f.n) == nil {
		return [2]float32{}
	}
	mx, my := z.fieldReach(f)
	if to := [2]float32{layout.Within(at[0], mx), layout.Within(at[1], my)}; to != at {
		z.scrolls[f.n], at = to, to
	}
	return at
}

// scrollField scrolls field f's text to o (tell: its control's to hear).
func (z *Zero) scrollField(f *zfield, o [2]float32, tell bool) {
	from := z.fieldScrolledTo(f)
	mx, my := z.fieldReach(f)
	whole := func(v float32) float32 { return float32(math.Round(float64(v))) }
	o = [2]float32{layout.Within(whole(o[0]), mx), layout.Within(whole(o[1]), my)}
	if o == from || z.scrolls == nil {
		return
	}
	z.scrolls[f.n] = o
	if tell {
		z.tellField(f)
	}
	z.scrolledIn(f.n)
	z.scrollEnded(f.n)
}

// tellField has field f's control scrolled to where the page has it.
func (z *Zero) tellField(f *zfield) {
	z.form.scrolled = z.scrolls
	z.form.value(f).scrolls++
	z.form.gen++
	z.restyled()
}

// holdField has n's text, which a script has changed, stay where it's
// scrolled to, if it's a text field's: its control would go to its caret.
func (z *Zero) holdField(n *dom.Node) {
	if z == nil || z.scrolls[n] == [2]float32{} {
		return
	}
	if f := z.fieldAt(n); f.typedIn() {
		z.tellField(f)
	}
}

// leftField has an <input> that lost the focus show its text from its
// start again.
func (z *Zero) leftField(n *dom.Node) {
	if n == nil || !n.Is(atom.Input) || z.scrolls[n] == [2]float32{} {
		return
	}
	if f := z.fieldAt(n); f.typedIn() {
		z.scrolls[n] = [2]float32{}
		z.tellField(f)
		z.scrolledIn(n)
		z.scrollEnded(n)
	}
}

// userScrolledField has the page know where its user (or their typing)
// scrolled a field's text to.
func (z *Zero) userScrolledField(s zp.InputScrolled) {
	f := z.form.byID[s.ID]
	if !f.typedIn() || z.form.value(f).scrolls != s.Edition || z.scriptsOn() == nil {
		return // (or a script's scrolled it since)
	}
	k := z.form.zoomed()
	z.scrollField(f, [2]float32{s.X / k, s.Y / k}, false)
}

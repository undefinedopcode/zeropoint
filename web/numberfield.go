package web

import (
	"math"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Number fields: Up and Down step them, as do the two buttons at their
// end, shown while the pointer's over one or it has the focus, which go
// on stepping while they're held. All as Chrome's are.

const (
	spinWidth = 15 // how wide the buttons are
	spinFirst = 250 * time.Millisecond
	spinNext  = 50 * time.Millisecond
)

// spinning is the pointer's doings with the buttons: the number field
// it's over, which button (1 up, -1 down, 0 neither), and which it holds.
type spinning struct {
	f    *zfield
	part float64
	held *zfield
	dir  float64
	turn int // counts presses: a timer of an old one does nothing
}

func numberField(f *zfield) bool {
	return f != nil && f.kind == fieldText && f.date == "" && inputType(f.n) == "number" && !f.readOnly && !f.disabled
}

// spinLook is how a number field has its buttons: shape is how much room
// they take, less than 0 at the left (0: it has none), and shows says
// they're to be seen now.
type spinLook struct {
	shape float32
	shows bool
	fade  float32
}

func (fm *zform) spinOf(f *zfield) (l spinLook) {
	if f.kind != fieldText || f.date != "" || inputType(f.n) != "number" {
		return l
	}
	c := style.Of(f.n)
	if c == nil || c.Standing != "" {
		return l
	}
	const name = "-webkit-inner-spin-button"
	s := c.GeneratedStyle(name)
	if s.Appearance == "none" || s.Display.Kind == style.DisplayNone {
		return l
	}
	if p, ok := fm.built[f.n]; ok && p.CW < spinWidth {
		return l
	}
	if l.shape = spinWidth; c.Direction == "rtl" {
		l.shape = -spinWidth
	}
	l.fade = 1
	if c.PseudoSays(name, "opacity") {
		l.fade = s.Opacity
	} else if !numberField(f) || fm.spin.f != f && f.n.State&dom.Focus == 0 {
		l.fade = 0
	}
	l.shows = l.fade > 0
	return l
}

// The buttons' arrows.
var spinUp, spinDown = func() (*zp.IconImage, *zp.IconImage) {
	arrow := func(points string) *zp.IconImage {
		ic, err := zp.SVGIcon(`<svg viewBox="0 0 8 8"><polygon points="` + points + `" fill="#000"/></svg>`)
		if err != nil {
			panic(err)
		}
		return ic
	}
	return arrow("0,6.3 4,1.7 8,6.3"), arrow("0,1.7 4,6.3 8,1.7")
}()

// paintSpin has e, f's control, draw its buttons.
func (fm *zform) paintSpin(t *zp.Theme, f *zfield, e *zp.El, l spinLook, mode layout.ControlMode) {
	k, dir := fm.zoomed(), 0.0
	if fm.spin.held == f {
		dir = fm.spin.dir
	}
	back, arrow, down := zp.RGB(252, 252, 252), zp.RGB(139, 139, 139), zp.RGB(99, 99, 99)
	if c := style.Of(f.n); mode != layout.ControlContent {
		back, arrow, down = zp.Color{}, t.TextDim, t.Text // (the box is the theme's)
	} else if c != nil && c.UsedDark() {
		back, arrow, down = zp.Color{}, zp.RGB(159, 159, 159), zp.RGB(220, 220, 220)
	}
	e.Over(func(p *zp.Painter) {
		w, h := p.Size()
		x, wide := w, float32(spinWidth)*k
		if l.shape < 0 {
			x = -wide
		}
		col := func(c zp.Color) zp.Color { return c.WithAlpha(c.A * l.fade) }
		if back.A > 0 {
			p.Rect(x, 0, wide, h, col(back))
		}
		half := h / 2
		size := min(8*k, half)
		at := func(d float64) zp.Color {
			if d == dir {
				return col(down)
			}
			return col(arrow)
		}
		p.Icon(spinUp, x+(wide-size)/2, half*0.44-size/2, size, at(1))
		p.Icon(spinDown, x+(wide-size)/2, h-half*0.44-size/2, size, at(-1))
	})
}

// fieldPlace is where field n is: as last painted, or as it's laid out.
func (z *Zero) fieldPlace(n *dom.Node) (p layout.Placed, ok bool) {
	if p, ok = z.page.Placed[n]; ok {
		return p, true
	}
	b, ok := z.page.PlaceOf(n)
	c := style.Of(n)
	if !ok || c == nil {
		return p, false
	}
	in := func(i int) float32 { return c.Padding[i].Resolve(b.W) + c.Border[i].Width }
	return layout.Placed{X: b.X, Y: b.Y, W: b.W, H: b.H, CX: b.X + in(3), CY: b.Y + in(0), CW: b.W - in(1) - in(3), CH: b.H - in(0) - in(2)}, true
}

// spinHover notes what of a number field the pointer's over.
func (z *Zero) spinHover(left bool) {
	fm := z.form
	if fm == nil {
		return
	}
	var f *zfield
	part := 0.0
	if !left {
		if f = z.fieldAt(z.hoverEl); !numberField(f) {
			f = nil
		}
	}
	if f != nil && z.page != nil {
		if p, ok := z.fieldPlace(f.n); ok {
			l := fm.spinOf(f)
			x, y := z.px+z.scrollX-p.CX, z.py+z.scrollY-p.CY
			if l.shape > 0 {
				x -= p.CW - spinWidth
			}
			if l.shape != 0 && x >= 0 && x < spinWidth && y >= 0 && y < p.CH {
				if part = 1; y >= p.CH/2 {
					part = -1
				}
			}
		}
	}
	s := &fm.spin
	if s.f != f {
		fm.gen++
		z.restyled()
	}
	s.f, s.part = f, part
}

// spinPress presses the button the pointer's on, if it is: a step now,
// and more while it's held.
func (z *Zero) spinPress() {
	fm := z.form
	if fm == nil || fm.spin.f == nil || fm.spin.part == 0 {
		return
	}
	s := &fm.spin
	f := s.f
	z.setFocus(f.n, false)
	if z.form != fm || s.f != f {
		return
	}
	s.held, s.dir = f, s.part
	s.turn++
	fm.gen++
	z.stepField(f, s.dir, false)
	z.spinAgain(fm, s.turn, spinFirst)
}

func (z *Zero) spinAgain(fm *zform, turn int, wait time.Duration) {
	e := z.scriptsOn()
	z.waits.after(wait, func() {
		run := z.top().post
		if e != nil {
			run = e.post
		}
		run(func() {
			if s := &fm.spin; z.form == fm && s.held != nil && s.turn == turn && s.held.n.Connected() && numberField(s.held) {
				z.stepField(s.held, s.dir, false)
				z.spinAgain(fm, turn, spinNext)
			}
		})
	})
}

// spinRelease lets the button go; the field's changed (scripts are told),
// if the pointer's still on them.
func (z *Zero) spinRelease() {
	fm := z.form
	if fm == nil || fm.spin.held == nil {
		return
	}
	f := fm.spin.held
	fm.spin.held = nil
	fm.gen++
	z.restyled()
	if e := z.scriptsOn(); e != nil && fm.spin.f == f && fm.spin.part != 0 && e.edited[f.n] {
		delete(e.edited, f.n)
		e.uiEvent(f.n, "Event", "change", true, false, nil)
	}
}

// stepField steps number field f as the user does, by a key or (not) its
// buttons. Scripts hear of it first, and may stop it.
func (z *Zero) stepField(f *zfield, dir float64, key bool) {
	fm, v := z.form, z.form.value(f)
	to, ok := stepped(f.n, v.text, dir, 1)
	if !ok || to == v.text && !key {
		return
	}
	e := z.scriptsOn()
	if e != nil && !e.uiEvent(f.n, "InputEvent", "beforeinput", true, true, map[string]any{"inputType": "insertText", "data": to, "isComposing": false}) {
		return
	}
	if z.form != fm || to == v.text {
		return
	}
	v.setText(to)
	fm.gen++
	z.valueMoved(f.n)
	z.restyled()
	validityChanged(f.n)
	if e == nil {
		return
	}
	e.uiEvent(f.n, "Event", "input", true, false, nil)
	if key {
		delete(e.edited, f.n)
		e.uiEvent(f.n, "Event", "change", true, false, nil)
	} else {
		e.edited[f.n] = true
	}
}

// stepped is input n's value now, by steps on in dir: to the next one if
// it's between two. (A step of "any" is taken as the type's own.) It's not
// ok if none is allowed.
func stepped(n *dom.Node, now string, dir, by float64) (string, bool) {
	t := inputType(n)
	s := numericTypes[t]
	if a := strings.TrimSpace(n.Attr("step")); a != "" {
		if x, err := strconv.ParseFloat(a, 64); err == nil && x > 0 {
			s = x * stepScale[t]
		}
	}
	x, held := valueNumber(t, now)
	if !held {
		x = 0
	}
	lo, hasLo := valueNumber(t, n.Attr("min"))
	hi, hasHi := valueNumber(t, n.Attr("max"))
	if hasLo && hasHi && hi < lo {
		return "", false
	}
	// The step base: min, or the value attribute, or 0 (a week's
	// is a Monday).
	base, was := 0.0, x
	if t == "week" {
		base = -259200000
	}
	if hasLo {
		base = lo
	} else if v, ok := valueNumber(t, n.Attr("value")); ok {
		base = v
	}
	// A value off the steps goes to the next one in that direction
	// (by aside); one on them moves by steps.
	k := (x - base) / s
	if r := math.Round(k); math.Abs(k-r) > 1e-9 {
		if dir > 0 {
			x = base + math.Ceil(k)*s
		} else {
			x = base + math.Floor(k)*s
		}
	} else {
		x = base + (r+dir*by)*s
	}
	if hasLo && x < lo {
		x = base + math.Ceil((lo-base)/s-1e-9)*s
	}
	if hasHi && x > hi {
		x = base + math.Floor((hi-base)/s+1e-9)*s
	}
	if held && (dir < 0 && x > was || dir > 0 && x < was) {
		return "", false // (past the limit on that side already: it stays)
	}
	if t == "number" || t == "range" { // (0.1 and 0.2 are 0.3)
		x = roundTo(x, max(decimals(n.Attr("step")), decimals(strconv.FormatFloat(base, 'f', -1, 64))))
	}
	return numberValue(t, x), true
}

// decimals is how many digits number s has after its point.
func decimals(s string) int {
	x, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0
	}
	_, after, _ := strings.Cut(strconv.FormatFloat(x, 'f', -1, 64), ".")
	return len(after)
}

func roundTo(x float64, places int) float64 {
	y, err := strconv.ParseFloat(strconv.FormatFloat(x, 'f', places, 64), 64)
	if err != nil {
		return x
	}
	return y
}

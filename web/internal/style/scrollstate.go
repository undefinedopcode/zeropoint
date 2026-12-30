package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// ScrollState is what scroll-state() asks of a container: the edges (Top,
// Right, Bottom, Left) it's stuck to, can be scrolled towards, and was
// last scrolled towards, and the axes (AxisX, AxisY) it's snapped on.
type ScrollState struct{ Stuck, Scrollable, Scrolled, Snapped uint8 }

// Edges and axes.
const (
	Top uint8 = 1 << iota
	Right
	Bottom
	Left

	AxisX uint8 = 1
	AxisY uint8 = 2
)

// AsksScrollState says whether any rule goes by containers' scroll states.
func (st *Styler) AsksScrollState() bool { return st.cont.scroll }

// ScrollStates takes the scroll states containers have now (those with
// any), marks what's in those with another than before for restyling, and
// says whether there's any.
func (st *Styler) ScrollStates(now map[*dom.Node]ScrollState) (again bool) {
	old := st.cont.states
	st.cont.states = now
	for n, s := range now {
		if old[n] != s {
			again = st.marksIn(n) || again
		}
	}
	for n := range old {
		if _, ok := now[n]; !ok && n.Connected() {
			again = st.marksIn(n) || again
		}
	}
	return again
}

// flowEdges are the edges s's block-start, block-end, inline-start and
// inline-end are.
func (s *Style) flowEdges() (bs, be, is, ie uint8) {
	bs, be, is, ie = Top, Bottom, Left, Right
	switch wm := s.WritingMode; {
	case wm == "vertical-rl" || wm == "sideways-rl":
		bs, be, is, ie = Right, Left, Top, Bottom
	case wm == "vertical-lr":
		bs, be, is, ie = Left, Right, Top, Bottom
	case wm == "sideways-lr":
		bs, be, is, ie = Left, Right, Bottom, Top
	}
	if s.Direction == "rtl" {
		is, ie = ie, is
	}
	return bs, be, is, ie
}

// stateFeature is what a feature of scroll-state() is of a container of
// style s, in state is.
func stateFeature(s *Style, is ScrollState, in []css.Token) css.Tri {
	f, ok := css.ParseFeature(in)
	if !ok {
		return css.False
	}
	want := ""
	if len(f.Cmps) > 0 {
		if want = kw(f.Cmps[0].Value); want == "" {
			return css.False
		}
	}
	vertical := strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways")
	if f.Name == "snapped" {
		block, inline := AxisY, AxisX
		if vertical {
			block, inline = AxisX, AxisY
		}
		switch want {
		case "":
			return css.TriOf(is.Snapped != 0)
		case "none":
			return css.TriOf(is.Snapped == 0)
		case "both":
			return css.TriOf(is.Snapped == AxisX|AxisY)
		case "x":
			return css.TriOf(is.Snapped&AxisX != 0)
		case "y":
			return css.TriOf(is.Snapped&AxisY != 0)
		case "block":
			return css.TriOf(is.Snapped&block != 0)
		case "inline":
			return css.TriOf(is.Snapped&inline != 0)
		}
		return css.False
	}
	at := is.Stuck
	switch f.Name {
	case "scrollable":
		at = is.Scrollable
	case "scrolled":
		at = is.Scrolled
	}
	bs, be, ins, ine := s.flowEdges()
	switch want {
	case "":
		return css.TriOf(at != 0)
	case "none":
		return css.TriOf(at == 0)
	}
	edges, ok := map[string]uint8{"top": Top, "right": Right, "bottom": Bottom, "left": Left, "x": Left | Right, "y": Top | Bottom,
		"block-start": bs, "block-end": be, "inline-start": ins, "inline-end": ine, "block": bs | be, "inline": ins | ine}[want]
	return css.TriOf(ok && at&edges != 0)
}

package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// justified is how a block among its parent's blocks is placed across it,
// by its justify-self, or its parent's justify-items (as Chrome does, in
// any block container, not only grids).
type justified struct {
	at      float32 // of the room left beside it, how much goes before it
	says    bool    // it's as wide as what's in it takes
	stretch bool    // it fills the room, whatever it is
	safe    bool    // it never sticks out before its parent's start
}

func justifiedIn(c *Box) justified {
	p := c.Parent
	if c.Kind != Block || c.Style == nil || p == nil || p.Style == nil || c.Anonymous && c.Pseudo == "" || c.legend ||
		c.Style.JustifySelf == "" && p.Style.JustifyItems == "" || outOfFlow(c) || isFlex(p) || isGrid(p) || isTable(p) {
		return justified{}
	}
	switch k := c.Style.Display.Kind; {
	case rowish(k), k == style.DisplayTableCell, spanner(c) && isMulticol(p):
		return justified{}
	}
	v := c.Style.JustifySelf
	if v == "" || v == "auto" {
		if len(c.inInline) > 0 {
			return justified{} // (it's in an inline box, which has nothing to say)
		}
		v = p.Style.JustifyItems
	}
	rtl := p.Style.Direction == "rtl"
	switch lastWord(v) {
	case "stretch":
		at, _, _ := selfAlign("start", rtl, false)
		return justified{at: at, stretch: true}
	case "baseline":
		v = "start"
	}
	at, says, _ := selfAlign(v, rtl, c.Style.Direction == "rtl")
	return justified{at: at, says: says, safe: safely(v)}
}

// share is how far along the box goes with left to spare beside it.
func (j justified) share(left float32) float32 {
	if left < 0 && j.safe {
		return 0
	}
	return left * j.at
}

// stretching gives c a style with width: stretch, if it's stretched by
// its justify-self and has no width, till what it returns is called.
func stretching(c *Box) func() {
	if !c.Style.Width.IsAuto() || !justifiedIn(c).stretch {
		return func() {}
	}
	was := c.Style
	s := *was
	s.Width = style.Length{Kind: style.Stretch}
	c.Style = &s
	return func() { c.Style = was }
}

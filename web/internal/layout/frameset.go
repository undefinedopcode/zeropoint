package layout

import (
	"math"
	"strconv"
	"strings"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Framesets: a page of frames, in rows and columns the size of the window,
// with bars between them (Chrome's sizes and bars).

func isFrameset(n *dom.Node) bool {
	return n != nil && n.Is(atom.Frameset) && n.Namespace == ""
}

func isFrame(n *dom.Node) bool { return n != nil && n.Is(atom.Frame) && n.Namespace == "" }

// framesetStyle is s, a frameset's or frame's style, without what neither
// goes by: its borders, padding and sizes, and being out of its place.
func framesetStyle(s *style.Style) *style.Style {
	c := *s
	c.Border = [4]style.BorderSide{}
	c.Padding = [4]style.Length{}
	auto, none := style.Length{Kind: style.Auto}, style.Length{Kind: style.None}
	c.Width, c.Height, c.MinWidth, c.MinHeight = auto, auto, auto, auto
	c.MaxWidth, c.MaxHeight = none, none
	c.Display = style.Display{Kind: style.DisplayBlock}
	c.Float, c.Position, c.WritingMode = "none", "static", "horizontal-tb"
	c.OverflowX, c.OverflowY = "visible", "visible"
	return &c
}

// frameTrack is one length of rows or cols: of kind 0 pixels, '%' or '*'.
type frameTrack struct {
	n    float64
	kind byte
}

// frameTracks reads a rows or cols attribute; one track is the default.
func frameTracks(v string) []frameTrack {
	var out []frameTrack
	for _, p := range strings.Split(strings.TrimSuffix(v, ","), ",") {
		if p = strings.TrimSpace(p); p == "" {
			out = append(out, frameTrack{1, '*'})
			continue
		}
		i := 0
		for i < len(p) && (p[i] >= '0' && p[i] <= '9' || p[i] == '.' || i == 0 && (p[i] == '-' || p[i] == '+')) {
			i++
		}
		n, _ := strconv.ParseFloat(p[:i], 64)
		t := frameTrack{n: min(max(n, 0), 1<<24)}
		switch rest := strings.TrimSpace(p[i:]); {
		case strings.HasPrefix(rest, "%"):
			t.kind = '%'
		case strings.HasPrefix(rest, "*"):
			t.kind = '*'
			t.n = math.Trunc(t.n)
		}
		if t.kind == 0 {
			t.n = math.Trunc(t.n)
		}
		out = append(out, t)
	}
	return out
}

// frameSizes shares room among the tracks in whole pixels: lengths first,
// then percentages, then the rest by *; what's left over goes to the
// percentages, or the lengths.
func frameSizes(ts []frameTrack, room int) []int {
	out := make([]int, len(ts))
	left := max(0, room)
	room = left
	total := map[byte]int{}
	count := map[byte]int{}
	for i, t := range ts {
		switch t.kind {
		case 0:
			out[i] = int(t.n)
		case '%':
			out[i] = int(t.n * float64(room) / 100)
		case '*':
			out[i] = max(1, int(t.n))
		}
		total[t.kind] += out[i]
		count[t.kind]++
	}
	for _, k := range []byte{0, '%'} {
		if total[k] <= left {
			left -= total[k]
			continue
		}
		of := left
		for i, t := range ts {
			if t.kind == k {
				out[i] = out[i] * of / total[k]
				left -= out[i]
			}
		}
	}
	if count['*'] > 0 {
		last, of := 0, left
		for i, t := range ts {
			if t.kind == '*' {
				out[i] = out[i] * of / total['*']
				left -= out[i]
				last = i
			}
		}
		out[last] += left
		return out
	}
	for _, k := range []byte{'%', 0} {
		if left > 0 && total[k] > 0 {
			of := left
			for i, t := range ts {
				if t.kind == k {
					more := of * out[i] / total[k]
					out[i] += more
					left -= more
				}
			}
			break
		}
	}
	for _, k := range []byte{'%', 0} {
		if left > 0 && count[k] > 0 {
			more := left / count[k]
			for i, t := range ts {
				if t.kind == k {
					out[i] += more
					left -= more
				}
			}
		}
	}
	out[len(out)-1] += left
	return out
}

// framesBordered says whether frameset or frame n has bars beside it: as
// its frameborder says, or that of what it's in.
func framesBordered(n *dom.Node) bool {
	for ; isFrameset(n) || isFrame(n); n = n.ParentElement() {
		if n.HasAttr("frameborder") {
			switch strings.ToLower(strings.TrimSpace(n.Attr("frameborder"))) {
			case "0", "no":
				return false
			}
			return true
		}
	}
	return true
}

// frameBar is how thick the bars in frameset n are.
func frameBar(n *dom.Node) int {
	if !framesBordered(n) {
		return 0
	}
	for ; isFrameset(n); n = n.ParentElement() {
		if n.HasAttr("border") {
			w, _ := style.HTMLInteger(n.Attr("border"))
			return max(0, w)
		}
	}
	return 6
}

// framesIn are the boxes of the frames and framesets in frameset b.
func framesIn(b *Box) []*Box {
	var out []*Box
	for _, c := range b.Children {
		if (isFrame(c.Node) || isFrameset(c.Node)) && c.Pseudo == "" && !c.Anonymous {
			out = append(out, c)
		}
	}
	return out
}

// frameset lays out the frames in frameset b, w wide and h high (h < 0: as
// high as the window), and returns how high it is.
func (l *Layout) frameset(b *Box, w, h float32) float32 {
	if h < 0 {
		h = l.vh
	}
	bar := frameBar(b.Node)
	ct, rt := frameTracks(b.Node.Attr("cols")), frameTracks(b.Node.Attr("rows"))
	cols := frameSizes(ct, int(w)-bar*(len(ct)-1))
	rows := frameSizes(rt, int(h)-bar*(len(rt)-1))
	b.bars = &frameBars{cols: cols, rows: rows, bar: bar}
	kids := framesIn(b)
	b.Children = b.Children[:0:0]
	x, y := 0, 0
	for i, c := range kids {
		cw, ch := 0, 0
		if r, k := i/len(cols), i%len(cols); r < len(rows) {
			if k == 0 {
				if x = 0; r > 0 {
					y += rows[r-1] + bar
				}
			}
			cw, ch = cols[k], rows[r]
		} else {
			x, y = 0, 0 // (no room for it)
		}
		edges(c, float32(cw))
		c.M = [4]float32{}
		c.forced = &[2]float32{float32(cw), float32(ch)}
		l.block(c, float32(cw), float32(ch), true, nil, 0, 0)
		c.forced = nil
		c.M = [4]float32{}
		c.X, c.Y = float32(x), float32(y)
		x += cw + bar
		b.Children = append(b.Children, c)
	}
	return h
}

// frameBars is how a frameset is shared out.
type frameBars struct {
	cols, rows []int
	bar        int
}

// frameBars draws the bars in frameset b, at (x, y), w by h: those beside
// anything that has them.
func (pt *painter) frameBars(b *Box, x, y, w, h float32) {
	f := b.bars
	if f == nil || f.bar == 0 {
		return
	}
	has := func(c *Box) bool { return framesBordered(c.Node) }
	nc := len(f.cols)
	colBar, rowBar := make([]bool, nc+1), make([]bool, len(f.rows)+1)
	for i, c := range framesIn(b) {
		if r, k := i/nc, i%nc; r < len(f.rows) && has(c) {
			colBar[k], colBar[k+1], rowBar[r], rowBar[r+1] = true, true, true, true
		}
	}
	fill := style.RGB8(208, 208, 208)
	for n := b.Node; isFrameset(n); n = n.ParentElement() {
		if c, ok := style.HTMLColor(n.Attr("bordercolor")); ok {
			fill = c
			break
		}
	}
	draw := func(x, y, w, h float32, along bool) {
		rect := func(x, y, w, h float32, c zp.Color) {
			pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Fill: c})
		}
		rect(x, y, w, h, zc(fill))
		if f.bar < 3 {
			return
		}
		dark, black := zp.RGB(170, 170, 170), zp.RGB(0, 0, 0)
		if along {
			rect(x, y, w, 1, dark)
			rect(x, y+h-1, w, 1, black)
		} else {
			rect(x, y, 1, h, dark)
			rect(x+w-1, y, 1, h, black)
		}
	}
	bar := float32(f.bar)
	at := x
	for i, cw := range f.cols[:nc-1] {
		if at += float32(cw); colBar[i+1] {
			draw(at, y, bar, h, false)
		}
		at += bar
	}
	at = y
	for i, rh := range f.rows[:len(f.rows)-1] {
		if at += float32(rh); rowBar[i+1] {
			draw(x, at, w, bar, true)
		}
		at += bar
	}
}

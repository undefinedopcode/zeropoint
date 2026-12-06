package svg

import (
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// SVG text (zeropoint): <text> and its <tspan>s, laid out on a line from
// their x, y, dx and dy (their first values) and anchored, each run of
// characters shaped by Doc.Shape into its glyphs' outlines, which are
// filled and stroked as a path is. (Not yet: per-character positions
// and rotations, <textPath>, vertical text.)

// Font is text's font, as SVG's properties have it.
type Font struct {
	Families []string // in order; generic ones lower case
	Size     float64  // in user units
	Weight   int      // 1 to 1000
	Italic   bool
}

// TextRun is text shaped: its glyphs' outlines (from its start on its
// alphabetic baseline, y down), how far it advances, and its font's
// ascent and descent (both up from the baseline as positive numbers,
// the descent below it).
type TextRun struct {
	Segs                     []icon.Seg
	Advance, Ascent, Descent float64
}

// inheritText is inherit for text's properties.
func (r *renderer) inheritText(st state, p map[string]string) state {
	if v, ok := p["font-family"]; ok {
		if f := families(v); len(f) > 0 {
			st.font.Families = f
		}
	}
	if v, ok := p["font-size"]; ok {
		st.font.Size = fontSize(v, st.font.Size, r.vp)
	}
	if v, ok := p["font-weight"]; ok {
		st.font.Weight = fontWeight(v, st.font.Weight)
	}
	if v, ok := p["font-style"]; ok {
		st.font.Italic = v == "italic" || v == "oblique"
	}
	if v, ok := p["text-anchor"]; ok {
		st.anchor = strings.TrimSpace(v)
	}
	for _, k := range []string{"dominant-baseline", "alignment-baseline"} {
		if v, ok := p[k]; ok {
			st.baseline = strings.TrimSpace(v)
		}
	}
	return st
}

// families is a font-family list's names.
func families(v string) []string {
	var out []string
	for _, f := range strings.Split(v, ",") {
		f = strings.TrimSpace(f)
		if len(f) >= 2 && (f[0] == '"' || f[0] == '\'') && f[len(f)-1] == f[0] {
			if u, err := strconv.Unquote(`"` + strings.ReplaceAll(f[1:len(f)-1], `"`, `\"`) + `"`); err == nil {
				f = u
			} else {
				f = f[1 : len(f)-1]
			}
		} else {
			switch g := strings.ToLower(f); g {
			case "serif", "sans-serif", "monospace", "cursive", "fantasy", "system-ui", "ui-sans-serif", "ui-serif", "ui-monospace":
				f = g
			}
		}
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

// fontSize is a font-size's size, in a parent's of size parent.
func fontSize(v string, parent float64, vp [2]float64) float64 {
	v = strings.TrimSpace(strings.ToLower(v))
	if k, ok := map[string]float64{"xx-small": 9, "x-small": 10, "small": 13, "medium": 16, "large": 18,
		"x-large": 24, "xx-large": 32, "xxx-large": 48}[v]; ok {
		return k
	}
	switch v {
	case "smaller":
		return parent / 1.2
	case "larger":
		return parent * 1.2
	}
	if f := emLength(v, parent, parent); f > 0 {
		return f
	}
	return parent
}

// emLength is a length in which em is size (and % of base).
func emLength(v string, size, base float64) float64 {
	v = strings.TrimSpace(v)
	switch {
	case strings.HasSuffix(v, "rem"):
		return num(strings.TrimSuffix(v, "rem")) * 16
	case strings.HasSuffix(v, "em"):
		return num(strings.TrimSuffix(v, "em")) * size
	case strings.HasSuffix(v, "ex"):
		return num(strings.TrimSuffix(v, "ex")) * size / 2
	}
	return unitLength(v, base)
}

func fontWeight(v string, parent int) int {
	switch v = strings.TrimSpace(strings.ToLower(v)); v {
	case "normal":
		return 400
	case "bold":
		return 700
	case "bolder":
		return min(900, max(parent+300, 400))
	case "lighter":
		return max(100, min(parent-300, 400))
	}
	if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 1000 {
		return n
	}
	return parent
}

// textPiece is a run of a <text>'s characters, shaped, where it goes.
type textPiece struct {
	run   TextRun
	x, y  float64
	st    state
	chunk int // a text chunk's (anchored together): from each new x or y
}

// text draws a <text> element (its own properties in st).
func (r *renderer) text(n *node, m icon.Affine, st state) {
	if r.d.Shape == nil {
		return
	}
	strs := collapsed(n)
	var pieces []textPiece
	var x, y float64
	chunk := 0
	var walk func(e *node, st state)
	walk = func(e *node, st state) {
		p := r.props(e)
		if e != n {
			if p["display"] == "none" {
				return
			}
			st = r.inherit(st, p)
		}
		xs, ys := strings.Fields(strings.ReplaceAll(p["x"], ",", " ")), strings.Fields(strings.ReplaceAll(p["y"], ",", " "))
		if len(xs) > 0 || len(ys) > 0 {
			chunk++
		}
		if len(xs) > 0 {
			x = emLength(xs[0], st.font.Size, r.vp[0])
		}
		if len(ys) > 0 {
			y = emLength(ys[0], st.font.Size, r.vp[1])
		}
		if d := strings.Fields(strings.ReplaceAll(p["dx"], ",", " ")); len(d) > 0 {
			x += emLength(d[0], st.font.Size, r.vp[0])
		}
		if d := strings.Fields(strings.ReplaceAll(p["dy"], ",", " ")); len(d) > 0 {
			y += emLength(d[0], st.font.Size, r.vp[1])
		}
		for _, k := range e.kids {
			switch k.name {
			case "#text":
				if s := strs[k]; s != "" {
					run := r.d.Shape(s, st.font)
					pieces = append(pieces, textPiece{run: run, x: x, y: y, st: st, chunk: chunk})
					x += run.Advance
				}
			case "tspan", "a":
				walk(k, st)
			}
		}
	}
	walk(n, st)
	// Each chunk anchored by its first piece's text-anchor.
	for i := 0; i < len(pieces); {
		j, lo, hi := i, pieces[i].x, pieces[i].x
		for ; j < len(pieces) && pieces[j].chunk == pieces[i].chunk; j++ {
			lo, hi = min(lo, pieces[j].x), max(hi, pieces[j].x+pieces[j].run.Advance)
		}
		shift := 0.0
		switch pieces[i].st.anchor {
		case "middle":
			shift = -(hi - lo) / 2
		case "end":
			shift = -(hi - lo)
		}
		for k := i; k < j; k++ {
			pieces[k].x += shift
		}
		i = j
	}
	for _, pc := range pieces {
		if !pc.st.visible || len(pc.run.Segs) == 0 {
			continue
		}
		asc, desc := pc.run.Ascent, pc.run.Descent
		dy := 0.0
		switch pc.st.baseline {
		case "central", "middle":
			dy = (asc - desc) / 2
		case "hanging":
			dy = asc * 0.8
		case "text-before-edge", "text-top":
			dy = asc
		case "text-after-edge", "text-bottom", "ideographic":
			dy = -desc
		case "mathematical":
			dy = asc / 2
		}
		st := pc.st
		st.evenOdd = false // (glyphs are nonzero)
		r.paintShape(pc.run.Segs, "text", m.Mul(icon.Affine{1, 0, 0, 1, pc.x, pc.y + dy}), st)
	}
}

// collapsed is a <text>'s character data, white space as SVG has it: line
// breaks gone, tabs spaces, runs of spaces one, none at its start or end.
func collapsed(n *node) map[*node]string {
	out := map[*node]string{}
	var texts []*node
	var each func(e *node)
	each = func(e *node) {
		for _, k := range e.kids {
			if k.name == "#text" {
				texts = append(texts, k)
			} else if k.name == "tspan" || k.name == "a" {
				each(k)
			}
		}
	}
	each(n)
	space := true // (none at the start)
	last := -1
	for i, t := range texts {
		var b strings.Builder
		for _, c := range t.text {
			switch c {
			case '\n', '\r':
				continue
			case '\t':
				c = ' '
			}
			if c == ' ' {
				if space {
					continue
				}
				space = true
			} else {
				space = false
			}
			b.WriteRune(c)
		}
		out[t] = b.String()
		if b.Len() > 0 {
			last = i
		}
	}
	if last >= 0 {
		out[texts[last]] = strings.TrimRight(out[texts[last]], " ")
	}
	return out
}

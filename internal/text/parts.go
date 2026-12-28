package text

import (
	"slices"

	"github.com/go-text/typesetting/shaping"
)

// ShapeParts shapes str as one, on a line, and cuts it where ends (in
// runes) say: what kerns and joins across the cuts does. A ligature across
// one is the first's, and takes no room in the next. Parts' glyphs are
// where they are on the whole line; their clusters count from the part's
// start. nil if it can't.
func (s *System) ShapeParts(str string, st Style, ends []int) []*Line {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.shapeWrap(str, st, Wrap{})
	if len(b.Lines) != 1 || len(ends) == 0 || b.Lines[0].Runes != ends[len(ends)-1] {
		return nil
	}
	if !slices.Equal(b.ends, ends) {
		b.ends, b.parts = slices.Clone(ends), b.Lines[0].cut(ends)
	}
	return b.parts
}

func (l *Line) cut(ends []int) []*Line {
	n := l.Runes
	starts := make([]bool, n+1) // where clusters do
	starts[n] = true
	order := 0 // the glyphs' clusters': 1 rising, -1 falling, 2 neither
	for i, g := range l.Glyphs {
		if g.Cluster >= 0 && g.Cluster < n {
			starts[g.Cluster] = true
		}
		if i > 0 {
			if d := g.Cluster - l.Glyphs[i-1].Cluster; d > 0 && order < 0 || d < 0 && order == 1 {
				order = 2
			} else if order == 0 && d != 0 {
				order = min(1, max(-1, d))
			}
		}
	}
	out := make([]*Line, len(ends))
	from, at := 0, 0
	if order < 0 {
		at = len(l.Glyphs)
	}
	for i, to := range ends {
		p := &Line{Ascent: l.Ascent, Descent: l.Descent, Runes: to - from, size: l.size}
		if len(l.rtl) >= to {
			p.rtl = l.rtl[from:to]
		}
		switch order {
		case 0, 1:
			j := at
			for j < len(l.Glyphs) && l.Glyphs[j].Cluster < to {
				j++
			}
			p.Glyphs = slices.Clone(l.Glyphs[at:j])
			at = j
		case -1:
			j := at
			for j > 0 && l.Glyphs[j-1].Cluster < to {
				j--
			}
			p.Glyphs = slices.Clone(l.Glyphs[j:at])
			at = j
		default:
			for _, g := range l.Glyphs {
				if g.Cluster >= from && g.Cluster < to {
					p.Glyphs = append(p.Glyphs, g)
				}
			}
		}
		for k := range p.Glyphs {
			p.Glyphs[k].Cluster -= from
			p.Width += p.Glyphs[k].adv
		}
		// (what's of a cluster that began before the part, and its end
		// inside one, are at that cluster's end)
		p.carets = slices.Clone(l.carets[from : to+1])
		for k := from; k < to && !starts[k]; k++ {
			p.carets[k-from] = l.carets[clusterEnd(starts, k)]
		}
		if !starts[to] {
			p.carets[to-from] = l.carets[clusterEnd(starts, to)]
		}
		out[i] = p
		from = to
	}
	return out
}

func clusterEnd(starts []bool, i int) int {
	for !starts[i] {
		i++
	}
	return i
}

// shapeBeside shapes run, with what's before and after its paragraph (0 if
// nothing) there for its letters to join.
func (s *System) shapeBeside(run shaping.Input, before, after rune) shaping.Output {
	if run.RunStart > 0 {
		before = 0
	}
	if run.RunEnd < len(run.Text) {
		after = 0
	}
	if before == 0 && after == 0 {
		return s.shaper.Shape(run)
	}
	n := 0
	text := make([]rune, 0, len(run.Text)+2)
	if before != 0 {
		text, n = append(text, before), 1
	}
	text = append(text, run.Text...)
	if after != 0 {
		text = append(text, after)
	}
	run.Text, run.RunStart, run.RunEnd = text, run.RunStart+n, run.RunEnd+n
	out := s.shaper.Shape(run)
	out.Runes.Offset -= n
	for i := range out.Glyphs {
		out.Glyphs[i].ClusterIndex -= n
	}
	return out
}

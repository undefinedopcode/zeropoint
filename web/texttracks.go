package web

// Text tracks: the scripts' side is zscript_tracks.js (TextTrack, VTTCue,
// the <track> element's loading, time marches on). The engine tells it
// when a <track> is put in or taken out of a media element, or its src
// changes, and keeps the cues it says are showing, to draw over the
// video.

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

//go:embed zscript_tracks.js
var scriptTracks string

// isTrackEl says whether n is an HTML <track>.
func isTrackEl(n *dom.Node) bool {
	return n.Type == dom.ElementNode && n.Namespace == "" && n.Is(atom.Track)
}

// trackMoved tells the scripts a <track> was put in (or, from non-nil,
// taken out of) a media element.
func (e *scriptEnv) trackMoved(n, from *dom.Node) {
	if !isTrackEl(n) {
		return
	}
	if p := n.Parent; from == nil && p != nil && isMediaEl(p) || from != nil && isMediaEl(from) {
		e.mediaNudge(n, "track")
	}
}

// tracksParsed tells the scripts of the <track>s the parser put in media
// elements.
func (e *scriptEnv) tracksParsed(root *dom.Node) {
	root.Walk(func(x *dom.Node) bool {
		if isTrackEl(x) && x.Parent != nil && isMediaEl(x.Parent) {
			e.mediaNudge(x, "track")
		}
		return true
	})
}

// vttShow is a cue showing, as the scripts' side gives it: its text's
// runs ([text, italic, bold, underline]) and its WebVTT settings.
type vttShow struct {
	Runs          [][4]any        `json:"runs"`
	Vertical      string          `json:"vertical"`
	Snap          bool            `json:"snap"`
	Line          any             `json:"line"` // a number, or "auto"
	LineAlign     string          `json:"lineAlign"`
	Position      any             `json:"position"`
	PositionAlign string          `json:"positionAlign"`
	Size          float64         `json:"size"`
	Align         string          `json:"align"`
	Order         float64         `json:"order"`
	Region        json.RawMessage `json:"region"`
}

// mediaCuesSet keeps the cues media element n shows now (JSON from the
// scripts' side), and has it drawn again.
func (e *scriptEnv) mediaCuesSet(n *dom.Node, data string) {
	if n == nil {
		return
	}
	var shows []vttShow
	if json.Unmarshal([]byte(data), &shows) != nil {
		return
	}
	if e.mediaCueShows == nil {
		e.mediaCueShows = map[*dom.Node][]vttShow{}
	}
	if len(shows) == 0 {
		delete(e.mediaCueShows, n)
	} else {
		e.mediaCueShows[n] = shows
	}
	z := e.z
	z.mu.Lock()
	z.paintGen++
	z.mu.Unlock()
	z.restyled()
}

// cueRun is a piece of a cue's text in one style.
type cueRun struct {
	text                    string
	italic, bold, underline bool
}

// runs is the cue's text as runs.
func (c *vttShow) runs() []cueRun {
	var out []cueRun
	for _, r := range c.Runs {
		s, _ := r[0].(string)
		on := func(v any) bool { f, _ := v.(float64); return f != 0 }
		out = append(out, cueRun{s, on(r[1]), on(r[2]), on(r[3])})
	}
	return out
}

// cueNum is a setting that's a number or "auto": the number, or false.
func cueNum(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// cueBox is where a cue's laid out (WebVTT's "apply WebVTT cue
// settings", for horizontal cues: vertical ones are laid out as these
// are), in percentages of the video's width: its left edge and width.
func (c *vttShow) cueBox() (left, width float64) {
	align := c.Align
	pos, ok := cueNum(c.Position)
	if !ok {
		switch align {
		case "start", "left":
			pos = 0
		case "end", "right":
			pos = 100
		default:
			pos = 50
		}
	}
	pa := c.PositionAlign
	if pa == "auto" || pa == "" {
		switch align {
		case "start", "left":
			pa = "line-left"
		case "end", "right":
			pa = "line-right"
		default:
			pa = "center"
		}
	}
	var most float64
	switch pa {
	case "line-left":
		most = 100 - pos
	case "line-right":
		most = pos
	default:
		most = 2 * min(pos, 100-pos)
	}
	width = min(c.Size, most)
	switch pa {
	case "line-left":
		left = pos
	case "line-right":
		left = pos - width
	default:
		left = pos - width/2
	}
	return left, width
}

// cueWord is a piece of a cue's line, as wrapped: a run's text that
// doesn't break.
type cueWord struct {
	cueRun
	w float32
}

// cueLines breaks a cue's runs into lines no wider than w, with measure
// giving a piece of text's width in a style.
func cueLines(runs []cueRun, w float32, measure func(string, cueRun) float32) [][]cueWord {
	var lines [][]cueWord
	var line []cueWord
	var lw float32
	flush := func() {
		// (spaces at the line's end aren't shown)
		for len(line) > 0 && strings.TrimSpace(line[len(line)-1].text) == "" {
			lw -= line[len(line)-1].w
			line = line[:len(line)-1]
		}
		if k := len(line) - 1; k >= 0 && strings.HasSuffix(line[k].text, " ") {
			line[k].text = strings.TrimRight(line[k].text, " ")
			line[k].w = measure(line[k].text, line[k].cueRun)
		}
		lines = append(lines, line)
		line, lw = nil, 0
	}
	for _, r := range runs {
		parts := strings.Split(r.text, "\n")
		for i, part := range parts {
			if i > 0 {
				flush()
			}
			// words with their spaces after them
			for len(part) > 0 {
				j := strings.IndexByte(part, ' ')
				word := part
				if j >= 0 {
					word = part[:j+1]
				}
				part = part[len(word):]
				ww := measure(word, r)
				if lw+ww > w && len(line) > 0 && strings.TrimSpace(word) != "" {
					flush()
				}
				if len(line) == 0 && strings.TrimSpace(word) == "" {
					continue // (no spaces at a line's start)
				}
				line = append(line, cueWord{cueRun{word, r.italic, r.bold, r.underline}, ww})
				lw += ww
			}
		}
	}
	if len(line) > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

// paintCues draws the cues media element n shows, over its w×h content
// box, above bottom (the top of its controls, if it has them): white
// text on a dark backing, 5% of the video's height, as browsers draw
// them.
func (p zeroPaint) paintCues(n *dom.Node, pt *zp.Painter, w, h, bottom float32) {
	e := p.z.scriptsOn()
	if e == nil || len(e.mediaCueShows[n]) == 0 || w <= 0 || h <= 0 {
		return
	}
	shows := append([]vttShow(nil), e.mediaCueShows[n]...)
	sort.SliceStable(shows, func(i, j int) bool { return shows[i].Order < shows[j].Order })
	fs := max(h*0.05, 10)
	style := func(r cueRun) zp.TextStyle {
		return zp.TextStyle{Color: zp.RGB(255, 255, 255), Font: "sans-serif", Size: fs, Bold: r.bold, Italic: r.italic}
	}
	measure := func(s string, r cueRun) float32 { tw, _ := pt.MeasureText(s, style(r)); return tw }
	_, lh := pt.MeasureText("M", style(cueRun{}))
	pad := fs * 0.25
	stack := bottom                        // (where the next cue on an auto line goes up from)
	for i := len(shows) - 1; i >= 0; i-- { // (later cues lower)
		c := &shows[i]
		left, width := c.cueBox()
		bx, bw := float32(left)/100*w, float32(width)/100*w
		lines := cueLines(c.runs(), bw-2*pad, measure)
		bh := float32(len(lines)) * lh
		var y float32
		line, numbered := cueNum(c.Line)
		switch {
		case c.Snap && !numbered:
			y = stack - bh
			stack = y
		case c.Snap && line >= 0:
			y = float32(line) * lh
		case c.Snap:
			y = bottom + float32(line+1)*lh - bh
		default:
			if !numbered {
				line = 100
			}
			y = float32(line) / 100 * h
			switch c.LineAlign {
			case "center":
				y -= bh / 2
			case "end":
				y -= bh
			}
		}
		y = max(0, min(y, bottom-bh))
		for _, ln := range lines {
			var lw float32
			for _, wd := range ln {
				lw += wd.w
			}
			x := bx + (bw-lw)/2
			switch c.Align {
			case "start", "left":
				x = bx + pad
			case "end", "right":
				x = bx + bw - lw - pad
			}
			if lw > 0 {
				pt.Rect(x-pad, y, lw+2*pad, lh, zp.RGBA(0, 0, 0, 0.8))
			}
			for _, wd := range ln {
				pt.Text(x, y, wd.text, style(wd.cueRun))
				if wd.underline {
					tw := wd.w
					if t := strings.TrimRight(wd.text, " "); t != wd.text {
						tw = measure(t, wd.cueRun)
					}
					pt.Rect(x, y+lh*0.88, tw, max(1, fs/14), zp.RGB(255, 255, 255))
				}
				x += wd.w
			}
			y += lh
		}
	}
}

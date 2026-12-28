package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// setTypes are the kinds of picture an image-set() may say it has.
var setTypes = map[string]bool{
	"image/png": true, "image/apng": true, "image/jpeg": true, "image/jpg": true, "image/pjpeg": true, "image/gif": true,
	"image/webp": true, "image/avif": true, "image/svg+xml": true, "image/bmp": true, "image/x-ms-bmp": true, "image/x-xbitmap": true,
	"image/x-icon": true, "image/vnd.microsoft.icon": true, "image/jxl": true,
}

// fromSet is the picture an image-set() stands for here: the first of
// the least resolution that's enough for the screen, or of the greatest;
// one that shows nothing if there's none of a kind we know.
func (c *computer) fromSet(parts [][]css.Token) *Image {
	want := 1.0
	if c.u.scale > 0 {
		want = c.u.scale
	}
	best := &Image{}
	at := -1.0
	for _, p := range parts {
		ws := words(css.TrimWS(p))
		if len(ws) == 0 {
			continue
		}
		res, known := 1.0, true
		for _, w := range ws[1:] {
			switch t := w[0]; {
			case t.Kind == css.Function && strings.EqualFold(t.Value, "type"):
				in, _ := css.Block(w, 0)
				if in = css.TrimWS(in); len(in) == 1 {
					kind, _, _ := strings.Cut(in[0].Value, ";")
					known = setTypes[strings.ToLower(strings.TrimSpace(kind))]
				}
			case t.Kind == css.Dimension:
				res, _ = plainUnit(t.Num, strings.ToLower(t.Unit))
			case t.Kind == css.Function && isMath(t.Value):
				if e := (&mparser{ts: w}).function(); e != nil && e.op == 'n' {
					res = max(0, e.n)
				}
			}
		}
		if !known || at >= 0 && (at >= want && (res >= at || res < want) || at < want && res <= at) {
			continue
		}
		im := &Image{}
		if t := ws[0][0]; t.Kind == css.String {
			im.URL = c.resolveURL(t.Value)
		} else if got, ok := c.image(ws[0]); ok && got != nil {
			im = got
		}
		if at = res; res <= 0 {
			im = &Image{}
		}
		if im.URL != "" && res != 1 {
			im.Density = float32(res)
		}
		best = im
	}
	return best
}

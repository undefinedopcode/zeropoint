package web

import (
	"context"
	"image"
	"io"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
	"golang.org/x/image/draw"
	"golang.org/x/net/html/atom"
)

// iconSize is the most pixels across an icon's picture is kept at.
const iconSize = 64

// Icon is the page's icon (its favicon), once it's loaded: nil if it
// has none, or it hasn't loaded yet. WebIconChanged reports it changing.
func (z *Zero) Icon() image.Image {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.icon
}

// iconLinks are the addresses of d's icons, best first: its <link
// rel=icon>s, those nearest 32 pixels square first (an SVG's any size),
// and then the site's /favicon.ico.
func iconLinks(d *zeroDoc) []string {
	if d == nil || d.dom == nil || d.url == nil {
		return nil
	}
	base := d.base
	if base == nil {
		base = d.url
	}
	type cand struct {
		u    string
		rank int
	}
	var cs []cand
	d.dom.Root.WalkShadow(func(n *dom.Node) bool {
		if n.Is(atom.Body) {
			return false
		}
		if !n.Is(atom.Link) {
			return true
		}
		rels := strings.Fields(strings.ToLower(n.Attr("rel")))
		href := strings.TrimSpace(n.Attr("href"))
		if !has(rels, "icon") || href == "" {
			return true
		}
		u, err := refURL(base, href)
		if err != nil {
			return true
		}
		cs = append(cs, cand{u.String(), iconRank(n.Attr("sizes"), n.Attr("type"), u.Path)})
		return true
	})
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].rank < cs[j].rank })
	var out []string
	for _, c := range cs {
		out = append(out, c.u)
	}
	if d.url.Scheme == "http" || d.url.Scheme == "https" {
		out = append(out, (&url.URL{Scheme: d.url.Scheme, Host: d.url.Host, Path: "/favicon.ico"}).String())
	}
	return out
}

// iconRank is how well an icon of these sizes and type would do (lower
// better): 32 to 64 pixels best, then larger, then unknown, then
// smaller.
func iconRank(sizes, typ, path string) int {
	if strings.Contains(typ, "svg") || strings.HasSuffix(strings.ToLower(path), ".svg") || strings.EqualFold(strings.TrimSpace(sizes), "any") {
		return 1
	}
	best := 0
	for _, s := range strings.Fields(strings.ToLower(sizes)) {
		w, _, ok := strings.Cut(s, "x")
		if n, err := strconv.Atoi(w); ok && err == nil {
			best = max(best, n)
		}
	}
	switch {
	case best >= 32 && best <= 64:
		return 0
	case best > 64:
		return 2 + best/1000
	case best == 0:
		return 4
	}
	return 6 + (32 - best)
}

// iconLinksChanged looks at d's icon links again, a script having
// changed a <link>, and loads its icon again if they've changed (once
// the page has loaded: till then, its load does).
func (z *Zero) iconLinksChanged(d *zeroDoc) {
	if !z.iconsOn || z.host != nil {
		return
	}
	z.mu.Lock()
	ready := z.doc == d && !z.loading && !d.coming.Load()
	z.mu.Unlock()
	if !ready {
		return
	}
	links := iconLinks(d)
	z.mu.Lock()
	same := slices.Equal(links, z.iconLinks)
	if !same {
		z.iconLinks = links
	}
	z.mu.Unlock()
	if !same {
		go z.loadIcon(d, links)
	}
}

// loadIcon fetches d's icon, the first of links that decodes, and makes
// it the page's (if d is still its document).
func (z *Zero) loadIcon(d *zeroDoc, links []string) {
	z.mu.Lock()
	z.iconLinks = links
	z.mu.Unlock()
	var img image.Image
	for _, s := range links {
		if img = z.fetchIcon(d, s); img != nil {
			break
		}
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.doc != d || !slices.Equal(links, z.iconLinks) {
		return // (another page's, or links changed since)
	}
	if img == nil && z.icon == nil {
		return
	}
	z.icon = img
	z.effects = append(z.effects, zp.WebIconChanged{Icon: img})
	z.notify()
}

func (z *Zero) fetchIcon(d *zeroDoc, s string) image.Image {
	if p := d.pol.Load(); p != nil {
		if u, err := url.Parse(s); err == nil && !p.lets("img-src", u) {
			return nil
		}
	}
	return z.pictureAt(context.Background(), d.url, s, iconSize)
}

// pictureAt is the picture at s, for the page at from, at most size
// pixels across (an SVG: that); nil if it doesn't come.
func (z *Zero) pictureAt(ctx context.Context, from *url.URL, s string, size int) image.Image {
	u, err := url.Parse(s)
	if err != nil {
		return nil
	}
	var data []byte
	ctype := ""
	if u.Scheme == "data" {
		if data, err = dataURL(s); err != nil {
			return nil
		}
		if i := strings.IndexAny(u.Opaque, ";,"); i >= 0 {
			ctype = u.Opaque[:i]
		}
	} else {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		r, err := fetchVia(ctx, z.fetch, &Request{URL: u, Referrer: from, Dest: "image", by: "-"})
		if err != nil {
			return nil
		}
		data, err = io.ReadAll(io.LimitReader(r.Body, 4<<20))
		r.Body.Close()
		if err != nil || r.Status >= 400 {
			return nil
		}
		ctype = r.ContentType
	}
	if isSVG(ctype, u.Path, data) {
		doc, err := svg.Parse(data)
		if err != nil {
			return nil
		}
		doc.Whole = true
		pix := doc.Render(size, size)
		if len(pix) != 4*size*size {
			return nil
		}
		return &image.RGBA{Pix: pix, Stride: 4 * size, Rect: image.Rect(0, 0, size, size)}
	}
	img, _, err := decodeImage(data)
	if err != nil || img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil
	}
	if b.Dx() > size || b.Dy() > size {
		k := float64(size) / float64(max(b.Dx(), b.Dy()))
		out := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k))))
		draw.CatmullRom.Scale(out, out.Bounds(), img, b, draw.Src, nil)
		img = out
	}
	return img
}

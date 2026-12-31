package layout

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Images that styles put in the page: content's, in ::before and the like
// or in an element's place, and list-style-image's.

// contentImage is the image that s, an element's style, has it show in
// place of what's in it: content being an image and nothing else.
func contentImage(s *style.Style) *style.Image {
	if len(s.Content) == 1 && s.Content[0].Kind == "image" {
		return s.Content[0].Image
	}
	return nil
}

// showing is what shows im: its picture, or a gradient, which has no size
// of its own.
func (b *builder) showing(s *style.Style, im *style.Image) *Replaced {
	if im.URL == "" {
		return &Replaced{Grad: im.Grad}
	}
	url := pictureURL(s, im)
	b.sized(url)
	return &Replaced{URL: url, Density: im.Density}
}

// shownImage is an image's size as it was when boxes were made for it: an
// element's are made again when it's otherwise.
type shownImage struct {
	url  string
	w, h int
	ok   bool
	had  bool // ok says if it failed, and nothing asks its size (failed)
}

// sized is how big the image at url is, noted for the element being made.
func (b *builder) sized(url string) shownImage {
	im := b.imageNow(url)
	if !slices.Contains(b.pictures, im) {
		b.pictures = append(b.pictures, im)
	}
	return im
}

func (b *builder) imageNow(url string) shownImage {
	im := shownImage{url: url}
	if b.l != nil && b.l.Images != nil {
		if b.l.Wants != nil {
			b.l.Wants(url)
		}
		im.w, im.h, im.ok = b.l.Images(url)
	}
	return im
}

// imagesMoved says whether any of those has come, or failed, since.
func (b *builder) imagesMoved(was []shownImage) bool {
	return slices.ContainsFunc(was, func(im shownImage) bool {
		if im.had {
			return b.failedNow(im.url) != im.ok
		}
		return b.imageNow(im.url) != im
	})
}

// picture is a box for im in generated content styled s, or nil if it
// couldn't be loaded: as big as it is, whatever s says; a gradient fills
// the box it's in.
func (b *builder) picture(s *style.Style, im *style.Image) *Box {
	rep := b.showing(s, im)
	is := style.Anonymous(s, style.DisplayInlineBlock)
	if im.URL == "" {
		is.Width, is.Height = style.Pct(100), style.Pct(100)
	} else if now := b.imageNow(rep.URL); !now.ok && now.w < 0 {
		return nil
	}
	return &Box{Kind: Atomic, Style: is, Replaced: rep, Anonymous: true}
}

// markerGap is the space between a marker that's an image and what it's
// beside.
const markerGap = 7

// markerImage is the box for a marker that's s's list-style-image, or nil
// if it has none, or that couldn't be loaded.
func (b *builder) markerImage(s, ms *style.Style) *Box {
	im := s.ListStyleImage
	if im == nil {
		return nil
	}
	p := b.picture(ms, im)
	if p == nil {
		return nil
	}
	if ratio, un := b.unsized(p.Replaced.URL); un {
		half := ms.Font.Size / 2
		p.Style.Width, p.Style.Height = style.Px(half), style.Px(half)
		if ratio > 0 {
			p.Style.Height = style.Px(half / ratio)
		}
	}
	at := 1
	if s.Direction == "rtl" {
		at = 3
	}
	p.Style.Margin[at] = style.Px(markerGap)
	return p
}

// contents are the boxes of content's items in a box of n's styled s: its
// text and its images, in order.
func (b *builder) contents(n *dom.Node, s *style.Style, items []style.ContentItem) (out []*Box) {
	for len(items) > 0 {
		i := slices.IndexFunc(items, func(it style.ContentItem) bool { return it.Kind == "image" })
		text := items
		if i >= 0 {
			text = items[:i]
		}
		if t := b.content(n, s, text); t != "" {
			out = append(out, &Box{Kind: Text, Style: s, Text: t, Anonymous: true})
		}
		if i < 0 {
			break
		}
		if p := b.picture(s, items[i].Image); p != nil {
			out = append(out, p)
		}
		items = items[i+1:]
	}
	return out
}

// unsized says whether an image (at url; "": a gradient) has no size of its
// own, and its ratio, if it has one.
func (b *builder) unsized(url string) (ratio float32, ok bool) {
	if url == "" {
		return 0, true
	}
	if b.l == nil || b.l.Unsized == nil {
		return 0, false
	}
	return b.l.Unsized(url)
}

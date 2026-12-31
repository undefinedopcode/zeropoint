package layout

import (
	"fmt"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// VideoURL is the URL a <video>'s current frame is painted from (the
// engine's images answer for it: its natural size is the video's, once
// it has a frame).
func VideoURL(n *dom.Node) string { return fmt.Sprintf("video:%p", n) }

// AsIs starts the URL of an image that's shown as it is in its file
// (image-orientation: none), not turned as its EXIF says.
const AsIs = "asis:"

// IsVideoURL says whether u is a video's.
func IsVideoURL(u string) bool { return strings.HasPrefix(u, "video:") }

// PaintMedia is a PaintImages that also paints media elements' controls
// into their content box (the painter's origin and size are the box's;
// x, y are where the box is in the view).
type PaintMedia interface {
	PaintMedia(n *dom.Node, p *zp.Painter, x, y float32)
	// MediaFrame says whether a <video> shows its picture (VideoURL's),
	// rather than its poster.
	MediaFrame(n *dom.Node) bool
}

// videoSize is a <video>'s natural size: its frames', once it has one.
func (l *Layout) videoSize(b *Box) (w, h int, ok bool) {
	if b.Node == nil || !b.Node.Is(atom.Video) || l.Images == nil {
		return 0, 0, false
	}
	return l.Images(VideoURL(b.Node))
}

// media paints an <audio> or <video>: a video's frame (else its poster),
// then the controls the engine draws.
func (pt *painter) media(b *Box, x, y, w, h float32) {
	r := b.Replaced
	if pt.images == nil {
		return
	}
	f, ok := pt.images.(PaintMedia)
	if b.Node.Is(atom.Video) {
		if ok && f.MediaFrame(b.Node) {
			pt.image(b, VideoURL(b.Node), x, y, w, h)
		} else if r.URL != "" {
			if nw, _, _ := pt.images.Natural(r.URL); nw >= 0 {
				pt.image(b, r.URL, x, y, w, h)
			}
		}
	}
	if ok {
		pt.p.Within(x+pt.dx, y+pt.dy, w, h, func(p *zp.Painter) { f.PaintMedia(b.Node, p, x+pt.dx, y+pt.dy) })
	}
}

// wants tells the page of the pictures a box styled s is painted with.
func (b *builder) wants(s *style.Style) {
	if b.l == nil || b.l.Wants == nil {
		return
	}
	for i := range s.Background.Layers {
		if u := pictureURL(s, &s.Background.Layers[i].Image); u != "" {
			b.l.Wants(u)
		}
	}
	for i := range s.Mask {
		if u := pictureURL(s, &s.Mask[i].Image); u != "" && !strings.Contains(u, "#") { // (not a <mask> in a file)
			b.l.Wants(u)
		}
	}
	for _, im := range []*style.Image{s.BorderImage, s.ListStyleImage} {
		if im != nil && im.URL != "" {
			b.l.Wants(pictureURL(s, im))
		}
	}
	for i := range s.CursorPics {
		if u := s.CursorPics[i].Image.URL; u != "" {
			b.l.Wants(u)
		}
	}
	if s.Outside != nil && s.Outside.Image != nil && s.Outside.Image.URL != "" {
		b.l.Wants(s.Outside.Image.URL)
	}
}

// pictureURL is the URL of im, one of the pictures of a box styled s.
func pictureURL(s *style.Style, im *style.Image) string {
	if im.URL == "" || s.ImageOrientation != "none" || strings.HasPrefix(im.URL, "data:image/svg") {
		return im.URL
	}
	return AsIs + im.URL
}

// Package pics reads images that may be animated, or not all here yet:
// a GIF, PNG (APNG), JPEG, WebP, AVIF, BMP or JPEG XL file's tracks and
// frames, each frame composed as it's shown, and a still picture's own
// YUV planes. Colours are as they are in the file (profiles aren't
// applied).
package pics

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"time"

	"golang.org/x/image/bmp"

	"github.com/undefinedopcode/zeropoint/web/internal/avif"
	"github.com/undefinedopcode/zeropoint/web/internal/jxl"
)

// ErrMore is for what needs more of the file than there is yet.
var ErrMore = errors.New("pics: more data's needed")

// errBad is a file that's not what it's said to be, or is broken.
var errBad = errors.New("pics: not a valid image")

// maxPixels bounds a picture.
const maxPixels = 1 << 26

// Track is one of a file's pictures: a still, or an animation.
type Track struct {
	Animated bool
	// Repeat is how many times it's shown again after the first (-1:
	// for ever).
	Repeat int
	Frames []time.Duration // how long each is shown
}

// Picture is a decoded frame: Img, or (asked for, and it has them) its
// own planes.
type Picture struct {
	Img   *image.NRGBA
	Alpha bool // it may have transparent pixels
	YUV   *avif.YUV
	// Rows is how much of it there is: all, if it's Complete.
	Rows     int
	Complete bool
}

// File is an image file, or what's come of it.
type File struct {
	Kind   string
	Tracks []Track
	// Prefer is the track shown unless it's said otherwise.
	Prefer int
	// Orient is how a JPEG's to be turned (EXIF's orientation, 1 to 8);
	// what Decode gives isn't.
	Orient int

	data []byte
	done bool
	src  composed   // (GIF, PNG, WebP)
	comp compositor // what it's shown last
	seq  *avif.Sequence
	jxl  []image.Image // (an animation's frames, once one's asked for)
}

// Kind is the kind of image a type's a name for ("": none that's read).
func Kind(mime string) string {
	switch mime {
	case "image/jpeg", "image/jpg", "image/pjpeg":
		return "jpeg"
	case "image/png", "image/x-png", "image/apng":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/avif":
		return "avif"
	case "image/bmp", "image/x-ms-bmp":
		return "bmp"
	case "image/jxl":
		return "jxl"
	}
	return ""
}

// Sniff is the kind of image data is ("": none that's read).
func Sniff(data []byte) string {
	has := func(p string) bool { return bytes.HasPrefix(data, []byte(p)) }
	switch {
	case has("GIF8"):
		return "gif"
	case has(pngSig):
		return "png"
	case has("\xff\xd8"):
		return "jpeg"
	case has("RIFF") && len(data) >= 12 && string(data[8:12]) == "WEBP":
		return "webp"
	case avif.Is(data):
		return "avif"
	case has("BM"):
		return "bmp"
	case jxl.Is(data):
		return "jxl"
	}
	return ""
}

// Parse reads what there is of a file (done: that's all of it): ErrMore
// until its tracks can be told.
func Parse(kind string, data []byte, done bool) (*File, error) {
	f := &File{Kind: kind, Orient: 1}
	return f, f.More(data, done)
}

// More reads the file again, now data's what has come of it.
func (f *File) More(data []byte, done bool) (err error) {
	defer func() {
		if x := recover(); x != nil { // (a broken image, not a crash)
			err = fmt.Errorf("pics: %v", x)
		}
		if err == ErrMore && done {
			err = errBad
		}
	}()
	f.data, f.done = data, done
	still := []Track{{Frames: []time.Duration{0}}}
	switch f.Kind {
	case "gif":
		f.src, err = parseGIF(data)
	case "png":
		f.src, err = parsePNG(data, done)
	case "webp":
		f.src, err = parseWebP(data, done)
	case "jpeg":
		f.Orient, err = parseJPEG(data)
		f.Tracks = still
	case "avif":
		if f.Tracks != nil {
			return nil // (read already)
		}
		return f.parseAVIF(data)
	case "bmp":
		if len(data) < 26 {
			return ErrMore
		}
		if !bytes.HasPrefix(data, []byte("BM")) {
			return errBad
		}
		f.Tracks = still
	case "jxl":
		if !done {
			return ErrMore
		}
		if !jxl.Is(data) {
			return errBad
		}
		f.Tracks = still
		if f.jxl != nil {
			break
		}
		times, plays, err := jxl.Timing(data)
		if err != nil {
			return err
		}
		if len(times) > 1 {
			f.Tracks = []Track{{Animated: true, Repeat: plays - 1, Frames: times}}
		}
	default:
		return errBad
	}
	if err == nil && f.src != nil {
		f.Tracks = []Track{f.src.track()}
	}
	return err
}

func (f *File) parseAVIF(data []byte) error {
	if len(data) < 12 {
		return ErrMore
	}
	if string(data[4:8]) != "ftyp" {
		return errBad
	}
	if !avif.Whole(data) {
		return ErrMore
	}
	seq, err := avif.ParseSequence(data)
	if err != nil {
		seq = nil
	}
	f.Tracks, f.Prefer = nil, 0
	if avif.Is(data) && avif.HasStill(data) {
		f.Tracks = append(f.Tracks, Track{Frames: []time.Duration{0}})
	}
	if seq != nil {
		if len(f.Tracks) > 0 && string(data[8:12]) == "avis" {
			f.Prefer = 1
		}
		f.seq = seq
		f.Tracks = append(f.Tracks, Track{Animated: true, Repeat: seq.Repeat, Frames: seq.Durations})
	}
	if len(f.Tracks) == 0 {
		return errBad
	}
	return nil
}

// Decode is a frame: ErrMore if it isn't all here (unless partial, and
// there's some of it). yuv asks for a still's own planes, if it has any
// that are kept.
func (f *File) Decode(track, i int, partial, yuv bool) (p *Picture, err error) {
	defer func() {
		if x := recover(); x != nil {
			f.comp = compositor{}
			p, err = nil, fmt.Errorf("pics: %v", x)
		}
	}()
	if track < 0 || track >= len(f.Tracks) || i < 0 || i >= len(f.Tracks[track].Frames) {
		return nil, ErrMore
	}
	if f.src != nil {
		if w, ok := f.src.(*webpFile); ok && yuv {
			if y := w.yuv(); y != nil {
				return &Picture{YUV: y, Rows: y.H, Complete: true}, nil
			}
		}
		return f.comp.frame(f.src, i, partial)
	}
	switch f.Kind {
	case "jpeg":
		if !f.done && !jpegEnded(f.data) {
			return nil, ErrMore
		}
		img, err := jpeg.Decode(bytes.NewReader(f.data))
		if err != nil {
			return nil, err
		}
		if yc, ok := img.(*image.YCbCr); ok && yuv {
			if y := fromYCbCr(yc); y != nil {
				y.Primaries, y.Transfer, y.Matrix, y.Full = 1, 13, 6, true
				return &Picture{YUV: y, Rows: y.H, Complete: true}, nil
			}
		}
		return whole(img, false), nil
	case "avif":
		if f.Tracks[track].Animated {
			img, alpha, err := f.seq.Frame(i)
			if err != nil {
				return nil, err
			}
			return whole(img, alpha), nil
		}
		if yuv {
			if y, err := avif.Planes(f.data); err == nil && y != nil {
				return &Picture{YUV: y, Rows: y.H, Complete: true}, nil
			}
		}
		img, err := avif.DecodeBytes(f.data)
		if err != nil {
			return nil, err
		}
		return whole(img, !opaque(img)), nil
	case "bmp":
		if !f.done && len(f.data) < int(binary.LittleEndian.Uint32(f.data[2:])) {
			return nil, ErrMore
		}
		img, err := bmp.Decode(bytes.NewReader(f.data))
		if err != nil {
			return nil, err
		}
		return whole(img, !opaque(img)), nil
	case "jxl":
		if f.Tracks[track].Animated {
			if f.jxl == nil {
				if f.jxl, err = jxl.Frames(f.data); err != nil {
					return nil, err
				}
			}
			if i >= len(f.jxl) {
				return nil, errBad
			}
			return whole(f.jxl[i], !opaque(f.jxl[i])), nil
		}
		img, err := jxl.DecodeBytes(f.data)
		if err != nil {
			return nil, err
		}
		return whole(img, !opaque(img)), nil
	}
	return nil, errBad
}

func whole(img image.Image, alpha bool) *Picture {
	n := NRGBA(img)
	return &Picture{Img: n, Alpha: alpha, Rows: n.Rect.Dy(), Complete: true}
}

func opaque(img image.Image) bool {
	o, ok := img.(interface{ Opaque() bool })
	return ok && o.Opaque()
}

// NRGBA is img so, from (0, 0): itself, if it's that.
func NRGBA(img image.Image) *image.NRGBA {
	b := img.Bounds()
	if n, ok := img.(*image.NRGBA); ok && b.Min == (image.Point{}) && n.Stride == 4*b.Dx() {
		return n
	}
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch m := img.(type) {
	case *image.NRGBA:
		for y := range b.Dy() {
			copy(out.Pix[y*out.Stride:(y+1)*out.Stride], m.Pix[y*m.Stride:])
		}
	case *image.Paletted:
		var pal [256][4]byte
		for i, c := range m.Palette {
			n := color.NRGBAModel.Convert(c).(color.NRGBA)
			pal[i&255] = [4]byte{n.R, n.G, n.B, n.A}
		}
		for y := range b.Dy() {
			for x := range b.Dx() {
				c := pal[m.Pix[y*m.Stride+x]]
				copy(out.Pix[y*out.Stride+4*x:], c[:])
			}
		}
	default:
		if opaque(img) {
			// (premultiplied or not is the same)
			rgba := &image.RGBA{Pix: out.Pix, Stride: out.Stride, Rect: out.Rect}
			draw.Draw(rgba, out.Rect, img, b.Min, draw.Src)
			return out
		}
		for y := range b.Dy() {
			for x := range b.Dx() {
				out.SetNRGBA(x, y, color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA))
			}
		}
	}
	return out
}

// fromYCbCr is a picture's planes, tightly packed (nil: subsampled as no
// pixel format is).
func fromYCbCr(m *image.YCbCr) *avif.YUV {
	w, h := m.Rect.Dx(), m.Rect.Dy()
	y := &avif.YUV{W: w, H: h, Depth: 8}
	switch m.SubsampleRatio {
	case image.YCbCrSubsampleRatio420:
		y.SubX, y.SubY = 1, 1
	case image.YCbCrSubsampleRatio422:
		y.SubX = 1
	case image.YCbCrSubsampleRatio444:
	default:
		return nil
	}
	pack := func(src []byte, stride, w, h int) []byte {
		out := make([]byte, w*h)
		for r := range h {
			copy(out[r*w:(r+1)*w], src[r*stride:])
		}
		return out
	}
	cw, ch := (w+y.SubX)>>y.SubX, (h+y.SubY)>>y.SubY
	c := m.COffset(m.Rect.Min.X, m.Rect.Min.Y)
	y.Planes = [3][]byte{pack(m.Y[m.YOffset(m.Rect.Min.X, m.Rect.Min.Y):], m.YStride, w, h),
		pack(m.Cb[c:], m.CStride, cw, ch), pack(m.Cr[c:], m.CStride, cw, ch)}
	return y
}

// ------------------------------------------------------------- JPEG --

// parseJPEG finds a JPEG's orientation: ErrMore until its frame header.
func parseJPEG(data []byte) (orient int, err error) {
	if len(data) < 2 {
		return 1, ErrMore
	}
	if data[0] != 0xff || data[1] != 0xd8 {
		return 1, errBad
	}
	orient = 1
	for p := data[2:]; ; {
		if len(p) < 4 {
			return orient, ErrMore
		}
		if p[0] != 0xff {
			return orient, errBad
		}
		m := p[1]
		if m == 0xff { // (fill)
			p = p[1:]
			continue
		}
		n := 2 + int(binary.BigEndian.Uint16(p[2:]))
		if len(p) < n {
			return orient, ErrMore
		}
		switch {
		case m == 0xe1 && bytes.HasPrefix(p[4:n], []byte("Exif\x00\x00")):
			if o := exifOrientation(p[10:n]); o != 0 {
				orient = o
			}
		case m >= 0xc0 && m <= 0xcf && m != 0xc4 && m != 0xc8 && m != 0xcc:
			return orient, nil
		case m == 0xda || m == 0xd9:
			return orient, errBad // (a scan of no frame)
		}
		p = p[n:]
	}
}

// Orientation is how a JPEG, PNG or WebP's to be turned to be shown, 1 to
// 8 (1: as it is, and for any other image).
func Orientation(data []byte) int {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		// (its eXIf chunk, if that's before its pixels)
		for p := data[8:]; len(p) >= 12; {
			n := uint64(binary.BigEndian.Uint32(p))
			if n+12 > uint64(len(p)) || string(p[4:8]) == "IDAT" {
				break
			}
			if string(p[4:8]) == "eXIf" {
				return max(1, exifOrientation(p[8:8+n]))
			}
			p = p[n+12:]
		}
		return 1
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		for p := data[12:]; len(p) >= 8; {
			n := uint64(binary.LittleEndian.Uint32(p[4:]))
			if n+8 > uint64(len(p)) {
				break
			}
			if string(p[:4]) == "EXIF" {
				return max(1, exifOrientation(bytes.TrimPrefix(p[8:8+n], []byte("Exif\x00\x00"))))
			}
			p = p[min(n+n&1+8, uint64(len(p))):]
		}
		return 1
	}
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	o, _ := parseJPEG(data)
	return o
}

// jpegEnded says whether a JPEG's end marker has come (after its frame
// header: a thumbnail has its own).
func jpegEnded(data []byte) bool {
	i := bytes.LastIndex(data, []byte{0xff, 0xd9})
	if i < 0 {
		return false
	}
	_, err := parseJPEG(data[:i])
	return err == nil
}

// exifOrientation is a TIFF's orientation tag (0: none, or not one).
func exifOrientation(b []byte) int {
	if len(b) < 8 {
		return 0
	}
	var o binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		o = binary.LittleEndian
	case "MM":
		o = binary.BigEndian
	default:
		return 0
	}
	at := uint64(o.Uint32(b[4:]))
	if at+2 > uint64(len(b)) {
		return 0
	}
	n := int(o.Uint16(b[at:]))
	for p := b[at+2:]; n > 0 && len(p) >= 12; n, p = n-1, p[12:] {
		if o.Uint16(p) == 0x112 && o.Uint16(p[2:]) == 3 {
			if v := int(o.Uint16(p[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}

// Turn is img turned as an orientation says.
func Turn(img image.Image, orient int) image.Image {
	if orient < 2 || orient > 8 {
		return img
	}
	src := NRGBA(img)
	w, h := src.Rect.Dx(), src.Rect.Dy()
	ow, oh := w, h
	if orient > 4 {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch orient {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(out.Pix[dy*out.Stride+4*dx:][:4], src.Pix[y*src.Stride+4*x:][:4])
		}
	}
	return out
}

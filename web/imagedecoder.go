package web

import (
	"image"
	"math"

	xdraw "golang.org/x/image/draw"

	"github.com/undefinedopcode/zeropoint/web/internal/avif"
	"github.com/undefinedopcode/zeropoint/web/internal/pics"
)

// imageWorker is what's under a script's ImageDecoder: it reads an
// image's file as it comes, and decodes its frames, on a goroutine of
// its own, a job at a time.
type imageWorker struct {
	e    *scriptEnv
	id   int
	jobs chan func()

	kind  string
	whole bool // the file was given all at once
	asIs  bool // colours aren't converted (colorSpaceConversion "none")
	// most is the most pixels a JPEG's scaled down to (0: it isn't).
	most   float64
	animat string // preferAnimation: "yes", "no" or "" (not said)

	data []byte
	done bool
	f    *pics.File
	bad  bool
	sent map[[2]int]int // a frame's rows, as last given in part
}

// imageOp is the ops ImageDecoder's script calls.
func (e *scriptEnv) imageOp(op string, a audioArgs) (any, bool) {
	cs := &e.codecs
	worker := func() *imageWorker {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		return cs.imgs[a.int(0)]
	}
	switch op {
	case "isupports":
		return pics.Kind(a.str(0)) != "", true
	case "iopen":
		// type, whole, as it is, desired width, height (or 0), animated
		w := &imageWorker{e: e, jobs: make(chan func(), 1024), kind: pics.Kind(a.str(0)), whole: a.bool(1), asIs: a.bool(2),
			most: float64(a.int(3)) * float64(a.int(4)), animat: a.str(5), sent: map[[2]int]int{}}
		cs.mu.Lock()
		cs.seq++
		w.id = cs.seq
		if cs.imgs == nil {
			cs.imgs = map[int]*imageWorker{}
		}
		cs.imgs[w.id] = w
		cs.mu.Unlock()
		go func() {
			for job := range w.jobs {
				job()
			}
		}()
		return float64(w.id), true
	case "idata":
		// decoder, bytes, whether that's all
		if w := worker(); w != nil {
			data, done := append([]byte(nil), a.bytes(1)...), a.bool(2)
			w.jobs <- func() { w.more(data, done) }
		}
		return nil, true
	case "iframe":
		// decoder, request, track, frame, whether in part
		if w := worker(); w != nil {
			req, track, i, partial := a.int(1), a.int(2), a.int(3), a.bool(4)
			w.jobs <- func() { w.frame(req, track, i, partial) }
		}
		return nil, true
	case "iclose":
		cs.mu.Lock()
		w := cs.imgs[a.int(0)]
		delete(cs.imgs, a.int(0))
		cs.mu.Unlock()
		if w != nil {
			close(w.jobs)
		}
		return nil, true
	case "fdrop":
		// (a frame kept that no one's to take)
		e.takeFrame(a.int(0))
		return nil, true
	}
	return nil, false
}

// more takes more of the file, and tells what's known of it: "more"
// (nothing yet), "bad", or "ok" with the track shown and each track's
// animated, frame count and repetitions.
func (w *imageWorker) more(data []byte, done bool) {
	w.data, w.done = append(w.data, data...), done
	if w.bad {
		return
	}
	var err error
	if w.f == nil {
		var f *pics.File
		if f, err = pics.Parse(w.kind, w.data, done); err == nil {
			w.f = f
		}
	} else {
		err = w.f.More(w.data, done)
	}
	out := []any{"ok", done}
	switch {
	case err == pics.ErrMore:
		out[0] = "more"
	case err != nil:
		w.bad = true
		out[0] = "bad"
	default:
		shown := w.f.Prefer
		for i, t := range w.f.Tracks {
			if w.animat != "" && t.Animated == (w.animat == "yes") {
				shown = i
				break
			}
		}
		out = append(out, float64(shown))
		for _, t := range w.f.Tracks {
			repeat := float64(t.Repeat)
			if t.Repeat < 0 {
				repeat = math.Inf(1)
			}
			out = append(out, t.Animated, float64(len(t.Frames)), repeat)
		}
	}
	w.e.codecNotify("imeta", w.id, out)
}

// frame decodes a frame for a request: "ok" with it, "more" (it isn't
// all here yet), "end" (nor will it be) or "bad".
func (w *imageWorker) frame(req, track, i int, partial bool) {
	say := func(v ...any) { w.e.codecNotify("iframe", w.id, append([]any{float64(req)}, v...)) }
	if w.bad || w.f == nil {
		say("bad")
		return
	}
	yuv := (w.whole || w.kind == "avif") && w.most == 0 && len(w.f.Tracks) == 1
	if yuv && (w.kind == "jpeg" || w.kind == "webp") {
		p := parseICC(iccOf(w.data, w.kind))
		yuv = p == nil || p.plain()
	}
	p, err := w.f.Decode(track, i, partial, yuv)
	at := [2]int{track, i}
	rows, given := w.sent[at]
	switch {
	case err == pics.ErrMore && !w.done, err == nil && !p.Complete && given && p.Rows <= rows:
		if w.done { // (no more of it than was given already)
			say("bad")
			return
		}
		say("more")
		return
	case err == pics.ErrMore && i > 0:
		say("end")
		return
	case err != nil:
		w.bad = true
		say("bad")
		return
	}
	w.sent[at] = p.Rows
	f, cs := w.picture(p)
	ts, dur := 0.0, any(nil)
	if t := w.f.Tracks[track]; t.Animated {
		for _, d := range t.Frames[:i] {
			ts += float64(d.Microseconds())
		}
		dur = float64(t.Frames[i].Microseconds())
	}
	rotation, flip := orientation(w.f.Orient)
	id := w.e.newFrame(f)
	say("ok", float64(id), f.format, float64(f.w), float64(f.h), p.Complete, ts, dur, cs[0], cs[1], cs[2], f.fullRange, float64(rotation), flip)
}

// orientation is an EXIF orientation as a frame's rotation, then flip.
func orientation(o int) (rotation int, flip bool) {
	switch o {
	case 2:
		return 0, true
	case 3:
		return 180, false
	case 4:
		return 180, true
	case 5:
		return 90, true
	case 6:
		return 90, false
	case 7:
		return 270, true
	case 8:
		return 270, false
	}
	return 0, false
}

// cicp's names in a VideoColorSpace.
var (
	cicpPrimaries = map[int]string{1: "bt709", 5: "bt470bg", 6: "smpte170m", 9: "bt2020", 12: "smpte432"}
	cicpTransfer  = map[int]string{1: "bt709", 6: "smpte170m", 8: "linear", 13: "iec61966-2-1", 16: "pq", 18: "hlg"}
	cicpMatrix    = map[int]string{1: "bt709", 5: "bt470bg", 6: "smpte170m", 9: "bt2020-ncl"}
)

// picture is a decoded picture as a VideoFrame's, and its primaries,
// transfer and matrix (nil: not said).
func (w *imageWorker) picture(p *pics.Picture) (*vframe, [3]any) {
	named := func(m map[int]string, n int) any {
		if s, ok := m[n]; ok {
			return s
		}
		return nil
	}
	if y := p.YUV; y != nil {
		f := &vframe{format: yuvFormat(y), w: y.W, h: y.H, planes: y.Planes[:], fullRange: y.Full, matrix: "bt709"}
		cs := [3]any{"bt709", "iec61966-2-1", named(cicpMatrix, y.Matrix)}
		if m, ok := cs[2].(string); ok {
			f.matrix = m
		} else if y.Matrix == 0 {
			f.matrix = "rgb" // (its planes are green, blue and red)
		}
		switch {
		case w.asIs: // (what goes with its matrix)
			switch {
			case y.Matrix == 1:
				cs[1] = "bt709"
			case y.Matrix == 6 && !y.Full:
				cs[0], cs[1] = "smpte170m", "smpte170m"
			case y.Matrix == 9:
				cs[0], cs[1] = "bt2020", nil
			}
		case y.Transfer == 16 || y.Transfer == 18 || y.Primaries == 12:
			cs[0], cs[1] = named(cicpPrimaries, y.Primaries), named(cicpTransfer, y.Transfer)
		}
		return f, cs
	}
	var img image.Image = p.Img
	if w.most > 0 && w.kind == "jpeg" {
		img = scaleDown(p.Img, w.most)
	}
	cs := [3]any{"bt709", "iec61966-2-1", "rgb"}
	if w.asIs {
		cs = [3]any{}
	} else if pr := parseICC(iccOf(w.data, w.kind)); pr != nil && !pr.plain() {
		img = pr.toSRGB(img)
	}
	n := pics.NRGBA(img)
	b := make([]byte, len(n.Pix))
	for i := 0; i+3 < len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = n.Pix[i+2], n.Pix[i+1], n.Pix[i], n.Pix[i+3]
	}
	f := &vframe{format: "BGRX", w: n.Rect.Dx(), h: n.Rect.Dy(), planes: [][]byte{b}, fullRange: true}
	if p.Alpha {
		f.format = "BGRA"
	}
	return f, cs
}

func yuvFormat(y *avif.YUV) string {
	f := "I444"
	switch {
	case y.SubX == 1 && y.SubY == 1:
		f = "I420"
	case y.SubX == 1:
		f = "I422"
	}
	switch y.Depth {
	case 10:
		f += "P10"
	case 12:
		f += "P12"
	}
	return f
}

// scaleDown is img at the most eighths of its size (JPEG's blocks',
// which are what a decoder can give fewer pixels of) that's no more
// than most pixels.
func scaleDown(img *image.NRGBA, most float64) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n := int(8 * math.Sqrt(most/float64(w*h)))
	if n >= 8 {
		return img
	}
	n = max(n, 1)
	out := image.NewNRGBA(image.Rect(0, 0, (w*n+7)/8, (h*n+7)/8))
	xdraw.BiLinear.Scale(out, out.Rect, img, img.Rect, xdraw.Src, nil)
	return out
}

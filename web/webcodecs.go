package web

// WebCodecs (https://w3c.github.io/webcodecs/): what's under the
// scripts' VideoDecoder, AudioDecoder and VideoFrame
// (zscript_webcodecs.js). A VideoFrame's pixels stay here (its object
// holds them, as a frameRef): canvases draw them, and copyTo converts
// them, without the script side handling them. Decoders run on
// goroutines of their own; what they give comes back through
// codecHook.

import (
	_ "embed"
	"encoding/binary"
	"math"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

//go:embed zscript_webcodecs.js
var scriptWebCodecs string

// codecState is a page's decoders and the frames made but not yet held
// by a VideoFrame object.
type codecState struct {
	mu      sync.Mutex
	seq     int
	pending map[int]*vframe
	vdecs   map[int]*videoWorker
	adecs   map[int]*audioWorker
	encs    map[int]*encWorker
	snaps   map[int]*encSnap
	imgs    map[int]*imageWorker
}

// ------------------------------------------------------------ frames --

// vframe is a VideoFrame's pixels: its planes, tightly packed, at its
// coded size.
type vframe struct {
	format  string
	w, h    int
	planes  [][]byte
	foreign bool // (from another origin's image)
	// how YUV converts to RGB
	matrix    string // "bt709", "bt470bg", "smpte170m", "bt2020-ncl" (or "rgb": the planes are G, B and R)
	fullRange bool
}

// frameRef is a VideoFrame object's: its pixels, and what of them it
// shows (its visible rectangle, drawn at its display size, rotated and
// flipped).
type frameRef struct {
	f              *vframe
	vx, vy, vw, vh int
	dw, dh         int
	rotation       int
	flip           bool
	img            *canvas2d.Image // (as it's drawn, once it has been)
}

// planeInfo is one of a format's planes: its subsampling, and its bytes
// a (subsampled) pixel.
type planeInfo struct{ sx, sy, bpp int }

// formatPlanes is a pixel format's planes (nil: not a format).
func formatPlanes(format string) []planeInfo {
	b := 1
	f := format
	if strings.HasSuffix(f, "P10") || strings.HasSuffix(f, "P12") {
		b, f = 2, f[:len(f)-3]
	}
	y := planeInfo{1, 1, b}
	switch f {
	case "I420":
		return []planeInfo{y, {2, 2, b}, {2, 2, b}}
	case "I420A":
		return []planeInfo{y, {2, 2, b}, {2, 2, b}, y}
	case "I422":
		return []planeInfo{y, {2, 1, b}, {2, 1, b}}
	case "I422A":
		return []planeInfo{y, {2, 1, b}, {2, 1, b}, y}
	case "I444":
		return []planeInfo{y, y, y}
	case "I444A":
		return []planeInfo{y, y, y, y}
	case "NV12":
		if b == 1 {
			return []planeInfo{y, {2, 2, 2}}
		}
	case "RGBA", "RGBX", "BGRA", "BGRX":
		if b == 1 {
			return []planeInfo{{1, 1, 4}}
		}
	}
	return nil
}

// formatBits is a format's bits a sample.
func formatBits(format string) int {
	switch {
	case strings.HasSuffix(format, "P10"):
		return 10
	case strings.HasSuffix(format, "P12"):
		return 12
	}
	return 8
}

// planeSize is a plane's width (samples) and height for a w×h picture.
func (p planeInfo) size(w, h int) (int, int) { return (w + p.sx - 1) / p.sx, (h + p.sy - 1) / p.sy }

func isRGB(format string) bool {
	return strings.HasPrefix(format, "RGB") || strings.HasPrefix(format, "BGR")
}

// planes is the rectangle (x, y, w, h: luma samples) of f's planes, each
// tightly packed.
func (f *vframe) rect(x, y, w, h int) [][]byte {
	out := make([][]byte, len(f.planes))
	for i, p := range formatPlanes(f.format) {
		pw, _ := p.size(f.w, f.h)
		rw, rh := p.size(w, h)
		px, py := x/p.sx, y/p.sy
		b := make([]byte, rw*rh*p.bpp)
		for r := range rh {
			src := f.planes[i][((py+r)*pw+px)*p.bpp:]
			copy(b[r*rw*p.bpp:(r+1)*rw*p.bpp], src)
		}
		out[i] = b
	}
	return out
}

// sample is plane i's sample at (x, y) (in luma samples), its component
// c, as 8 bits.
func (f *vframe) sample(i, c int, x, y int, ps []planeInfo, shift uint) int {
	p := ps[i]
	pw, _ := p.size(f.w, f.h)
	off := ((y/p.sy)*pw + x/p.sx) * p.bpp
	if shift > 0 {
		// (more than 8 bits: two bytes a sample)
		return int(binary.LittleEndian.Uint16(f.planes[i][off+2*c:])) >> shift
	}
	return int(f.planes[i][off+c])
}

// rgba converts the rectangle (x, y, w, h) of f to RGBA, not
// premultiplied (alpha 255 for a format without).
func (f *vframe) rgba(x, y, w, h int) []byte {
	out := make([]byte, w*h*4)
	ps := formatPlanes(f.format)
	if isRGB(f.format) {
		bgr := f.format[0] == 'B'
		opaque := f.format[3] == 'X'
		pw := f.w
		for r := range h {
			src := f.planes[0][((y+r)*pw+x)*4:]
			dst := out[r*w*4:]
			for i := range w {
				s, d := src[i*4:], dst[i*4:]
				if bgr {
					d[0], d[1], d[2] = s[2], s[1], s[0]
				} else {
					d[0], d[1], d[2] = s[0], s[1], s[2]
				}
				d[3] = s[3]
				if opaque {
					d[3] = 255
				}
			}
		}
		return out
	}
	shift := uint(formatBits(f.format) - 8)
	kr, kb := 0.2126, 0.0722
	switch f.matrix {
	case "bt470bg", "smpte170m":
		kr, kb = 0.299, 0.114
	case "bt2020-ncl":
		kr, kb = 0.2627, 0.0593
	}
	kg := 1 - kr - kb
	nv12 := f.format == "NV12"
	if f.matrix == "rgb" && !nv12 {
		for r := range h {
			for i := range w {
				d := out[(r*w+i)*4:]
				for k, pl := range [3]int{2, 0, 1} {
					v := f.sample(pl, 0, x+i, y+r, ps, shift)
					if !f.fullRange {
						v = max(0, min(255, (v-16)*255/219))
					}
					d[k] = byte(v)
				}
				d[3] = 255
			}
		}
		return out
	}
	alpha := len(ps) == 4
	for r := range h {
		for i := range w {
			px, py := x+i, y+r
			yy := float64(f.sample(0, 0, px, py, ps, shift))
			var u, v float64
			if nv12 {
				u = float64(f.sample(1, 0, px, py, ps, 0))
				v = float64(f.sample(1, 1, px, py, ps, 0))
			} else {
				u = float64(f.sample(1, 0, px, py, ps, shift))
				v = float64(f.sample(2, 0, px, py, ps, shift))
			}
			var Y, Cb, Cr float64
			if f.fullRange {
				Y, Cb, Cr = yy/255, (u-128)/255, (v-128)/255
			} else {
				Y, Cb, Cr = (yy-16)/219, (u-128)/224, (v-128)/224
			}
			R := Y + 2*(1-kr)*Cr
			B := Y + 2*(1-kb)*Cb
			G := (Y - kr*R - kb*B) / kg
			d := out[(r*w+i)*4:]
			d[0], d[1], d[2], d[3] = unit8(R), unit8(G), unit8(B), 255
			if alpha {
				d[3] = byte(f.sample(3, 0, px, py, ps, shift))
			}
		}
	}
	return out
}

func unit8(v float64) byte {
	v = math.Round(v * 255)
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// image is r as it's drawn: its visible rectangle at its display size,
// rotated and flipped, premultiplied.
func (r *frameRef) image() canvas2d.Image {
	if r.img != nil {
		return *r.img
	}
	px := r.f.rgba(r.vx, r.vy, r.vw, r.vh)
	src := canvas2d.Image{W: r.vw, H: r.vh, Pix: premulBytes(px)}
	if r.rotation == 0 && !r.flip && r.dw == r.vw && r.dh == r.vh {
		r.img = &src // (as it is)
		return src
	}
	// The display size is as it's shown, rotated: the picture's scaled
	// to it unrotated (sideways, for a quarter turn or three), turned
	// about its middle, then flipped.
	w, h := r.dw, r.dh
	pw, ph := w, h
	if r.rotation == 90 || r.rotation == 270 {
		pw, ph = h, w
	}
	out := canvas2d.NewBitmap(max(w, 1), max(h, 1))
	c := canvas2d.New(out)
	c.S.Smoothing = true
	c.Translate(float64(w)/2, float64(h)/2)
	if r.flip {
		c.Scale(-1, 1)
	}
	c.Rotate(float64(r.rotation) * math.Pi / 180)
	c.DrawImage(src, 0, 0, float64(r.vw), float64(r.vh), -float64(pw)/2, -float64(ph)/2, float64(pw), float64(ph))
	img := canvas2d.Image{W: out.W, H: out.H, Pix: out.Pix}
	r.img = &img
	return img
}

// unturned is r as image gives it, but not rotated or flipped.
func (r *frameRef) unturned() canvas2d.Image {
	u := &frameRef{f: r.f, vx: r.vx, vy: r.vy, vw: r.vw, vh: r.vh, dw: r.dw, dh: r.dh}
	if r.rotation == 90 || r.rotation == 270 {
		u.dw, u.dh = r.dh, r.dw
	}
	return u.image()
}

// newFrame keeps f for a VideoFrame object to take (frameBind): its id.
func (e *scriptEnv) newFrame(f *vframe) int {
	cs := &e.codecs
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.pending == nil {
		cs.pending = map[int]*vframe{}
	}
	cs.seq++
	cs.pending[cs.seq] = f
	return cs.seq
}

// takeFrame is the frame kept as id, which a VideoFrame object's taking.
func (e *scriptEnv) takeFrame(id int) *vframe {
	cs := &e.codecs
	cs.mu.Lock()
	defer cs.mu.Unlock()
	f := cs.pending[id]
	delete(cs.pending, id)
	return f
}

// frameFromImage is a VideoFrame's pixels from an image's (premultiplied).
func frameFromImage(img canvas2d.Image, foreign bool) *vframe {
	px := make([]byte, len(img.Pix))
	copy(px, img.Pix)
	for i := 0; i+3 < len(px); i += 4 {
		if a := int(px[i+3]); a != 0 && a != 255 {
			for c := range 3 {
				px[i+c] = byte(min(255, (int(px[i+c])*255+a/2)/a))
			}
		}
	}
	return &vframe{format: "RGBA", w: img.W, h: img.H, planes: [][]byte{px}, foreign: foreign, fullRange: true}
}

// ------------------------------------------------------------ the op --

// codecOp is the script side's one way in: op, then its arguments. A
// frameRef argument is a VideoFrame's.
func (e *scriptEnv) codecOp(op string, a audioArgs) any {
	switch op {
	case "videoCodec":
		_, err := media.VideoCodec(a.str(0))
		return codecVerdict(err)
	case "audioCodec":
		return codecVerdict(media.AudioCodec(a.str(0)))
	case "fnew":
		// format, w, h, then each plane's bytes (tightly packed)
		format, w, h := a.str(0), a.int(1), a.int(2)
		f := &vframe{format: format, w: w, h: h, matrix: a.str(3), fullRange: a.bool(4)}
		for i := 5; i < len(a); i++ {
			f.planes = append(f.planes, append([]byte(nil), a.bytes(i)...))
		}
		if len(f.planes) != len(formatPlanes(format)) {
			return &audioErr{"TypeError", "The planes don't match the format."}
		}
		if isRGB(format) && format[3] == 'X' {
			// (what's not alpha is opaque)
			for i := 3; i < len(f.planes[0]); i += 4 {
				f.planes[0][i] = 255
			}
		}
		return float64(e.newFrame(f))
	case "fclone":
		r := frameArg(a, 0)
		if r == nil || r.f == nil {
			return &audioErr{"InvalidStateError", "The frame is closed."}
		}
		return float64(e.newFrame(r.f))
	case "fderive":
		// frame, format: its pixels as another format that has its
		// planes, or fewer (alpha discarded: I420A as I420, RGBA as
		// RGBX)
		r := frameArg(a, 0)
		if r == nil || r.f == nil {
			return &audioErr{"InvalidStateError", "The frame is closed."}
		}
		ps := formatPlanes(a.str(1))
		if ps == nil || len(ps) > len(r.f.planes) {
			return &audioErr{"NotSupportedError", "Can't be that format."}
		}
		f := *r.f
		f.format, f.planes = a.str(1), r.f.planes[:len(ps)]
		return float64(e.newFrame(&f))
	case "finfo":
		// [format, w, h, foreign]
		r := frameArg(a, 0)
		if r == nil || r.f == nil {
			return nil
		}
		return []any{r.f.format, float64(r.f.w), float64(r.f.h), r.f.foreign}
	case "fcopy":
		// frame, rect x, y, w, h, format ("": its own), whether it's to be
		// display-p3 (an RGB format): the planes
		r := frameArg(a, 0)
		if r == nil || r.f == nil {
			return &audioErr{"InvalidStateError", "The frame is closed."}
		}
		x, y, w, h, to, p3 := a.int(1), a.int(2), a.int(3), a.int(4), a.str(5), a.bool(6)
		if !p3 && (to == "" || to == r.f.format) {
			planes := r.f.rect(x, y, w, h)
			out := make([]any, len(planes))
			for i, p := range planes {
				out[i] = p
			}
			return out
		}
		px := r.f.rgba(x, y, w, h)
		if p3 {
			convertPixels(px, &toP3)
		}
		if to[0] == 'B' {
			for i := 0; i+3 < len(px); i += 4 {
				px[i], px[i+2] = px[i+2], px[i]
			}
		}
		if to[3] == 'X' {
			for i := 3; i < len(px); i += 4 {
				px[i] = 255
			}
		}
		return []any{px}
	case "fclose":
		if r := frameArg(a, 0); r != nil {
			r.f, r.img = nil, nil
		}
		return nil
	case "vconfigure":
		// codec, description (or null): the decoder's id
		d, err := media.NewChunkVideoDecoder(a.str(0), a.bytes(1))
		if err != nil {
			return &audioErr{"NotSupportedError", "Unsupported configuration: " + err.Error()}
		}
		return float64(e.startVideoWorker(d))
	case "vdecode":
		// decoder, chunk's tag, key, data
		if w := e.videoWorker(a.int(0)); w != nil {
			tag, key, data := a.int(1), a.bool(2), append([]byte(nil), a.bytes(3)...)
			w.jobs <- func() { w.decode(data, key, tag) }
		}
		return nil
	case "vflush":
		if w := e.videoWorker(a.int(0)); w != nil {
			id := a.int(1)
			w.jobs <- func() { w.flush(id) }
		}
		return nil
	case "vclose":
		e.stopVideoWorker(a.int(0))
		return nil
	case "aconfigure":
		// codec, rate, channels, description (or null)
		d, err := media.NewChunkAudioDecoder(a.str(0), a.int(1), a.int(2), a.bytes(3))
		if err != nil {
			return &audioErr{"NotSupportedError", "Unsupported configuration: " + err.Error()}
		}
		return float64(e.startAudioWorker(d))
	case "adecode":
		if w := e.audioWorker(a.int(0)); w != nil {
			tag, data := a.int(1), append([]byte(nil), a.bytes(2)...)
			w.jobs <- func() { w.decode(data, tag) }
		}
		return nil
	case "aflush":
		if w := e.audioWorker(a.int(0)); w != nil {
			id := a.int(1)
			w.jobs <- func() { w.flush(id) }
		}
		return nil
	case "aclose":
		e.stopAudioWorker(a.int(0))
		return nil
	}
	if v, ok := e.encOp(op, a); ok {
		return v
	}
	if v, ok := e.imageOp(op, a); ok {
		return v
	}
	return &audioErr{"NotSupportedError", "No such operation: " + op}
}

// codecVerdict is a codec string's: "ok", "unsupported" or "invalid".
func codecVerdict(err error) string {
	switch err {
	case nil:
		return "ok"
	case media.ErrCodec:
		return "invalid"
	}
	return "unsupported"
}

func frameArg(a audioArgs, i int) *frameRef {
	if i < len(a) {
		if r, ok := a[i].(*frameRef); ok {
			return r
		}
	}
	return nil
}

// ---------------------------------------------------------- decoders --

// videoWorker decodes on a goroutine of its own, a job at a time.
type videoWorker struct {
	e    *scriptEnv
	id   int
	d    media.ChunkVideoDecoder
	jobs chan func()
	bad  bool // (it's failed: what's queued is dropped)
}

func (e *scriptEnv) startVideoWorker(d media.ChunkVideoDecoder) int {
	cs := &e.codecs
	cs.mu.Lock()
	cs.seq++
	w := &videoWorker{e: e, id: cs.seq, d: d, jobs: make(chan func(), 1024)}
	if cs.vdecs == nil {
		cs.vdecs = map[int]*videoWorker{}
	}
	cs.vdecs[w.id] = w
	cs.mu.Unlock()
	go func() {
		for job := range w.jobs {
			job()
		}
	}()
	return w.id
}

func (e *scriptEnv) videoWorker(id int) *videoWorker {
	e.codecs.mu.Lock()
	defer e.codecs.mu.Unlock()
	return e.codecs.vdecs[id]
}

func (e *scriptEnv) stopVideoWorker(id int) {
	e.codecs.mu.Lock()
	w := e.codecs.vdecs[id]
	delete(e.codecs.vdecs, id)
	e.codecs.mu.Unlock()
	if w != nil {
		close(w.jobs)
	}
}

func (w *videoWorker) decode(data []byte, key bool, tag int) {
	if w.bad {
		return
	}
	err := media.ErrCodec // (an empty chunk's nothing to decode)
	if len(data) > 0 {
		err = w.d.Decode(data, key, tag)
	}
	w.give()
	if err != nil {
		w.bad = true
		w.e.codecNotify("verror", w.id, err.Error())
		return
	}
	w.e.codecNotify("vtaken", w.id, nil)
}

func (w *videoWorker) flush(id int) {
	if w.bad {
		return
	}
	w.d.Flush()
	w.give()
	w.e.codecNotify("vflushed", w.id, float64(id))
}

// give tells the script side of the pictures decoded: each a frame
// kept for it, with its tag, size and color.
func (w *videoWorker) give() {
	for _, p := range w.d.Pictures() {
		f := &vframe{format: "I420", w: p.W, h: p.H, planes: [][]byte{p.Y, p.U, p.V}, fullRange: p.FullRange}
		switch p.Matrix {
		case 1:
			f.matrix = "bt709"
		case 9:
			f.matrix = "bt2020-ncl"
		case 5:
			f.matrix = "bt470bg"
		default:
			f.matrix = "smpte170m"
		}
		tag, _ := p.Tag.(int)
		id := w.e.newFrame(f)
		w.e.codecNotify("vframe", w.id, []any{float64(id), float64(tag), float64(p.W), float64(p.H), f.matrix, p.FullRange})
	}
}

// audioWorker decodes sound on a goroutine of its own.
type audioWorker struct {
	e    *scriptEnv
	id   int
	d    media.ChunkAudioDecoder
	jobs chan func()
	bad  bool
}

func (e *scriptEnv) startAudioWorker(d media.ChunkAudioDecoder) int {
	cs := &e.codecs
	cs.mu.Lock()
	cs.seq++
	w := &audioWorker{e: e, id: cs.seq, d: d, jobs: make(chan func(), 1024)}
	if cs.adecs == nil {
		cs.adecs = map[int]*audioWorker{}
	}
	cs.adecs[w.id] = w
	cs.mu.Unlock()
	go func() {
		for job := range w.jobs {
			job()
		}
	}()
	return w.id
}

func (e *scriptEnv) audioWorker(id int) *audioWorker {
	e.codecs.mu.Lock()
	defer e.codecs.mu.Unlock()
	return e.codecs.adecs[id]
}

func (e *scriptEnv) stopAudioWorker(id int) {
	e.codecs.mu.Lock()
	w := e.codecs.adecs[id]
	delete(e.codecs.adecs, id)
	e.codecs.mu.Unlock()
	if w != nil {
		close(w.jobs)
	}
}

func (w *audioWorker) decode(data []byte, tag int) {
	if w.bad {
		return
	}
	chans, err := w.d.Decode(data)
	if err == nil && len(data) == 0 {
		err = media.ErrCodec
	}
	if err != nil {
		w.bad = true
		w.e.codecNotify("aerror", w.id, err.Error())
		return
	}
	if len(chans) > 0 && len(chans[0]) > 0 {
		out := []any{float64(tag), float64(w.d.Rate())}
		for _, c := range chans {
			out = append(out, f32bytes(c))
		}
		w.e.codecNotify("adata", w.id, out)
	}
	w.e.codecNotify("ataken", w.id, nil)
}

func (w *audioWorker) flush(id int) {
	if !w.bad {
		w.e.codecNotify("aflushed", w.id, float64(id))
	}
}

// dropCodecs stops a page's decoders (it's going).
func (e *scriptEnv) dropCodecs() {
	e.codecs.mu.Lock()
	vs, as, es, is := e.codecs.vdecs, e.codecs.adecs, e.codecs.encs, e.codecs.imgs
	e.codecs.imgs = nil
	e.codecs.vdecs, e.codecs.adecs, e.codecs.pending, e.codecs.encs, e.codecs.snaps = nil, nil, nil, nil, nil
	e.codecs.mu.Unlock()
	for _, w := range is {
		close(w.jobs)
	}
	for _, w := range es {
		close(w.jobs)
	}
	for _, w := range vs {
		close(w.jobs)
	}
	for _, w := range as {
		close(w.jobs)
	}
}

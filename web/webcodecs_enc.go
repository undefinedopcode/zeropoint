package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

// ---------------------------------------------------------- encoders --

// encWorker encodes on a goroutine of its own, a job at a time: video
// (v) or sound (a).
type encWorker struct {
	e    *scriptEnv
	id   int
	jobs chan func()
	bad  bool

	v    media.ChunkVideoEncoder
	w, h int

	a        *media.OpusChunkEncoder
	rate, ch int
	base     int64 // (the timestamp of the sound since the last flush)
	based    bool
}

// encSnap is a frame as it was when it was given to encode.
type encSnap struct {
	f          *vframe
	x, y, w, h int
}

func (e *scriptEnv) startEncWorker(w *encWorker) int {
	cs := &e.codecs
	cs.mu.Lock()
	cs.seq++
	w.e, w.id, w.jobs = e, cs.seq, make(chan func(), 1024)
	if cs.encs == nil {
		cs.encs = map[int]*encWorker{}
	}
	cs.encs[w.id] = w
	cs.mu.Unlock()
	go func() {
		for job := range w.jobs {
			job()
		}
		if w.v != nil {
			w.v.Close()
		}
	}()
	return w.id
}

func (e *scriptEnv) encWorker(id int) *encWorker {
	e.codecs.mu.Lock()
	defer e.codecs.mu.Unlock()
	return e.codecs.encs[id]
}

func (e *scriptEnv) stopEncWorker(id int) {
	e.codecs.mu.Lock()
	w := e.codecs.encs[id]
	delete(e.codecs.encs, id)
	e.codecs.mu.Unlock()
	if w != nil {
		close(w.jobs)
	}
}

// encOp is codecOp's for encoders.
func (e *scriptEnv) encOp(op string, a audioArgs) (any, bool) {
	switch op {
	case "vencCodec":
		return codecVerdict(media.VideoEncoderCodec(a.str(0))), true
	case "venc":
		// codec, width, height, bitrate, framerate, constant, realtime,
		// layers
		c := media.VideoEncoderConfig{Codec: a.str(0), Width: a.int(1), Height: a.int(2), Bitrate: a.int(3),
			Framerate: a.num(4), Constant: a.bool(5), Realtime: a.bool(6), Layers: a.int(7)}
		if err := media.VideoEncoderCodec(c.Codec); err != nil {
			return &audioErr{"NotSupportedError", "Unsupported configuration: " + err.Error()}, true
		}
		v, err := media.NewChunkVideoEncoder(c)
		if err != nil {
			return &audioErr{"NotSupportedError", "Unsupported configuration: " + err.Error()}, true
		}
		return float64(e.startEncWorker(&encWorker{v: v, w: c.Width, h: c.Height})), true
	case "vesnap":
		// frame: a handle on its pixels as they are
		r := frameArg(a, 0)
		if r == nil || r.f == nil {
			return &audioErr{"TypeError", "The frame is closed."}, true
		}
		cs := &e.codecs
		cs.mu.Lock()
		defer cs.mu.Unlock()
		cs.seq++
		if cs.snaps == nil {
			cs.snaps = map[int]*encSnap{}
		}
		cs.snaps[cs.seq] = &encSnap{r.f, r.vx, r.vy, r.vw, r.vh}
		return float64(cs.seq), true
	case "vedrop":
		e.codecs.mu.Lock()
		delete(e.codecs.snaps, a.int(0))
		e.codecs.mu.Unlock()
		return nil, true
	case "vencode":
		// encoder, tag, snapshot, key
		e.codecs.mu.Lock()
		sn := e.codecs.snaps[a.int(2)]
		delete(e.codecs.snaps, a.int(2))
		e.codecs.mu.Unlock()
		if w := e.encWorker(a.int(0)); w != nil && sn != nil {
			tag, key := a.int(1), a.bool(3)
			w.jobs <- func() { w.encodeVideo(sn, tag, key) }
		}
		return nil, true
	case "aenc":
		// rate, channels, bitrate, constant, frame duration, complexity,
		// dtx: [id, description]
		o, err := media.NewOpusChunkEncoder(media.OpusEncoderConfig{Rate: a.int(0), Channels: a.int(1), Bitrate: a.int(2),
			Constant: a.bool(3), FrameDuration: a.int(4), Complexity: a.int(5), DTX: a.bool(6)})
		if err != nil {
			return &audioErr{"NotSupportedError", "Unsupported configuration: " + err.Error()}, true
		}
		id := e.startEncWorker(&encWorker{a: o, rate: a.int(0), ch: a.int(1)})
		return []any{float64(id), o.Description()}, true
	case "aencode":
		// encoder, timestamp, rate, channel bytes (f32)...
		if w := e.encWorker(a.int(0)); w != nil {
			ts, rate := int64(a.num(1)), a.int(2)
			var chans [][]float32
			for i := 3; i < len(a); i++ {
				chans = append(chans, f32s(a.bytes(i)))
			}
			w.jobs <- func() { w.encodeAudio(ts, rate, chans) }
		}
		return nil, true
	case "veflush", "aeflush":
		if w := e.encWorker(a.int(0)); w != nil {
			id := a.int(1)
			w.jobs <- func() { w.flush(id) }
		}
		return nil, true
	case "veclose", "aeclose":
		e.stopEncWorker(a.int(0))
		return nil, true
	}
	return nil, false
}

func (w *encWorker) fail(err error) {
	w.bad = true
	kind := "veerror"
	if w.a != nil {
		kind = "aeerror"
	}
	w.e.codecNotify(kind, w.id, err.Error())
}

func (w *encWorker) encodeVideo(sn *encSnap, tag int, key bool) {
	if w.bad {
		return
	}
	p := sn.f.i420(sn.x, sn.y, sn.w, sn.h, w.w, w.h)
	matrix, full := sn.f.matrix, sn.f.fullRange
	if isRGB(sn.f.format) {
		matrix, full = "bt709", false
	}
	p.Matrix, p.FullRange = matrixCode(matrix), full
	out, err := w.v.Encode(p, key)
	if err != nil {
		w.fail(err)
		return
	}
	w.e.codecNotify("vechunk", w.id, []any{float64(tag), out.Key, float64(out.Layer), out.Data, matrix, full})
	w.e.codecNotify("vetaken", w.id, nil)
}

func (w *encWorker) encodeAudio(ts int64, rate int, chans [][]float32) {
	if w.bad {
		return
	}
	if rate != w.rate || len(chans) != w.ch {
		w.fail(media.ErrCodec)
		return
	}
	if !w.based {
		w.base, w.based = ts, true
	}
	out, err := w.a.Encode(chans)
	if err != nil {
		w.fail(err)
		return
	}
	w.giveAudio(out)
	w.e.codecNotify("aetaken", w.id, nil)
}

func (w *encWorker) giveAudio(out []media.EncodedAudio) {
	for _, p := range out {
		w.e.codecNotify("aechunk", w.id, []any{float64(w.base + p.Offset), float64(p.Duration), p.Data})
	}
}

func (w *encWorker) flush(id int) {
	if w.bad {
		return
	}
	kind := "veflushed"
	if w.a != nil {
		kind = "aeflushed"
		out, err := w.a.Flush()
		if err != nil {
			w.fail(err)
			return
		}
		w.giveAudio(out)
		w.based = false
	}
	w.e.codecNotify(kind, w.id, float64(id))
}

// matrixCode is a matrix's matrix_coefficients.
func matrixCode(m string) int {
	switch m {
	case "bt709":
		return 1
	case "bt470bg":
		return 5
	case "smpte170m":
		return 6
	case "bt2020-ncl":
		return 9
	}
	return 2
}

// i420 is the rectangle (x, y, w, h) of f scaled (nearest) to ow by oh,
// as I420.
func (f *vframe) i420(x, y, w, h, ow, oh int) *media.Picture {
	cw, ch := (ow+1)/2, (oh+1)/2
	if f.format == "I420" && x == 0 && y == 0 && w == f.w && h == f.h && ow == w && oh == h {
		return &media.Picture{W: ow, H: oh, Y: f.planes[0], U: f.planes[1], V: f.planes[2], YStride: ow, CStride: cw}
	}
	p := &media.Picture{W: ow, H: oh, Y: make([]byte, ow*oh), U: make([]byte, cw*ch), V: make([]byte, cw*ch), YStride: ow, CStride: cw}
	sx := func(ox int) int { return x + min(w-1, (2*ox+1)*w/(2*ow)) }
	sy := func(oy int) int { return y + min(h-1, (2*oy+1)*h/(2*oh)) }
	if isRGB(f.format) {
		px := f.rgba(x, y, w, h)
		at := func(ox, oy int) (float64, float64, float64) {
			i := ((sy(oy)-y)*w + sx(ox) - x) * 4
			return float64(px[i]), float64(px[i+1]), float64(px[i+2])
		}
		for oy := range oh {
			for ox := range ow {
				r, g, b := at(ox, oy)
				p.Y[oy*ow+ox] = unit8((16 + 219*(0.2126*r+0.7152*g+0.0722*b)/255) / 255)
			}
		}
		for cy := range ch {
			for cx := range cw {
				var u, v float64
				n := 0.0
				for dy := 0; dy < 2 && 2*cy+dy < oh; dy++ {
					for dx := 0; dx < 2 && 2*cx+dx < ow; dx++ {
						r, g, b := at(2*cx+dx, 2*cy+dy)
						l := 0.2126*r + 0.7152*g + 0.0722*b
						u += (b - l) / 1.8556
						v += (r - l) / 1.5748
						n++
					}
				}
				p.U[cy*cw+cx] = unit8((128 + 224*u/n/255) / 255)
				p.V[cy*cw+cx] = unit8((128 + 224*v/n/255) / 255)
			}
		}
		return p
	}
	ps := formatPlanes(f.format)
	var shift uint
	if b := formatBits(f.format); b > 8 {
		shift = uint(b - 8)
	}
	for oy := range oh {
		for ox := range ow {
			p.Y[oy*ow+ox] = byte(f.sample(0, 0, sx(ox), sy(oy), ps, shift))
		}
	}
	for cy := range ch {
		for cx := range cw {
			lx, ly := sx(min(2*cx, ow-1)), sy(min(2*cy, oh-1))
			if f.format == "NV12" {
				p.U[cy*cw+cx] = byte(f.sample(1, 0, lx, ly, ps, 0))
				p.V[cy*cw+cx] = byte(f.sample(1, 1, lx, ly, ps, 0))
			} else {
				p.U[cy*cw+cx] = byte(f.sample(1, 0, lx, ly, ps, shift))
				p.V[cy*cw+cx] = byte(f.sample(2, 0, lx, ly, ps, shift))
			}
		}
	}
	return p
}

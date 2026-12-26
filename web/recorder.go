package web

import (
	"encoding/binary"
	"math"
	"sync"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

// MediaRecorder's engine side (the API is zscript_recorder.js): the
// first video and audio tracks of a stream, encoded as they come to a
// WebM (or Matroska) file, which the page takes in pieces.

// recorder is a recording being made.
type recorder struct {
	e            *scriptEnv
	id           int
	video, audio *captureTrack // (nil: none)
	vt, at       int           // their tracks in the file
	vcodec       string        // "vp8", "vp9"
	pcm          bool          // the sound isn't encoded
	vbps, abps   int
	constant     bool
	keyEvery     time.Duration // a key frame at least so often (0: the default)
	keyCount     int           // or each so many frames (0: not)
	slice        time.Duration // tell the page of data so often (< 0: never)

	mu      sync.Mutex
	w       *media.WebMWriter
	clock   time.Duration // recorded, till since
	since   time.Time     // (zero: paused)
	resumes int           // times it's been resumed: the sound starts again from what's newest
	stop    chan struct{}
	once    sync.Once
}

// elapsed is how much has been recorded (r.mu held).
func (r *recorder) elapsed() time.Duration {
	if r.since.IsZero() {
		return r.clock
	}
	return r.clock + time.Since(r.since)
}

// recordStart begins recording tracks; nil if one can't be. Errors come
// as "recerror", data as "recdata" (every slice), and the end as
// "recstop".
func (e *scriptEnv) recordStart(r *recorder, doc string) *recorder {
	var ts []media.WebMTrack
	var enc *media.OpusChunkEncoder
	ch := 0
	if r.video != nil {
		r.vt = len(ts)
		codec := "V_VP8"
		if r.vcodec == "vp9" {
			codec = "V_VP9"
		}
		w, h, _, _, ok := r.video.picture()
		if !ok {
			w, h = 640, 480 // (none's come: the frames say their own sizes)
			if r.video.w > 0 && r.video.h > 0 {
				w, h = r.video.w, r.video.h
			}
		}
		w, h = recordSize(w, h)
		ts = append(ts, media.WebMTrack{Codec: codec, Width: w, Height: h})
	}
	if r.audio != nil {
		r.at = len(ts)
		ch = min(max(r.audio.source().ch, 1), 2)
		t := media.WebMTrack{Codec: "A_PCM/FLOAT/IEEE", Rate: audioRecordRate, Channels: ch}
		if !r.pcm {
			var err error
			// (Opus's least and most)
			enc, err = media.NewOpusChunkEncoder(media.OpusEncoderConfig{Rate: audioRecordRate, Channels: ch,
				Bitrate: min(max(r.abps, 6000), 256000*ch), Constant: r.constant})
			if err != nil {
				return nil
			}
			t.Codec, t.Private = "A_OPUS", enc.Description()
			t.PreSkip = int64(binary.LittleEndian.Uint16(t.Private[10:])) * 1e9 / 48000
		}
		ts = append(ts, t)
	}
	r.e, r.w, r.stop, r.since = e, media.NewWebMWriter(doc, ts), make(chan struct{}), time.Now()
	c := &e.mcap
	c.mu.Lock()
	c.seq++
	r.id = c.seq
	if c.recorders == nil {
		c.recorders = map[int]*recorder{}
	}
	c.recorders[r.id] = r
	c.mu.Unlock()

	var wg sync.WaitGroup
	if r.video != nil {
		wg.Add(1)
		go func() { defer wg.Done(); r.runVideo() }()
	}
	if r.audio != nil {
		wg.Add(1)
		go func() { defer wg.Done(); r.runAudio(enc, ch) }()
	}
	go func() {
		if r.slice >= 0 {
			t := time.NewTicker(max(r.slice, 10*time.Millisecond))
			defer t.Stop()
		wait:
			for {
				select {
				case <-t.C:
					e.captureNotify("recdata", r.id, nil)
				case <-r.stop:
					break wait
				}
			}
		}
		wg.Wait()
		r.mu.Lock()
		r.w.Finish(r.clock.Milliseconds())
		r.mu.Unlock()
		e.captureNotify("recstop", r.id, nil)
	}()
	return r
}

const audioRecordRate = 48000

// recordSize is the size a w×h picture's recorded at: the encoder's at
// most, and even.
func recordSize(w, h int) (int, int) {
	if f := 4096 / float64(max(w, h)); f < 1 {
		w, h = int(float64(w)*f), int(float64(h)*f)
	}
	return max(w&^1, 2), max(h&^1, 2)
}

// end stops the recording; "recstop" comes once what's left is written.
func (r *recorder) end() {
	r.once.Do(func() {
		r.mu.Lock()
		r.clock, r.since = r.elapsed(), time.Time{}
		r.mu.Unlock()
		close(r.stop)
	})
}

// pause stops the recording's clock, or starts it again.
func (r *recorder) pause(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if on == r.since.IsZero() {
		return
	}
	if on {
		r.clock, r.since = r.elapsed(), time.Time{}
	} else {
		r.since = time.Now()
		r.resumes++
	}
}

// take is what's been written and not taken; head: the file's start at
// least, if that's not been.
func (r *recorder) take(head bool) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.w.Take(head)
}

func (r *recorder) runVideo() {
	var enc media.ChunkVideoEncoder
	defer func() {
		if enc != nil {
			enc.Close()
		}
	}()
	codec := "vp8"
	if r.vcodec == "vp9" {
		codec = "vp09.00.10.08"
	}
	keyEvery := r.keyEvery
	if keyEvery <= 0 && r.keyCount <= 0 {
		keyEvery = 5 * time.Second
	}
	ew, eh, lastSeq, frames, sinceKey := 0, 0, -1, 0, 0
	var last, lastKey time.Duration
	// frame encodes the picture there is, if it's new (or a second's
	// passed, or it's the end: a file's as long as its last frame).
	frame := func(final bool) bool {
		r.mu.Lock()
		at, paused := r.elapsed(), r.since.IsZero()
		r.mu.Unlock()
		if paused && !final || r.video.stopped.Load() && frames > 0 {
			return true
		}
		pw, ph, px, seq, ok := r.video.picture()
		if !ok || pw < 1 || ph < 1 {
			return true
		}
		if seq == lastSeq && at-last < time.Second && !(final && at-last > 50*time.Millisecond) {
			return true
		}
		key := frames == 0 || keyEvery > 0 && at-lastKey >= keyEvery || r.keyCount > 0 && sinceKey >= r.keyCount
		if w, h := recordSize(pw, ph); enc == nil || w != ew || h != eh {
			if enc != nil {
				enc.Close()
				enc = nil
			}
			e, err := media.NewChunkVideoEncoder(media.VideoEncoderConfig{Codec: codec,
				Width: w, Height: h, Bitrate: max(r.vbps, 1000), Framerate: 30, Constant: r.constant, Realtime: true, Layers: 1})
			if err != nil {
				return false
			}
			enc, ew, eh, key = e, w, h, true
		}
		out, err := enc.Encode(rgbaToI420(px, pw, ph, ew, eh), key)
		if err != nil || len(out.Data) == 0 {
			return true // (dropped, to keep to its rate)
		}
		if out.Key {
			lastKey, sinceKey = at, 0
		}
		sinceKey++
		frames++
		lastSeq, last = seq, at
		r.mu.Lock()
		r.w.Block(r.vt, at.Milliseconds(), 0, out.Key, out.Data)
		r.mu.Unlock()
		return true
	}
	tick := time.NewTicker(8 * time.Millisecond)
	defer tick.Stop()
	for {
		if !frame(false) {
			r.e.captureNotify("recerror", r.id, nil)
			return
		}
		select {
		case <-r.stop:
			frame(true)
			return
		case <-tick.C:
		}
	}
}

func (r *recorder) runAudio(enc *media.OpusChunkEncoder, ch int) {
	const chunk = audioRecordRate / 50
	pos, sent, resumes := -1.0, int64(0), 0
	buf := make([]float32, chunk*2)
	put := func(ps []media.EncodedAudio) {
		r.mu.Lock()
		for _, p := range ps {
			r.w.Block(r.at, p.Offset/1000, p.Duration/1000, true, p.Data)
		}
		r.mu.Unlock()
	}
	// pull records the sound up to now: silence where the track gives
	// none (it's disabled, or its source is late or gone).
	pull := func(final bool) {
		for {
			r.mu.Lock()
			at, again := r.elapsed(), r.resumes != resumes
			resumes = r.resumes
			r.mu.Unlock()
			if again {
				pos = -1
			}
			due := int64(at.Seconds()*audioRecordRate) - sent
			if due < chunk && !(final && due > 0) {
				return
			}
			n := int(min(due, chunk))
			clear(buf)
			if r.audio.live() {
				got := r.audio.source().read(&pos, buf[:n*2], audioRecordRate)
				if got < n && due < audioRecordRate/5 && !final {
					// Not all there yet: give it till it's 200 ms late.
					pos -= float64(got) * float64(r.audio.source().rate) / audioRecordRate
					return
				}
				if !r.audio.enabled.Load() {
					clear(buf)
				}
			}
			chans := make([][]float32, ch)
			for c := range chans {
				chans[c] = make([]float32, n)
				for i := range n {
					chans[c][i] = buf[2*i+c]
				}
			}
			if enc != nil {
				ps, err := enc.Encode(chans)
				if err != nil {
					return
				}
				put(ps)
			} else {
				b := make([]byte, 0, n*ch*4)
				for i := range n {
					for c := range chans {
						b = binary.LittleEndian.AppendUint32(b, math.Float32bits(chans[c][i]))
					}
				}
				put([]media.EncodedAudio{{Data: b, Offset: sent * 1000000 / audioRecordRate, Duration: int64(n) * 1000000 / audioRecordRate}})
			}
			sent += int64(n)
		}
	}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-r.stop:
			pull(true)
			if enc != nil {
				if ps, err := enc.Flush(); err == nil {
					put(ps)
				}
			}
			return
		case <-tick.C:
			pull(false)
		}
	}
}

// recordOp is MediaRecorder's operations:
//
//	recStart doc vcodec acodec vbps abps constant keyMs keyCount slice video audio: an id (0: it can't be)
//	recPause id on; recStop id; recTake id head: what's been written; recDrop id
func (e *scriptEnv) recordOp(op string, a audioArgs) any {
	if op == "recGone" { // (its page is: nothing's recorded any more)
		return e.gone()
	}
	if op == "recStart" {
		r := &recorder{vcodec: a.str(1), pcm: a.str(2) == "pcm", vbps: a.int(3), abps: a.int(4), constant: a.bool(5),
			keyEvery: time.Duration(a.num(6) * float64(time.Millisecond)), keyCount: a.int(7),
			slice: time.Duration(a.num(8) * float64(time.Millisecond)), video: e.track(a.int(9)), audio: e.track(a.int(10))}
		if r.video == nil && r.audio == nil || e.recordStart(r, a.str(0)) == nil {
			return 0
		}
		return r.id
	}
	e.mcap.mu.Lock()
	r := e.mcap.recorders[a.int(0)]
	if op == "recDrop" {
		delete(e.mcap.recorders, a.int(0))
	}
	e.mcap.mu.Unlock()
	if r == nil {
		return nil
	}
	switch op {
	case "recPause":
		r.pause(a.bool(1))
	case "recStop", "recDrop":
		r.end()
	case "recTake":
		if b := r.take(a.bool(1)); b != nil {
			return b
		}
	}
	return nil
}

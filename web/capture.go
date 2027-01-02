package web

// Media capture (https://w3c.github.io/mediacapture-main/): what's
// under the scripts' getUserMedia, MediaStream and MediaStreamTrack
// (zscript_capture.js). The devices are the embedder's
// (ZeroOptions.Capture), and so is the say over who may use them
// (ZeroOptions.Permissions); without them pages find no cameras or
// microphones. A device open is a captureSource, shared by the tracks
// on it; its pictures and sound stay here, where <video> elements and
// Web Audio take them.

import (
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/audio"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/media"
	"github.com/undefinedopcode/zeropoint/web/internal/webaudio"
)

//go:embed zscript_capture.js
var scriptCapture string

// CaptureDevice is a camera, a microphone or speakers the embedder
// offers pages.
type CaptureDevice struct {
	// ID is the embedder's own, and stable (pages see it hashed, by
	// their origin).
	ID string
	// Kind is "videoinput", "audioinput" or "audiooutput".
	Kind  string
	Label string
	// Group is the same for devices of one piece of hardware.
	Group string
	// Facing is a camera's: "user", "environment", "left", "right" or
	// "" (not known).
	Facing string
}

// VideoMode is a size and frame rate a camera captures at.
type VideoMode struct {
	Width, Height int
	FrameRate     float64
}

// AudioFormat is how a microphone captures.
type AudioFormat struct {
	Rate, Channels int
}

// CaptureDevices are what pages may capture from.
type CaptureDevices interface {
	// Devices are the devices there now.
	Devices() []CaptureDevice
	// VideoModes are a camera's modes (the largest first is best).
	VideoModes(id string) []VideoMode
	// AudioFormat is a microphone's.
	AudioFormat(id string) AudioFormat
	// OpenVideo starts a camera capturing in a mode of its.
	OpenVideo(id string, m VideoMode) (VideoCapture, error)
	// OpenAudio starts a microphone capturing.
	OpenAudio(id string) (AudioCapture, error)
}

// VideoCapture is a camera capturing.
type VideoCapture interface {
	// Frame waits for the next picture: RGBA, w×h, a slice the caller
	// may keep. io.EOF once it's closed, or the camera's gone.
	Frame() (w, h int, rgba []byte, err error)
	Close() error
}

// AudioCapture is a microphone capturing.
type AudioCapture interface {
	// Read waits for sound and gives it (interleaved, its format's
	// channels), a whole number of frames. io.EOF once it's closed, or
	// the microphone's gone.
	Read(p []float32) (int, error)
	Close() error
}

// Permissions decide what pages may use. Names are the Permissions
// API's: "camera" and "microphone".
type Permissions interface {
	// State is "granted", "denied" or "prompt" (it'd ask).
	State(origin, name string) string
	// Request asks the user (if State says to) whether origin may use
	// what's named, and calls answer once, on any goroutine.
	Request(origin string, names []string, answer func(granted bool))
}

// --------------------------------------------------------- fake devices --

// FakeCaptureDevices are a camera and a microphone that aren't there,
// for tests (as browsers' fake devices are): the camera's pictures are
// a test card with a bar that moves, the microphone's sound a 440 Hz
// tone. Never offer them to real pages.
func FakeCaptureDevices() CaptureDevices { return fakeDevices{} }

type fakeDevices struct{}

func (fakeDevices) Devices() []CaptureDevice {
	return []CaptureDevice{
		{ID: "fake-camera", Kind: "videoinput", Label: "Fake Camera", Group: "fake-camera", Facing: "user"},
		{ID: "fake-mic", Kind: "audioinput", Label: "Fake Microphone", Group: "fake-audio"},
		{ID: "fake-speakers", Kind: "audiooutput", Label: "Fake Speakers", Group: "fake-audio"},
	}
}

func (fakeDevices) VideoModes(id string) []VideoMode {
	if id != "fake-camera" {
		return nil
	}
	return []VideoMode{{1280, 720, 30}, {640, 480, 30}}
}

func (fakeDevices) AudioFormat(id string) AudioFormat { return AudioFormat{48000, 1} }

func (fakeDevices) OpenVideo(id string, m VideoMode) (VideoCapture, error) {
	if id != "fake-camera" {
		return nil, errors.New("no such camera")
	}
	return &fakeCamera{m: m, start: time.Now(), done: make(chan struct{})}, nil
}

func (fakeDevices) OpenAudio(id string) (AudioCapture, error) {
	if id != "fake-mic" {
		return nil, errors.New("no such microphone")
	}
	return &fakeMic{start: time.Now(), done: make(chan struct{})}, nil
}

type fakeCamera struct {
	m     VideoMode
	start time.Time
	n     int
	done  chan struct{}
	once  sync.Once
}

func (c *fakeCamera) Frame() (int, int, []byte, error) {
	due := c.start.Add(time.Duration(float64(c.n) / c.m.FrameRate * float64(time.Second)))
	select {
	case <-c.done:
		return 0, 0, nil, io.EOF
	case <-time.After(time.Until(due)):
	}
	w, h := c.m.Width, c.m.Height
	px := make([]byte, w*h*4)
	// (a green card, a white bar a second across it, and a red square
	// in the middle)
	bar := c.n % int(c.m.FrameRate) * w / int(c.m.FrameRate)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := px[(y*w+x)*4:]
			switch {
			case x >= bar && x < bar+w/16:
				p[0], p[1], p[2] = 255, 255, 255
			case x >= w*3/8 && x < w*5/8 && y >= h*3/8 && y < h*5/8:
				p[0], p[1], p[2] = 220, 20, 20
			default:
				p[0], p[1], p[2] = 30, 140, 60
			}
			p[3] = 255
		}
	}
	c.n++
	return w, h, px, nil
}

func (c *fakeCamera) Close() error { c.once.Do(func() { close(c.done) }); return nil }

type fakeMic struct {
	start time.Time
	n     int // frames given
	done  chan struct{}
	once  sync.Once
}

func (m *fakeMic) Read(p []float32) (int, error) {
	// (as a microphone does: what's been heard since, 10 ms at least)
	for {
		due := int(time.Since(m.start).Seconds()*48000) - m.n
		if due >= 480 {
			n := min(due, len(p))
			for i := range n {
				p[i] = float32(0.25 * math.Sin(2*math.Pi*440*float64(m.n+i)/48000))
			}
			m.n += n
			return n, nil
		}
		select {
		case <-m.done:
			return 0, io.EOF
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (m *fakeMic) Close() error { m.once.Do(func() { close(m.done) }); return nil }

// --------------------------------------------------------------- sources --

// captureSource is a device capturing, shared by the tracks on it (a
// page's, or other pages' of the app): it keeps the last picture, or the
// last two seconds of sound.
type captureSource struct {
	key   sourceKey
	video bool
	mu    sync.Mutex
	refs  int
	ended bool
	vc    VideoCapture
	ac    AudioCapture
	// pictures
	w, h int
	rgba []byte
	seq  int
	// sound: ring holds frames [wpos-len(ring)/ch, wpos)
	rate, ch int
	ring     []float32
	wpos     int64
	// enders hear that it ended (the device went)
	enders map[*captureTrack]bool
}

type sourceKey struct {
	devs CaptureDevices
	id   string
	mode VideoMode
}

var captureSources = struct {
	sync.Mutex
	m map[sourceKey]*captureSource
}{m: map[sourceKey]*captureSource{}}

// openSource is the source for a device (in mode, a camera), opened if
// it isn't, with a reference more.
func openSource(devs CaptureDevices, id string, video bool, mode VideoMode) (*captureSource, error) {
	k := sourceKey{devs, id, mode}
	captureSources.Lock()
	defer captureSources.Unlock()
	if s := captureSources.m[k]; s != nil {
		s.mu.Lock()
		ended := s.ended
		if !ended {
			s.refs++
		}
		s.mu.Unlock()
		if !ended {
			return s, nil
		}
	}
	s := &captureSource{key: k, video: video, refs: 1, enders: map[*captureTrack]bool{}}
	if video {
		vc, err := devs.OpenVideo(id, mode)
		if err != nil {
			return nil, err
		}
		s.vc, s.w, s.h = vc, mode.Width, mode.Height
		go s.runVideo()
	} else {
		ac, err := devs.OpenAudio(id)
		if err != nil {
			return nil, err
		}
		f := devs.AudioFormat(id)
		s.ac, s.rate, s.ch = ac, max(f.Rate, 8000), max(f.Channels, 1)
		s.ring = make([]float32, 2*s.rate*s.ch)
		go s.runAudio()
	}
	captureSources.m[k] = s
	return s, nil
}

// release lets a reference go: the device closes with the last.
func (s *captureSource) release() {
	captureSources.Lock()
	s.mu.Lock()
	s.refs--
	last := s.refs == 0
	if last && captureSources.m[s.key] == s {
		delete(captureSources.m, s.key)
	}
	s.mu.Unlock()
	captureSources.Unlock()
	if last {
		if s.vc != nil {
			s.vc.Close()
		}
		if s.ac != nil {
			s.ac.Close()
		}
	}
}

func (s *captureSource) runVideo() {
	for {
		w, h, px, err := s.vc.Frame()
		s.mu.Lock()
		if err != nil {
			s.end()
			return
		}
		if w > 0 && h > 0 && len(px) >= w*h*4 {
			s.w, s.h, s.rgba = w, h, px
			s.seq++
		}
		s.mu.Unlock()
	}
}

func (s *captureSource) runAudio() {
	buf := make([]float32, s.rate/100*s.ch)
	for {
		n, err := s.ac.Read(buf)
		s.mu.Lock()
		if err != nil && n == 0 {
			s.end()
			return
		}
		frames := len(s.ring) / s.ch
		for i := 0; i < n/s.ch; i++ {
			at := int((s.wpos + int64(i)) % int64(frames))
			copy(s.ring[at*s.ch:(at+1)*s.ch], buf[i*s.ch:])
		}
		s.wpos += int64(n / s.ch)
		s.mu.Unlock()
	}
}

// end: the device went (s.mu held, and let go).
func (s *captureSource) end() {
	s.ended = true
	var ts []*captureTrack
	for t := range s.enders {
		ts = append(ts, t)
	}
	s.mu.Unlock()
	for _, t := range ts {
		t.deviceEnded()
	}
}

// read resamples the sound at *pos (in the source's frames) into out
// (stereo, at rate), as far as there is, and moves *pos on; a reader
// that's fallen out of the ring, or not begun, starts just behind what's
// newest. It gives how many frames there were.
func (s *captureSource) read(pos *float64, out []float32, rate float64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	frames := int64(len(s.ring) / s.ch)
	lag := float64(s.rate) / 20 // (50 ms)
	if *pos < 0 || *pos < float64(s.wpos-frames+1) || *pos > float64(s.wpos) {
		*pos = max(0, float64(s.wpos)-lag)
	}
	step := float64(s.rate) / rate
	sample := func(f int64, c int) float32 {
		return s.ring[int(f%frames)*s.ch+min(c, s.ch-1)]
	}
	for i := 0; i+1 < len(out); i += 2 {
		f := int64(*pos)
		if f+1 >= s.wpos {
			return i / 2 // (it's not come yet)
		}
		k := float32(*pos - float64(f))
		for c := 0; c < 2; c++ {
			out[i+c] = sample(f, c)*(1-k) + sample(f+1, c)*k
		}
		*pos += step
	}
	return len(out) / 2
}

// ----------------------------------------------------------------- tracks --

// captureTrack is a MediaStreamTrack's: its source, and what it makes
// of it (its own size and frame rate, a camera's; whether it's enabled).
type captureTrack struct {
	e       *scriptEnv
	id      int
	srcp    atomic.Pointer[captureSource] // (applyConstraints may change a camera's mode)
	enabled atomic.Bool
	stopped atomic.Bool
	mu      sync.Mutex
	w, h    int     // (a camera's track's: what its pictures are scaled to)
	fps     float64 // (and how often they change, at most: 0 as often as the camera's do)
	// the last picture made, for the source's seq, and when
	pic    []byte
	picSeq int
	picOn  bool
	picAt  time.Time
	// push takes its pictures, if they're given (a canvas's)
	push *pushCapture
}

func (t *captureTrack) source() *captureSource { return t.srcp.Load() }

// captureState is a page's tracks.
type captureState struct {
	mu        sync.Mutex
	seq       int
	tracks    map[int]*captureTrack
	recorders map[int]*recorder
	salt      string
}

func (e *scriptEnv) newTrack(src *captureSource, w, h int) *captureTrack {
	c := &e.mcap
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	t := &captureTrack{e: e, id: c.seq, w: w, h: h}
	if pc, ok := src.vc.(*pushCapture); ok {
		t.push = pc
	}
	t.srcp.Store(src)
	t.enabled.Store(true)
	if c.tracks == nil {
		c.tracks = map[int]*captureTrack{}
	}
	c.tracks[t.id] = t
	src.mu.Lock()
	src.enders[t] = true
	src.mu.Unlock()
	return t
}

func (e *scriptEnv) track(id int) *captureTrack {
	e.mcap.mu.Lock()
	defer e.mcap.mu.Unlock()
	return e.mcap.tracks[id]
}

// stop lets the track's source go; it gives nothing more.
func (t *captureTrack) stop() {
	if t.stopped.Swap(true) {
		return
	}
	s := t.source()
	s.mu.Lock()
	delete(s.enders, t)
	s.mu.Unlock()
	s.release()
	c := &t.e.mcap
	c.mu.Lock()
	delete(c.tracks, t.id)
	c.mu.Unlock()
}

// deviceEnded: its device went; the script side hears (and stops it).
func (t *captureTrack) deviceEnded() {
	if !t.stopped.Load() {
		t.e.captureNotify("ended", t.id, nil)
	}
}

// live says whether it gives anything: not stopped, nor its device gone.
func (t *captureTrack) live() bool {
	if t.stopped.Load() {
		return false
	}
	s := t.source()
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.ended
}

// setMode moves a camera track to another of its camera's modes.
func (t *captureTrack) setMode(devs CaptureDevices, m VideoMode) error {
	old := t.source()
	if old.key.mode == m {
		return nil
	}
	ns, err := openSource(devs, old.key.id, true, m)
	if err != nil {
		return err
	}
	ns.mu.Lock()
	ns.enders[t] = true
	ns.mu.Unlock()
	t.srcp.Store(ns)
	old.mu.Lock()
	delete(old.enders, t)
	old.mu.Unlock()
	old.release()
	return nil
}

// picture is a camera track's picture (at its size; black while it's
// disabled), and a number that changes when it does; ok false before
// the camera's given one.
func (t *captureTrack) picture() (w, h int, rgba []byte, seq int, ok bool) {
	s := t.source()
	s.mu.Lock()
	sw, sh, spx, sseq := s.w, s.h, s.rgba, s.seq
	s.mu.Unlock()
	t.mu.Lock()
	defer t.mu.Unlock()
	if spx == nil {
		return 0, 0, nil, 0, false
	}
	w, h = t.w, t.h
	if w <= 0 || h <= 0 {
		w, h = sw, sh
	}
	on := t.enabled.Load()
	if t.pic != nil && t.picOn == on && len(t.pic) == w*h*4 && t.fps > 0 && time.Since(t.picAt).Seconds() < 0.9/t.fps {
		sseq = t.picSeq // (too soon for another, at its frame rate)
	}
	if t.pic == nil || t.picSeq != sseq || t.picOn != on || len(t.pic) != w*h*4 {
		t.picAt = time.Now()
		if !on {
			t.pic = make([]byte, w*h*4)
			for i := 3; i < len(t.pic); i += 4 {
				t.pic[i] = 255
			}
		} else if w == sw && h == sh {
			t.pic = spx
		} else {
			t.pic = cropScale(spx, sw, sh, w, h)
		}
		t.picSeq, t.picOn = sseq, on
	}
	seq = sseq * 2
	if !on {
		seq++
	}
	return w, h, t.pic, seq, true
}

// cropScale is a picture cropped (about its middle) to w:h's shape and
// scaled to w×h (the "crop-and-scale" resize mode).
func cropScale(px []byte, sw, sh, w, h int) []byte {
	cw, ch := sw, sh
	if sw*h > sh*w {
		cw = sh * w / h
	} else {
		ch = sw * h / w
	}
	ox, oy := (sw-cw)/2, (sh-ch)/2
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		sy := oy + y*ch/h
		for x := 0; x < w; x++ {
			sx := ox + x*cw/w
			copy(out[(y*w+x)*4:(y*w+x)*4+4], px[(sy*sw+sx)*4:])
		}
	}
	return out
}

// -------------------------------------------------------- playing them --

// liveFeed is what a media element plays of a MediaStream: its audio
// tracks' sound, mixed, as the mixer asks for it, and the first video
// track's pictures as they come.
type liveFeed struct {
	audio []*liveReader
	video *captureTrack
	// again: start the sound again from what's newest (it was paused)
	again atomic.Bool
}

type liveReader struct {
	t   *captureTrack
	pos float64
}

// newLiveFeed is a feed of tracks (an <audio>'s: their sound only).
func newLiveFeed(tracks []*captureTrack, video bool) *liveFeed {
	f := &liveFeed{}
	for _, t := range tracks {
		if t.source().video {
			if video && f.video == nil {
				f.video = t
			}
		} else {
			f.audio = append(f.audio, &liveReader{t: t, pos: -1})
		}
	}
	return f
}

// mix adds the next of the sound to buf (stereo), at vol (or gives it to
// tap).
func (f *liveFeed) mix(buf []float32, vol float32, tap *mediaTap) {
	tmp := make([]float32, len(buf))
	sum := make([]float32, len(buf))
	again := f.again.Swap(false)
	for _, r := range f.audio {
		if again {
			r.pos = -1
		}
		clear(tmp)
		r.t.source().read(&r.pos, tmp, audio.Rate)
		if !r.t.enabled.Load() || r.t.stopped.Load() {
			continue // (silence, but its place moves on)
		}
		for i, v := range tmp {
			sum[i] += v * vol
		}
	}
	if tap != nil {
		tap.write(sum)
		return
	}
	for i, v := range sum {
		buf[i] += v
	}
}

// trackFeed is an audio track's sound for a Web Audio graph (a
// MediaStreamAudioSourceNode's), at its rate.
type trackFeed struct {
	t    *captureTrack
	rate float64
	pos  float64
}

func (f *trackFeed) Pull(frames int) [][]float32 {
	buf := make([]float32, frames*2)
	f.t.source().read(&f.pos, buf, f.rate)
	l, r := make([]float32, frames), make([]float32, frames)
	if f.t.enabled.Load() && !f.t.stopped.Load() {
		for i := range frames {
			l[i], r[i] = buf[2*i], buf[2*i+1]
		}
	}
	return [][]float32{l, r}
}

// graphCapture is a Web Audio graph's sound, as a microphone's would be
// (a MediaStreamAudioDestinationNode's track's): what its tap's heard.
type graphCapture struct {
	g    *webaudio.Graph
	tp   *webaudio.Tapped
	l, r []float32
	done chan struct{}
	once sync.Once
}

func (c *graphCapture) Read(p []float32) (int, error) {
	for len(c.l) == 0 {
		c.g.Mu.Lock()
		ch := c.tp.Take()
		c.g.Mu.Unlock()
		if len(ch) > 0 {
			c.l = append(c.l, ch[0]...)
			if len(ch) > 1 {
				c.r = append(c.r, ch[1]...)
			} else {
				c.r = append(c.r, ch[0]...)
			}
			continue
		}
		select {
		case <-c.done:
			return 0, io.EOF
		case <-time.After(5 * time.Millisecond):
		}
	}
	n := min(len(p)/2, len(c.l), len(c.r))
	for i := range n {
		p[2*i], p[2*i+1] = c.l[i], c.r[i]
	}
	c.l, c.r = c.l[n:], c.r[n:]
	return n * 2, nil
}

func (c *graphCapture) Close() error { c.once.Do(func() { close(c.done) }); return nil }

// graphTrack is a track of a graph's sound, from its tap.
func (e *scriptEnv) graphTrack(g *webaudio.Graph, tp *webaudio.Tapped) *captureTrack {
	s := &captureSource{enders: map[*captureTrack]bool{}, refs: 1, rate: int(g.Rate), ch: 2,
		ac: &graphCapture{g: g, tp: tp, done: make(chan struct{})}}
	s.ring = make([]float32, 2*s.rate*s.ch)
	go s.runAudio()
	return e.newTrack(s, 0, 0)
}

// pushCapture is pictures given it, as a camera's would be (a
// canvas's, captured: canvas.captureStream).
type pushCapture struct {
	ch   chan []any // [w, h, rgba]
	done chan struct{}
	once sync.Once
}

func (c *pushCapture) Frame() (int, int, []byte, error) {
	select {
	case f := <-c.ch:
		return f[0].(int), f[1].(int), f[2].([]byte), nil
	case <-c.done:
		return 0, 0, nil, io.EOF
	}
}

// push gives it a picture (the newest: one not yet taken is dropped).
func (c *pushCapture) push(w, h int, px []byte) {
	for {
		select {
		case c.ch <- []any{w, h, px}:
			return
		default:
		}
		select {
		case <-c.ch:
		default:
		}
	}
}

func (c *pushCapture) Close() error { c.once.Do(func() { close(c.done) }); return nil }

// resync starts the sound again from what's newest (after a pause).
func (f *liveFeed) resync() { f.again.Store(true) }

// ended says whether every track has ended.
func (f *liveFeed) ended() bool {
	for _, r := range f.audio {
		if r.t.live() {
			return false
		}
	}
	return f.video == nil || !f.video.live()
}

// openLive starts an element playing tracks.
func (z *Zero) openLive(tracks []*captureTrack, video bool, notify func(string, float64)) *mediaPlayer {
	mixer := z.audioOut
	if mixer == nil {
		mixer = silentMixer()
	}
	buf := media.NewBuffer()
	buf.Finish(nil)
	p := &mediaPlayer{mixer: mixer, buf: buf, cancel: func() {}, notify: notify, vol: 1, rate: 1,
		dur: math.Inf(1), video: video, loaded: true, live: newLiveFeed(tracks, video)}
	p.cond = sync.NewCond(&p.mu)
	go p.decodeLive()
	return p
}

// decodeLive tells the element about the stream: its metadata once
// there's a picture (if it has video), its pictures' size as it
// changes, and its end.
func (p *mediaPlayer) decodeLive() {
	told := false
	for {
		p.mu.Lock()
		closed := p.closed
		f := p.live
		p.mu.Unlock()
		if closed {
			return
		}
		if f.ended() {
			p.mu.Lock()
			p.playing = false
			p.ended = true
			p.mu.Unlock()
			if told {
				p.notify("ended", 0)
			} else {
				p.notify("meta", math.Inf(1))
			}
			return
		}
		w, h := 0, 0
		ok := true
		if p.video && f.video != nil {
			w, h, _, _, ok = f.video.picture()
		}
		if ok {
			p.mu.Lock()
			resized := told && (w != p.vw || h != p.vh)
			p.vw, p.vh = w, h
			p.mu.Unlock()
			if !told {
				told = true
				p.notify("meta", math.Inf(1))
			} else if resized {
				p.notify("resize", float64(w*65536+h))
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// liveFrame is the picture a live player shows: the newest while it
// plays, the one it paused on while it doesn't. (p.mu not held.)
func (p *mediaPlayer) liveFrame() *videoFrame {
	p.mu.Lock()
	t := p.live.video
	if t == nil || !p.video {
		p.mu.Unlock()
		return nil
	}
	playing := p.playing
	held := p.liveHeld
	p.mu.Unlock()
	if !playing && held != nil {
		return held
	}
	w, h, px, seq, ok := t.picture()
	if !ok {
		return held
	}
	f := &videoFrame{w: w, h: h, rgba: px, seq: seq + 1}
	p.mu.Lock()
	p.liveHeld = f
	p.mu.Unlock()
	return f
}

// --------------------------------------------------------------- the ops --

// deviceID is what an origin sees of a device's ID (and, with a
// document's salt, of its group's).
func deviceID(origin, id string) string {
	sum := sha256.Sum256([]byte("zeropoint-device\x00" + origin + "\x00" + id))
	return hex.EncodeToString(sum[:])
}

// saltOf is the document's salt, for its devices' group IDs (which
// aren't to be matched across documents).
func (c *captureState) saltOf() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.salt == "" {
		var b [16]byte
		rand.Read(b[:])
		c.salt = hex.EncodeToString(b[:])
	}
	return c.salt
}

// captureOrigin is the page's origin, as permissions are kept by.
func (e *scriptEnv) captureOrigin() string {
	if e.worker != nil {
		return e.ownerOrigin
	}
	u := e.z.pageURL()
	if u == nil {
		return "null"
	}
	return u.Scheme + "://" + u.Host
}

// policyAllows says whether a page's own Permissions-Policy lets it use
// feature (with none said, it may: the default's its own origin).
func (z *Zero) policyAllows(feature string) bool { return z.policyAllowsAt(feature, z.featureURL()) }

// policyAllowsAt is policyAllows for a document at at (a frame of z's).
func (z *Zero) policyAllowsAt(feature string, at *url.URL) bool {
	p := z.featPolicy.Load()
	return p == nil || z.listAllows(p.lists, feature, at)
}

// listAllows says whether lists, of z's page, let a document at at use
// feature.
func (z *Zero) listAllows(lists map[string][]string, feature string, at *url.URL) bool {
	list, ok := lists[feature]
	if !ok {
		return true
	}
	for _, m := range list {
		if m == "*" || m == "self" && sameSiteURL(at, z.featureURL()) || policyMatch(m, at) {
			return true
		}
	}
	return false
}

// sameSiteURL says whether documents at a and b are of one origin (one
// at no host, about:blank say, is of the one that made it's).
func sameSiteURL(a, b *url.URL) bool {
	if a == nil || a.Host == "" {
		return true
	}
	return b != nil && a.Scheme == b.Scheme && a.Host == b.Host
}

// policyMatch says whether m, an origin in a permissions policy (its host
// may start "*."), is u's.
func policyMatch(m string, u *url.URL) bool {
	if u == nil {
		return false
	}
	scheme, host, ok := strings.Cut(strings.TrimSuffix(m, "/"), "://")
	if !ok || scheme != u.Scheme {
		return false
	}
	if tail, ok := strings.CutPrefix(host, "*"); ok {
		return strings.HasPrefix(tail, ".") && strings.HasSuffix(u.Host, tail)
	}
	return host == u.Host
}

// frameAllow is what iframe f's allow attribute (allow) says of feature
// for the document f shows: said, whether it names it; ok, whether it
// may.
func (f *Zero) frameAllow(allow, feature string) (ok, said bool) {
	mine, parent := f.featureURL(), f.host.parent
	for _, d := range strings.Split(allow, ";") {
		w := strings.Fields(d)
		if len(w) == 0 || w[0] != feature {
			continue
		}
		if len(w) == 1 {
			w = append(w, "'src'")
		}
		for _, m := range w[1:] {
			switch m {
			case "*":
				ok = true
			case "'self'", "self":
				ok = ok || sameSiteURL(mine, parent.featureURL())
			case "'src'", "src":
				src, err := url.Parse(parent.resolve(f.host.el.Attr("src")))
				ok = ok || err != nil || src.Host == "" || f.host.el.HasAttr("srcdoc") || sameSiteURL(mine, src)
			default:
				ok = ok || policyMatch(m, mine)
			}
		}
		return ok, true
	}
	return false, false
}

// captureAllowed says whether the page may use a feature ("camera",
// "microphone"): if its Permissions-Policy lets it, and a frame of
// another origin than its parent's only if its iframe's allow attribute
// names it, and only if its parent may.
func (z *Zero) captureAllowed(feature string) bool { return z.featureAllowed(feature, false) }

// featureAllowed is captureAllowed; all says the feature's default is
// every origin's frames, not its own origin's alone.
func (z *Zero) featureAllowed(feature string, all bool) bool {
	if !z.policyAllows(feature) {
		return false
	}
	for f := z; f.host != nil; f = f.host.parent {
		if !f.host.parent.policyAllows(feature) || !f.host.parent.policyAllowsAt(feature, f.featureURL()) {
			return false
		}
		mine, theirs := f.featureURL(), f.host.parent.featureURL()
		same := mine != nil && theirs != nil && mine.Scheme == theirs.Scheme && mine.Host == theirs.Host
		allow, said := f.frameAllow(f.allowNoted(), feature)
		if said && !allow || !said && !same && !all {
			return false
		}
	}
	return true
}

// allowNoted is frame f's iframe's allow attribute, as it was when f's
// document was made: changed since, it's for the next.
func (f *Zero) allowNoted() string {
	if e := f.js; e != nil && !e.closed && e.fs.noted {
		return e.fs.allow
	}
	return f.host.el.Attr("allow")
}

// frameFeature is featureAllowed for the document iframe n's src names
// (what the iframe's featurePolicy says).
func (e *scriptEnv) frameFeature(n *dom.Node, feature string, all bool) bool {
	if !e.z.featureAllowed(feature, all) {
		return false
	}
	if allow, said := allowAttr(n.Attr("allow"), feature); said {
		return allow
	}
	u, err := url.Parse(e.resolve(n.Attr("src")))
	return all || err != nil || !n.HasAttr("src") || n.HasAttr("srcdoc") || u.Host == "" || origin(u) == e.z.docOrigin()
}

// hasFocus is document.hasFocus(): a frame's says whether the focus is
// in it.
func (z *Zero) hasFocus() bool {
	for f := z; f.host != nil && f.host.parent != nil; f = f.host.parent {
		if o := f.host.parent.frameFocus; o == nil || o.child != f {
			return false
		}
	}
	return z.active()
}

// allowAttr is what an iframe's allow attribute says of feature: said
// whether it names it, ok whether it lets the frame's document use it
// (taken as the origins it lists including the frame's own, as pages
// write them; 'none' doesn't).
func allowAttr(allow, feature string) (ok, said bool) {
	for _, d := range strings.Split(allow, ";") {
		f := strings.Fields(d)
		if len(f) > 0 && f[0] == feature {
			return len(f) == 1 || f[1] != "'none'", true
		}
	}
	return false, false
}

// permState is the page's permission for name: denied without the
// embedder's say, or a frame not allowed it.
func (e *scriptEnv) permState(name string) string {
	if e.z.perms == nil || e.z.capture == nil || !e.z.captureAllowed(name) {
		return "denied"
	}
	switch s := e.z.perms.State(e.captureOrigin(), name); s {
	case "granted", "denied", "prompt":
		return s
	}
	return "prompt"
}

// captureOp is the scripts' capture(op, ...args):
//
//	devices: the devices, [kind, id, label, group, facing, modes
//	  ([w, h, fps]...), rate, channels]... (ids as the page sees them)
//	state name: the page's permission
//	request req names...: asks for permission; "perm" (req, granted)
//	  answers
//	open id video W H F w h fps: a track on the device (a camera in the
//	  mode [W H F], its pictures w×h, at most fps a second); its id
//	size track w h fps: a camera track's pictures now
//	mode track W H F: a camera track's camera's mode now
//	enable track on; stop track; clone track: a new track on its source
//	play video tracks...: a media element's player of them
func (e *scriptEnv) captureOp(op string, a audioArgs) any {
	devs := e.z.capture
	origin := e.captureOrigin()
	switch op {
	case "recGone", "recStart", "recPause", "recStop", "recTake", "recDrop":
		return e.recordOp(op, a)
	case "devices":
		if devs == nil {
			return []any{}
		}
		var out []any
		for _, d := range devs.Devices() {
			var modes []any
			rate, ch := 0, 0
			switch d.Kind {
			case "videoinput":
				for _, m := range devs.VideoModes(d.ID) {
					modes = append(modes, []any{float64(m.Width), float64(m.Height), m.FrameRate})
				}
			case "audioinput":
				f := devs.AudioFormat(d.ID)
				rate, ch = f.Rate, f.Channels
			}
			out = append(out, []any{d.Kind, deviceID(origin, d.ID), d.Label, deviceID(origin, "group:"+e.mcap.saltOf()+":"+d.Group), d.Facing,
				append([]any{}, modes...), float64(rate), float64(ch)})
		}
		return append([]any{}, out...)
	case "state":
		return e.permState(a.str(0))
	case "allowed":
		return e.z.captureAllowed(a.str(0))
	case "request":
		req := a.int(0)
		var names []string
		for i := 1; i < len(a); i++ {
			names = append(names, a.str(i))
		}
		answer := func(ok bool) { e.captureNotify("perm", req, ok) }
		ask := false
		for _, n := range names {
			switch e.permState(n) {
			case "denied":
				go answer(false)
				return nil
			case "prompt":
				ask = true
			}
		}
		if !ask {
			go answer(true)
			return nil
		}
		e.z.perms.Request(origin, names, answer)
		return nil
	case "open":
		if devs == nil {
			return &audioErr{"NotFoundError", "Requested device not found"}
		}
		var dev *CaptureDevice
		for _, d := range devs.Devices() {
			if deviceID(origin, d.ID) == a.str(0) {
				dev = &d
				break
			}
		}
		video := a.bool(1)
		if dev == nil || video != (dev.Kind == "videoinput") {
			return &audioErr{"NotFoundError", "Requested device not found"}
		}
		mode := VideoMode{}
		if video {
			mode = VideoMode{a.int(2), a.int(3), a.num(4)}
		}
		src, err := openSource(devs, dev.ID, video, mode)
		if err != nil {
			return &audioErr{"NotReadableError", "Could not start " + map[bool]string{true: "video", false: "audio"}[video] + " source"}
		}
		t := e.newTrack(src, a.int(5), a.int(6))
		t.fps = a.num(7)
		return float64(t.id)
	case "size":
		if t := e.track(a.int(0)); t != nil {
			t.mu.Lock()
			t.w, t.h, t.fps = a.int(1), a.int(2), a.num(3)
			t.mu.Unlock()
		}
	case "mode":
		if t := e.track(a.int(0)); t != nil && devs != nil {
			if t.setMode(devs, VideoMode{a.int(1), a.int(2), a.num(3)}) != nil {
				return &audioErr{"NotReadableError", "Could not start video source"}
			}
		}
	case "enable":
		if t := e.track(a.int(0)); t != nil {
			t.enabled.Store(a.bool(1))
		}
	case "stop":
		if t := e.track(a.int(0)); t != nil {
			t.stop()
		}
	case "clone":
		t := e.track(a.int(0))
		if t == nil || !t.live() {
			return float64(0)
		}
		s := t.source()
		s.mu.Lock()
		s.refs++
		s.mu.Unlock()
		t.mu.Lock()
		w, h, fps := t.w, t.h, t.fps
		t.mu.Unlock()
		c := e.newTrack(s, w, h)
		c.fps = fps
		c.enabled.Store(t.enabled.Load())
		return float64(c.id)
	case "play":
		var ts []*captureTrack
		for i := 1; i < len(a); i++ {
			if t := e.track(a.int(i)); t != nil {
				ts = append(ts, t)
			}
		}
		video := a.bool(0)
		return float64(e.newPlayer(func(notify func(string, float64)) *mediaPlayer { return e.z.openLive(ts, video, notify) }))
	case "canvas":
		// canvas(el): a track of a canvas's pictures, as they're given
		// (canvasFrame)
		n := a.node(0)
		if n == nil {
			return nil
		}
		if ce := e.canvas(n, true); ce.tainted {
			return &audioErr{"SecurityError", "Failed to execute 'captureStream' on 'HTMLCanvasElement': Canvas is not origin-clean."}
		}
		pc := &pushCapture{ch: make(chan []any, 1), done: make(chan struct{})}
		s := &captureSource{enders: map[*captureTrack]bool{}, refs: 1, video: true, vc: pc}
		go s.runVideo()
		return float64(e.newTrack(s, 0, 0).id)
	case "canvasFrame":
		// canvasFrame(track, el): the canvas's picture now, for its track
		t, n := e.track(a.int(0)), a.node(1)
		if t == nil || t.push == nil || n == nil {
			return nil
		}
		ce := e.canvas(n, true)
		ce.gl.frame()
		if ce.bmp.W > 0 && ce.bmp.H > 0 && !ce.tainted {
			t.push.push(ce.bmp.W, ce.bmp.H, append([]byte(nil), ce.bmp.Pix[:ce.bmp.W*ce.bmp.H*4]...))
		}
	case "retrack":
		// retrack(player, tracks...): what a stream's player plays now
		// (its tracks changed)
		p := e.media[uint64(a.int(0))]
		if p == nil || p.live == nil {
			return nil
		}
		var ts []*captureTrack
		for i := 1; i < len(a); i++ {
			if t := e.track(a.int(i)); t != nil {
				ts = append(ts, t)
			}
		}
		p.mu.Lock()
		p.live = newLiveFeed(ts, p.video)
		p.mu.Unlock()
	}
	return nil
}

// dropCapture stops a page's tracks (its document's gone).
func (e *scriptEnv) dropCapture() {
	e.mcap.mu.Lock()
	var ts []*captureTrack
	for _, t := range e.mcap.tracks {
		ts = append(ts, t)
	}
	rs := e.mcap.recorders
	e.mcap.recorders = nil
	e.mcap.mu.Unlock()
	for _, r := range rs {
		r.end()
	}
	for _, t := range ts {
		t.stop()
	}
}

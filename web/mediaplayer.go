package web

// The engine's side of <audio> and <video>: a player for each element's
// resource, which downloads it (into a media.Buffer, played as it
// comes), decodes it on a goroutine of its own (half a second ahead,
// resampled to the mixer's rate) and gives the mixer what's decoded while
// it plays. The element's script side (the prelude's HTMLMediaElement)
// drives it, and hears back what happened (notify, on its thread).

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/audio"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/media"
	"golang.org/x/net/html/atom"
)

// mediaMaxBytes is the most of a media resource kept.
const mediaMaxBytes = 1 << 30

// silentMixer plays the media of engines given no audio output: the
// time passes as it would, with nothing to hear.
var silentMixer = sync.OnceValue(audio.Silent)

// mediaPlayer plays an element's resource.
type mediaPlayer struct {
	mixer  *audio.Mixer
	buf    *media.Buffer
	cancel context.CancelFunc
	// notify tells the element what happened: "meta" (the duration),
	// "duration", "progress", "loaded", "error" (the MediaError code),
	// "seeked", "ended". It's called on any goroutine.
	notify func(ev string, v float64)
	video  bool // (a <video>'s: it shows the pictures)
	// src is the MediaSource it plays, if it does (what's appended to
	// it, not a resource fetched).
	src *media.Source

	mu      sync.Mutex
	cond    *sync.Cond
	stream  media.Stream // (the decoding goroutine's)
	chunks  []mediaChunk
	queued  int // frames queued
	playing bool
	vol     float32
	rate    float64
	now     float64 // the time of the next frame mixed
	seekTo  float64
	seekGen int
	seekDid int
	eos     bool // decoded to the end
	ended   bool // played to the end
	closed  bool
	added   bool // the mixer has it
	loaded  bool // the resource has all come
	dur     float64
	size    int64 // the resource's size, if it said
	// (a MediaSource's: whether there's enough to play at the time, as
	// "ready" tells the element; a seek's "seeked" waits for it)
	enough     bool
	seekedWait bool
	// tap takes its sound for a Web Audio graph, if one has it
	tap *mediaTap

	// A <video>'s pictures: decoded a few ahead by a goroutine of their
	// own, by the same clock (now) as the sound (a video without sound
	// has silence, as long as its pictures); frames[0] is showing.
	vid      media.Video
	vw, vh   int
	frames   []videoFrame
	vSeekDid int
	vEOS     bool
	awaited  bool // the first picture was, and didn't come (firstFrame)
	frameSeq atomic.Int64
	img      *zp.ImageData // what paint shows (the UI thread's)
	imgSeq   int

	// The resource's tracks (once it's open), the ones playing, and the
	// ones the element chose (its AudioTrackList's enabled track, its
	// VideoTrackList's selected track): a change of sound track reopens
	// the sound (pickGen), of video track the pictures (vidGen).
	tracks   []media.Track
	cur      trackPick
	pick     trackPick
	pickGen  int
	pickDid  int
	vidGen   int
	picked   bool // (the element's chosen: else the first of each kind)
	audioOff bool // (no sound track's enabled: it plays silence)
	videoOff bool // (no video track's selected: no pictures show)

	// live is a MediaStream's tracks, if it plays them (capture.go):
	// nothing's decoded, buffered or sought; liveHeld is the picture
	// it's showing.
	live    *liveFeed
	refused bool                 // the page's policy doesn't let it load
	allowed func(*Response) bool // whether its answer is the page's to have, by CORS (nil: it is)
	pip     bool                 // they show in a window of their own (PiP)
	unseen  bool                 // the page isn't: its pictures aren't decoded
	// far says it's a long way from what shows: its pictures aren't
	// decoded either, unless they've been asked for (at asked). behind:
	// they weren't for a while, and frames are of before that.
	far, behind bool
	asked       time.Time
	liveHeld    *videoFrame
}

// trackPick is a sound track and a video track: by their IDs, and (a
// MediaSource's) their SourceBuffers.
type trackPick struct {
	audioBuf *media.SourceBuffer
	audio    string
	videoBuf *media.SourceBuffer
	video    string
}

// videoFrame is a decoded picture and its time.
type videoFrame struct {
	t    float64
	w, h int
	rgba []byte
	seq  int
}

// mediaChunk is decoded sound at the mixer's rate, and the time of its
// first frame and how much time each frame is.
type mediaChunk struct {
	pcm    []float32
	t0, dt float64
	off    int // frames played
}

// mediaCORS is a media element's crossorigin: asks says it has one, cred
// that it's with cookies.
type mediaCORS struct{ asks, cred bool }

// openMedia starts loading u for an element.
func (z *Zero) openMedia(u *url.URL, ref *url.URL, dest string, cors mediaCORS, pol *pagePolicy, notify func(string, float64)) *mediaPlayer {
	mixer := z.audioOut
	if mixer == nil {
		mixer = silentMixer()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &mediaPlayer{mixer: mixer, buf: media.NewBuffer(), cancel: cancel, notify: notify, vol: 1, rate: 1,
		dur: math.NaN(), video: dest == "video"}
	p.cond = sync.NewCond(&p.mu)
	req := &Request{URL: u, Referrer: ref, Dest: dest, refuse: pol.hop("media-src", u)}
	if cors.asks && ref != nil {
		if req.Mode = "cors"; cors.cred {
			req.creds = "include"
		}
		if !sameOrigin(u, ref) && (u.Scheme == "http" || u.Scheme == "https") {
			req.Header, req.Anonymous = http.Header{"Origin": {origin(ref)}}, !cors.cred
			p.allowed = func(r *Response) bool {
				return r.swType != "" || corsAllowed(r.Header, origin(ref), cors.cred)
			}
		}
	}
	p.refused = !pol.lets("media-src", u)
	go p.download(ctx, z.fetch, req)
	go p.decode()
	return p
}

// openMediaSource starts playing a MediaSource's media for an element.
func (z *Zero) openMediaSource(src *media.Source, dest string, notify func(string, float64)) *mediaPlayer {
	mixer := z.audioOut
	if mixer == nil {
		mixer = silentMixer()
	}
	p := &mediaPlayer{mixer: mixer, buf: media.NewBuffer(), cancel: func() {}, notify: notify, vol: 1, rate: 1,
		dur: math.NaN(), video: dest == "video", src: src, loaded: true}
	p.buf.Finish(nil)
	p.cond = sync.NewCond(&p.mu)
	go p.decode()
	return p
}

func (p *mediaPlayer) download(ctx context.Context, f Fetcher, req *Request) {
	var r *Response
	err := errPolicy
	if !p.refused {
		r, err = fetchVia(ctx, f, req)
	}
	if err == nil && (r.Status < 200 || r.Status > 299 || p.allowed != nil && !p.allowed(r)) {
		r.Body.Close()
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		p.buf.Finish(err)
		p.finished()
		return
	}
	defer r.Body.Close()
	if n := r.Header.Get("Content-Length"); n != "" {
		var size int64
		for _, c := range n {
			if c < '0' || c > '9' {
				size = 0
				break
			}
			size = size*10 + int64(c-'0')
		}
		p.mu.Lock()
		p.size = size
		p.mu.Unlock()
	}
	chunk := make([]byte, 64<<10)
	var total int64
	last := time.Now()
	for {
		n, rerr := r.Body.Read(chunk)
		if n > 0 {
			if _, werr := p.buf.Write(chunk[:n]); werr != nil {
				return // (closed)
			}
			total += int64(n)
			if time.Since(last) > 350*time.Millisecond {
				last = time.Now()
				p.notify("progress", 0)
			}
		}
		if total > mediaMaxBytes {
			rerr = io.ErrShortBuffer
		}
		if rerr != nil {
			if rerr == io.EOF {
				rerr = nil
			}
			p.buf.Finish(rerr)
			break
		}
	}
	p.finished()
}

// finished: the download's done (or failed).
func (p *mediaPlayer) finished() {
	p.mu.Lock()
	p.loaded = true
	p.cond.Broadcast()
	p.mu.Unlock()
	if p.buf.Err() == nil {
		p.notify("loaded", 0)
	}
}

// decode opens the stream, then keeps half a second decoded ahead.
func (p *mediaPlayer) decode() {
	var s media.Stream
	var err error
	if p.src != nil {
		// (a MediaSource's: once each SourceBuffer's had its
		// initialization segment)
		for {
			ver := p.src.Version()
			p.mu.Lock()
			closed := p.closed
			p.mu.Unlock()
			if closed {
				return
			}
			if p.src.Ready() {
				break
			}
			p.src.Wait(ver)
		}
		var v media.Video
		s, v, err = media.OpenSource(p.src, p.video)
		ab, a := p.src.FirstTrack(false)
		vb, vi := p.src.FirstTrack(true)
		p.mu.Lock()
		p.cur = trackPick{audioBuf: ab, audio: a, videoBuf: vb, video: vi}
		p.mu.Unlock()
		if v != nil {
			p.mu.Lock()
			p.vid = v
			p.vw, p.vh = v.Size()
			p.mu.Unlock()
			go p.decodeVideo(v, 0, math.NaN())
		}
	} else {
		s, err = media.Open(p.buf)
		if err == nil {
			ts := media.Tracks(p.buf)
			p.mu.Lock()
			p.tracks = ts
			p.cur = trackPick{audio: media.FirstTrack(ts, false), video: media.FirstTrack(ts, true)}
			p.mu.Unlock()
		}
	}
	if err == nil && p.src == nil && p.video && media.HasVideo(s) {
		v, verr := media.OpenVideo(p.buf)
		if verr != nil {
			err = media.ErrUnsupported // (pictures it can't decode: H.264)
		} else {
			p.mu.Lock()
			p.vid = v
			p.vw, p.vh = v.Size()
			p.mu.Unlock()
			go p.decodeVideo(v, 0, math.NaN())
		}
	}
	if err != nil {
		// (MEDIA_ERR_SRC_NOT_SUPPORTED: what isn't something this plays,
		// and what couldn't be fetched at all; MEDIA_ERR_NETWORK: what
		// stopped coming part way)
		code := 4.0
		if err == media.ErrClosed {
			return
		}
		if n, _ := p.buf.Progress(); p.buf.Err() != nil && n > 0 {
			code = 2
		} else if p.refused {
			code = -4 // (4, by the page's policy)
		}
		p.notify("error", code)
		return
	}
	p.mu.Lock()
	p.stream = s
	p.dur = s.Duration()
	dur := p.dur
	p.reconcile() // (tracks picked before it opened)
	p.mu.Unlock()
	if math.IsNaN(dur) {
		dur = math.Inf(1)
	}
	p.notify("meta", dur)
	srcRate := float64(s.Rate())
	ch := s.Channels()
	in := make([]float32, 4096/ch*ch)
	var res resampler
	t := 0.0 // the time of the next frame resampled
	durKnown := !math.IsNaN(p.dur)
	for {
		p.mu.Lock()
		for !p.closed && p.seekGen == p.seekDid && p.pickGen == p.pickDid && (p.eos || p.queued >= audio.Rate/2) && (durKnown || !p.loaded) {
			p.cond.Wait()
		}
		if p.closed {
			p.mu.Unlock()
			return
		}
		if p.pickGen != p.pickDid && p.seekGen == p.seekDid {
			// Another sound track: it plays on from the time.
			gen, pk, to := p.pickGen, p.pick, p.now
			p.mu.Unlock()
			var ns media.Stream
			var err error
			if p.src != nil {
				ns, _, err = media.OpenSourcePick(p.src, false, media.SourcePick{AudioBuf: pk.audioBuf, Audio: pk.audio})
			} else {
				ns, err = media.OpenTrack(p.buf, pk.audio)
			}
			if err == nil {
				err = ns.Seek(to)
			}
			p.mu.Lock()
			p.pickDid = gen
			if err == nil && gen == p.pickGen && p.seekGen == p.seekDid {
				s, p.stream = ns, ns
				p.cur.audioBuf, p.cur.audio = pk.audioBuf, pk.audio
				srcRate, ch = float64(s.Rate()), s.Channels()
				in = make([]float32, 4096/ch*ch)
				p.chunks, p.queued, p.eos = nil, 0, false
				t, res = p.now, resampler{}
			}
			p.mu.Unlock()
			continue
		}
		if !durKnown && p.loaded {
			// The whole resource came: its length may be known now.
			durKnown = true
			p.mu.Unlock()
			if d := s.Duration(); !math.IsNaN(d) {
				p.mu.Lock()
				p.dur = d
				p.mu.Unlock()
				p.notify("duration", d)
			}
			continue
		}
		if p.seekGen != p.seekDid {
			to, gen := p.seekTo, p.seekGen
			p.mu.Unlock()
			err := s.Seek(to)
			p.mu.Lock()
			if gen == p.seekGen {
				p.seekDid = gen
				p.chunks, p.queued, p.eos, p.ended = nil, 0, false, false
				p.now, t = to, to
				res = resampler{}
			}
			now := gen == p.seekGen && p.src == nil
			if p.src != nil && gen == p.seekGen {
				p.seekedWait = true // (once there's something there)
				p.enough = false
			}
			p.mu.Unlock()
			if err == nil && now {
				p.notify("seeked", to)
			}
			continue
		}
		rate, gen := p.rate, p.seekGen
		p.mu.Unlock()
		ver := 0
		if p.src != nil {
			ver = p.src.Version()
		}
		n, err := s.Read(in)
		if n == 0 && err == media.ErrStalled {
			// (a MediaSource's: nothing's been appended there yet)
			p.src.Wait(ver)
			continue
		}
		if err == media.ErrStalled {
			err = nil
		}
		frames := n / ch
		stereo := make([]float32, frames*2)
		for i := 0; i < frames; i++ {
			l := in[i*ch]
			r := l
			if ch > 1 {
				r = in[i*ch+1]
			}
			stereo[2*i], stereo[2*i+1] = l, r
		}
		step := srcRate * max(rate, 0.0625) / audio.Rate
		out := res.run(stereo, step)
		c := mediaChunk{pcm: out, t0: t, dt: step / srcRate}
		t += float64(len(out)/2) * c.dt
		p.mu.Lock()
		if gen == p.seekGen {
			if len(out) > 0 {
				p.chunks = append(p.chunks, c)
				p.queued += len(out) / 2
			}
			if err != nil {
				p.eos = true // (the end, or what can't be decoded)
			}
		}
		var tell []string
		if p.src != nil && gen == p.seekGen && (p.queued >= audio.Rate/10 || p.eos) {
			if p.seekedWait {
				p.seekedWait = false
				tell = append(tell, "seeked")
			}
			if !p.enough {
				p.enough = true
				tell = append(tell, "ready")
			}
		}
		to := p.seekTo
		p.mu.Unlock()
		for _, ev := range tell {
			if ev == "seeked" {
				p.notify(ev, to)
			} else {
				p.notify(ev, 4)
			}
		}
	}
}

// Mix gives the mixer what's next, while playing.
func (p *mediaPlayer) Mix(buf []float32) {
	p.mu.Lock()
	if p.live != nil {
		if !p.playing || p.closed {
			p.mu.Unlock()
			return
		}
		vol, tap, f := p.vol, p.tap, p.live
		p.now += float64(len(buf)/2) / audio.Rate
		p.mu.Unlock()
		f.mix(buf, vol, tap)
		return
	}
	if !p.playing || p.closed || p.seekGen != p.seekDid {
		p.mu.Unlock()
		return
	}
	vol := p.vol
	if p.audioOff {
		vol = 0
	}
	want := len(buf) / 2
	i := 0
	for i < want && len(p.chunks) > 0 {
		c := &p.chunks[0]
		n := min(want-i, len(c.pcm)/2-c.off)
		src := c.pcm[c.off*2 : (c.off+n)*2]
		if p.tap != nil {
			scaled := make([]float32, len(src))
			for k, v := range src {
				scaled[k] = v * vol
			}
			p.tap.write(scaled)
		} else {
			dst := buf[i*2 : (i+n)*2]
			for k, v := range src {
				dst[k] += v * vol
			}
		}
		c.off += n
		i += n
		p.now = c.t0 + float64(c.off)*c.dt
		if c.off*2 >= len(c.pcm) {
			p.chunks = p.chunks[1:]
		}
	}
	p.queued -= i
	p.cond.Broadcast()
	end := len(p.chunks) == 0 && p.eos && !p.ended
	if end {
		p.ended, p.playing = true, false
		if !math.IsNaN(p.dur) && p.src == nil {
			p.now = p.dur
		}
	}
	starved := p.src != nil && i < want && len(p.chunks) == 0 && !p.eos && p.enough
	if starved {
		p.enough = false // (it's run out: it waits for more)
	}
	p.mu.Unlock()
	if starved {
		go p.notify("ready", 2)
	}
	if end {
		go func() {
			// (out of the mixer, unless it's playing again already: the
			// mixer counts each Add, so a play() racing this still has
			// the one it added)
			p.mu.Lock()
			remove := p.added && !p.playing
			if remove {
				p.added = false
			}
			p.mu.Unlock()
			if remove {
				p.mixer.Remove(p)
			}
			p.notify("ended", 0)
		}()
	}
}

// play starts (or carries on) playing; pause stops it.
func (p *mediaPlayer) play() {
	p.mu.Lock()
	if p.live != nil && !p.playing {
		p.live.resync()
	}
	p.playing, p.ended = true, false
	add := !p.added
	p.added = true
	p.mu.Unlock()
	if add {
		p.mixer.Add(p)
	}
}

func (p *mediaPlayer) pause() {
	p.mu.Lock()
	p.playing = false
	remove := p.added
	p.added = false
	p.mu.Unlock()
	if remove {
		p.mixer.Remove(p)
	}
}

// seek goes to t (seconds); "seeked" says when it's there.
func (p *mediaPlayer) seek(t float64) {
	if p.live != nil {
		return // (a stream's live: there's nowhere to go)
	}
	p.mu.Lock()
	p.seekTo = t
	p.seekGen++
	p.now = t
	p.cond.Broadcast()
	p.mu.Unlock()
	if p.src != nil {
		p.src.Interrupt()
	}
}

func (p *mediaPlayer) setVolume(v float64) {
	p.mu.Lock()
	p.vol = float32(v)
	p.mu.Unlock()
}

func (p *mediaPlayer) setRate(r float64) {
	p.mu.Lock()
	p.rate = r
	p.mu.Unlock()
}

// time is the time of what's playing.
func (p *mediaPlayer) time() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.now
}

// buffered is how far the resource has come, in seconds.
func (p *mediaPlayer) buffered() float64 {
	n, done := p.buf.Progress()
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case math.IsNaN(p.dur):
		return 0
	case done:
		return p.dur
	case p.size > 0:
		return p.dur * float64(n) / float64(p.size)
	}
	return 0
}

// close stops the player and lets the resource go.
func (p *mediaPlayer) close() {
	p.pause()
	p.mu.Lock()
	p.closed = true
	p.chunks = nil
	p.cond.Broadcast()
	p.mu.Unlock()
	if p.src != nil {
		p.src.Interrupt()
	}
	p.cancel()
	p.buf.Close()
}

// resampler resamples stereo sound by linear interpolation, carrying its
// place from chunk to chunk.
type resampler struct {
	prev [2]float32
	have bool
	pos  float64 // where the next output frame is, from prev (0) on
}

func (r *resampler) run(in []float32, step float64) []float32 {
	n := len(in) / 2
	if n == 0 {
		return nil
	}
	if !r.have {
		r.prev, r.have = [2]float32{in[0], in[1]}, true
	}
	at := func(i int) (float32, float32) {
		if i == 0 {
			return r.prev[0], r.prev[1]
		}
		return in[2*(i-1)], in[2*(i-1)+1]
	}
	out := make([]float32, 0, int(float64(n)/step+2)*2)
	p := r.pos
	for p < float64(n) {
		i := int(p)
		f := float32(p - float64(i))
		l0, r0 := at(i)
		l1, r1 := at(i + 1)
		out = append(out, l0+(l1-l0)*f, r0+(r1-r0)*f)
		p += step
	}
	r.pos = p - float64(n)
	r.prev = [2]float32{in[2*n-2], in[2*n-1]}
	return out
}

// setTap has the player's sound go to t (a Web Audio graph's).
func (p *mediaPlayer) setTap(t *mediaTap) {
	p.mu.Lock()
	p.tap = t
	p.mu.Unlock()
}

// dropMedia closes e's players (its document's gone).
func (e *scriptEnv) dropMedia() {
	e.dropAudio()
	e.dropCodecs()
	e.dropCapture()
	e.dropRTC()
	for _, p := range e.media {
		p.close()
	}
	e.media = nil
	e.mediaUIs = nil
	e.z.mediaRects = nil
	e.z.playingChanged()
}

// mediaMayPlay says whether a page's media may start playing (silent:
// with nothing to hear), by the autoplay policy (SetAutoplay):
//   - AutoplayMuted (browsers' default): silently whenever; with sound
//     once the user has interacted with the page (HTML's sticky
//     activation);
//   - AutoplayAllowed: whenever;
//   - AutoplayBlocked: only as the user just did something (transient
//     activation: a click on its play button), silent or not.
func (z *Zero) mediaMayPlay(silent bool) bool {
	switch z.Autoplay() {
	case AutoplayAllowed:
		return true
	case AutoplayBlocked:
		return z.activated()
	}
	return silent || z.stickyActivated() || z.activated()
}

// AutoplayPolicy is when pages' media may start playing by themselves
// (ZeroOptions.AutoplayPolicy, Zero.SetAutoplay).
type AutoplayPolicy int32

const (
	// AutoplayMuted lets media play by itself silently (muted), and
	// with sound once the user has interacted with the page: browsers'
	// default.
	AutoplayMuted AutoplayPolicy = iota
	// AutoplayAllowed lets media play by itself, with sound.
	AutoplayAllowed
	// AutoplayBlocked lets media play only when the user starts it
	// (Firefox's "Block Audio and Video").
	AutoplayBlocked
)

// SetAutoplay sets the autoplay policy, for what starts playing from now
// on (and its frames').
func (z *Zero) SetAutoplay(p AutoplayPolicy) { z.top().autoplayPolicy.Store(int32(p)) }

// Autoplay is the autoplay policy.
func (z *Zero) Autoplay() AutoplayPolicy { return AutoplayPolicy(z.top().autoplayPolicy.Load()) }

// isMediaEl says whether n is an <audio> or <video>.
func isMediaEl(n *dom.Node) bool {
	return n.Type == dom.ElementNode && n.Namespace == "" && (n.Is(atom.Audio) || n.Is(atom.Video))
}

// mediaInserted are the media elements n's insertion may start loading:
// those in it, or the one a <source> was put in.
func mediaInserted(n *dom.Node) []*dom.Node {
	if n.Type == dom.TextNode || n.Type == dom.CommentNode {
		return nil
	}
	if n.Type == dom.ElementNode && n.Is(atom.Source) && n.Namespace == "" && n.Parent != nil && isMediaEl(n.Parent) {
		return []*dom.Node{n.Parent}
	}
	var out []*dom.Node
	n.Walk(func(x *dom.Node) bool {
		if isMediaEl(x) {
			out = append(out, x)
		}
		return true
	})
	return out
}

// hasSrc says whether media element n has a src attribute (in no
// namespace: what loads it).
func hasSrc(n *dom.Node) bool {
	for _, a := range n.Attrs {
		if a.Name == "src" && a.NS == "" {
			return true
		}
	}
	return false
}

// mediaIn are the media elements in n (n too).
func mediaIn(n *dom.Node) []*dom.Node {
	var out []*dom.Node
	if n.Type == dom.TextNode || n.Type == dom.CommentNode {
		return nil
	}
	n.Walk(func(x *dom.Node) bool {
		if isMediaEl(x) {
			out = append(out, x)
		}
		return true
	})
	return out
}

// decodeVideo keeps a few pictures decoded ahead of the time, and after
// a seek, decodes from the key frame before it to the picture at it. It
// decodes v till the video track changes (vidGen isn't gen); from, if
// it's not NaN, is where it starts (the time it took over at).
func (p *mediaPlayer) decodeVideo(v media.Video, gen0 int, from float64) {
	// frame is the next picture; a MediaSource's waits for what's not
	// been appended yet (errSuperseded if it's sought, or closed, while
	// it waits).
	frame := func() (videoFrame, error) {
		for {
			ver := 0
			if p.src != nil {
				ver = p.src.Version()
			}
			p.mu.Lock()
			gen := p.seekGen
			p.mu.Unlock()
			t, w, h, px, err := v.Next()
			if err == media.ErrStalled {
				p.src.Wait(ver)
				p.mu.Lock()
				gone := p.closed || gen != p.seekGen || gen0 != p.vidGen
				p.mu.Unlock()
				if gone {
					return videoFrame{}, errSuperseded
				}
				continue
			}
			// (numbered for the player: what paint last showed may be
			// another track's)
			return videoFrame{t: t, w: w, h: h, rgba: px, seq: int(p.frameSeq.Add(1))}, err
		}
	}
	for {
		p.mu.Lock()
		held := false
		for !p.closed && gen0 == p.vidGen && math.IsNaN(from) && p.vSeekDid == p.seekGen &&
			(p.vEOS || p.framesAhead() >= 3 || p.rests() && len(p.frames) > 0) {
			held = held || p.rests()
			p.behind = p.behind || held
			p.cond.Wait()
		}
		if n := len(p.frames); held && n > 0 && !p.vEOS && math.IsNaN(from) && p.now > p.frames[n-1].t {
			from = p.now // (seen again: on from where the sound is)
		} else {
			p.behind = false
		}
		if p.closed || gen0 != p.vidGen {
			p.mu.Unlock()
			return
		}
		if p.vSeekDid != p.seekGen || !math.IsNaN(from) {
			gen, to := p.seekGen, p.seekTo
			if p.vSeekDid == p.seekGen {
				to = from
			}
			from = math.NaN()
			p.mu.Unlock()
			var frames []videoFrame
			eos := v.Seek(to) != nil
			for !eos {
				f, err := frame()
				if err == errSuperseded {
					break
				}
				if err != nil {
					eos = true
					break
				}
				if f.t > to+1e-6 {
					frames = append(frames, f)
					break
				}
				frames = append(frames[:0], f) // (the last at or before the time)
			}
			p.mu.Lock()
			if gen == p.seekGen && gen0 == p.vidGen {
				p.vSeekDid, p.frames, p.vEOS, p.behind = gen, frames, eos, false
			}
			p.mu.Unlock()
			continue
		}
		gen := p.seekGen
		p.mu.Unlock()
		f, err := frame()
		p.mu.Lock()
		if gen == p.seekGen && gen0 == p.vidGen && err != errSuperseded {
			if err != nil {
				p.vEOS = true
			} else {
				p.frames = append(p.frames, f)
				p.passFrames()
			}
		}
		resized := err == nil && f.w > 0 && (f.w != p.vw || f.h != p.vh)
		if resized {
			p.vw, p.vh = f.w, f.h
		}
		p.mu.Unlock()
		if resized {
			p.notify("resize", float64(f.w*65536+f.h))
		}
	}
}

var errSuperseded = errors.New("superseded")

// frame is the picture showing: the last at or before the time (the
// first, before it begins), or nil.
func (p *mediaPlayer) frame() *videoFrame {
	if p.live != nil {
		return p.liveFrame()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.videoOff {
		return nil
	}
	if p.passFrames() {
		p.cond.Broadcast()
	}
	if len(p.frames) == 0 {
		return nil
	}
	f := p.frames[0]
	return &f
}

// firstFrame is frame for a script that draws the video: told there's
// something to show, it finds it, though the first picture's still being
// decoded (which takes a moment: it's waited for, once).
//
// One whose pictures were left alone, being far from what shows, has the
// one that's its time's decoded first.
func (p *mediaPlayer) firstFrame() *videoFrame {
	p.ask()
	for end := time.Now().Add(catchUp); p.isBehind() && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	for end := time.Now().Add(100 * time.Millisecond); ; time.Sleep(time.Millisecond) {
		if f := p.frame(); f != nil || p.live != nil {
			return f
		}
		p.mu.Lock()
		none := p.awaited || p.videoOff || p.vEOS || p.closed || p.img != nil
		p.awaited = p.awaited || time.Now().After(end)
		p.mu.Unlock()
		if none {
			return nil
		}
	}
}

// picture is the picture showing, as paint draws it (on the UI thread).
func (p *mediaPlayer) picture() *zp.ImageData {
	p.ask() // (it's painted, so it isn't far)
	f := p.frame()
	if f == nil {
		if p.live == nil && p.isVideoOff() {
			return nil
		}
		return p.img
	}
	if p.img == nil {
		p.img = &zp.ImageData{}
	}
	if f.seq != p.imgSeq {
		p.img.UpdateRGBA(f.w, f.h, f.rgba, nil)
		p.imgSeq = f.seq
	}
	return p.img
}

// videoSize is the pictures' size, if it's known.
func (p *mediaPlayer) videoSize() (w, h int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.vw, p.vh
}

// passFrames drops the pictures the time has passed (keeping the one
// showing); true if it dropped any. (p.mu held.)
func (p *mediaPlayer) passFrames() bool {
	n := 0
	for n+1 < len(p.frames) && p.frames[n+1].t <= p.now+0.001 {
		n++
	}
	p.frames = p.frames[n:]
	return n > 0
}

// framesAhead is how many pictures are decoded ahead of the time. (p.mu
// held.)
func (p *mediaPlayer) framesAhead() int {
	n := 0
	for _, f := range p.frames {
		if f.t > p.now+0.001 {
			n++
		}
	}
	return n
}

// mediaParsed starts the media elements the parser made loading, once
// the scripts it ran have run (as they would have before a browser's
// parser got to the elements after them).
func (e *scriptEnv) mediaParsed() {
	if e.d == nil {
		return
	}
	for _, m := range mediaInserted(e.d.dom.Root) {
		e.mediaNudge(m, "insert")
	}
	e.tracksParsed(e.d.dom.Root)
}

func (p *mediaPlayer) isVideoOff() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.videoOff
}

// trackList is the resource's tracks (none till it's open, or if it's a
// MediaSource's: its SourceBuffers say theirs).
func (p *mediaPlayer) trackList() []media.Track {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tracks
}

// choose plays the tracks the element chose: its sound track (audioOn
// false: none, silence) and video track (videoOn false: none, no
// pictures). Another track than the one playing is opened, and plays on
// from the time (once the resource is open: it's opened with the first
// of each kind).
func (p *mediaPlayer) choose(pk trackPick, audioOn, videoOn bool) {
	p.mu.Lock()
	if p.live != nil || p.closed {
		p.mu.Unlock()
		return
	}
	p.picked = true
	p.audioOff, p.videoOff = !audioOn, !videoOn
	if audioOn {
		p.pick.audioBuf, p.pick.audio = pk.audioBuf, pk.audio
	}
	if videoOn {
		p.pick.videoBuf, p.pick.video = pk.videoBuf, pk.video
	}
	interrupt := p.reconcile()
	p.mu.Unlock()
	if interrupt && p.src != nil {
		p.src.Interrupt()
	}
}

// reconcile has the player play the tracks picked, if it's open: true
// if a MediaSource's waits are to be interrupted. (p.mu held.)
func (p *mediaPlayer) reconcile() bool {
	if p.stream == nil {
		return false
	}
	if !p.picked {
		p.pick = p.cur
	}
	interrupt := false
	if !p.audioOff && (p.pick.audioBuf != p.cur.audioBuf || p.pick.audio != p.cur.audio) {
		p.pickGen++
		p.cond.Broadcast()
		interrupt = true
	}
	if !p.videoOff && p.video && (p.pick.videoBuf != p.cur.videoBuf || p.pick.video != p.cur.video) {
		pk := p.pick
		p.cur.videoBuf, p.cur.video = pk.videoBuf, pk.video
		p.vidGen++
		gen := p.vidGen
		p.frames, p.vEOS = nil, false
		p.cond.Broadcast()
		interrupt = true
		go func() {
			var v media.Video
			var err error
			if p.src != nil {
				_, v, err = media.OpenSourcePick(p.src, true, media.SourcePick{VideoBuf: pk.videoBuf, Video: pk.video})
			} else {
				v, err = media.OpenVideoTrack(p.buf, pk.video)
			}
			p.mu.Lock()
			if gen != p.vidGen || p.closed || err != nil || v == nil {
				p.mu.Unlock()
				return
			}
			p.vid = v
			now := p.now
			p.mu.Unlock()
			p.decodeVideo(v, gen, now)
		}()
	}
	return interrupt
}

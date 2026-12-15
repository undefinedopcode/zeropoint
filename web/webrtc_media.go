package web

import (
	"crypto/rand"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media/samplebuilder"

	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

// WebRTC's media: transceivers, what their senders send (a capture
// track's pictures, encoded VP8 or VP9; its sound, Opus) and what their
// receivers get (decoded, as a track's pictures and sound: VP8, VP9,
// H.264, AV1; Opus, G.711).
//
// Pion's transceivers send and receive both (each has a sender, with an
// rtcSendTrack); the page's directions are put in the descriptions made
// (direct), and the senders send only while the page's say they may.

// rtcMediaEngine is the codecs offered: those decoded here.
func rtcMediaEngine() (*webrtc.MediaEngine, *interceptor.Registry) {
	m := &webrtc.MediaEngine{}
	for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo} {
		for _, c := range rtcCodecs(k) {
			_ = m.RegisterCodec(c, k)
		}
	}
	for _, uri := range []string{"urn:ietf:params:rtp-hdrext:sdes:mid", "urn:ietf:params:rtp-hdrext:sdes:rtp-stream-id", "urn:ietf:params:rtp-hdrext:sdes:repaired-rtp-stream-id"} {
		for _, k := range []webrtc.RTPCodecType{webrtc.RTPCodecTypeAudio, webrtc.RTPCodecTypeVideo} {
			if uri == "urn:ietf:params:rtp-hdrext:sdes:repaired-rtp-stream-id" && k == webrtc.RTPCodecTypeAudio {
				continue
			}
			_ = m.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: uri}, k)
		}
	}
	ir := &interceptor.Registry{}
	_ = webrtc.RegisterDefaultInterceptors(m, ir)
	return m, ir
}

// rtcTr is a transceiver: pion's, and the page's direction for it, its
// sender's track, and its receiver's (a capture track the remote's
// media is given to).
type rtcTr struct {
	id      int
	peer    *rtcPeer
	tr      *webrtc.RTPTransceiver
	kind    string // "audio", "video"
	dir     string // the page's direction
	stopped bool
	send    *rtcSendTrack
	recv    *captureTrack
	inVideo *pushCapture
	inAudio *rtcAudioIn
	reading atomic.Bool
}

// rtcTrOf is the record of one of pion's transceivers (made, with its
// receiver's track and a sender, the first time it's seen: one the
// remote's description made).
func (e *scriptEnv) rtcTrOf(p *rtcPeer, tr *webrtc.RTPTransceiver, dir string) *rtcTr {
	for _, t := range p.trs {
		if t.tr == tr {
			return t
		}
	}
	kind := "audio"
	if tr.Kind() == webrtc.RTPCodecTypeVideo {
		kind = "video"
	}
	t := &rtcTr{id: e.rtcNext(), peer: p, tr: tr, kind: kind, dir: dir}
	if s := tr.Sender(); s != nil {
		if st, ok := s.Track().(*rtcSendTrack); ok {
			t.send = st
		}
	}
	if t.send == nil {
		t.send = newSendTrack(tr.Kind())
		if s, err := p.api.NewRTPSender(t.send, p.pc.SCTP().Transport()); err == nil {
			if tr.SetSender(s, t.send) == nil {
				go t.send.feedback(s)
			}
		}
	}
	src := &captureSource{enders: map[*captureTrack]bool{}, refs: 1}
	if kind == "video" {
		t.inVideo = &pushCapture{ch: make(chan []any, 1), done: make(chan struct{})}
		src.video, src.vc = true, t.inVideo
		go src.runVideo()
	} else {
		t.inAudio = newAudioIn()
		src.ac, src.rate, src.ch = t.inAudio, 48000, 2
		src.ring = make([]float32, 2*src.rate*src.ch)
		go src.runAudio()
	}
	t.recv = e.newTrack(src, 0, 0)
	p.trs = append(p.trs, t)
	return t
}

// end stops its receiver's track's media (the connection's closed).
func (t *rtcTr) end() {
	if t.inVideo != nil {
		t.inVideo.Close()
	}
	if t.inAudio != nil {
		t.inAudio.Close()
	}
	t.send.src.Store(nil)
	t.send.sending.Store(false)
}

func dirOf(send, recv bool) string {
	switch {
	case send && recv:
		return "sendrecv"
	case send:
		return "sendonly"
	case recv:
		return "recvonly"
	}
	return "inactive"
}

func dirSends(d string) bool { return d == "sendrecv" || d == "sendonly" }
func dirRecvs(d string) bool { return d == "sendrecv" || d == "recvonly" }

// direct puts the page's directions in a description pion made (an
// offer's are the page's; an answer's what pion would answer, and the
// page's, both allow), and its senders' streams (a=msid: pion says only
// the first). Pion keeps its own: it's given that back (p.made), and
// the page's shown its own (p.patches, by the description without its
// candidates, which pion adds as they're gathered).
func (p *rtcPeer) direct(sdp string, answer bool) string {
	patches := map[string]secPatch{}
	eachSection(sdp, func(mid, kind string, lines []string) []string {
		for _, t := range p.trs {
			if mid == "" || t.tr.Mid() != mid || t.kind != kind {
				continue
			}
			if t.stopped {
				// (rejected: port 0)
				patches[mid] = secPatch{dir: "inactive", port0: true}
				continue
			}
			dir := ""
			for _, l := range lines {
				switch l {
				case "a=sendrecv", "a=sendonly", "a=recvonly", "a=inactive":
					dir = l[2:]
				}
			}
			d := t.dir
			if answer {
				d = dirOf(dirSends(dir) && dirSends(t.dir), dirRecvs(dir) && dirRecvs(t.dir))
			}
			t.send.mu.Lock()
			var msid []string
			for _, sid := range append(t.send.streams, "-")[:max(1, len(t.send.streams))] {
				msid = append(msid, "a=msid:"+sid+" "+t.send.trackID)
			}
			t.send.mu.Unlock()
			patches[mid] = secPatch{dir: d, msid: msid}
		}
		return lines
	})
	out := withPatches(sdp, patches)
	if p.made == nil {
		p.made, p.patches = map[string]string{}, map[string]map[string]secPatch{}
	}
	p.made[out] = sdp
	p.patches[noCandidates(sdp)] = patches
	return out
}

// secPatch is what a media section's given: its direction, its msid
// lines.
type secPatch struct {
	dir   string
	msid  []string
	port0 bool
}

// shown is a local description as the page's shown it.
func (p *rtcPeer) shown(d *webrtc.SessionDescription) any {
	if d == nil {
		return nil
	}
	if ps, ok := p.patches[noCandidates(d.SDP)]; ok {
		return []any{d.Type.String(), withPatches(d.SDP, ps)}
	}
	return descPair(d)
}

func noCandidates(sdp string) string {
	var b strings.Builder
	for _, l := range strings.Split(sdp, "\r\n") {
		if !strings.HasPrefix(l, "a=candidate:") && l != "a=end-of-candidates" {
			b.WriteString(l)
			b.WriteString("\r\n")
		}
	}
	return b.String()
}

// eachSection gives f each media section's mid, kind ("audio", "video",
// "application") and lines, and takes the lines it gives back.
func eachSection(sdp string, f func(mid, kind string, lines []string) []string) string {
	secs := strings.Split(sdp, "\r\nm=")
	for i := 1; i < len(secs); i++ {
		lines := strings.Split(secs[i], "\r\n")
		mid := ""
		for _, l := range lines {
			if m, ok := strings.CutPrefix(l, "a=mid:"); ok {
				mid = m
			}
		}
		kind, _, _ := strings.Cut(lines[0], " ")
		secs[i] = strings.Join(f(mid, kind, lines), "\r\n")
	}
	return strings.Join(secs, "\r\nm=")
}

func withPatches(sdp string, ps map[string]secPatch) string {
	return eachSection(sdp, func(mid, kind string, lines []string) []string {
		pt, ok := ps[mid]
		if kind == "application" {
			ok = false
		}
		if !ok {
			return lines
		}
		out := make([]string, 0, len(lines)+len(pt.msid))
		for i, l := range lines {
			switch {
			case i == 0 && pt.port0:
				if f := strings.Fields(l); len(f) > 2 {
					f[1] = "0"
					out = append(out, strings.Join(f, " "))
				} else {
					out = append(out, l)
				}
			case l == "a=sendrecv" || l == "a=sendonly" || l == "a=recvonly" || l == "a=inactive":
				out = append(out, "a="+pt.dir)
				if dirSends(pt.dir) {
					out = append(out, pt.msid...)
				}
			case strings.HasPrefix(l, "a=msid:"):
				// (put with the direction)
			default:
				out = append(out, l)
			}
		}
		return out
	})
}

// trOp is a transceiver's operations.
func (e *scriptEnv) rtcTrOp(op string, p *rtcPeer, a audioArgs) any {
	switch op {
	case "trAdd":
		// trAdd(pc, kind, direction): [transceiver, its receiver's track]
		kind := webrtc.RTPCodecTypeAudio
		if a.str(1) == "video" {
			kind = webrtc.RTPCodecTypeVideo
		}
		st := newSendTrack(kind)
		tr, err := p.pc.AddTransceiverFromTrack(st, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendrecv})
		if err != nil {
			return rtcErr("InvalidStateError", err)
		}
		go st.feedback(tr.Sender())
		t := e.rtcTrOf(p, tr, a.str(2))
		return []any{float64(t.id), float64(t.recv.id)}
	case "trSet":
		// trSet(pc, transceiver, direction, sending, track (0: none),
		// track id, stream ids (space separated))
		t := p.tr(a.int(1))
		if t == nil {
			return nil
		}
		t.dir = a.str(2)
		t.send.sending.Store(a.bool(3) && !t.stopped)
		var src *captureTrack
		if id := a.int(4); id > 0 {
			src = e.track(id)
		}
		t.send.src.Store(src)
		if src != nil {
			t.send.key.Store(true)
		}
		t.send.mu.Lock()
		if id := a.str(5); id != "" {
			t.send.trackID = id
		}
		t.send.streams = strings.Fields(a.str(6))
		t.send.streamID = strings.Fields(a.str(6) + " -")[0]
		t.send.mu.Unlock()
	case "trStop":
		if t := p.tr(a.int(1)); t != nil && !t.stopped {
			t.stopped = true
			t.send.sending.Store(false)
			_ = t.tr.Stop()
		}
	case "trCodecs":
		// trCodecs(pc, transceiver, [mimeType, clockRate, channels, fmtp]...)
		t := p.tr(a.int(1))
		if t == nil {
			return nil
		}
		var cs []webrtc.RTPCodecParameters
		for i := 2; i < len(a); i++ {
			c, _ := a[i].([]any)
			if len(c) < 4 {
				continue
			}
			x := audioArgs(c)
			cs = append(cs, webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{
				MimeType: x.str(0), ClockRate: uint32(x.int(1)), Channels: uint16(x.int(2)), SDPFmtpLine: x.str(3)}})
		}
		// (pion wants their payload types: those registered)
		if err := t.tr.SetCodecPreferences(rtcRegistered(t.tr.Kind(), cs)); err != nil {
			return &audioErr{"InvalidModificationError", "Failed to execute 'setCodecPreferences' on 'RTCRtpTransceiver': Invalid codec preferences."}
		}
	}
	return nil
}

func (p *rtcPeer) tr(id int) *rtcTr {
	for _, t := range p.trs {
		if t.id == id {
			return t
		}
	}
	return nil
}

// rtcCodecs are the codecs of a kind, as registered.
func rtcCodecs(kind webrtc.RTPCodecType) []webrtc.RTPCodecParameters {
	var out []webrtc.RTPCodecParameters
	audio := []webrtc.RTPCodecParameters{
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"}, PayloadType: 111},
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMU, ClockRate: 8000}, PayloadType: 0},
		{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypePCMA, ClockRate: 8000}, PayloadType: 8},
	}
	if kind == webrtc.RTPCodecTypeAudio {
		return audio
	}
	fb := []webrtc.RTCPFeedback{{Type: "goog-remb"}, {Type: "transport-cc"}, {Type: "ccm", Parameter: "fir"}, {Type: "nack"}, {Type: "nack", Parameter: "pli"}}
	for _, v := range rtcVideoCodecs {
		out = append(out, webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: v.mime, ClockRate: 90000, SDPFmtpLine: v.fmtp, RTCPFeedback: fb}, PayloadType: v.pt},
			webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeRTX, ClockRate: 90000, SDPFmtpLine: "apt=" + itoa(int(v.pt))}, PayloadType: v.rtx})
	}
	return out
}

var rtcVideoCodecs = []struct {
	mime, fmtp string
	pt, rtx    webrtc.PayloadType
}{
	{webrtc.MimeTypeVP8, "", 96, 97},
	{webrtc.MimeTypeVP9, "profile-id=0", 98, 99},
	{webrtc.MimeTypeH264, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42001f", 102, 103},
	{webrtc.MimeTypeH264, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f", 106, 107},
	{webrtc.MimeTypeH264, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=4d001f", 127, 125},
	{webrtc.MimeTypeH264, "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=64001f", 112, 113},
	{webrtc.MimeTypeAV1, "", 45, 46},
}

// rtcRegistered is codecs (as a page names them) as registered (with
// their payload types); one not registered is kept, for pion to refuse.
func rtcRegistered(kind webrtc.RTPCodecType, cs []webrtc.RTPCodecParameters) []webrtc.RTPCodecParameters {
	reg := rtcCodecs(kind)
	out := make([]webrtc.RTPCodecParameters, 0, len(cs))
	for _, c := range cs {
		found := false
		for _, r := range reg {
			if strings.EqualFold(r.MimeType, c.MimeType) && r.ClockRate == c.ClockRate && r.SDPFmtpLine == c.SDPFmtpLine {
				out = append(out, r)
				found = true
				break
			}
		}
		if !found {
			out = append(out, c)
		}
	}
	return out
}

// --------------------------------------------------------------- sending --

// rtcSendTrack is what a sender sends: its track's pictures or sound
// (src), encoded, while the page's direction says to.
type rtcSendTrack struct {
	kind              webrtc.RTPCodecType
	mu                sync.Mutex
	trackID, streamID string
	streams           []string // (all the sender's: the first's streamID)
	src               atomic.Pointer[captureTrack]
	sending           atomic.Bool
	key               atomic.Bool // a key frame's wanted
	binds             map[string]chan struct{}
}

func newSendTrack(kind webrtc.RTPCodecType) *rtcSendTrack {
	return &rtcSendTrack{kind: kind, trackID: rtcRandomID(), streamID: "-", binds: map[string]chan struct{}{}}
}

func rtcRandomID() string { return rand.Text() }

func (t *rtcSendTrack) ID() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.trackID
}

func (t *rtcSendTrack) StreamID() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.streamID
}

func (t *rtcSendTrack) RID() string               { return "" }
func (t *rtcSendTrack) Kind() webrtc.RTPCodecType { return t.kind }

// Bind picks the first of the codecs agreed on that's encoded here, and
// sends with it till it's unbound.
func (t *rtcSendTrack) Bind(ctx webrtc.TrackLocalContext) (webrtc.RTPCodecParameters, error) {
	for _, c := range ctx.CodecParameters() {
		mime := strings.ToLower(c.MimeType)
		ok := false
		switch t.kind {
		case webrtc.RTPCodecTypeVideo:
			ok = mime == strings.ToLower(webrtc.MimeTypeVP8) || mime == strings.ToLower(webrtc.MimeTypeVP9)
		case webrtc.RTPCodecTypeAudio:
			ok = mime == strings.ToLower(webrtc.MimeTypeOpus)
		}
		if !ok {
			continue
		}
		stop := make(chan struct{})
		t.mu.Lock()
		if old := t.binds[ctx.ID()]; old != nil {
			close(old)
		}
		t.binds[ctx.ID()] = stop
		t.mu.Unlock()
		if t.kind == webrtc.RTPCodecTypeVideo {
			go t.sendVideo(ctx, c, stop)
		} else {
			go t.sendAudio(ctx, c, stop)
		}
		return c, nil
	}
	return webrtc.RTPCodecParameters{}, webrtc.ErrUnsupportedCodec
}

func (t *rtcSendTrack) Unbind(ctx webrtc.TrackLocalContext) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.binds[ctx.ID()]; c != nil {
		close(c)
		delete(t.binds, ctx.ID())
	}
	return nil
}

// feedback reads what the remote says of what's sent (its asking for a
// key frame), as pion needs it read.
func (t *rtcSendTrack) feedback(s *webrtc.RTPSender) {
	if s == nil {
		return
	}
	for {
		pkts, _, err := s.ReadRTCP()
		if err != nil {
			return
		}
		for _, p := range pkts {
			switch p.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
				t.key.Store(true)
			}
		}
	}
}

// source is the track to send from: nil while there's nothing to send.
func (t *rtcSendTrack) source() *captureTrack {
	if !t.sending.Load() {
		return nil
	}
	s := t.src.Load()
	if s == nil || !s.live() {
		return nil
	}
	return s
}

func (t *rtcSendTrack) sendVideo(ctx webrtc.TrackLocalContext, c webrtc.RTPCodecParameters, stop chan struct{}) {
	codec, pay := "vp8", rtp.Payloader(&codecs.VP8Payloader{EnablePictureID: true})
	if strings.EqualFold(c.MimeType, webrtc.MimeTypeVP9) {
		codec, pay = "vp09.00.10.08", &codecs.VP9Payloader{}
	}
	pk := rtp.NewPacketizer(1200, uint8(c.PayloadType), uint32(ctx.SSRC()), pay, rtp.NewRandomSequencer(), 90000)
	w := ctx.WriteStream()
	tick := time.NewTicker(time.Second / 30)
	defer tick.Stop()
	var enc media.ChunkVideoEncoder
	defer func() {
		if enc != nil {
			enc.Close()
		}
	}()
	ew, eh, lastSeq := 0, 0, -1
	var lastSent, lastKey, prev time.Time
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		src := t.source()
		if src == nil {
			continue
		}
		pw, ph, px, seq, ok := src.picture()
		if !ok || pw < 2 || ph < 2 {
			continue
		}
		now := time.Now()
		if seq == lastSeq && now.Sub(lastSent) < time.Second && !t.key.Load() {
			continue
		}
		// (even sides, at most 1920×1080)
		ow, oh := pw&^1, ph&^1
		if ow > 1920 || oh > 1080 {
			f := min(1920/float64(ow), 1080/float64(oh))
			ow, oh = int(float64(ow)*f)&^1, int(float64(oh)*f)&^1
		}
		if enc == nil || ow != ew || oh != eh {
			if enc != nil {
				enc.Close()
				enc = nil
			}
			e, err := media.NewChunkVideoEncoder(media.VideoEncoderConfig{Codec: codec, Width: ow, Height: oh, Framerate: 30, Realtime: true, Layers: 1})
			if err != nil {
				continue
			}
			enc, ew, eh = e, ow, oh
			t.key.Store(true)
		}
		key := t.key.Swap(false) || now.Sub(lastKey) > 5*time.Second
		out, err := enc.Encode(rgbaToI420(px, pw, ph, ow, oh), key)
		if err != nil || len(out.Data) == 0 {
			continue
		}
		if out.Key {
			lastKey = now
		}
		samples := uint32(90000 / 30)
		if !prev.IsZero() {
			samples = uint32(now.Sub(prev).Seconds() * 90000)
		}
		prev = now
		for _, p := range pk.Packetize(out.Data, samples) {
			if _, err := w.WriteRTP(&p.Header, p.Payload); err != nil && err == io.ErrClosedPipe {
				return
			}
		}
		lastSeq, lastSent = seq, now
	}
}

func (t *rtcSendTrack) sendAudio(ctx webrtc.TrackLocalContext, c webrtc.RTPCodecParameters, stop chan struct{}) {
	enc, err := media.NewOpusChunkEncoder(media.OpusEncoderConfig{Rate: 48000, Channels: 2})
	if err != nil {
		return
	}
	pk := rtp.NewPacketizer(1200, uint8(c.PayloadType), uint32(ctx.SSRC()), &codecs.OpusPayloader{}, rtp.NewRandomSequencer(), 48000)
	w := ctx.WriteStream()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	pos := -1.0
	buf := make([]float32, 960*2)
	l, r := make([]float32, 960), make([]float32, 960)
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		src := t.source()
		if src == nil || src.source().video {
			pk.SkipSamples(960)
			pos = -1
			continue
		}
		clear(buf)
		src.source().read(&pos, buf, 48000)
		on := src.enabled.Load()
		for i := range 960 {
			if on {
				l[i], r[i] = buf[2*i], buf[2*i+1]
			} else {
				l[i], r[i] = 0, 0
			}
		}
		pkts, err := enc.Encode([][]float32{l, r})
		if err != nil {
			continue
		}
		for _, p := range pkts {
			for _, rp := range pk.Packetize(p.Data, uint32(p.Duration*48/1000)) {
				if _, err := w.WriteRTP(&rp.Header, rp.Payload); err == io.ErrClosedPipe {
					return
				}
			}
		}
	}
}

// rgbaToI420 is a w×h RGBA picture, scaled (nearest) to ow×oh, as I420
// (BT.601, limited range).
func rgbaToI420(px []byte, w, h, ow, oh int) *media.Picture {
	cw, ch := (ow+1)/2, (oh+1)/2
	p := &media.Picture{W: ow, H: oh, Y: make([]byte, ow*oh), U: make([]byte, cw*ch), V: make([]byte, cw*ch), YStride: ow, CStride: cw}
	at := func(x, y int) (int32, int32, int32) {
		i := ((y*h/oh)*w + x*w/ow) * 4
		return int32(px[i]), int32(px[i+1]), int32(px[i+2])
	}
	for y := range oh {
		for x := range ow {
			r, g, b := at(x, y)
			p.Y[y*ow+x] = byte((66*r+129*g+25*b+128)>>8 + 16)
		}
	}
	for y := range ch {
		for x := range cw {
			r, g, b := at(min(2*x, ow-1), min(2*y, oh-1))
			p.U[y*cw+x] = byte((-38*r-74*g+112*b+128)>>8 + 128)
			p.V[y*cw+x] = byte((112*r-94*g-18*b+128)>>8 + 128)
		}
	}
	return p
}

// i420ToRGBA is a decoded picture as RGBA (BT.601, limited range).
func i420ToRGBA(p media.Picture) []byte {
	out := make([]byte, p.W*p.H*4)
	for y := range p.H {
		yr := p.Y[y*p.YStride:]
		ur, vr := p.U[(y/2)*p.CStride:], p.V[(y/2)*p.CStride:]
		o := out[y*p.W*4:]
		for x := range p.W {
			c := (int32(yr[x]) - 16) * 298
			d, e := int32(ur[x/2])-128, int32(vr[x/2])-128
			o[x*4] = clampByte((c + 409*e + 128) >> 8)
			o[x*4+1] = clampByte((c - 100*d - 208*e + 128) >> 8)
			o[x*4+2] = clampByte((c + 516*d + 128) >> 8)
			o[x*4+3] = 255
		}
	}
	return out
}

func clampByte(v int32) byte {
	return byte(min(max(v, 0), 255))
}

// ------------------------------------------------------------- receiving --

// rtcAudioIn is a receiver's sound, decoded (stereo, 48 kHz), till its
// track's source reads it (a second of it at most).
type rtcAudioIn struct {
	mu     sync.Mutex
	cond   *sync.Cond
	buf    []float32
	closed bool
}

func newAudioIn() *rtcAudioIn {
	a := &rtcAudioIn{}
	a.cond = sync.NewCond(&a.mu)
	return a
}

func (a *rtcAudioIn) write(p []float32) {
	a.mu.Lock()
	a.buf = append(a.buf, p...)
	if over := len(a.buf) - 2*48000; over > 0 {
		a.buf = append(a.buf[:0], a.buf[over&^1:]...)
	}
	a.cond.Broadcast()
	a.mu.Unlock()
}

func (a *rtcAudioIn) Read(p []float32) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.buf) == 0 && !a.closed {
		a.cond.Wait()
	}
	if len(a.buf) == 0 {
		return 0, io.EOF
	}
	n := copy(p, a.buf) &^ 1
	a.buf = append(a.buf[:0], a.buf[n:]...)
	return n, nil
}

func (a *rtcAudioIn) Close() error {
	a.mu.Lock()
	a.closed = true
	a.cond.Broadcast()
	a.mu.Unlock()
	return nil
}

// rawDepacketizer is G.711's: a packet's payload is its samples.
type rawDepacketizer struct{}

func (rawDepacketizer) Unmarshal(b []byte) ([]byte, error) { return b, nil }
func (rawDepacketizer) IsPartitionHead([]byte) bool        { return true }
func (rawDepacketizer) IsPartitionTail(bool, []byte) bool  { return true }

// rtcReceive decodes what a remote track sends, for its transceiver's
// receiver's track; the script's told when it starts (unmute) and stops
// (mute).
func (e *scriptEnv) rtcReceive(t *rtcTr, track *webrtc.TrackRemote) {
	if t.reading.Swap(true) {
		return
	}
	defer t.reading.Store(false)
	mime := strings.ToLower(track.Codec().MimeType)
	var dp rtp.Depacketizer
	var vcodec, acodec string
	rate := uint32(90000)
	switch mime {
	case "video/vp8":
		dp, vcodec = &codecs.VP8Packet{}, "vp8"
	case "video/vp9":
		dp, vcodec = &codecs.VP9Packet{}, "vp09.00.10.08"
	case "video/h264":
		dp, vcodec = &codecs.H264Packet{}, "avc1.640028"
	case "video/av1":
		dp, vcodec = &codecs.AV1Depacketizer{}, "av01.0.08M.08"
	case "audio/opus":
		dp, acodec, rate = &codecs.OpusPacket{}, "opus", 48000
	case "audio/pcmu":
		dp, acodec, rate = rawDepacketizer{}, "ulaw", 8000
	case "audio/pcma":
		dp, acodec, rate = rawDepacketizer{}, "alaw", 8000
	default:
		return
	}
	p := t.peer
	pli := func() {
		_ = p.pc.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}})
	}
	maxLate := uint16(10)
	if vcodec != "" {
		maxLate = 128
		pli()
	}
	sb := samplebuilder.New(maxLate, dp, rate)
	var vdec media.ChunkVideoDecoder
	var adec media.ChunkAudioDecoder
	var err error
	if vcodec != "" {
		vdec, err = media.NewChunkVideoDecoder(vcodec, nil)
	} else {
		ch := 1
		if acodec == "opus" {
			ch = 2
		}
		adec, err = media.NewChunkAudioDecoder(acodec, int(rate), ch, nil)
	}
	if err != nil {
		return
	}
	unmuted := false
	unmute := func() {
		if !unmuted {
			unmuted = true
			e.rtcNotify("trmute", p.id, []any{float64(t.id), false})
		}
	}
	defer func() {
		if unmuted {
			e.rtcNotify("trmute", p.id, []any{float64(t.id), true})
		}
	}()
	keyed := vcodec != "vp8"
	var lastPLI time.Time
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		sb.Push(pkt)
		for s := sb.Pop(); s != nil; s = sb.Pop() {
			if len(s.Data) == 0 {
				continue
			}
			if vdec != nil {
				key := vcodec == "vp8" && s.Data[0]&1 == 0
				if key {
					keyed = true
				}
				if !keyed || s.PrevDroppedPackets > 0 && vcodec == "vp8" && !key {
					keyed = false
					if time.Since(lastPLI) > 500*time.Millisecond {
						lastPLI = time.Now()
						pli()
					}
					continue
				}
				if err := vdec.Decode(s.Data, key, nil); err != nil {
					if vcodec == "vp8" {
						keyed = false
					}
					if time.Since(lastPLI) > 500*time.Millisecond {
						lastPLI = time.Now()
						pli()
					}
					continue
				}
				for _, pic := range vdec.Pictures() {
					if pic.W > 0 && pic.H > 0 {
						t.inVideo.push(pic.W, pic.H, i420ToRGBA(pic))
						unmute()
					}
				}
				continue
			}
			chans, err := adec.Decode(s.Data)
			if err != nil || len(chans) == 0 || len(chans[0]) == 0 {
				continue
			}
			t.inAudio.write(toStereo48k(chans, adec.Rate()))
			unmute()
		}
	}
}

// toStereo48k is planar sound at rate as interleaved stereo at 48 kHz.
func toStereo48k(chans [][]float32, rate int) []float32 {
	l, r := chans[0], chans[0]
	if len(chans) > 1 {
		r = chans[1]
	}
	n := len(l)
	if rate <= 0 {
		rate = 48000
	}
	m := n * 48000 / rate
	out := make([]float32, 2*m)
	for i := range m {
		f := float64(i) * float64(rate) / 48000
		j := int(f)
		k := float32(f - float64(j))
		j1 := min(j+1, n-1)
		out[2*i] = l[j]*(1-k) + l[j1]*k
		out[2*i+1] = r[j]*(1-k) + r[j1]*k
	}
	return out
}

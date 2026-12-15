package web

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/json"
	"math/big"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/webrtc/v4"
)

// WebRTC (https://w3c.github.io/webrtc-pc/): peer connections and data
// channels, by pion (github.com/pion/webrtc: ICE, DTLS, SCTP, SRTP in
// Go). The script side (zscript_webrtc.js) keeps the states pages see,
// and the order things happen in; this side does them, through
// rtc(op, ...args), and tells it what happened (rtcNotify).
//
// A page's addresses aren't shown to its peers: its host candidates are
// mDNS names (as browsers' are), unless ZeroOptions.RTCLoopbackOnly
// says it's a test.

//go:embed zscript_webrtc.js
var scriptWebRTC string

// rtcState is a document's peer connections, channels and certificates.
type rtcState struct {
	seq   int
	pcs   map[int]*rtcPeer
	dcs   map[int]*rtcChannel
	certs map[int]*webrtc.Certificate
}

type rtcPeer struct {
	id     int
	pc     *webrtc.PeerConnection
	closed bool
	// fixed: remote descriptions as pion was given them → as the page
	// gave them (see noMedia)
	fixed map[string]string
}

// noMedia is a description without media sections (and so without ICE
// details, which pion insists on) given ICE details that go nowhere, at
// session level: there's nothing to connect.
func noMedia(sdp string) (string, bool) {
	if strings.Contains(sdp, "\nm=") || strings.Contains(sdp, "a=ice-ufrag") {
		return sdp, false
	}
	i := strings.Index(sdp, "\nt=")
	if i < 0 {
		return sdp, false
	}
	j := strings.Index(sdp[i+1:], "\n")
	if j < 0 {
		return sdp, false
	}
	at := i + 1 + j + 1
	add := "a=ice-ufrag:none\r\na=ice-pwd:nonenonenonenonenonenone\r\na=fingerprint:sha-256 " +
		strings.TrimSuffix(strings.Repeat("00:", 32), ":") + "\r\n"
	return sdp[:at] + add + sdp[at:], true
}

type rtcChannel struct {
	id   int // (0 till the script's told of it)
	peer *rtcPeer
	dc   *webrtc.DataChannel
	// queued: bytes given it to send; told: of those, how many the script
	// was told went (bufferedAmount's decrease)
	queued, told atomic.Uint64
	done         chan struct{}
	doneOnce     sync.Once
	closing      atomic.Bool // close() was called here
}

// inFlight is how much of what a channel's sent may be on its way still
// (unacknowledged) and count as sent: pion counts bytes till they're
// acknowledged, where bufferedAmount is what's not yet sent.
const inFlight = 128 << 10

// report tells the script of what the channel's sent since it was last
// told (in a task: soon, before an answer can come back).
func (c *rtcChannel) report(e *scriptEnv) {
	q := c.queued.Load()
	buf := c.dc.BufferedAmount()
	sent := q
	if buf > inFlight {
		sent = q - min(q, buf-inFlight)
	}
	told := c.told.Load()
	if sent <= told {
		return
	}
	c.told.Store(sent)
	n := float64(sent - told)
	e.post(func() {
		if c.id != 0 && !c.peer.closed {
			e.rtcCall("dcdrained", c.id, n)
		}
	})
}

func (c *rtcChannel) stop() { c.doneOnce.Do(func() { close(c.done) }) }

func (e *scriptEnv) rtcNext() int {
	e.rtc.seq++
	return e.rtc.seq
}

// rtcAPI is pion as a page uses it.
func (e *scriptEnv) rtcAPI() *webrtc.API {
	var se webrtc.SettingEngine
	lf := logging.NewDefaultLoggerFactory()
	lf.DefaultLogLevel = logging.LogLevelDisabled
	se.LoggerFactory = lf
	if e.z.rtcLoopback {
		se.SetInterfaceFilter(func(name string) bool { return name == "lo" || strings.HasPrefix(name, "lo0") })
		se.SetIncludeLoopbackCandidate(true)
		se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
		se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	} else {
		se.SetICEMulticastDNSMode(ice.MulticastDNSModeQueryAndGather)
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se))
}

// rtcErr is a pion error as the DOMException a page gets.
func rtcErr(name string, err error) *audioErr {
	return &audioErr{name, strings.TrimPrefix(err.Error(), "webrtc: ")}
}

func descPair(d *webrtc.SessionDescription) any {
	if d == nil {
		return nil
	}
	return []any{d.Type.String(), d.SDP}
}

func (e *scriptEnv) rtcPeerOf(a audioArgs) *rtcPeer {
	p := e.rtc.pcs[a.int(0)]
	if p == nil || p.closed {
		return nil
	}
	return p
}

// rtcConfig is a page's RTCConfiguration (JSON, its own fields' names,
// which are pion's), and its certificates.
func (e *scriptEnv) rtcConfig(js string, certs []int) (webrtc.Configuration, *audioErr) {
	var c webrtc.Configuration
	if js != "" {
		if err := json.Unmarshal([]byte(js), &c); err != nil {
			return c, &audioErr{"SyntaxError", err.Error()}
		}
	}
	for _, id := range certs {
		if cert := e.rtc.certs[id]; cert != nil {
			c.Certificates = append(c.Certificates, *cert)
		}
	}
	return c, nil
}

func (e *scriptEnv) rtcOp(op string, a audioArgs) any {
	if e.rtc.pcs == nil {
		e.rtc.pcs, e.rtc.dcs, e.rtc.certs = map[int]*rtcPeer{}, map[int]*rtcChannel{}, map[int]*webrtc.Certificate{}
	}
	switch op {
	case "pc":
		// pc(config, certificate ids...): a new peer connection
		var certs []int
		for i := 1; i < len(a); i++ {
			certs = append(certs, a.int(i))
		}
		cfg, cerr := e.rtcConfig(a.str(0), certs)
		if cerr != nil {
			return cerr
		}
		pc, err := e.rtcAPI().NewPeerConnection(cfg)
		if err != nil {
			return rtcErr("InvalidAccessError", err)
		}
		p := &rtcPeer{id: e.rtcNext(), pc: pc}
		e.rtc.pcs[p.id] = p
		e.rtcWatch(p)
		return float64(p.id)
	case "setConfig":
		p := e.rtcPeerOf(a)
		if p == nil {
			return nil
		}
		cfg, cerr := e.rtcConfig(a.str(1), nil)
		if cerr != nil {
			return cerr
		}
		cfg.Certificates = p.pc.GetConfiguration().Certificates
		if err := p.pc.SetConfiguration(cfg); err != nil {
			return rtcErr("InvalidModificationError", err)
		}
	case "offer", "answer":
		// offer(pc, iceRestart), answer(pc): [type, sdp]
		p := e.rtcPeerOf(a)
		if p == nil {
			return &audioErr{"InvalidStateError", "The RTCPeerConnection's signalingState is 'closed'."}
		}
		var d webrtc.SessionDescription
		var err error
		if op == "offer" {
			// (a page's candidates trickle: it's told of them as they come)
			d, err = p.pc.CreateOffer(&webrtc.OfferOptions{ICERestart: a.bool(1), OfferAnswerOptions: webrtc.OfferAnswerOptions{ICETricklingSupported: true}})
		} else {
			d, err = p.pc.CreateAnswer(&webrtc.AnswerOptions{OfferAnswerOptions: webrtc.OfferAnswerOptions{ICETricklingSupported: true}})
		}
		if err != nil {
			return rtcErr("OperationError", err)
		}
		return []any{d.Type.String(), d.SDP}
	case "setLocal", "setRemote":
		// setLocal(pc, type, sdp)
		p := e.rtcPeerOf(a)
		if p == nil {
			return &audioErr{"InvalidStateError", "The RTCPeerConnection's signalingState is 'closed'."}
		}
		d := webrtc.SessionDescription{Type: webrtc.NewSDPType(a.str(1)), SDP: a.str(2)}
		var err error
		if op == "setLocal" {
			err = p.pc.SetLocalDescription(d)
		} else {
			if fixed, ok := noMedia(d.SDP); ok && d.Type != webrtc.SDPTypeRollback {
				if p.fixed == nil {
					p.fixed = map[string]string{}
				}
				p.fixed[fixed] = d.SDP
				d.SDP = fixed
			}
			err = p.pc.SetRemoteDescription(d)
		}
		if err != nil {
			return rtcErr("OperationError", err)
		}
	case "addIce":
		// addIce(pc, candidate, sdpMid ("": none), sdpMLineIndex (-1:
		// none), usernameFragment)
		p := e.rtcPeerOf(a)
		if p == nil {
			return &audioErr{"InvalidStateError", "The RTCPeerConnection's signalingState is 'closed'."}
		}
		c := webrtc.ICECandidateInit{Candidate: a.str(1)}
		if m := a.str(2); m != "" || a.int(3) < 0 {
			c.SDPMid = &m
		}
		if i := a.int(3); i >= 0 {
			u := uint16(i)
			c.SDPMLineIndex = &u
		}
		if u := a.str(4); u != "" {
			c.UsernameFragment = &u
		}
		if err := p.pc.AddICECandidate(c); err != nil {
			return rtcErr("OperationError", err)
		}
	case "snapshot":
		// snapshot(pc): [signalingState, pendingLocal, currentLocal,
		// pendingRemote, currentRemote, sctp max message size (0: none)]
		p := e.rtcPeerOf(a)
		if p == nil {
			return nil
		}
		pc := p.pc
		// (an SCTP transport once a description has data: its largest
		// message the remote's say, 64 KiB till then)
		mms := 0.0
		hasData := func(d *webrtc.SessionDescription) bool { return d != nil && strings.Contains(d.SDP, "m=application") }
		if hasData(pc.LocalDescription()) || hasData(pc.RemoteDescription()) {
			mms = 65536
			if s := pc.SCTP(); s != nil && hasData(pc.RemoteDescription()) {
				if m := s.GetCapabilities().MaxMessageSize; m > 0 {
					mms = float64(m)
				}
			}
		}
		remote := func(d *webrtc.SessionDescription) any {
			if d != nil {
				if orig, ok := p.fixed[d.SDP]; ok {
					return []any{d.Type.String(), orig}
				}
			}
			return descPair(d)
		}
		return []any{pc.SignalingState().String(), descPair(pc.PendingLocalDescription()), descPair(pc.CurrentLocalDescription()),
			remote(pc.PendingRemoteDescription()), remote(pc.CurrentRemoteDescription()), mms}
	case "close":
		p := e.rtcPeerOf(a)
		if p == nil {
			return nil
		}
		p.closed = true
		for id, c := range e.rtc.dcs {
			if c.peer == p {
				c.stop()
				delete(e.rtc.dcs, id)
			}
		}
		delete(e.rtc.pcs, p.id)
		go p.pc.Close() // (it waits for its goroutines)
	case "dc":
		// dc(pc, label, ordered, maxPacketLifeTime (-1: none),
		// maxRetransmits (-1), protocol, negotiated, id (-1)): [channel,
		// its id (-1: not yet)]
		p := e.rtcPeerOf(a)
		if p == nil {
			return &audioErr{"InvalidStateError", "The RTCPeerConnection's signalingState is 'closed'."}
		}
		ordered, negotiated, proto := a.bool(2), a.bool(6), a.str(5)
		init := &webrtc.DataChannelInit{Ordered: &ordered, Protocol: &proto, Negotiated: &negotiated}
		if v := a.int(3); v >= 0 {
			u := uint16(v)
			init.MaxPacketLifeTime = &u
		}
		if v := a.int(4); v >= 0 {
			u := uint16(v)
			init.MaxRetransmits = &u
		}
		if v := a.int(7); v >= 0 && negotiated { // (else the id's ignored)
			u := uint16(v)
			init.ID = &u
		}
		dc, err := p.pc.CreateDataChannel(a.str(1), init)
		if err != nil {
			return rtcErr("OperationError", err)
		}
		c := &rtcChannel{peer: p, dc: dc, done: make(chan struct{})}
		c.id = e.rtcNext()
		e.rtc.dcs[c.id] = c
		e.rtcChannelEvents(c, false)
		sid := -1.0
		if dc.ID() != nil {
			sid = float64(*dc.ID())
		}
		return []any{float64(c.id), sid}
	case "send":
		// send(channel, data (a string, or bytes))
		c := e.rtc.dcs[a.int(0)]
		if c == nil {
			return &audioErr{"InvalidStateError", "RTCDataChannel.readyState is not 'open'"}
		}
		var err error
		var n int
		switch v := a[1].(type) {
		case string:
			n = len(v)
			err = c.dc.SendText(v)
		default:
			b := a.bytes(1)
			n = len(b)
			err = c.dc.Send(b)
		}
		if err != nil {
			return rtcErr("OperationError", err)
		}
		c.queued.Add(uint64(n))
		c.report(e)
	case "dcClose":
		if c := e.rtc.dcs[a.int(0)]; c != nil {
			c.closing.Store(true)
			go c.dc.Close()
		}
	case "stats":
		// stats(pc): pion's report, as JSON (the spec's dictionaries)
		p := e.rtcPeerOf(a)
		if p == nil {
			return "{}"
		}
		b, _ := json.Marshal(p.pc.GetStats())
		return string(b)
	case "cert":
		// cert(name, namedCurve, modulusLength, expires (ms; 0: 30 days)):
		// [certificate, expires (ms since the epoch), [[algorithm, value]...]]
		var key any
		var err error
		switch strings.ToUpper(a.str(0)) {
		case "ECDSA":
			if a.str(1) != "P-256" {
				return &audioErr{"NotSupportedError", "Only the P-256 curve is supported."}
			}
			key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		case "RSASSA-PKCS1-V1_5":
			bits := a.int(2)
			if bits < 1024 || bits > 8192 {
				return &audioErr{"NotSupportedError", "Unsupported modulus length."}
			}
			key, err = rsa.GenerateKey(rand.Reader, bits)
		default:
			return &audioErr{"NotSupportedError", "Unsupported algorithm."}
		}
		if err != nil {
			return rtcErr("OperationError", err)
		}
		// (expires: -1 not said, 30 days; a year at most)
		life := 30 * 24 * time.Hour
		if ms := a.num(3); ms >= 0 {
			life = min(time.Duration(ms)*time.Millisecond, 365*24*time.Hour)
		}
		cert, err := rtcCertificate(key, life)
		if err != nil {
			return rtcErr("OperationError", err)
		}
		id := e.rtcNext()
		e.rtc.certs[id] = cert
		fps, _ := cert.GetFingerprints()
		var out []any
		for _, f := range fps {
			out = append(out, []any{f.Algorithm, f.Value})
		}
		return []any{float64(id), float64(cert.Expires().UnixMilli()), out}
	}
	return nil
}

// rtcCertificate is a self-signed certificate of key's, good for life.
func rtcCertificate(key any, life time.Duration) (*webrtc.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	return webrtc.NewCertificate(key, x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "WebRTC"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(life),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	})
}

// rtcNotify tells the script (from any goroutine) of a connection's
// doings, while it's open.
func (e *scriptEnv) rtcNotify(kind string, id int, data any) {
	e.post(func() {
		if p := e.rtc.pcs[id]; p != nil && !p.closed {
			e.rtcCall(kind, id, data)
		}
	})
}

// rtcWatch tells the script of a connection's goings on.
func (e *scriptEnv) rtcWatch(p *rtcPeer) {
	pc := p.pc
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		var data any
		if c != nil {
			j := c.ToJSON()
			mid, idx, ufrag := "", -1.0, ""
			if j.SDPMid != nil {
				mid = *j.SDPMid
			}
			if j.SDPMLineIndex != nil {
				idx = float64(*j.SDPMLineIndex)
			}
			if j.UsernameFragment != nil {
				ufrag = *j.UsernameFragment
			}
			data = []any{j.Candidate, mid, idx, ufrag}
		}
		e.rtcNotify("ice", p.id, data)
	})
	pc.OnICEGatheringStateChange(func(s webrtc.ICEGatheringState) { e.rtcNotify("gathering", p.id, s.String()) })
	pc.OnICEConnectionStateChange(func(s webrtc.ICEConnectionState) { e.rtcNotify("iceconn", p.id, s.String()) })
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) { e.rtcNotify("conn", p.id, s.String()) })
	go e.rtcSCTP(p)
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		c := &rtcChannel{peer: p, dc: dc, done: make(chan struct{})}
		e.rtcChannelEvents(c, true)
		e.post(func() {
			if p.closed {
				return
			}
			c.id = e.rtcNext()
			e.rtc.dcs[c.id] = c
			mpl, mr, sid := -1.0, -1.0, -1.0
			if v := dc.MaxPacketLifeTime(); v != nil {
				mpl = float64(*v)
			}
			if v := dc.MaxRetransmits(); v != nil {
				mr = float64(*v)
			}
			if v := dc.ID(); v != nil {
				sid = float64(*v)
			}
			e.rtcCall("dcnew", p.id, []any{float64(c.id), dc.Label(), dc.Ordered(), mpl, mr, dc.Protocol(), dc.Negotiated(), sid})
		})
	})
}

// rtcSCTP tells the script when the connection's SCTP transport changes
// state, with its channels' ids then (pion has no event for it).
func (e *scriptEnv) rtcSCTP(p *rtcPeer) {
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	was := webrtc.SCTPTransportState(0)
	for range t.C {
		st := p.pc.SCTP().State()
		if st == was {
			if st == webrtc.SCTPTransportStateClosed || p.pc.ConnectionState() == webrtc.PeerConnectionStateClosed {
				return
			}
			continue
		}
		was = st
		maxCh := float64(p.pc.SCTP().MaxChannels())
		e.post(func() {
			if p.closed {
				return
			}
			var ids []any
			for _, c := range e.rtc.dcs {
				if c.peer == p {
					if id := c.dc.ID(); id != nil {
						ids = append(ids, []any{float64(c.id), float64(*id)})
					}
				}
			}
			e.rtcCall("sctp", p.id, []any{st.String(), maxCh, ids})
		})
	}
}

// rtcChannelEvents tells the script of a channel's (once it's told of
// the channel: c.id's read when the event's handled).
func (e *scriptEnv) rtcChannelEvents(c *rtcChannel, announced bool) {
	dc := c.dc
	tell := func(kind string, data func() any) {
		e.post(func() {
			if c.id == 0 || c.peer.closed {
				return
			}
			var d any
			if data != nil {
				d = data()
			}
			e.rtcCall(kind, c.id, d)
		})
	}
	dc.OnOpen(func() {
		if !announced {
			tell("dcopen", func() any {
				if id := dc.ID(); id != nil {
					return float64(*id)
				}
				return -1.0
			})
		}
		go c.drain(e)
	})
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		data := append([]byte(nil), m.Data...)
		tell("dcmsg", func() any {
			if m.IsString {
				return []any{true, string(data)}
			}
			return []any{false, data}
		})
	})
	dc.OnError(func(err error) { tell("dcerror", func() any { return err.Error() }) })
	dc.OnClose(func() {
		c.stop()
		// (the other end's gone, not just the channel: an abort)
		if !c.closing.Load() {
			if st := c.peer.pc.SCTP().State(); st == webrtc.SCTPTransportStateClosed || c.peer.pc.ConnectionState() != webrtc.PeerConnectionStateConnected {
				tell("dcerror", func() any { return "abort" })
			}
		}
		tell("dcclose", nil)
	})
}

// drain tells the script, every so often, of what the channel's sent
// of what it was given (for bufferedAmount).
func (c *rtcChannel) drain(e *scriptEnv) {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		if c.queued.Load() != c.told.Load() {
			c.report(e)
		}
	}
}

// dropRTC closes a document's connections (it's going).
func (e *scriptEnv) dropRTC() {
	for _, p := range e.rtc.pcs {
		p.closed = true
		go p.pc.Close()
	}
	for _, c := range e.rtc.dcs {
		c.stop()
	}
	e.rtc.pcs, e.rtc.dcs = nil, nil
}

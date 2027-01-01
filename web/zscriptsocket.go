package web

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// WebSockets (RFC 6455), as scripts have them: the prelude's WebSocket
// over these host calls. The handshake goes through the engine's Fetcher
// (its proxy, TLS, cookies and user agent) as an upgrade; frames are read
// on a goroutine of the socket's own and written on another, and what
// happens comes to the runtime that made the socket as tasks. Sockets end
// with their page or worker.

const (
	wsGUID       = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMessageMax = 64 << 20         // the most a message may be
	wsHandshake  = 30 * time.Second // the most the handshake may take
	wsClosing    = 5 * time.Second  // how long a close waits for the server's
)

// wsSocket is a WebSocket's connection.
type wsSocket struct {
	net    *netRecord // what devtools are told of it (nil: nothing)
	e      *scriptEnv
	cb     js.Value // the prelude's: cb(kind, ...)
	ctx    context.Context
	cancel context.CancelFunc

	rw io.ReadWriteCloser
	br *bufio.Reader

	mu        sync.Mutex
	queue     []wsFrame // to write
	wake      chan struct{}
	closeSent bool // a close frame is queued, or written
	done      bool // the connection's gone
	refused   bool // the page's policy doesn't let it be made
	blocked   bool // its port's one that's blocked
	lost      bool // a message couldn't be written

	// A WebSocketStream's (nil: a WebSocket's): pulls has one in it for a
	// message that's wanted; leaving's closed once it's closing, when what
	// comes is dropped.
	pulls, leaving chan struct{}
}

// wanted waits till the next message is, and says whether it's to be told.
func (s *wsSocket) wanted() bool {
	if s.pulls == nil {
		return true
	}
	select {
	case <-s.leaving:
		return false
	default:
	}
	select {
	case <-s.pulls:
		return true
	case <-s.leaving:
	case <-s.ctx.Done():
	}
	return false
}

type wsFrame struct {
	op   byte
	data []byte
	n    int // what bufferedAmount counted for it
}

const (
	wsCont   = 0x0
	wsText   = 0x1
	wsBinary = 0x2
	wsClose  = 0x8
	wsPing   = 0x9
	wsPong   = 0xA
)

func (e *scriptEnv) setupSockets(host *js.Object) {
	vm := e.vm
	// wsOpen(url, protocols, cb, stream): the socket's id, or throws what the
	// constructor throws ("SyntaxError: …", "SecurityError: …" as an
	// [name, message] pair). cb gets ("open", protocol, extensions),
	// ("message", string or ArrayBuffer), ("sent", n), ("error") and
	// ("close", code, reason, wasClean), each as a task. stream: it's a
	// WebSocketStream's, whose messages come one for each wsPull, and who's
	// told of every message sent.
	host.SetOperation("wsOpen", 0, func(c js.Call) js.Value {
		var protos []string
		if err := vm.ExportTo(c.Arg(1), &protos); err != nil {
			protos = nil
		}
		stream := c.Arg(3).Truthy()
		u, err := e.wsURL(map[bool]string{false: "WebSocket", true: "WebSocketStream"}[stream], c.Arg(0).String(), protos)
		if err != nil {
			name, msg, _ := strings.Cut(err.Error(), ": ")
			return vm.ToValue([]string{name, msg})
		}
		ctx, cancel := context.WithCancel(e.ctx)
		s := &wsSocket{e: e, cb: c.Arg(2), ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
		if stream {
			s.pulls, s.leaving = make(chan struct{}, 1), make(chan struct{})
		}
		e.wsSeq++
		id := e.wsSeq
		if e.sockets == nil {
			e.sockets = map[int64]*wsSocket{}
		}
		e.sockets[id] = s
		s.refused, s.blocked = !e.connectOK(u), badPort(wsHTTP(u))
		go s.run(ctx, id, u, protos)
		return vm.ToValue([]any{"ok", u.String(), wsOrigin(u), id})
	})
	// wsSend(id, data): data (a string, or an ArrayBuffer) as a message.
	host.SetOperation("wsSend", 0, func(c js.Call) js.Value {
		s := e.sockets[c.Arg(0).ToInteger()]
		if s == nil {
			return js.Undefined
		}
		switch d := c.Arg(1).Export().(type) {
		case string:
			b := []byte(strings.ToValidUTF8(d, "�"))
			s.send(wsFrame{op: wsText, data: b, n: len(b)})
		case []byte:
			b := append([]byte(nil), d...)
			s.send(wsFrame{op: wsBinary, data: b, n: len(b)})
		}
		return js.Undefined
	})
	// wsPull(id): the next message is wanted (wsOpen's stream).
	host.SetOperation("wsPull", 0, func(c js.Call) js.Value {
		if s := e.sockets[c.Arg(0).ToInteger()]; s != nil {
			select {
			case s.pulls <- struct{}{}:
			default:
			}
		}
		return js.Undefined
	})
	// wsClose(id, code, reason): start closing (code 0: none given).
	host.SetOperation("wsClose", 0, func(c js.Call) js.Value {
		if s := e.sockets[c.Arg(0).ToInteger()]; s != nil {
			s.close(int(c.Arg(1).ToInteger()), c.Arg(2).String())
		}
		return js.Undefined
	})
}

// wsURL is a WebSocket's URL, checked as its constructor does: resolved,
// http(s) taken as ws(s), with no fragment, and not insecure from a
// secure page; with protocols that are tokens, none twice. what's the
// interface whose it is.
func (e *scriptEnv) wsURL(what, raw string, protos []string) (*url.URL, error) {
	u, err := url.Parse(resolveInW(e.baseOf(e.d.dom), raw, nil)) // (UTF-8, whatever the page's in)
	if err != nil || u.Scheme == "" {
		return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The URL '%s' is invalid.", what, raw)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The URL's scheme must be either 'http', 'https', 'ws', or 'wss'. '%s' is not allowed.", what, u.Scheme)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The URL '%s' is invalid.", what, raw)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The URL contains a fragment identifier ('%s'). Fragment identifiers are not allowed in WebSocket URLs.", what, u.Fragment)
	}
	if u.Scheme == "ws" && e.d != nil && e.d.url != nil && e.d.url.Scheme == "https" && !trustworthy(&url.URL{Scheme: "http", Host: u.Host}) {
		return nil, fmt.Errorf("SecurityError: Failed to construct '%s': An insecure WebSocket connection may not be initiated from a page loaded over HTTPS.", what)
	}
	seen := map[string]bool{}
	for _, p := range protos {
		if p == "" || !httpToken(p) {
			return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The subprotocol '%s' is invalid.", what, p)
		}
		if seen[p] {
			return nil, fmt.Errorf("SyntaxError: Failed to construct '%s': The subprotocol '%s' is duplicated.", what, p)
		}
		seen[p] = true
	}
	return u, nil
}

// wsHTTP is a WebSocket URL as its handshake's asked for.
func wsHTTP(u *url.URL) *url.URL {
	h := *u
	h.Scheme = map[string]string{"ws": "http", "wss": "https"}[u.Scheme]
	return &h
}

// wsOrigin is a WebSocket URL's origin, as its messages give it.
func wsOrigin(u *url.URL) string {
	h := strings.ToLower(u.Host)
	if (u.Scheme == "ws" && strings.HasSuffix(h, ":80")) || (u.Scheme == "wss" && strings.HasSuffix(h, ":443")) {
		h = h[:strings.LastIndexByte(h, ':')]
	}
	return u.Scheme + "://" + h
}

// isToken says whether s is an HTTP token.
func httpToken(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`()<>@,;:\"/[]?={}`, c) >= 0 {
			return false
		}
	}
	return s != ""
}

// say tells the prelude, as a task.
func (s *wsSocket) say(args ...func(vm *js.Runtime) js.Value) {
	s.e.post(func() {
		vm := s.e.vm
		vs := make([]js.Value, len(args))
		for i, a := range args {
			vs[i] = a(vm)
		}
		s.e.call(s.cb, js.Undefined, vs...)
	})
}

func wsStr(v string) func(*js.Runtime) js.Value {
	return func(vm *js.Runtime) js.Value { return vm.ToValue(v) }
}

func wsNum(v int) func(*js.Runtime) js.Value {
	return func(vm *js.Runtime) js.Value { return vm.ToValue(v) }
}

// run connects, then reads until the connection ends.
func (s *wsSocket) run(ctx context.Context, id int64, u *url.URL, protos []string) {
	code, reason, clean := 1006, "", false
	defer func() {
		s.cancel()
		s.net.over(nil)
		s.mu.Lock()
		s.done = true
		rw := s.rw
		s.mu.Unlock()
		if rw != nil {
			rw.Close()
		}
		s.say(wsStr("close"), wsNum(code), wsStr(reason), func(vm *js.Runtime) js.Value { return vm.ToValue(clean) })
		s.e.post(func() { delete(s.e.sockets, id) })
	}()
	start := time.Now()
	var proto string
	err := errors.New("refused by the page's Content Security Policy")
	if s.blocked {
		err = errors.New("its port is blocked")
	} else if !s.refused {
		proto, err = s.handshake(ctx, u, protos)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) && s.e.ctx.Err() == nil {
			err = errors.New("WebSocket is closed before the connection is established.")
		}
		s.e.post(func() {
			s.e.log("error", fmt.Sprintf("WebSocket connection to '%s' failed: %s (%v)", u, err, time.Since(start).Round(time.Millisecond)))
		})
		s.say(wsStr("error"))
		return
	}
	s.e.post(func() {
		s.e.log("net", fmt.Sprintf("WebSocket %s 101 (%v)", u, time.Since(start).Round(time.Millisecond)))
	})
	s.say(wsStr("open"), wsStr(proto), wsStr(""))
	go s.writer()

	var msg []byte
	msgOp := byte(0)
	for {
		fin, op, data, err := s.readFrame()
		if err != nil {
			s.mu.Lock()
			closing := s.closeSent
			s.mu.Unlock()
			if !closing {
				s.e.post(func() { s.e.log("error", fmt.Sprintf("WebSocket %s: %v", u, err)) })
				s.say(wsStr("error"))
			}
			if pe := (wsProtocolError{}); errors.As(err, &pe) {
				s.close(pe.code, "")
				s.drained(time.Second)
			}
			return
		}
		switch op {
		case wsPing:
			s.send(wsFrame{op: wsPong, data: data})
		case wsPong:
		case wsClose:
			code, reason, clean = 1005, "", true
			if len(data) >= 2 {
				code = int(binary.BigEndian.Uint16(data))
				reason = string(data[2:])
			}
			s.unsent()
			s.close(code, reason) // the reply (unless it's ours being answered)
			s.drained(wsClosing)
			s.mu.Lock()
			clean = !s.lost // (not with messages that never went)
			s.mu.Unlock()
			return
		case wsText, wsBinary, wsCont:
			if op != wsCont {
				if msgOp != 0 {
					s.fail(1002, "a new message before the last one ended")
					return
				}
				msgOp = op
			} else if msgOp == 0 {
				s.fail(1002, "a continuation with no message")
				return
			}
			if len(msg)+len(data) > wsMessageMax {
				s.fail(1009, "a message too big")
				return
			}
			msg = append(msg, data...)
			if !fin {
				continue
			}
			whole, kind := msg, msgOp
			msg, msgOp = nil, 0
			s.net.message(false, kind != wsText, whole)
			if !s.wanted() {
				continue
			}
			if kind == wsText {
				if !utf8.Valid(whole) {
					s.fail(1007, "text that isn't UTF-8")
					return
				}
				s.say(wsStr("message"), wsStr(string(whole)))
			} else {
				s.say(wsStr("message"), func(vm *js.Runtime) js.Value { return vm.ToValue(vm.NewArrayBuffer(whole)) })
			}
		default:
			s.fail(1002, fmt.Sprintf("an unknown opcode %d", op))
			return
		}
	}
}

// handshake asks for the connection, and checks the answer.
func (s *wsSocket) handshake(ctx context.Context, u *url.URL, protos []string) (string, error) {
	e := s.e
	hu := wsHTTP(u)
	var k [16]byte
	rand.Read(k[:])
	key := base64.StdEncoding.EncodeToString(k[:])
	h := http.Header{}
	if in := hu.User; in != nil {
		pass, _ := in.Password()
		h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(in.Username()+":"+pass)))
		hu.User = nil
	}
	h.Set("Upgrade", "websocket")
	h.Set("Connection", "Upgrade")
	h.Set("Sec-WebSocket-Key", key)
	h.Set("Sec-WebSocket-Version", "13")
	h.Set("Cache-Control", "no-cache")
	h.Set("Pragma", "no-cache")
	if len(protos) > 0 {
		h.Set("Sec-WebSocket-Protocol", strings.Join(protos, ", "))
	}
	var page *url.URL
	if e.d != nil {
		page = e.d.url
		h.Set("Origin", origin(page))
	}
	// The handshake has its own time; the connection, the page's.
	timer := time.AfterFunc(wsHandshake, s.cancel)
	q := &Request{URL: hu, Header: h, Initiator: page, Dest: "websocket", Mode: "websocket", Upgrade: true}
	r, err := e.z.fetch.Fetch(ctx, q)
	s.net = q.net
	if !timer.Stop() && err == nil {
		r.Body.Close()
		return "", errors.New("the handshake took too long")
	}
	if err != nil {
		return "", err
	}
	fail := func(msg string) (string, error) {
		r.Body.Close()
		return "", errors.New(msg)
	}
	if r.Status != http.StatusSwitchingProtocols {
		return fail(fmt.Sprintf("Error during WebSocket handshake: Unexpected response code: %d", r.Status))
	}
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") || !wsToken(r.Header.Get("Connection"), "upgrade") {
		return fail("Error during WebSocket handshake: 'Upgrade' header is missing")
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	if r.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return fail("Error during WebSocket handshake: Incorrect 'Sec-WebSocket-Accept' header value")
	}
	if r.Header.Get("Sec-WebSocket-Extensions") != "" {
		return fail("Error during WebSocket handshake: an extension was given that wasn't asked for")
	}
	proto := r.Header.Get("Sec-WebSocket-Protocol")
	if proto != "" && !wsHas(protos, proto) || proto == "" && len(protos) > 0 && r.Header.Get("Sec-WebSocket-Protocol") != "" {
		return fail("Error during WebSocket handshake: 'Sec-WebSocket-Protocol' header value '" + proto + "' wasn't asked for")
	}
	rw, ok := r.Body.(io.ReadWriteCloser)
	if !ok {
		return fail("the connection can't be written to")
	}
	s.mu.Lock()
	s.rw, s.br = rw, bufio.NewReader(rw)
	s.mu.Unlock()
	return proto, nil
}

func wsToken(h, tok string) bool {
	for _, t := range strings.Split(h, ",") {
		if strings.EqualFold(strings.TrimSpace(t), tok) {
			return true
		}
	}
	return false
}

func wsHas(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

type wsProtocolError struct {
	code int
	msg  string
}

func (e wsProtocolError) Error() string { return e.msg }

// readFrame reads a frame: a control frame whole, a data frame's part.
func (s *wsSocket) readFrame() (fin bool, op byte, data []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(s.br, h[:]); err != nil {
		return
	}
	fin, op = h[0]&0x80 != 0, h[0]&0x0f
	if h[0]&0x70 != 0 {
		return false, 0, nil, wsProtocolError{1002, "reserved bits set (no extension was agreed)"}
	}
	if h[1]&0x80 != 0 {
		return false, 0, nil, wsProtocolError{1002, "a masked frame from the server"}
	}
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(s.br, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(s.br, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if op >= wsClose && (n > 125 || !fin) {
		return false, 0, nil, wsProtocolError{1002, "a control frame too long, or in parts"}
	}
	if n > wsMessageMax {
		return false, 0, nil, wsProtocolError{1009, "a frame too big"}
	}
	data = make([]byte, n)
	_, err = io.ReadFull(s.br, data)
	return
}

// send queues a frame to write.
func (s *wsSocket) send(f wsFrame) {
	s.mu.Lock()
	if s.done || s.closeSent {
		s.mu.Unlock()
		return
	}
	if f.op == wsClose {
		s.closeSent = true
		if s.leaving != nil {
			close(s.leaving)
		}
	}
	s.queue = append(s.queue, f)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// close starts closing with a code (0: none) and reason.
func (s *wsSocket) close(code int, reason string) {
	var data []byte
	if code != 0 {
		data = binary.BigEndian.AppendUint16(nil, uint16(code))
		data = append(data, reason...)
	}
	s.mu.Lock()
	open := s.rw != nil
	s.mu.Unlock()
	if !open {
		s.cancel() // still connecting: give up on it
		return
	}
	s.send(wsFrame{op: wsClose, data: data})
	// The server has a while to answer, then the connection goes.
	time.AfterFunc(wsClosing, s.cancel)
}

// fail fails the connection: a close with code, the error reported.
func (s *wsSocket) fail(code int, msg string) {
	s.e.post(func() { s.e.log("error", "WebSocket: "+msg) })
	s.say(wsStr("error"))
	s.close(code, "")
	s.drained(time.Second)
}

// unsent is the server's closing: what hasn't gone by now it doesn't read,
// so it's dropped (but what's being written), and the close isn't a clean
// one.
func (s *wsSocket) unsent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keep []wsFrame
	for i, f := range s.queue {
		data := f.op == wsText || f.op == wsBinary
		s.lost = s.lost || data
		if i == 0 || !data {
			keep = append(keep, f)
		}
	}
	s.queue = keep
}

// drained waits (at most d) for what's queued to be written.
func (s *wsSocket) drained(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		s.mu.Lock()
		n := len(s.queue)
		s.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// writer writes what's queued, masked, until the connection goes.
func (s *wsSocket) writer() {
	done := s.ctx.Done()
	for {
		s.mu.Lock()
		q := s.queue
		s.mu.Unlock()
		if len(q) == 0 {
			select {
			case <-s.wake:
				continue
			case <-done:
				s.rw.Close() // the page went, or the close was too slow
				return
			}
		}
		f := q[0]
		if f.op == wsText || f.op == wsBinary { // (before its answer can be)
			s.net.message(true, f.op == wsBinary, f.data)
		}
		err := writeFrame(s.rw, f.op, f.data)
		s.mu.Lock()
		s.queue = s.queue[1:]
		s.lost = s.lost || err != nil && f.op != wsClose
		lost := s.lost
		s.mu.Unlock()
		if !lost && (f.n > 0 || s.pulls != nil && (f.op == wsText || f.op == wsBinary)) {
			s.say(wsStr("sent"), wsNum(f.n))
		}
		if err != nil {
			s.rw.Close()
			return
		}
	}
}

// writeFrame writes a whole, masked frame.
func writeFrame(w io.Writer, op byte, data []byte) error {
	h := []byte{0x80 | op, 0}
	switch n := len(data); {
	case n < 126:
		h[1] = byte(n)
	case n <= 0xffff:
		h[1] = 126
		h = binary.BigEndian.AppendUint16(h, uint16(n))
	default:
		h[1] = 127
		h = binary.BigEndian.AppendUint64(h, uint64(n))
	}
	h[1] |= 0x80
	var mask [4]byte
	rand.Read(mask[:])
	h = append(h, mask[:]...)
	out := make([]byte, len(h)+len(data))
	copy(out, h)
	for i, b := range data {
		out[len(h)+i] = b ^ mask[i&3]
	}
	_, err := w.Write(out)
	return err
}

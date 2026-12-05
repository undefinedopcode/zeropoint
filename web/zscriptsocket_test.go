package web

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// wsServer is a small WebSocket server for the tests: /echo sends back
// what it's sent (and closes as asked, saying why back); "bye" makes it
// close with 4001 "done"; /chat takes the chat subprotocol; /drop drops
// the connection with no close; anything else isn't a WebSocket. It
// keeps the handshakes' headers.
type wsServer struct {
	mu   sync.Mutex
	seen []http.Header
}

func (ws *wsServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/":
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><title>ws</title>`)
		return
	case "/worker.js":
		w.Header().Set("Content-Type", "text/javascript")
		io.WriteString(w, `var s = new WebSocket("/echo"); s.binaryType = "arraybuffer";
			s.onopen = function () { s.send("from worker"); };
			s.onmessage = function (e) { postMessage("worker got " + e.data); s.close(); };`)
		return
	case "/echo", "/chat", "/drop":
	default:
		http.NotFound(w, r)
		return
	}
	ws.mu.Lock()
	ws.seen = append(ws.seen, r.Header.Clone())
	ws.mu.Unlock()
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "not a websocket", http.StatusBadRequest)
		return
	}
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + wsGUID))
	conn, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	head := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " +
		base64.StdEncoding.EncodeToString(sum[:]) + "\r\n"
	if r.URL.Path == "/chat" {
		head += "Sec-WebSocket-Protocol: chat\r\n"
	}
	rw.WriteString(head + "\r\n")
	rw.Flush()
	if r.URL.Path == "/drop" {
		return
	}
	for {
		op, data, err := serverRead(rw.Reader)
		if err != nil {
			return
		}
		switch {
		case op == wsClose:
			serverWrite(conn, wsClose, data) // the same code and reason back
			return
		case op == wsText && string(data) == "bye":
			serverWrite(conn, wsClose, append([]byte{0x0f, 0xa1}, "done"...)) // 4001
			serverRead(rw.Reader)                                             // the reply
			return
		case op == wsText || op == wsBinary:
			// Sent back in two parts, to be put together.
			half := len(data) / 2
			serverWriteFrame(conn, false, op, data[:half])
			serverWriteFrame(conn, true, wsCont, data[half:])
		}
	}
}

// serverRead reads a (masked, whole) frame from the client.
func serverRead(r *bufio.Reader) (byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var b [2]byte
		io.ReadFull(r, b[:])
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		io.ReadFull(r, b[:])
		n = binary.BigEndian.Uint64(b[:])
	}
	var mask [4]byte
	if h[1]&0x80 == 0 {
		return 0, nil, io.ErrUnexpectedEOF // clients must mask
	}
	io.ReadFull(r, mask[:])
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return 0, nil, err
	}
	for i := range data {
		data[i] ^= mask[i&3]
	}
	return h[0] & 0x0f, data, nil
}

func serverWrite(w net.Conn, op byte, data []byte) { serverWriteFrame(w, true, op, data) }

func serverWriteFrame(w net.Conn, fin bool, op byte, data []byte) {
	b0 := op
	if fin {
		b0 |= 0x80
	}
	h := []byte{b0}
	switch n := len(data); {
	case n < 126:
		h = append(h, byte(n))
	case n <= 0xffff:
		h = binary.BigEndian.AppendUint16(append(h, 126), uint16(n))
	default:
		h = binary.BigEndian.AppendUint64(append(h, 127), uint64(n))
	}
	w.Write(append(h, data...))
}

func socketPage(t *testing.T) (*Zero, *wsServer, *httptest.Server) {
	t.Helper()
	ws := &wsServer{}
	srv := httptest.NewServer(ws)
	t.Cleanup(srv.Close)
	f := &NetFetcher{Cookies: NewCookieJar(filepath.Join(t.TempDir(), "cookies.json"))}
	z := NewZero(ZeroOptions{Fetcher: f, Scripts: true})
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	if z.js == nil {
		t.Fatal("no scripting")
	}
	t.Cleanup(z.closeScripts)
	return z, ws, srv
}

// A WebSocket echoes text and binary (each sent back in two parts),
// closes cleanly with a code and reason, and its handshake is the
// engine's (the page's origin and cookies).
func TestWebSocketEcho(t *testing.T) {
	z, ws, srv := socketPage(t)
	eval(t, z, `var log = [];
		var s = new WebSocket("/echo");
		log.push("state " + s.readyState + " " + s.url.replace(location.host, "HOST"));
		s.onopen = function () {
			log.push("open " + s.readyState + " [" + s.protocol + "]");
			s.send("héllo");
			s.send(new Uint8Array([1, 2, 3, 250]));
			log.push("buffered " + s.bufferedAmount);
		};
		var n = 0;
		s.onmessage = function (e) {
			if (typeof e.data === "string") log.push("text " + e.data + " from " + e.origin.replace(location.host, "HOST"));
			else log.push("blob " + (e.data instanceof Blob));
			if (++n === 2) { s.binaryType = "arraybuffer"; s.send(new Uint8Array([9, 8, 7]).buffer); }
			if (n === 3) { log.push("arraybuffer " + Array.from(new Uint8Array(e.data)).join(".") + " buffered " + s.bufferedAmount); s.close(4000, "finished"); log.push("closing " + s.readyState); }
		};
		s.onclose = function (e) { log.push("close " + e.code + " " + e.reason + " " + e.wasClean + " " + s.readyState); };
		s.onerror = function () { log.push("error"); };`)
	waitJS(t, z, `log.some(function (l) { return l.indexOf("close ") === 0; })`)
	got := eval(t, z, `log.join("\n")`)
	for _, w := range []string{
		"state 0 ws://HOST/echo",
		"open 1 []",
		"buffered 10", // héllo is 6 bytes, then 4
		"text héllo from ws://HOST",
		"blob true",
		"arraybuffer 9.8.7 buffered 0",
		"closing 2",
		"close 4000 finished true 3",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
	if strings.Contains(got, "error") {
		t.Errorf("an error:\n%s", got)
	}
	ws.mu.Lock()
	h := ws.seen[0]
	ws.mu.Unlock()
	if h.Get("Origin") != srv.URL || !strings.Contains(h.Get("Cookie"), "sid=abc") || !strings.Contains(h.Get("User-Agent"), "zeropoint") || h.Get("Sec-WebSocket-Version") != "13" {
		t.Errorf("handshake headers: %v", h)
	}
}

// The server closing, a subprotocol, failures (error then close, 1006),
// and what the constructor and close() refuse.
func TestWebSocketCloseAndFail(t *testing.T) {
	z, _, _ := socketPage(t)
	eval(t, z, `var log = [];
		function watch(s, tag) {
			s.onopen = function () { log.push(tag + " open " + s.protocol); if (tag === "chat") s.send("bye"); };
			s.onerror = function () { log.push(tag + " error"); };
			s.onclose = function (e) { log.push(tag + " close " + e.code + " " + e.reason + " " + e.wasClean); };
		}
		watch(new WebSocket("/chat", ["x", "chat"]), "chat");
		watch(new WebSocket("/nope"), "nope");
		watch(new WebSocket("/drop"), "drop");
		var early = new WebSocket("/echo"); watch(early, "early"); early.close();
		function err(f) { try { f(); return "none"; } catch (e) { return e.name; } }
		log.push("bad scheme " + err(function () { new WebSocket("ftp://x/"); }));
		log.push("fragment " + err(function () { new WebSocket("/echo#x"); }));
		log.push("dup protocol " + err(function () { new WebSocket("/echo", ["a", "a"]); }));
		var s2 = new WebSocket("/echo");
		log.push("send connecting " + err(function () { s2.send("x"); }));
		log.push("bad code " + err(function () { s2.close(1001); }));
		log.push("long reason " + err(function () { s2.close(1000, "x".repeat(124)); }));
		s2.close();`)
	waitJS(t, z, `["chat close", "nope close", "drop close", "early close"].every(function (p) { return log.some(function (l) { return l.indexOf(p) === 0; }); })`)
	got := eval(t, z, `log.join("\n")`)
	for _, w := range []string{
		"chat open chat", "chat close 4001 done true",
		"nope error", "nope close 1006  false",
		"drop open", "drop error", "drop close 1006  false",
		"early error", "early close 1006  false",
		"bad scheme SyntaxError", "fragment SyntaxError", "dup protocol SyntaxError",
		"send connecting InvalidStateError", "bad code InvalidAccessError", "long reason SyntaxError",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
}

// A worker has WebSocket too.
func TestWebSocketInWorker(t *testing.T) {
	z, _, _ := socketPage(t)
	eval(t, z, `var log = []; var w = new Worker("/worker.js"); w.onmessage = function (e) { log.push(e.data); };`)
	waitJS(t, z, `log.length > 0`)
	if got := eval(t, z, `log[0]`); got != "worker got from worker" {
		t.Errorf("got %s", got)
	}
}

// Sockets go with their page.
func TestWebSocketEndsWithPage(t *testing.T) {
	z, _, _ := socketPage(t)
	eval(t, z, `var log = []; var s = new WebSocket("/echo"); s.onopen = function () { log.push("open"); };`)
	waitJS(t, z, `log.length > 0`)
	var ss []*wsSocket
	for _, s := range z.js.sockets {
		ss = append(ss, s)
	}
	z.closeScripts()
	for _, s := range ss {
		select {
		case <-s.ctx.Done():
		case <-time.After(2 * time.Second):
			t.Error("a socket outlived its page")
		}
	}
}

// wss: to a server that speaks HTTP/2 too (the page came over it): the
// handshake still goes over HTTP/1.1, as upgrades must.
func TestWebSocketTLS(t *testing.T) {
	ws := &wsServer{}
	srv := httptest.NewUnstartedServer(ws)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	c := srv.Client()
	c.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Client: c}, Scripts: true})
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	t.Cleanup(z.closeScripts)
	eval(t, z, `var log = []; var s = new WebSocket("/echo");
		s.onopen = function () { s.send("over tls"); };
		s.onmessage = function (e) { log.push(e.data + " " + s.url.slice(0, 6)); s.close(); };
		s.onerror = function () { log.push("error"); };`)
	waitJS(t, z, `log.length > 0`)
	if got := eval(t, z, `log[0]`); got != "over tls wss://" {
		t.Errorf("got %s", got)
	}
}

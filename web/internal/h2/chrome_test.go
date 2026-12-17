package h2

import (
	"io"
	"net"
	"net/http"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/http2/hpack"
)

// What the client sends is Chrome's: its SETTINGS in Chrome's order
// (no MAX_FRAME_SIZE), the connection window's update, and HEADERS with
// Chrome's priority and its pseudo-headers and headers in Chrome's order
// (one cookie field); a second, less urgent stream depends on the first.
func TestChromeFrames(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cl, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	sv, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer sv.Close()
	tr := &Transport{MaxHeaderListSize: 262144, MaxDecoderHeaderTableSize: 65536, ConnWindow: 15663105, StreamWindow: 6291456, DisableCompression: true}
	type frames struct {
		settings []Setting
		update   uint32
		heads    []*MetaHeadersFrame
	}
	got := make(chan frames, 1)
	go func() {
		var f frames
		defer func() { got <- f }()
		pre := make([]byte, len(ClientPreface))
		if _, err := io.ReadFull(sv, pre); err != nil {
			return
		}
		fr := NewFramer(sv, sv)
		fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
		for len(f.heads) < 2 {
			x, err := fr.ReadFrame()
			if err != nil {
				return
			}
			switch x := x.(type) {
			case *SettingsFrame:
				if !x.IsAck() {
					x.ForeachSetting(func(s Setting) error { f.settings = append(f.settings, s); return nil })
					fr.WriteSettings()
					fr.WriteSettingsAck()
				}
			case *WindowUpdateFrame:
				f.update = x.Increment
			case *MetaHeadersFrame:
				f.heads = append(f.heads, x)
			}
		}
	}()
	cc, err := tr.NewClientConn(cl)
	if err != nil {
		t.Fatal(err)
	}
	send := func(prio string) {
		req, _ := http.NewRequest("GET", "https://example.test/p?q", nil)
		req.Header.Set("Accept-Language", "en")
		req.Header.Set("User-Agent", "ua")
		req.Header.Set("X-Page", "1")
		req.Header.Set("Accept", "*/*")
		req.Header.Set("Cookie", "a=1; b=2")
		req.Header.Set("Priority", prio)
		go cc.RoundTrip(req)
	}
	send("u=0, i")
	f := <-func() chan frames {
		// (the second once the first's HEADERS is out)
		for {
			cc.mu.Lock()
			n := len(cc.streams)
			cc.mu.Unlock()
			if n == 1 {
				break
			}
			time.Sleep(time.Millisecond)
		}
		send("u=1")
		return got
	}()
	want := []Setting{{SettingHeaderTableSize, 65536}, {SettingEnablePush, 0}, {SettingInitialWindowSize, 6291456}, {SettingMaxHeaderListSize, 262144}}
	if !slices.Equal(f.settings, want) {
		t.Errorf("settings %v", f.settings)
	}
	if f.update != 15663105 {
		t.Errorf("window update %d", f.update)
	}
	if len(f.heads) != 2 {
		t.Fatalf("%d HEADERS", len(f.heads))
	}
	var names []string
	for _, h := range f.heads[0].Fields {
		names = append(names, h.Name)
	}
	if w := []string{":method", ":authority", ":scheme", ":path", "x-page", "user-agent", "accept", "accept-language", "cookie", "priority"}; !slices.Equal(names, w) {
		t.Errorf("order %v", names)
	}
	if p := f.heads[0].Priority; p != (PriorityParam{StreamDep: 0, Exclusive: true, Weight: 255}) {
		t.Errorf("first priority %+v", p)
	}
	if p := f.heads[1].Priority; p != (PriorityParam{StreamDep: 1, Exclusive: true, Weight: 219}) {
		t.Errorf("second priority %+v", p)
	}
}

package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// SetChromeConnections switches the transport new requests go by.
func TestChromeConnectionsSwitch(t *testing.T) {
	was := ChromeConnections()
	t.Cleanup(func() { SetChromeConnections(was) })
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
	defer s.Close()
	got := func() {
		t.Helper()
		if b, err := fetchAll(t, s.URL+"/", "document", ""); err != nil || b != "ok" {
			t.Fatalf("%q, %v", b, err)
		}
	}
	SetChromeConnections(true)
	got()
	bt := browserTransports
	bt.mu.Lock()
	_, isChrome := bt.ct.(*chromeTransport)
	bt.mu.Unlock()
	if !ChromeConnections() || !isChrome {
		t.Errorf("on: Chrome's transport not used")
	}
	SetChromeConnections(false)
	got()
	bt.mu.Lock()
	_, isGo := bt.gt.(*http.Transport)
	bt.mu.Unlock()
	if ChromeConnections() || !isGo {
		t.Errorf("off: Go's transport not used")
	}
}

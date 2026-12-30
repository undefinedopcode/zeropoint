package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// What a server says as it refuses is shown whatever it's written in: a
// frame's is a document of its own origin.
func TestErrorPagesShown(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			io.WriteString(w, `<!DOCTYPE html><iframe id=a src=/json></iframe><iframe id=b src=/text></iframe>`)
			return
		}
		w.Header().Set("Content-Type", map[string]string{"/json": "application/json", "/text": "text/plain"}[r.URL.Path])
		w.WriteHeader(404)
		io.WriteString(w, `"no"`)
	}))
	defer s.Close()
	z := NewZero(ZeroOptions{Scripts: true})
	defer z.Close()
	z.Load(s.URL + "/")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 400, 300, time.Second)
	want := `application/json"no" text/plain"no"`
	if got := till(t, z, `[a, b].map(f => f.contentDocument && f.contentDocument.URL != "about:blank" ? f.contentDocument.contentType + f.contentDocument.body.textContent : "").join(" ").trim().replace(/^\S*$/, "")`); got != want {
		t.Error(got)
	}
}

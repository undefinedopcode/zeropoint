package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// An asynchronous XHR's body comes as it arrives: LOADING and a progress
// event for each part, with responseText growing (decoded across parts),
// as Chrome does; abort clears it, and responseText throws for responses
// that aren't text.
func TestXHRStreams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		for _, p := range []string{"h\xc3", "\xa9llo ", "w\xc3\xb6rld"} {
			w.Write([]byte(p))
			w.(http.Flusher).Flush()
			time.Sleep(80 * time.Millisecond)
		}
	}))
	t.Cleanup(srv.Close)
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	eval(t, z, `var R = {};
(function () {
  var x = new XMLHttpRequest(), texts = [], states = [];
  x.onreadystatechange = function () { states.push(x.readyState); };
  x.onprogress = function () { texts.push(x.responseText); };
  x.onload = function () { R.stream = [texts.length > 1, texts.every(function (s) { return s.indexOf('�') < 0; }), texts[0].length < x.responseText.length, x.responseText, states[states.length - 1]].join(); };
  x.open('GET', '/s'); x.send();
  var y = new XMLHttpRequest(), n = 0;
  y.onprogress = function () { if (++n === 1) { y.abort(); R.abort = y.readyState + ':' + JSON.stringify(y.responseText); } };
  y.open('GET', '/a'); y.send();
  var a = new XMLHttpRequest(); a.responseType = 'arraybuffer';
  a.onload = function () { try { a.responseText; R.ab = 'no throw'; } catch (e) { R.ab = e.name + ' ' + a.response.byteLength; } };
  a.open('GET', '/b'); a.send();
})();`)
	waitJS(t, z, "!!(R.stream && R.abort && R.ab)")
	if got := eval(t, z, `[R.stream, R.abort, R.ab].join(' | ')`); got != `true,true,true,héllo wörld,4 | 0:"" | InvalidStateError 13` {
		t.Errorf("got %s", got)
	}
}

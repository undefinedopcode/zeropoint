package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func tracePage(t *testing.T) (*Zero, *httptest.Server) {
	t.Helper()
	ws := &wsServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "cookiesecret"})
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><title>Traced</title><style>p { made-up: 1 }</style><link rel=stylesheet href=/a.css>
			<input type=password name=p value=fieldsecret><p id=x>hello</p><iframe src=/frame></iframe><img src=/gone.png>`)
	})
	mux.HandleFunc("/frame", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<script>fetch("/data.json?in=frame")</script>`)
	})
	mux.HandleFunc("/a.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Header().Set("Cache-Control", "max-age=60")
		io.WriteString(w, "p { color: red }")
	})
	mux.HandleFunc("/gone.png", http.NotFound)
	mux.HandleFunc("/data.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"answer":42}`)
	})
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/data.json", http.StatusFound) })
	mux.Handle("/echo", ws)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{Cookies: NewCookieJar(filepath.Join(t.TempDir(), "c.json")), Cache: NewHTTPCache("")}, Scripts: true})
	z.RecordBodies(true)
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	t.Cleanup(z.closeScripts)
	return z, srv
}

// The page's requests, its frame's and its sockets' are recorded, with
// what they sent and got.
func TestNetRecord(t *testing.T) {
	z, srv := tracePage(t)
	eval(t, z, `window.done = 0;
		fetch("/hop?token=urlsecret", {method: "POST", headers: {"Content-Type": "application/json", Authorization: "Bearer headsecret"},
			body: '{"user":"me","password":"bodysecret"}'}).then(r => r.text()).then(() => done++);
		var s = new WebSocket("/echo"); s.onopen = () => s.send("ping!"); s.onmessage = () => { done++; s.close() };
		console.error("went wrong at https://e.com/?token=logsecret")`)
	if waitEval(t, z, `done == 2 ? "yes" : ""`) != "yes" {
		t.Fatal("the page's requests weren't answered")
	}
	find := func(part string) *NetEntry {
		t.Helper()
		for _, e := range z.Requests() {
			if strings.Contains(e.URL, part) {
				return &e
			}
		}
		t.Fatalf("no request for %s", part)
		return nil
	}
	if e := z.Requests()[0]; e.URL != srv.URL+"/" || e.Type != "document" || e.Status != 200 || !strings.Contains(string(e.Body), "Traced") || e.End.IsZero() || e.Page != 1 {
		t.Errorf("the page: %+v", e)
	}
	if e := find("a.css"); e.Type != "style" || string(e.Body) != "p { color: red }" || e.Size != 16 || e.RequestHeader.Get("User-Agent") == "" {
		t.Errorf("the sheet: %+v", e)
	}
	if e := find("gone.png"); e.Type != "image" || e.Status != 404 || !e.Failed() {
		t.Errorf("the image: %+v", e)
	}
	n := 0
	for _, e := range z.Requests() {
		if strings.Contains(e.URL, "gone.png") {
			n++
		}
	}
	said := false
	for _, l := range z.ConsoleSince(0) {
		said = said || l.Level == "error" && strings.Contains(l.Text, "gone.png: 404 Not Found")
	}
	if n != 1 || !said {
		t.Errorf("the image that's gone: asked for %d times, said %v", n, said)
	}
	if e := find("/frame"); e.Type != "frame" || e.Page != 1 {
		t.Errorf("the frame: %+v", e)
	}
	if e := find("in=frame"); e.Type != "fetch" || e.Frame != srv.URL+"/frame" {
		t.Errorf("the frame's: %+v", e)
	}
	e := find("/hop")
	if e.Method != "POST" || !strings.Contains(string(e.Sent), "bodysecret") || string(e.Body) != `{"answer":42}` ||
		len(e.Redirects) != 1 || e.Redirects[0].Status != 302 || !strings.Contains(e.RequestHeader.Get("Cookie"), "cookiesecret") {
		t.Errorf("the redirected: %+v", e)
	}
	if e := find("/echo"); e.Type != "websocket" || e.Status != 101 || len(e.Messages) != 2 || !e.Messages[0].Out || string(e.Messages[1].Data) != "ping!" {
		t.Errorf("the socket: %+v", e)
	}
	if e.Head.Before(e.Start) || e.End.Before(e.Head) || e.Wrote.IsZero() {
		t.Errorf("times: %+v", e)
	}

	// Saved, with nothing in it that lets others be the user; or with.
	for _, secrets := range []bool{false, true} {
		var b bytes.Buffer
		if err := z.SaveTrace(&b, TraceOptions{Secrets: secrets, App: "test 1"}); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		for _, f := range zr.File {
			r, _ := f.Open()
			d, _ := io.ReadAll(r)
			files[f.Name] = string(d)
		}
		for name, want := range map[string]string{"trace.json": `"title": "Traced"`, "console.txt": "went wrong", "page.html": `<p id="x" data-zp="box`, "css.json": "made-up: 1", "network.har": `{\"answer\":42}`} {
			if !strings.Contains(files[name], want) {
				t.Errorf("%s lacks %s:\n%s", name, want, files[name])
			}
		}
		var har struct {
			Log struct {
				Version string
				Pages   []any
				Entries []struct {
					Pageref string
					Time    float64
					Request struct{ Method, URL string }
				}
			}
		}
		if err := json.Unmarshal([]byte(files["network.har"]), &har); err != nil || har.Log.Version != "1.2" || len(har.Log.Pages) != 1 || len(har.Log.Entries) != len(z.Requests()) {
			t.Errorf("the HAR: %v, %+v", err, har)
		}
		all := files["trace.json"] + files["console.txt"] + files["console.jsonl"] + files["network.har"]
		for _, s := range []string{"cookiesecret", "headsecret", "bodysecret", "urlsecret", "logsecret"} {
			if strings.Contains(all, s) != secrets {
				t.Errorf("secrets %v: %s in it: %v", secrets, s, !secrets)
			}
		}
		// (the page's own answer has the field's value: only the snapshot is cleaned)
		if strings.Contains(files["page.html"], "fieldsecret") != secrets {
			t.Errorf("secrets %v: the password field's in the page: %v", secrets, !secrets)
		}
	}
	z.ClearRequests()
	if n := len(z.Requests()); n != 0 {
		t.Errorf("%d requests once cleared", n)
	}
}

// Without the devtools open, bodies aren't kept; the cache's answers say
// they are.
func TestNetRecordPlain(t *testing.T) {
	z, _ := tracePage(t)
	z.RecordBodies(false)
	z.ClearRequests()
	eval(t, z, `window.done = 0; fetch("/data.json").then(r => r.text()).then(() => fetch("/a.css")).then(r => r.text()).then(() => done = 1)`)
	if waitEval(t, z, `done == 1 ? "yes" : ""`) != "yes" {
		t.Fatal("the page's requests weren't answered")
	}
	var l []NetEntry
	for _, e := range z.Requests() { // (the frame's and the favicon may come late)
		if e.Frame == "" && (strings.HasSuffix(e.URL, "/data.json") || strings.HasSuffix(e.URL, ".css")) {
			l = append(l, e)
		}
	}
	if len(l) != 2 || l[0].Kept || l[0].Body != nil || l[0].Size != 13 || !l[1].Cached || l[1].Status != 200 {
		t.Errorf("%+v", l)
	}
}

func TestCleanURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://e.com/a?b=1":                           "https://e.com/a?b=1",
		"https://me:pw@e.com/?access_token=abc&x=y":     "https://me:REMOVED@e.com/?access_token=REMOVED&x=y",
		"https://e.com/cb#id_token=abc&state=1":         "https://e.com/cb#id_token=REMOVED&state=1",
		"https://e.com/?keyboard=1&monkey=2&tokenless=": "https://e.com/?keyboard=1&monkey=2&tokenless=",
	} {
		if got := cleanURL(in); got != want {
			t.Errorf("%s\n is %s\nnot %s", in, got, want)
		}
	}
}

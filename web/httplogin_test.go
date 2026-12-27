package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestChallenges(t *testing.T) {
	got := challenges([]string{`Negotiate, Basic realm="a \"b\", c", charset=UTF-8 , Digest realm=r, nonce = "n==", qop="auth,auth-int"`, `Bearer`})
	want := []challenge{{"negotiate", map[string]string{}}, {"basic", map[string]string{"realm": `a "b", c`, "charset": "UTF-8"}},
		{"digest", map[string]string{"realm": "r", "nonce": "n==", "qop": "auth,auth-int"}}, {"bearer", map[string]string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	challenges([]string{`= , "`, `Basic realm="unended`, `Basic realm=`}) // (doesn't hang)
}

// RFC 7616's own examples (3.9.1), and RFC 2617's.
func TestDigestAnswer(t *testing.T) {
	d := &digestState{realm: "http-auth@example.org", nonce: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v",
		opaque: "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS", alg: "MD5", auth: true, n: 1}
	const cn = "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ"
	if a := d.answer("Mufasa", "Circle of Life", "GET", "/dir/index.html", cn); !strings.Contains(a, `response="8ca523f5e9506fed4657c9700eebdbec"`) {
		t.Error("MD5:", a)
	}
	d.alg = "SHA-256"
	if a := d.answer("Mufasa", "Circle of Life", "GET", "/dir/index.html", cn); !strings.Contains(a, `response="753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1"`) {
		t.Error("SHA-256:", a)
	}
}

// loginSite is a server with folders that want a login: /basic/,
// /digest/ and /other/ (another realm's).
func loginSite(t *testing.T) (*httptest.Server, *atomic.Int32) {
	var refused atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		no := func(h string) {
			refused.Add(1)
			w.Header().Set("WWW-Authenticate", h)
			w.WriteHeader(401)
			io.WriteString(w, "refused")
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/basic/"), strings.HasPrefix(r.URL.Path, "/other/"):
			realm := r.URL.Path[1:6]
			if u, p, _ := r.BasicAuth(); u != "ann" || p != realm {
				no(`Basic realm="` + realm + `"`)
				return
			}
		case strings.HasPrefix(r.URL.Path, "/digest/"):
			cs := challenges(r.Header.Values("Authorization"))
			if len(cs) != 1 || cs[0].scheme != "digest" {
				no(`Digest realm="d", nonce="n1", qop="auth", algorithm=MD5`)
				return
			}
			p := cs[0].params
			d := &digestState{realm: "d", nonce: p["nonce"], alg: "MD5", auth: true}
			if p["nonce"] == "n1" && p["nc"] == "00000003" {
				no(`Digest realm="d", nonce="n2", qop="auth", algorithm=MD5, stale=true`)
				return
			}
			for range 9 {
				if d.n++; strings.Contains(d.answer("ann", "digest", r.Method, r.URL.RequestURI(), p["cnonce"]), `response="`+p["response"]+`"`) && p["uri"] == r.URL.RequestURI() {
					b, _ := io.ReadAll(r.Body)
					io.WriteString(w, "in "+string(b))
					return
				}
			}
			no(`Digest realm="d", nonce="n1", qop="auth", algorithm=MD5`)
			return
		case r.URL.Path == "/to":
			http.Redirect(w, r, "/basic/x", 302)
			return
		}
		b, _ := io.ReadAll(r.Body)
		io.WriteString(w, "in "+string(b)+r.Header.Get("Authorization")[:min(5, len(r.Header.Get("Authorization")))])
	}))
	t.Cleanup(srv.Close)
	return srv, &refused
}

func TestHTTPLogin(t *testing.T) {
	srv, refused := loginSite(t)
	var mu sync.Mutex
	var asks []LoginAsk
	var give []string // the passwords to give, in turn; "" no
	f := &NetFetcher{Logins: NewLogins(), Login: func(_ context.Context, a LoginAsk) (string, string, bool) {
		mu.Lock()
		defer mu.Unlock()
		asks = append(asks, a)
		if len(give) == 0 {
			return "", "", false
		}
		p := give[0]
		give = give[1:]
		return "ann", p, p != ""
	}}
	page, _ := url.Parse(srv.URL + "/page")
	else1, _ := url.Parse("https://elsewhere.example/")
	get := func(what, path, dest string, from *url.URL, status int, body string, asked, no int) {
		t.Helper()
		mu.Lock()
		asks = nil
		mu.Unlock()
		refused.Store(0)
		u, _ := url.Parse(srv.URL + path)
		resp, err := f.Fetch(context.Background(), &Request{URL: u, Dest: dest, Initiator: from})
		if err != nil {
			t.Errorf("%s: %v", what, err)
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Status != status || string(b) != body || len(asks) != asked || int(refused.Load()) != no {
			t.Errorf("%s: %d %q, %d asked, %d refused", what, resp.Status, b, len(asks), refused.Load())
		}
	}
	get("turned down", "/basic/a", "document", nil, 401, "refused", 1, 1)
	get("a picture, soon after", "/basic/a.png", "image", page, 401, "refused", 0, 1)
	get("another site's picture", "/basic/a.png", "image", else1, 401, "refused", 0, 1)
	give = []string{"wrong", "basic"}
	get("wrong, then right", "/basic/a", "document", nil, 200, "in Basic", 2, 2)
	if a := asks[1]; !a.Again || a.User != "ann" || a.Realm != "basic" || !a.Plain || asks[0].Again {
		t.Errorf("asked %+v", asks)
	}
	get("known", "/basic/deeper/b", "image", page, 200, "in Basic", 0, 0)
	get("not sent elsewhere", "/open", "document", nil, 200, "in ", 0, 0)
	get("redirected", "/to", "document", nil, 200, "in Basic", 0, 0)
	give = []string{"other"}
	get("another realm", "/other/a", "document", nil, 200, "in Basic", 1, 1)
	get("the first still", "/basic/c", "document", nil, 200, "in Basic", 0, 0)
	give = []string{"digest"}
	get("digest", "/digest/a?q=1", "document", nil, 200, "in ", 1, 1)
	get("digest known", "/digest/b", "document", nil, 200, "in ", 0, 0)
	get("digest stale", "/digest/b", "document", nil, 200, "in ", 0, 1)

	// a form's body goes again
	f.Logins.Clear()
	give = []string{"digest"}
	u, _ := url.Parse(srv.URL + "/digest/form")
	resp, err := f.Fetch(context.Background(), &Request{URL: u, Dest: "document", Method: "POST", Body: strings.NewReader("a=b")})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(resp.Body); string(b) != "in a=b" {
		t.Errorf("posted: %q", b)
	}
	resp.Body.Close()

	// the address's own, unasked
	f.Logins.Clear()
	asks = nil
	u.User = url.UserPassword("ann", "digest")
	if resp, err = f.Fetch(context.Background(), &Request{URL: u, Dest: "document"}); err != nil || resp.Status != 200 || len(asks) > 0 {
		t.Errorf("in the address: %v %v, %d asked", resp, err, len(asks))
	}
	resp.Body.Close()
}

// Several at once are asked about once.
func TestHTTPLoginOnce(t *testing.T) {
	srv, _ := loginSite(t)
	var asked atomic.Int32
	f := &NetFetcher{Logins: NewLogins(), Login: func(context.Context, LoginAsk) (string, string, bool) {
		asked.Add(1)
		time.Sleep(100 * time.Millisecond)
		return "ann", "basic", true
	}}
	u, _ := url.Parse(srv.URL + "/basic/x")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			resp, err := f.Fetch(context.Background(), &Request{URL: u, Dest: "image", Initiator: u})
			if err != nil || resp.Status != 200 {
				t.Errorf("%v %v", resp, err)
				return
			}
			resp.Body.Close()
		})
	}
	wg.Wait()
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times", n)
	}
}

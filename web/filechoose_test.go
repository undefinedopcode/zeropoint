package web

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// fakeChooser answers with paths, and keeps what it was asked.
type fakeChooser struct {
	paths atomic.Pointer[[]string]
	asked chan FileAsk
}

func newChooser() *fakeChooser { return &fakeChooser{asked: make(chan FileAsk, 20)} }

func (f *fakeChooser) will(paths ...string) { f.paths.Store(&paths) }

func (f *fakeChooser) choose(ctx context.Context, a FileAsk) []string {
	f.asked <- a
	return *f.paths.Load()
}

func (f *fakeChooser) last(t *testing.T) FileAsk {
	t.Helper()
	select {
	case a := <-f.asked:
		return a
	case <-time.After(5 * time.Second):
		t.Fatal("not asked")
	}
	return FileAsk{}
}

func writeFile(t *testing.T, p, s string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFileInput(t *testing.T) {
	dir := t.TempDir()
	a, b := writeFile(t, filepath.Join(dir, "a.txt"), "hello"), writeFile(t, filepath.Join(dir, "b.png"), "png!")
	writeFile(t, filepath.Join(dir, "tree", "x.txt"), "x")
	writeFile(t, filepath.Join(dir, "tree", "sub", "y.txt"), "y")
	os.Symlink(a, filepath.Join(dir, "tree", "link.txt"))
	ch := newChooser()
	z := scripted(t, onePage(`<form id=f><input type=file id=i name=up accept="image/*,.TXT , nonsense" multiple required></form>
<script>var log=[]; for (const k of ["input","change","cancel"]) document.addEventListener(k, e => log.push(k+":"+e.isTrusted+":"+[...e.target.files].map(f=>f.name)));</script>`),
		"https://e.com/", func(o *ZeroOptions) { o.ChooseFiles = ch.choose })

	// Not without the user's doing.
	ch.will(a, b)
	eval(t, z, `i.click()`)
	if len(ch.asked) != 0 {
		t.Fatal("asked without activation")
	}
	z.userActivated()
	eval(t, z, `i.click()`)
	waitJS(t, z, `log.length == 2`)
	want := FileAsk{Page: "https://e.com", Multiple: true, Kinds: []FileKind{{Types: []string{"image/*", ".txt"}}}}
	if got := ch.last(t); !reflect.DeepEqual(got, want) {
		t.Errorf("asked %+v", got)
	}
	for _, c := range [][2]string{
		{`log.join()`, "input:true:a.txt,b.png,change:true:a.txt,b.png"},
		{`[i.value, i.files.length, i.files[1].type, i.files[0].size, i.checkValidity(), i.files[0].webkitRelativePath === ""].join()`, `C:\fakepath\a.txt,2,image/png,5,true,true`},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	eval(t, z, `var r = []; (async () => {
		const f = i.files[0];
		r.push(await f.text(), await f.slice(1, -1).text(), await f.slice(1, 4).slice(1).text(), new TextDecoder().decode(await new Response(f.stream()).arrayBuffer()));
		r.push(await new Blob(["<", f, ">"]).text(), await structuredClone(f).text(), await new Response(new FormData(document.forms.f)).text());
		const fr = new FileReader(); fr.onload = () => { r.push(fr.result); r.done = 1 }; fr.readAsDataURL(f);
	})()`)
	waitJS(t, z, `!!r.done`)
	if got := eval(t, z, `r.slice(0, 6).join() + "," + r[7]`); got != "hello,ell,ll,hello,<hello>,hello,data:text/plain;base64,aGVsbG8=" {
		t.Errorf("read %q", got)
	}
	if got := eval(t, z, `String(/filename="b.png"\r\nContent-Type: image\/png\r\n\r\npng!/.test(r[6]))`); got != "true" {
		t.Errorf("form data %q", eval(t, z, `r[6]`))
	}

	// The same again, or none: cancel.
	eval(t, z, `log = []; i.click()`)
	waitJS(t, z, `log.length == 1`)
	ch.will()
	eval(t, z, `i.click()`)
	waitJS(t, z, `log.length == 2`)
	if got := eval(t, z, `log.join()`); got != "cancel:true:a.txt,b.png,cancel:true:a.txt,b.png" {
		t.Errorf("cancelled: %q", got)
	}

	// A file changed since can't be read.
	writeFile(t, a, "changed!")
	eval(t, z, `r = []; i.files[0].text().catch(e => r.push(e.name)); var fr = new FileReader(); fr.onerror = () => r.push(fr.error.name); fr.readAsText(i.files[0])`)
	waitJS(t, z, `r.length == 2`)
	if got := eval(t, z, `r.join()`); got != "NotReadableError,NotReadableError" {
		t.Errorf("changed: %q", got)
	}

	// Reset, and one out of the document, of a folder.
	if got := eval(t, z, `f.reset(); [i.files.length, i.value, i.checkValidity()].join()`); got != "0,,false" {
		t.Errorf("reset: %q", got)
	}
	ch.will(filepath.Join(dir, "tree"))
	eval(t, z, `var d = document.createElement("input"); d.type = "file"; d.webkitdirectory = true; r = []; d.onchange = () => r.push(...[...d.files].map(f => f.webkitRelativePath)); d.showPicker()`)
	waitJS(t, z, `!!r.length`)
	if got := eval(t, z, `r.join()`); got != "tree/sub/y.txt,tree/x.txt" {
		t.Errorf("folder: %q", got)
	}
}

// A form's files go with it: with scripts and without.
func TestFileSubmit(t *testing.T) {
	p := writeFile(t, filepath.Join(t.TempDir(), `a "q".txt`), "body")
	got := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "POST" {
			_, ps, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, ps["boundary"])
			var out []string
			for {
				part, err := mr.NextPart()
				if err != nil {
					break
				}
				b, _ := io.ReadAll(part)
				_, dp, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
				fn, isFile := dp["filename"]
				if !isFile {
					fn = "-"
				}
				out = append(out, strings.Join([]string{part.FormName(), fn, part.Header.Get("Content-Type"), string(b)}, ":"))
			}
			got <- strings.Join(out, "|")
			return
		}
		io.WriteString(w, `<body style="margin:0"><form method=post action=/up enctype=multipart/form-data><input type=file name=up><input type=file name=none><input name=t value=v><button id=b>go</button></form>`+
			`<script>document.forms[0].addEventListener("formdata", e => e.formData.append("x", "a\nb"))</script>`)
	}))
	defer srv.Close()
	for _, scripts := range []bool{true, false} {
		ch := newChooser()
		ch.will(p)
		z := NewZero(ZeroOptions{Scripts: scripts, ChooseFiles: ch.choose})
		defer z.Close()
		z.Load(srv.URL)
		z.WaitLoaded(5 * time.Second)
		z.Settle(testText, 800, 600, 2*time.Second)
		var in *zfield
		for _, f := range z.form.fields {
			if f.name == "up" {
				in = f
			}
		}
		z.fieldEvent(zp.Click{ID: in.id})
		ch.last(t)
		for end := time.Now().Add(5 * time.Second); len(z.cur.chosen) == 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("nothing chosen")
			}
			z.Settle(testText, 800, 600, 20*time.Millisecond)
		}
		for _, f := range z.form.fields {
			if f.kind == fieldSubmit {
				z.submit(f, f)
			}
		}
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		want := `up:a "q".txt:text/plain:body|none::application/octet-stream:|t:-::v`
		if scripts {
			want += "|x:-::a\r\nb"
		}
		select {
		case s := <-got:
			if s = strings.ReplaceAll(s, "%22", `"`); s != want {
				t.Errorf("scripts %v: sent %q, want %q", scripts, s, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("not sent")
		}
	}
}

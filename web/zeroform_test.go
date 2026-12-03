package web

import (
	"context"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

func formDoc(t *testing.T, src string) (*Zero, *zform) {
	t.Helper()
	z := NewZero(ZeroOptions{})
	u, _ := url.Parse("https://e.com/dir/page.html")
	d, err := z.parse(context.Background(), strings.NewReader(src), u, "text/html", "", 800, 600, false)
	if err != nil {
		t.Fatal(err)
	}
	z.cur = d
	z.form = parseForm(d)
	return z, z.form
}

func field(fm *zform, name string) *zfield {
	for _, f := range fm.fields {
		if f.name == name {
			return f
		}
	}
	return nil
}

const testForm = `<form id="f" action="search?old=1#frag">
<input name="q" value="go lang">
<input type="password" name="pw" value="s3">
<input type="checkbox" name="c1" checked><input type="checkbox" name="c2" value="yes">
<input type="radio" name="r" value="a" checked><input type="radio" name="r" value="b">
<select name="s"><option>One<option selected value="2">Two</select>
<select name="m" multiple><option selected>A<option>B<option selected>C</select>
<textarea name="t">
line one
line two</textarea>
<input type="hidden" name="h" value="hid">
<input type="range" name="rg" min="0" max="10">
<input name="dis" value="x" disabled>
<input type="submit" name="go" value="Go"><input type="submit" name="alt" value="Alt" formmethod="post">
<input type="reset">
</form><input name="outside" form="f" value="o"><input name="stray" value="no">`

func TestFormGet(t *testing.T) {
	_, fm := formDoc(t, testForm)
	u, post, ok := fm.submission(field(fm, "q"), nil)
	if !ok || post != nil {
		t.Fatalf("submission: %v %v", ok, post)
	}
	want := "q=go+lang&pw=s3&c1=on&r=a&s=2&m=A&m=C&t=line+one%0D%0Aline+two&h=hid&rg=5&go=Go&outside=o"
	if u.String() != "https://e.com/dir/search?"+want {
		t.Errorf("GET:\n got %s\nwant https://e.com/dir/search?%s", u, want)
	}
	// Changed values; Enter's default button is the first.
	v := fm.value(field(fm, "q"))
	v.text = "a&b"
	fm.value(field(fm, "c2")).checked = true
	fm.pick(fm.fields[5]) // radio b
	fm.value(field(fm, "s")).choice = "One"
	u, _, _ = fm.submission(field(fm, "q"), nil)
	q := u.Query()
	if q.Get("q") != "a&b" || q.Get("c2") != "yes" || q.Get("r") != "b" || q.Get("s") != "One" {
		t.Errorf("changed values: %s", u.RawQuery)
	}
	fm.reset(field(fm, "q").form)
	if fm.value(field(fm, "q")).text != "go lang" {
		t.Error("reset")
	}
}

func TestFormPost(t *testing.T) {
	_, fm := formDoc(t, testForm)
	alt := field(fm, "alt")
	u, post, ok := fm.submission(field(fm, "q"), alt)
	if !ok || post == nil {
		t.Fatal("formmethod=post didn't post")
	}
	if u.RawQuery != "old=1" || u.Fragment != "" {
		t.Errorf("POST URL %s", u)
	}
	if post.ctype != "application/x-www-form-urlencoded" || !strings.Contains(string(post.body), "alt=Alt") ||
		strings.Contains(string(post.body), "go=Go") {
		t.Errorf("POST %s: %s", post.ctype, post.body)
	}
	_, fm = formDoc(t, `<form method=post enctype="multipart/form-data" action="/up"><input name="a" value="1"><textarea name="b">x
y</textarea></form>`)
	_, post, _ = fm.submission(field(fm, "a"), nil)
	_, params, err := mime.ParseMediaType(post.ctype)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(strings.NewReader(string(post.body)), params["boundary"])
	got := map[string]string{}
	for {
		p, err := r.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		got[p.FormName()] = string(b)
	}
	if got["a"] != "1" || got["b"] != "x\r\ny" {
		t.Errorf("multipart: %v", got)
	}
	_, fm = formDoc(t, `<form method=post enctype="text/plain"><input name="a" value="1 2"></form>`)
	_, post, _ = fm.submission(field(fm, "a"), nil)
	if string(post.body) != "a=1 2\r\n" || post.ctype != "text/plain" {
		t.Errorf("text/plain: %q", post.body)
	}
	// javascript: actions go nowhere.
	_, fm = formDoc(t, `<form action="javascript:void(0)"><input name="a"></form>`)
	if _, _, ok := fm.submission(field(fm, "a"), nil); ok {
		t.Error("javascript: action submitted")
	}
}

func TestFormEvents(t *testing.T) {
	z, fm := formDoc(t, testForm)
	ev := func(e zp.Event) { z.ControlEvent(e) }
	c2, s, m, pw := field(fm, "c2"), field(fm, "s"), field(fm, "m"), field(fm, "pw")
	gen := fm.gen
	ev(zp.Toggled{ID: c2.id, On: true})
	ev(zp.Selected{ID: s.id, Value: "One"})
	ev(zp.Selected{ID: m.id, Value: "B"})
	ev(zp.Selected{ID: m.id, Value: "A"})
	ev(zp.TextChanged{ID: pw.id, Text: "new"})
	ev(zp.Selected{ID: fm.fields[5].id, Value: "on"})
	if fm.gen == gen {
		t.Error("changes don't rebuild the controls")
	}
	ev(zp.TextChanged{ID: field(fm, "dis").id, Text: "typed"}) // disabled
	u, _, _ := fm.submission(c2, nil)
	q := u.Query()
	if q.Get("c2") != "yes" || q.Get("s") != "One" || strings.Join(q["m"], ",") != "B,C" || q.Get("pw") != "new" ||
		q.Get("r") != "b" || q.Has("dis") {
		t.Errorf("after events: %s", u.RawQuery)
	}
	// Disabled fields aren't sent, and the stray one outside isn't either.
	if q.Has("stray") {
		t.Error("a field outside the form was sent")
	}
}

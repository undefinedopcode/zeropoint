package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

// Spans are put in one another, and those not the page's thread's aside.
func TestRecordingNest(t *testing.T) {
	t0 := time.Now()
	at := func(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }
	sp := func(kind string, from, took int) Span {
		return Span{Kind: kind, Start: at(from), Dur: time.Duration(took) * time.Millisecond}
	}
	r := &Recording{Start: t0, Took: time.Second, Spans: []Span{
		sp("forced style", 20, 5), sp("forced layout", 25, 10), sp("task", 10, 40), sp("paint", 50, 20), sp("parse", 0, 500), sp("task", 200, 30),
	}}
	r.nest()
	got := map[string]time.Duration{}
	for _, k := range r.Kinds() {
		got[k.Kind] = k.Self / time.Millisecond
	}
	for k, want := range map[string]time.Duration{"task": 55, "forced style": 5, "forced layout": 10, "paint": 20, "parse": 0} {
		if got[k] != want {
			t.Errorf("%s: %d ms, not %d", k, got[k], want)
		}
	}
	if l := r.Long(); len(l) != 1 || l[0].Dur != 60*time.Millisecond || l[0].Parts[0].Kind != "task" {
		t.Errorf("long stretches: %+v", l)
	}
	if f := r.ForcedLayouts(); len(f) != 1 || f[0].Count != 1 || f[0].Total != 15*time.Millisecond {
		t.Errorf("forced: %+v", f)
	}
}

// A page recorded: its busy script's function, the layouts it forced and
// where, in a trace without the secrets of its address.
func TestRecordPage(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": `<!doctype html><p id=p>text</p><script src="/app.js?token=urlsecret"></script>`,
		"https://a.test/app.js?token=urlsecret": `function churn() {
	var p = document.getElementById("p"), end = performance.now() + 150, n = 0;
	while (performance.now() < end) { p.style.width = (100 + n++ % 50) + "px"; p.offsetHeight; }
	return n;
}
window.go = () => setTimeout(() => { window.done = String(churn()); }, 0);`}}, "https://a.test/")
	if len(z.tl.spans) != 0 {
		t.Error("recorded before it was asked to")
	}
	z.StartRecording()
	if _, on := z.Recording(); !on {
		t.Fatal("not recording")
	}
	eval(t, z, `go()`)
	waitEval(t, z, `window.done || ""`)
	z.StopRecording()
	r := z.LastRecording()
	if r == nil {
		t.Fatal("no recording")
	}
	f := r.ForcedLayouts()
	if len(f) == 0 || !strings.Contains(f[0].Where, "app.js") || !strings.Contains(f[0].Where, ":3:") || f[0].Count < 2 {
		t.Errorf("forced: %+v", f)
	}
	if l := r.Long(); len(l) == 0 || l[0].Dur < 100*time.Millisecond {
		t.Errorf("long: %+v", l)
	}
	found := false
	for _, fn := range r.Funcs {
		found = found || fn.Name == "churn" && fn.Total > 20*time.Millisecond
	}
	if r.Funcs != nil && !found { // (nil: another test was sampling)
		t.Errorf("churn isn't in %+v", r.Funcs)
	}
	var b bytes.Buffer
	if err := z.SaveTrace(&b, TraceOptions{}); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	pf, err := zr.Open("performance.json")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(pf)
	var got struct{ TraceEvents []map[string]any }
	if json.Unmarshal(data, &got) != nil || len(got.TraceEvents) < 5 {
		t.Errorf("%d events", len(got.TraceEvents))
	}
	if strings.Contains(string(data), "urlsecret") {
		t.Error("a secret's in it")
	}
	if len(z.tl.spans) != 0 || z.tl.recording() {
		t.Error("still recording")
	}
}

package web

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// testRecognizer hears a phrase for each quarter second of sound
// ("heard 1", "heard 2"…), noting what it's asked; it doesn't know
// "xx", and fails for "fail".
type testRecognizer struct {
	mu   sync.Mutex
	reqs []string
}

func (r *testRecognizer) Available(lang string) bool { return lang != "xx" }

func (r *testRecognizer) Recognize(ctx context.Context, req RecognitionRequest, audio <-chan []float32, phrase func(string)) error {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Lang+":"+strings.Join(req.Phrases, "|"))
	r.mu.Unlock()
	if req.Lang == "fail" {
		return errors.New("no")
	}
	got, said := 0, 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case pcm, ok := <-audio:
			if !ok {
				return nil
			}
			got += len(pcm)
			for got >= (said+1)*recognitionRate/4 {
				said++
				phrase(fmt.Sprint("heard ", said))
			}
		}
	}
}

func recPage(t *testing.T, rec SpeechRecognizer, perms *testPerms, u string) *Zero {
	t.Helper()
	return scripted(t, onePage(`<!doctype html><script>var log = [], out = {};
function watch(r) {
  ["start", "audiostart", "soundstart", "speechstart", "speechend", "soundend", "audioend", "end", "nomatch"].forEach(function (k) { r.addEventListener(k, function (e) { log.push(k + (e.isTrusted ? "" : "!")); }); });
  r.onerror = function (e) { log.push("error=" + e.error); };
  r.onresult = function (e) { log.push("result " + e.resultIndex + "/" + e.results.length + ":" + e.results[e.resultIndex][0].transcript + ":" + e.results.item(e.resultIndex).isFinal + ":" + e.results[e.resultIndex].length); };
  return r;
}
</script>`), u, func(o *ZeroOptions) {
		o.Recognizer, o.Capture = rec, FakeCaptureDevices()
		if perms != nil {
			o.Permissions = perms
		}
	})
}

// A page recognizes what the microphone hears, once it's allowed: one
// phrase, then it stops; continuously, each phrase (the results so far
// in each event) until it's stopped, with the page's phrases; a track's
// sound. Aborting, a language not known, a recognizer failing and
// permission refused are errors; a recognition can't start twice.
func TestSpeechRecognition(t *testing.T) {
	rec := &testRecognizer{}
	perms := &testPerms{states: map[string]string{}, answer: true}
	z := recPage(t, rec, perms, "https://e.com/")
	eval(t, z, `var r = watch(new SpeechRecognition()); r.lang = "en-GB"; r.start();
try { r.start(); } catch (e) { out.twice = e.name; }`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `log.join() + " " + out.twice`); got != "start,audiostart,soundstart,speechstart,result 0/1:heard 1:true:1,speechend,soundend,audioend,end InvalidStateError" {
		t.Errorf("one phrase: %s", got)
	}
	perms.mu.Lock()
	asked := strings.Join(perms.asked, ";")
	perms.mu.Unlock()
	if asked != "https://e.com microphone" {
		t.Errorf("asked %q", asked)
	}

	eval(t, z, `log = []; r.continuous = true; r.lang = "";
r.phrases = [new SpeechRecognitionPhrase("zeropoint"), new SpeechRecognitionPhrase("Puddle Jumper", 2)];
r.addEventListener("result", function (e) { if (e.results.length === 3) r.stop(); });
r.start();`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `log.slice(0, 7).join() + " … " + log.slice(-4).join()`); !strings.HasPrefix(got, "start,audiostart,soundstart,speechstart,result 0/1:heard 1:true:1,result 1/2:heard 2:true:1,result 2/3:heard 3:true:1 … ") || !strings.HasSuffix(got, "speechend,soundend,audioend,end") {
		t.Errorf("continuous: %s", got)
	}

	eval(t, z, `log = []; r.continuous = false; r.phrases = []; r.onstart = function () { r.abort(); }; r.start();`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `log.join()`); got != "start,error=aborted,end" {
		t.Errorf("abort: %s", got)
	}
	eval(t, z, `log = []; r.onstart = null; r.lang = "xx"; r.start();`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	eval(t, z, `out.xx = log.join(); log = []; r.lang = "fail"; r.start();`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `out.xx + " " + log.join()`); got != "error=language-not-supported,end start,audiostart,error=network,audioend,end" {
		t.Errorf("unknown, failing: %s", got)
	}

	// (a track's sound: the fake microphone's, by getUserMedia)
	eval(t, z, `log = []; r.lang = "";
navigator.mediaDevices.getUserMedia({audio: true}).then(function (s) { out.track = s.getAudioTracks()[0]; r.start(out.track); });`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `log.join()`); !strings.Contains(got, "result 0/1:heard 1") || !strings.HasSuffix(got, ",end") {
		t.Errorf("a track: %s", got)
	}
	rec.mu.Lock()
	reqs := strings.Join(rec.reqs, ",")
	rec.mu.Unlock()
	if reqs != "en-GB:,:zeropoint|Puddle Jumper,fail:,:" {
		t.Errorf("asked to recognize %q", reqs)
	}

	if got := eval(t, z, `var o2 = [];
try { r.start(new MediaStreamTrack()); } catch (e) { o2.push(e.name); }
try { new SpeechRecognitionPhrase(""); } catch (e) { o2.push(e.name); }
try { new SpeechRecognitionErrorEvent("error", {}); } catch (e) { o2.push(e.name); }
o2.push(new SpeechRecognitionErrorEvent("error", {error: "network", message: "m"}).message);
try { new SpeechRecognitionEvent("result", {}); } catch (e) { o2.push(e.name); }
var gl = new webkitSpeechGrammarList(); gl.addFromString("x", 0.5);
o2.push(gl.length, gl[0].weight, gl.item(1) === null ? "" : "?", gl[1] === undefined ? "" : "?", webkitSpeechRecognition === SpeechRecognition, r.maxAlternatives, r.grammars.length);
Promise.all([SpeechRecognition.available({langs: ["en-US"], processLocally: true}), SpeechRecognition.available({langs: ["en", "xx"]}),
  SpeechRecognition.install({langs: ["xx"]}), SpeechRecognition.available({langs: [""]}).catch(function (e) { return e.name; })]).then(function (a) { out.avail = a.join(); });
o2.join();`); got != "TypeError,SyntaxError,TypeError,m,TypeError,1,0.5,,,true,1,0" {
		t.Errorf("IDL: %s", got)
	}
	waitFor(t, z, `!!out.avail`)
	if got := eval(t, z, `out.avail`); got != "available,unavailable,false,SyntaxError" {
		t.Errorf("available: %s", got)
	}

	// (refused the microphone)
	perms2 := &testPerms{states: map[string]string{"microphone": "denied"}}
	z = recPage(t, rec, perms2, "https://e.com/")
	eval(t, z, `watch(new SpeechRecognition()).start();`)
	waitFor(t, z, `log.indexOf("end") >= 0`)
	if got := eval(t, z, `log.join()`); got != "error=not-allowed,end" {
		t.Errorf("refused: %s", got)
	}
	// (not a secure context; no recognizer)
	z = recPage(t, rec, perms2, "http://e.com/")
	z2 := recPage(t, nil, perms2, "https://e.com/")
	if got := eval(t, z, `typeof SpeechRecognition + typeof webkitSpeechRecognition`) + eval(t, z2, `typeof SpeechRecognition + typeof SpeechGrammarList`); got != "undefinedundefinedundefinedundefined" {
		t.Errorf("not offered: %s", got)
	}
}

// Whisper finds a go-whisper server's model that transcribes, sends it
// the sound as 16-bit samples at 16 kHz over its WebSocket, with the
// language and phrases, and hears its segments.
func TestWhisper(t *testing.T) {
	var mu sync.Mutex
	var query string
	var samples int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/model", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"count":3,"body":[{"id":"ggml-tiny.en","capabilities":["transcribe"],"languages":["en"]},
{"id":"Kokoro-82M-F32","capabilities":["speak"],"path":"k"},{"id":"ggml-base","capabilities":["transcribe","translate"],"languages":["en","fr"],"path":"ggerganov/whisper.cpp/ggml-base","pulled_at":"2026-12-01T00:00:00Z"}]}`)
	})
	mux.Handle("GET /api/transcribe", websocket.Handler(func(c *websocket.Conn) {
		mu.Lock()
		query = c.Request().URL.RawQuery
		mu.Unlock()
		send := func(ev string, data any) {
			b, _ := json.Marshal(map[string]any{"event": ev, "data": data})
			websocket.Message.Send(c, string(b))
		}
		send("task", map[string]any{"id": "1"})
		got := 0
		for {
			var b []byte
			if err := websocket.Message.Receive(c, &b); err != nil {
				return
			}
			if len(b) == 0 {
				break
			}
			for i := 0; i+1 < len(b); i += 2 {
				if v := int16(binary.LittleEndian.Uint16(b[i:])); v > 16000 || v < -16000 {
					t.Errorf("a sample %d", v)
					return
				}
			}
			got += len(b) / 2
			if got >= recognitionRate && got-len(b)/2 < recognitionRate {
				send("segment", map[string]any{"id": 0, "start": 0, "end": 1, "text": " Hello there. "})
			}
		}
		mu.Lock()
		samples = got
		mu.Unlock()
		send("segment", map[string]any{"id": 1, "start": 1, "end": 2, "text": " The rest."})
		send("done", map[string]any{"text": "Hello there. The rest."})
	}))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv("GOWHISPER_ADDR", strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("GOWHISPER_MODEL", "")
	w := FindWhisper(2 * time.Second)
	if w == nil || w.Model != "ggml-base" || !w.Available("fr-CA") || w.Available("de") || !w.Available("") {
		t.Fatalf("found %+v", w)
	}
	audio := make(chan []float32)
	var heard []string
	done := make(chan error)
	go func() {
		done <- w.Recognize(context.Background(), RecognitionRequest{Lang: "en-GB", Phrases: []string{"zeropoint", "PJ"}}, audio, func(s string) { heard = append(heard, s) })
	}()
	for range 30 {
		pcm := make([]float32, 800)
		for i := range pcm {
			pcm[i] = 0.25 * float32(i%2*2-1)
		}
		audio <- pcm
	}
	close(audio)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(heard, "|") != "Hello there.|The rest." || samples != 24000 || query != "language=en&model=ggml-base&prompt=zeropoint%2C+PJ" {
		t.Errorf("heard %q, %d samples, %s", heard, samples, query)
	}
	// (nothing there)
	t.Setenv("GOWHISPER_ADDR", "127.0.0.1:1")
	if FindWhisper(time.Second) != nil {
		t.Error("found a server that isn't there")
	}
}

// With ZP_REAL_WHISPER=1, a go-whisper server (as FindWhisper finds it)
// recognizes what Piper says (made and heard in memory: nothing's
// played).
func TestWhisperReal(t *testing.T) {
	if os.Getenv("ZP_REAL_WHISPER") != "1" {
		t.Skip("ZP_REAL_WHISPER not set")
	}
	w := FindWhisper(5 * time.Second)
	if w == nil {
		t.Fatal("no go-whisper server, or no model that transcribes")
	}
	sp := SystemSpeech()
	if sp == nil {
		t.Skip("no Piper")
	}
	var voice string
	for _, v := range sp.Voices() {
		if v.Lang == "en-US" {
			voice = v.URI
			break
		}
	}
	pcm, rate, err := sp.Synthesize(context.Background(), "The quick brown fox jumps over the lazy dog.", voice, 1)
	if err != nil {
		t.Fatal(err)
	}
	// (at 16 kHz, then a second's quiet: a pause ends a segment)
	n := len(pcm) * recognitionRate / rate
	in := make([]float32, n+recognitionRate)
	for i := range n {
		in[i] = pcm[min(len(pcm)-1, i*rate/recognitionRate)]
	}
	audio := make(chan []float32)
	go func() {
		for i := 0; i < len(in); i += 1600 {
			audio <- in[i:min(len(in), i+1600)]
		}
		close(audio)
	}()
	var heard []string
	start := time.Now()
	if err := w.Recognize(context.Background(), RecognitionRequest{Lang: "en-US"}, audio, func(s string) { heard = append(heard, s) }); err != nil {
		t.Fatal(err)
	}
	got := strings.ToLower(strings.Join(heard, " "))
	t.Logf("%s heard %q in %v", w.Model, heard, time.Since(start))
	if !strings.Contains(got, "quick brown fox") || !strings.Contains(got, "lazy dog") {
		t.Errorf("heard %q", heard)
	}
}

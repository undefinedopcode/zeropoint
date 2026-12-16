package web

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
)

// testSpeech speaks a tenth of a second of tone a character (none for
// "fail"), noting what it's asked.
type testSpeech struct {
	mu   sync.Mutex
	said []string
}

func (s *testSpeech) Voices() []SpeechVoice {
	return []SpeechVoice{{URI: "t:fr", Name: "Test French", Lang: "fr-FR", Local: true},
		{URI: "t:us", Name: "Test US", Lang: "en-US", Local: true}, {URI: "t:gb", Name: "Test GB", Lang: "en-GB", Local: true}}
}

func (s *testSpeech) Synthesize(ctx context.Context, text, voice string, rate float64) ([]float32, int, error) {
	s.mu.Lock()
	s.said = append(s.said, voice+":"+text)
	s.mu.Unlock()
	if text == "fail" {
		return nil, 0, errors.New("no")
	}
	return make([]float32, 1600*len(text)), 16000, nil
}

// A page lists the voices (the default its language's), speaks an
// utterance (start, then end, its elapsed time the sound's), in its
// voice or by its language, queues another behind it, and cancels;
// pause holds the queue until resume; a synthesizer's failure is an
// error event. The constructors take their dictionaries as the IDL has
// them.
func TestSpeechSynthesis(t *testing.T) {
	sp := &testSpeech{}
	z := scripted(t, onePage(`<!doctype html><script>var log = [];
function watch(u, name) {
  ["start", "end", "error", "pause", "resume"].forEach(function (k) {
    u.addEventListener(k, function (e) { log.push(name + ":" + k + (e.error ? "=" + e.error : "") + (k === "end" ? (e.elapsedTime > 150 ? ">150" : "=" + e.elapsedTime) : "") + (e.isTrusted ? "" : "!")); });
  });
  return u;
}
</script>`), "https://e.com/", func(o *ZeroOptions) { o.Speech, o.Autoplay = sp, true })
	if got := eval(t, z, `speechSynthesis.getVoices().map(function (v) { return v.name + (v.default ? "*" : "") + ":" + v.lang + ":" + v.localService; }).join() + " " + (speechSynthesis.getVoices()[0] === speechSynthesis.getVoices()[0]) + " " + speechSynthesis.speaking + speechSynthesis.pending + speechSynthesis.paused`); got != "Test French:fr-FR:true,Test US*:en-US:true,Test GB:en-GB:true true falsefalsefalse" {
		t.Errorf("voices: %s", got)
	}
	eval(t, z, `var a = watch(new SpeechSynthesisUtterance("ab"), "a"), b = watch(new SpeechSynthesisUtterance("cde"), "b");
b.voice = speechSynthesis.getVoices()[2];
speechSynthesis.speak(a); speechSynthesis.speak(b);
var state = speechSynthesis.speaking + ":" + speechSynthesis.pending;`)
	waitFor(t, z, `log.length >= 4`)
	if got := eval(t, z, `state + " " + log.join()`); got != "true:true a:start,a:end>150,b:start,b:end>150" {
		t.Errorf("two: %s", got)
	}
	eval(t, z, `log = []; var c = watch(new SpeechSynthesisUtterance("fghij"), "c"), d = watch(new SpeechSynthesisUtterance("k"), "d"), f = watch(new SpeechSynthesisUtterance("fail"), "f");
c.lang = "fr"; c.onstart = function () { speechSynthesis.cancel(); };
speechSynthesis.speak(c); speechSynthesis.speak(d);`)
	waitFor(t, z, `log.length >= 3`)
	if got := eval(t, z, `log.join() + " " + speechSynthesis.speaking`); got != "c:start,c:error=interrupted,d:error=canceled false" {
		t.Errorf("cancel: %s", got)
	}
	eval(t, z, `log = []; speechSynthesis.pause(); speechSynthesis.speak(f); speechSynthesis.speak(d);
setTimeout(function () { log.push("paused:" + speechSynthesis.paused + ":" + speechSynthesis.speaking); speechSynthesis.resume(); }, 100);`)
	waitFor(t, z, `log.length >= 4`)
	if got := eval(t, z, `log.join()`); got != "paused:true:false,f:error=synthesis-failed,d:start,d:end=100" {
		t.Errorf("pause, fail: %s", got)
	}
	sp.mu.Lock()
	said := strings.Join(sp.said, ",")
	sp.mu.Unlock()
	if said != "t:us:ab,t:gb:cde,t:fr:fghij,t:us:fail,t:us:k" {
		t.Errorf("said: %s", said)
	}
	if got := eval(t, z, `var out = [];
[[], ["x"], ["x", {}], ["x", {utterance: 1}]].forEach(function (a) { try { new SpeechSynthesisEvent(...a); out.push("ok"); } catch (e) { out.push(e.name); } });
var u = new SpeechSynthesisUtterance(null), e = new SpeechSynthesisEvent("x", {utterance: u, charIndex: 5, elapsedTime: 2.5, name: "n"});
out.push(u.text, u.lang === "" && u.voice === null && u.volume === 1 && u.rate === 1 && u.pitch === 1, new SpeechSynthesisUtterance(undefined).text === "");
out.push(e.utterance === u, e.charIndex, e.charLength, e.elapsedTime, e.name, e.bubbles);
try { new SpeechSynthesisErrorEvent("x", {utterance: u}); } catch (x) { out.push(x.name); }
try { new SpeechSynthesisErrorEvent("x", {utterance: u, error: "nope"}); } catch (x) { out.push(x.name); }
out.push(new SpeechSynthesisErrorEvent("x", {utterance: u, error: "network"}).error);
try { u.rate = NaN; } catch (x) { out.push(x.name); }
try { new SpeechSynthesisVoice(); } catch (x) { out.push(x.name); }
try { speechSynthesis.speak({}); } catch (x) { out.push(x.name); }
out.join();`); got != "TypeError,TypeError,TypeError,TypeError,null,true,true,true,5,0,2.5,n,false,TypeError,TypeError,network,TypeError,TypeError,TypeError" {
		t.Errorf("constructors: %s", got)
	}
}

// Without the person's interacting with it, a page can't speak; with no
// synthesizer, it has no speechSynthesis.
func TestSpeechNotAllowed(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>var log = [];
var u = new SpeechSynthesisUtterance("hi"); u.onerror = function (e) { log.push(e.error); }; u.onstart = function () { log.push("start"); };
speechSynthesis.speak(u);
</script>`), "https://e.com/", func(o *ZeroOptions) { o.Speech = &testSpeech{} })
	waitFor(t, z, `log.length > 0`)
	if got := eval(t, z, `log.join()`); got != "not-allowed" {
		t.Errorf("got %s", got)
	}
	z = scripted(t, onePage(`<!doctype html>`), "https://e.com/")
	if got := eval(t, z, `typeof speechSynthesis + typeof SpeechSynthesisUtterance + ("speechSynthesis" in window)`); got != "undefinedundefinedfalse" {
		t.Errorf("without speech: %s", got)
	}
}

// Piper (when it's installed) lists its voices and speaks: samples,
// not silence (not played: nothing's heard).
func TestPiper(t *testing.T) {
	if _, err := exec.LookPath("piper-tts"); err != nil {
		t.Skip("no piper-tts")
	}
	s := SystemSpeech()
	if s == nil {
		t.Skip("no Piper voices")
	}
	vs := s.Voices()
	var us string
	for _, v := range vs {
		if v.Lang == "en-US" && us == "" {
			us = v.URI
		}
		if !v.Local || v.Name == "" || !strings.HasPrefix(v.URI, "piper:") {
			t.Errorf("voice %+v", v)
		}
	}
	if us == "" {
		t.Skip("no en-US voice")
	}
	pcm, rate, err := s.Synthesize(context.Background(), "Hello.", us, 1)
	if err != nil {
		t.Fatal(err)
	}
	loud := 0
	for _, v := range pcm {
		if v > 0.05 || v < -0.05 {
			loud++
		}
	}
	if rate < 8000 || len(pcm) < rate/4 || loud < 100 {
		t.Errorf("%d samples at %d, %d loud", len(pcm), rate, loud)
	}
	fast, _, err := s.Synthesize(context.Background(), "Hello.", us, 2)
	if err != nil || len(fast) > len(pcm)*3/4 {
		t.Errorf("at twice the pace: %d samples (%v), against %d", len(fast), err, len(pcm))
	}
}

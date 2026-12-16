package web

import (
	"context"
	_ "embed"
	"math"
	"strings"
	"sync"
	"time"
)

//go:embed zscript_recognition.js
var scriptRecognition string

// recOn says whether the page may recognize speech: the app does, and
// the page is still there.
func (e *scriptEnv) recOn() bool {
	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	return e.z.recognizer != nil && !closed
}

// recPhrases are the script's phrases, a line each.
func recPhrases(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// SpeechRecognizer recognizes speech for pages (the Web Speech API's
// SpeechRecognition). Pages see the API only when there's one (Whisper
// is a go-whisper server's).
type SpeechRecognizer interface {
	// Available says whether it recognizes lang (BCP 47; "": whatever
	// language is spoken).
	Available(lang string) bool
	// Recognize recognizes the speech in what's sent on audio (mono
	// samples, -1 to 1, at 16 kHz), telling phrase (on any goroutine)
	// each phrase it hears, until audio's closed and the rest is
	// recognized, or ctx ends.
	Recognize(ctx context.Context, r RecognitionRequest, audio <-chan []float32, phrase func(text string)) error
}

// RecognitionRequest is what's to be recognized: speech in Lang (""
// whatever's spoken), Phrases words and names likely to be said.
type RecognitionRequest struct {
	Lang    string
	Phrases []string
}

// recognitionRate is the rate recognizers hear at.
const recognitionRate = 16000

// noSpeechAfter is how long a recognition that's not continuous listens
// for speech before it gives up ("no-speech").
const noSpeechAfter = 8 * time.Second

// recSession is a SpeechRecognition's listening: the sound it reads
// (a microphone's, or a track's), and the recognizer's progress.
type recSession struct {
	id         float64
	continuous bool
	cancel     context.CancelFunc
	stopOnce   sync.Once
	stopc      chan struct{} // closed: no more sound
	release    func()        // lets go of the microphone
	phrases    int
	sound      bool // soundstart's been told
	audio      bool // and audiostart
	done       bool
}

// recStart starts recognition id listening (the page's microphone, or
// trackID's track's sound) for speech in lang. What happens is told by
// recFire(id, kind, text): "start", "audiostart", "soundstart",
// "speechstart", "result" (text), "speechend", "soundend", "audioend",
// "error" (text: the error code), then "end".
func (e *scriptEnv) recStart(id float64, lang string, phrases []string, continuous bool, trackID int) {
	fail := func(code string) {
		e.post(func() {
			e.recFire(id, "error", code)
			e.recFire(id, "end", "")
		})
	}
	switch {
	case e.z.recognizer == nil:
		fail("service-not-allowed")
		return
	case !e.z.captureAllowed("microphone"):
		fail("not-allowed")
		return
	case !e.z.recognizer.Available(lang):
		fail("language-not-supported")
		return
	}
	s := &recSession{id: id, continuous: continuous, stopc: make(chan struct{})}
	if e.recs == nil {
		e.recs = map[float64]*recSession{}
	}
	e.recs[id] = s
	begin := func() {
		if e.recs[id] != s || s.done {
			return
		}
		src, release, code := e.recSource(trackID)
		if code != "" {
			delete(e.recs, id)
			s.done = true
			e.recFire(id, "error", code)
			e.recFire(id, "end", "")
			return
		}
		s.release = release
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		audio := make(chan []float32, 256)
		e.recFire(id, "start", "")
		if s.done { // (aborted as it started)
			cancel()
			release()
			return
		}
		s.audio = true
		e.recFire(id, "audiostart", "")
		go e.recPump(s, src, audio)
		rec := e.z.recognizer
		go func() {
			err := rec.Recognize(ctx, RecognitionRequest{Lang: lang, Phrases: phrases}, audio, func(text string) {
				e.post(func() { e.recPhrase(s, text) })
			})
			e.post(func() { e.recFinish(s, err) })
		}()
	}
	if trackID > 0 {
		begin()
		return
	}
	switch e.permState("microphone") {
	case "denied":
		delete(e.recs, id)
		fail("not-allowed")
	case "granted":
		begin()
	default:
		e.z.perms.Request(e.captureOrigin(), []string{"microphone"}, func(ok bool) {
			e.post(func() {
				if !ok {
					if e.recs[id] == s {
						delete(e.recs, id)
						s.done = true
						e.recFire(id, "error", "not-allowed")
						e.recFire(id, "end", "")
					}
					return
				}
				begin()
			})
		})
	}
}

// recSource is the sound recognition hears: trackID's track's, or the
// first microphone's (released by release); code is why there's none.
func (e *scriptEnv) recSource(trackID int) (src *captureSource, release func(), code string) {
	if trackID > 0 {
		t := e.track(trackID)
		if t == nil || !t.live() || t.source().video {
			return nil, nil, "audio-capture"
		}
		return t.source(), func() {}, ""
	}
	devs := e.z.capture
	if devs == nil {
		return nil, nil, "audio-capture"
	}
	for _, d := range devs.Devices() {
		if d.Kind != "audioinput" {
			continue
		}
		s, err := openSource(devs, d.ID, false, VideoMode{})
		if err != nil {
			return nil, nil, "audio-capture"
		}
		return s, s.release, ""
	}
	return nil, nil, "audio-capture"
}

// recPump reads src's sound at the recognizer's rate, mono, onto audio
// until the session stops (or, not continuous, hears nothing for a
// while), then closes audio.
func (e *scriptEnv) recPump(s *recSession, src *captureSource, audio chan<- []float32) {
	defer close(audio)
	defer s.release()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	start := time.Now()
	pos := -1.0
	buf := make([]float32, 2*recognitionRate/5) // (stereo, at most 200 ms a read)
	heard := false
	for {
		select {
		case <-s.stopc:
			return
		case <-tick.C:
		}
		for i := range buf {
			buf[i] = float32(math.NaN())
		}
		src.read(&pos, buf, recognitionRate)
		n := 0
		for n+1 < len(buf) && !math.IsNaN(float64(buf[n])) {
			n += 2
		}
		if n == 0 {
			continue
		}
		mono := make([]float32, n/2)
		var sum float64
		for i := range mono {
			mono[i] = (buf[2*i] + buf[2*i+1]) / 2
			sum += float64(mono[i]) * float64(mono[i])
		}
		if !heard && math.Sqrt(sum/float64(len(mono))) > 0.02 {
			heard = true
			e.post(func() {
				if !s.done && !s.sound {
					s.sound = true
					e.recFire(s.id, "soundstart", "")
				}
			})
		}
		select {
		case audio <- mono:
		default: // (the recognizer's behind: this is dropped)
		}
		if !s.continuous && time.Since(start) > noSpeechAfter {
			e.post(func() {
				if s.phrases == 0 {
					e.recStop(s.id)
				}
			})
		}
	}
}

// recPhrase: the recognizer heard text.
func (e *scriptEnv) recPhrase(s *recSession, text string) {
	if s.done || e.recs[s.id] != s {
		return
	}
	if s.phrases == 0 {
		if !s.sound {
			s.sound = true
			e.recFire(s.id, "soundstart", "")
		}
		e.recFire(s.id, "speechstart", "")
	}
	s.phrases++
	e.recFire(s.id, "result", text)
	if !s.continuous {
		e.recStop(s.id) // (one phrase is all it listens for)
	}
}

// recFinish: the recognizer's done (err: why it stopped early).
func (e *scriptEnv) recFinish(s *recSession, err error) {
	if s.done {
		return
	}
	s.done = true
	s.stop()
	s.cancel()
	if e.recs[s.id] == s {
		delete(e.recs, s.id)
	}
	switch {
	case err != nil:
		e.recFire(s.id, "error", "network")
	case s.phrases == 0:
		e.recFire(s.id, "error", "no-speech")
	}
	if s.phrases > 0 {
		e.recFire(s.id, "speechend", "")
	}
	if s.sound {
		e.recFire(s.id, "soundend", "")
	}
	if s.audio {
		e.recFire(s.id, "audioend", "")
	}
	e.recFire(s.id, "end", "")
}

func (s *recSession) stop() { s.stopOnce.Do(func() { close(s.stopc) }) }

// recStop stops recognition id listening: what it's heard is still
// recognized.
func (e *scriptEnv) recStop(id float64) {
	if s := e.recs[id]; s != nil {
		s.stop()
		if s.cancel == nil { // (it's not begun: waiting to be allowed)
			delete(e.recs, id)
			s.done = true
			e.recFire(id, "end", "")
		}
	}
}

// recAbort stops recognition id at once ("aborted"), with nothing more
// recognized.
func (e *scriptEnv) recAbort(id float64) {
	s := e.recs[id]
	if s == nil {
		return
	}
	delete(e.recs, id)
	s.done = true
	s.stop()
	if s.cancel != nil {
		s.cancel()
	}
	e.recFire(id, "error", "aborted")
	if s.audio {
		e.recFire(id, "audioend", "")
	}
	e.recFire(id, "end", "")
}

// recStopAll stops the page's recognitions (it's going).
func (e *scriptEnv) recStopAll() {
	for id, s := range e.recs {
		delete(e.recs, id)
		s.done = true
		s.stop()
		if s.cancel != nil {
			s.cancel()
		}
	}
}

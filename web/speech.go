package web

import (
	"context"
	_ "embed"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/undefinedopcode/zeropoint/audio"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

//go:embed zscript_speech.js
var scriptSpeech string

// SpeechSynthesizer speaks text for pages (the Web Speech API's
// speechSynthesis). Pages see the API only when there is one, with
// voices.
type SpeechSynthesizer interface {
	// Voices are the voices it speaks in.
	Voices() []SpeechVoice
	// Synthesize is text spoken in the voice whose URI is voice, rate
	// times its usual pace: mono samples (-1 to 1) at sampleRate. It may
	// take a while; ctx's end stops it.
	Synthesize(ctx context.Context, text, voice string, rate float64) (pcm []float32, sampleRate int, err error)
}

// SpeechVoice is a voice: URI names it, Name is what people see, Lang
// is its language (BCP 47: "en-US"); Local says it speaks on this
// machine.
type SpeechVoice struct {
	URI, Name, Lang string
	Local           bool
}

// maxSpeechText is the longest text spoken (UTF-16 units, as Chrome's
// limit): longer is a "text-too-long" error.
const maxSpeechText = 32767

// speechState is the utterance a page is speaking: being synthesized,
// then (src) being played.
type speechState struct {
	id     float64
	cancel context.CancelFunc
	src    *speechSource
	paused bool
}

// speechVoices are the voices a page sees, each [uri, name, lang,
// local, default]: the default is the first in the page's language (its
// region's, else its language's), else the first; nil for none.
func (e *scriptEnv) speechVoices() []any {
	if e.z.speech == nil {
		return nil
	}
	vs := e.z.speech.Voices()
	if len(vs) == 0 {
		return nil
	}
	def := speechDefault(vs, e.languages())
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = []any{v.URI, v.Name, v.Lang, v.Local, i == def}
	}
	return out
}

// speechDefault is the voice for langs (most preferred first): the
// first that's the first language exactly, else the first in its
// language ("fr" for "fr-CA", "fr-FR" for "fr"), else the next
// language's, else the first.
func speechDefault(vs []SpeechVoice, langs []string) int {
	norm := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, "_", "-")) }
	for _, l := range langs {
		for i, v := range vs {
			if norm(v.Lang) == norm(l) {
				return i
			}
		}
		p, _, _ := strings.Cut(norm(l), "-")
		for i, v := range vs {
			if q, _, _ := strings.Cut(norm(v.Lang), "-"); q == p {
				return i
			}
		}
	}
	return 0
}

// speechVoiceFor is the voice to speak in: uri's, if it's one, else
// lang's, else the page's default.
func (e *scriptEnv) speechVoiceFor(uri, lang string) string {
	vs := e.z.speech.Voices()
	for _, v := range vs {
		if v.URI == uri {
			return uri
		}
	}
	if len(vs) == 0 {
		return ""
	}
	if lang != "" {
		return vs[speechDefault(vs, append([]string{lang}, e.languages()...))].URI
	}
	return vs[speechDefault(vs, e.languages())].URI
}

// speechSay starts speaking id's utterance: text in voice (a URI, or ""
// for lang's), at rate, at volume (0 to 1). It answers an error code
// (the utterance isn't spoken), or "": what happens then is told by
// speechFire(id, "start" | "end" | "error", elapsed ms, code). A page
// speaks once the person has interacted with it, as browsers have it.
func (e *scriptEnv) speechSay(id float64, text, voice, lang string, rate, volume float64) string {
	switch {
	case e.z.speech == nil:
		return "synthesis-unavailable"
	case !e.z.mediaMayPlay(false):
		return "not-allowed"
	case len(text) > maxSpeechText && dom.Len16(text) > maxSpeechText:
		return "text-too-long"
	}
	e.speechStop()
	ctx, cancel := context.WithCancel(context.Background())
	st := &speechState{id: id, cancel: cancel}
	e.speech = st
	v := e.speechVoiceFor(voice, lang)
	rate = max(0.1, min(10, rate))
	volume = max(0, min(1, volume))
	synth := e.z.speech
	go func() {
		var pcm []float32
		var sr int
		var err error
		if strings.TrimSpace(text) != "" {
			pcm, sr, err = synth.Synthesize(ctx, text, v, rate)
		}
		e.post(func() {
			if e.speech != st {
				return // (stopped)
			}
			if err != nil {
				e.speech = nil
				cancel()
				e.speechFire(id, "error", 0, "synthesis-failed")
				return
			}
			st.src = newSpeechSource(pcm, sr, volume, func() {
				e.post(func() {
					if e.speech == st {
						e.speech = nil
						e.speechMixer().Remove(st.src)
						cancel()
						e.speechFire(id, "end", st.src.elapsed(), "")
					}
				})
			})
			st.src.paused.Store(st.paused)
			e.speechFire(id, "start", 0, "")
			if e.speech == st {
				e.speechMixer().Add(st.src)
			}
		})
	}()
	return ""
}

// speechStop stops the utterance being spoken, if any.
func (e *scriptEnv) speechStop() {
	st := e.speech
	if st == nil {
		return
	}
	e.speech = nil
	st.cancel()
	if st.src != nil {
		e.speechMixer().Remove(st.src)
	}
}

// speechPause pauses (or resumes) the utterance being spoken, and those
// after it start paused: the script's queue keeps them back.
func (e *scriptEnv) speechPause(p bool) {
	if st := e.speech; st != nil {
		st.paused = p
		if st.src != nil {
			st.src.paused.Store(p)
		}
	}
}

// speechElapsed is how long the utterance has been spoken (ms).
func (e *scriptEnv) speechElapsed() float64 {
	if st := e.speech; st != nil && st.src != nil {
		return st.src.elapsed()
	}
	return 0
}

// speechMixer is where pages' speech plays: the app's sound output, or
// a clock with nothing to hear.
func (e *scriptEnv) speechMixer() *audio.Mixer {
	if e.z.audioOut != nil {
		return e.z.audioOut
	}
	return silentMixer()
}

// speechSource plays speech: mono samples at the mixer's rate, to both
// channels.
type speechSource struct {
	pcm    []float32
	pos    atomic.Int64
	paused atomic.Bool
	done   func()
	once   sync.Once
}

// newSpeechSource is pcm (at rate) resampled to the mixer's, at volume;
// done is called (on the mixer's goroutine) once it's all played.
func newSpeechSource(pcm []float32, rate int, volume float64, done func()) *speechSource {
	s := &speechSource{done: done}
	if len(pcm) > 0 && rate > 0 {
		n := int(int64(len(pcm)) * audio.Rate / int64(rate))
		s.pcm = make([]float32, n)
		step := float64(rate) / audio.Rate
		for i := range s.pcm {
			x := float64(i) * step
			j := int(x)
			f := float32(x - float64(j))
			a := pcm[min(j, len(pcm)-1)]
			b := pcm[min(j+1, len(pcm)-1)]
			s.pcm[i] = (a + (b-a)*f) * float32(volume)
		}
	}
	return s
}

func (s *speechSource) Mix(buf []float32) {
	if s.paused.Load() {
		return
	}
	p := int(s.pos.Load())
	n := max(0, min(len(buf)/2, len(s.pcm)-p))
	for i := range n {
		v := s.pcm[p+i]
		buf[2*i] += v
		buf[2*i+1] += v
	}
	s.pos.Store(int64(p + n))
	if p+n >= len(s.pcm) {
		s.once.Do(s.done)
	}
}

// elapsed is how much has been played (ms).
func (s *speechSource) elapsed() float64 {
	return float64(s.pos.Load()) * 1000 / audio.Rate
}

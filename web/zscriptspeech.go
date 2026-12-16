//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// setupSpeech runs zscript_speech.js, with its operations (speech.go's):
// speechVoices() (null: no speech), speechSay(id, text, voice, lang,
// rate, volume) (an error code, or ""), speechStop(), speechPause(p),
// speechElapsed() and speechHook(f): f(id, kind, elapsed, code) as an
// utterance starts, ends or fails.
func (e *scriptEnv) setupSpeech() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("speechVoices", 0, func(c js.Call) js.Value {
		l := e.speechVoices()
		if l == nil {
			return js.Null
		}
		return e.audioValue(l)
	})
	host.SetOperation("speechSay", 6, func(c js.Call) js.Value {
		return js.Str(e.speechSay(c.Arg(0).ToNumber(), c.Arg(1).String(), c.Arg(2).String(), c.Arg(3).String(), c.Arg(4).ToNumber(), c.Arg(5).ToNumber()))
	})
	host.SetOperation("speechStop", 0, func(c js.Call) js.Value {
		e.speechStop()
		return js.Undefined
	})
	host.SetOperation("speechPause", 1, func(c js.Call) js.Value {
		e.speechPause(c.Arg(0).Truthy())
		return js.Undefined
	})
	host.SetOperation("speechElapsed", 0, func(c js.Call) js.Value {
		return js.Float(e.speechElapsed())
	})
	host.SetOperation("speechHook", 1, func(c js.Call) js.Value {
		e.speechHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("speech")
	e.builtin("speech", scriptSpeech)
}

// speechFire tells the scripts what's become of utterance id.
func (e *scriptEnv) speechFire(id float64, kind string, elapsed float64, code string) {
	if !e.speechHookFn.IsUndefined() {
		e.call(e.speechHookFn, js.Undefined, js.Float(id), js.Str(kind), js.Float(elapsed), js.Str(code))
	}
}

// setupRecognition runs zscript_recognition.js, with its operations
// (recognition.go's): recOn(), recLang(lang), recStart(id, lang,
// phrases, continuous, track), recStop(id), recAbort(id) and
// recHook(f): f(id, kind, text).
func (e *scriptEnv) setupRecognition() {
	if e.worker != nil || e.hostObj == nil {
		return
	}
	vm, host := e.vm, e.hostObj
	host.SetOperation("recOn", 0, func(c js.Call) js.Value { return js.Bool(e.recOn()) })
	host.SetOperation("recLang", 1, func(c js.Call) js.Value {
		return js.Bool(e.z.recognizer != nil && e.z.recognizer.Available(c.Arg(0).String()))
	})
	host.SetOperation("recStart", 5, func(c js.Call) js.Value {
		e.recStart(c.Arg(0).ToNumber(), c.Arg(1).String(), recPhrases(c.Arg(2).String()), c.Arg(3).Truthy(), int(c.Arg(4).ToNumber()))
		return js.Undefined
	})
	host.SetOperation("recStop", 1, func(c js.Call) js.Value {
		e.recStop(c.Arg(0).ToNumber())
		return js.Undefined
	})
	host.SetOperation("recAbort", 1, func(c js.Call) js.Value {
		e.recAbort(c.Arg(0).ToNumber())
		return js.Undefined
	})
	host.SetOperation("recHook", 1, func(c js.Call) js.Value {
		e.recHookFn = c.Arg(0)
		return js.Undefined
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("recognition")
	e.builtin("recognition", scriptRecognition)
}

// recFire tells the scripts of recognition id's event.
func (e *scriptEnv) recFire(id float64, kind, text string) {
	if !e.recHookFn.IsUndefined() {
		e.call(e.recHookFn, js.Undefined, js.Float(id), js.Str(kind), js.Str(text))
	}
}

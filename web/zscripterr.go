package web

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// Uncaught exceptions, told to the window (or a worker's global scope) as
// HTML's "report an exception" has it: an ErrorEvent, which onerror hears
// as its five arguments. Those of a script from elsewhere that the page
// may not read are "Script error." and no more.

// uncaught tells e's window of an exception nothing caught, and says
// whether it was handled (the event cancelled: it's not logged then).
func (e *scriptEnv) uncaught(ex *js.Exception, file string, line, col int) bool {
	if e.inUncaught || e.winErrFn.IsUndefined() || e.worker != nil || e.gone() {
		return false // (one from an error handler goes to the console only)
	}
	thrown := ex.Value()
	msg := "Uncaught " + e.thrownText(thrown)
	file = e.errorFile(file)
	if e.muted[file] {
		msg, file, line, col, thrown = "Script error.", "", 0, 0, js.Null
	}
	handled := false
	e.reporting(func() {
		handled = e.call(e.winErrFn, js.Undefined, e.vm.ToValue(msg), e.vm.ToValue(file), e.vm.ToValue(line), e.vm.ToValue(col), thrown).Truthy()
	})
	return handled
}

// reporting runs f, which fires an error event: another error meanwhile
// isn't told. Promise jobs wait till it's over, for theirs to be.
func (e *scriptEnv) reporting(f func()) {
	e.inUncaught = true
	defer func() { e.inUncaught = false }()
	e.vm.JobsHeld(f)
}

// thrownText is a thrown value as a string, as browsers' messages have it.
func (e *scriptEnv) thrownText(v js.Value) string {
	s := "exception"
	e.vm.Try(func() { s = v.String() })
	return s
}

// errorFile is a script's name as its URL: the page's, for code that's no
// file of its own (eval's, an attribute's, a timer's).
func (e *scriptEnv) errorFile(name string) string {
	name = strings.TrimSuffix(strings.TrimSuffix(name, " (inserted)"), " (inline)")
	if !strings.Contains(name, ":") || strings.HasPrefix(name, "a ") {
		return e.d.url.String()
	}
	return name
}

// thrownAt is where ex was thrown (or, that not known, made).
func thrownAt(ex *js.Exception) (file string, line, col int) {
	if file, line, col = ex.Thrown(); line > 0 {
		return
	}
	for _, f := range ex.Frames() {
		if f.File != "" && f.File != "<native>" && f.File != "<anonymous>" {
			return f.File, f.Line, f.Col
		}
	}
	return "", 0, 0
}

// setupErrors gives host what the prelude's reportError and queueMicrotask
// need.
func (e *scriptEnv) setupErrors(host *js.Object) {
	// errorHook(f): f(message, file, line, col, error) fires an error event
	// at the window, and says whether it was cancelled.
	host.SetOperation("errorHook", 0, func(c js.Call) js.Value {
		e.winErrFn = c.Arg(0)
		return js.Undefined
	})
	// reportException(v) is reportError.
	host.SetOperation("reportException", 0, func(c js.Call) js.Value {
		if e.gone() {
			return js.Undefined
		}
		v := c.Arg(0)
		ex := e.vm.ExceptionOf(v)
		file, line, col := thrownAt(ex)
		if line == 0 {
			// (not an error: where it's reported)
			for _, f := range e.vm.CaptureStack(0) {
				if !e.vm.IsBuiltin(f.File) {
					file, line, col = f.File, f.Line, f.Col
					break
				}
			}
		}
		e.reportEx(ex, "reportError", file, line, col)
		return js.Undefined
	})
	// callback(f): f called, what it throws reported.
	host.SetOperation("callback", 0, func(c js.Call) js.Value {
		e.call(c.Arg(0), js.Undefined)
		return js.Undefined
	})
	// checkpoint(): one of several callbacks a task calls has returned.
	host.SetOperation("checkpoint", 0, func(js.Call) js.Value {
		e.vm.Checkpoint()
		return js.Undefined
	})
}

// reportEx tells of an exception nothing caught: the window (or the
// worker), and, if that doesn't handle it, the console.
func (e *scriptEnv) reportEx(ex *js.Exception, what, file string, line, col int) {
	e.errors++
	if e.uncaught(ex, file, line, col) {
		return
	}
	msg := e.thrownText(ex.Value()) // (no getters run for the console's sake)
	if s := ex.Stack(); s != "" {
		msg = s
	} else if ex.Value().Object() == nil {
		msg = ex.Error()
	} else if strings.HasPrefix(msg, "[object ") {
		msg = e.inspect(ex.Value(), 0, true)
	}
	en := ConsoleEntry{Source: what, Text: "Uncaught " + msg}
	if short, full := frameSource(ex.Frames()); short != "" {
		en.Source, en.SourceURL = short, full
	}
	e.logEntry("error", what+": "+msg, en)
	if e.worker != nil {
		e.workerUncaughtAt(ex, file, line, col)
	}
}

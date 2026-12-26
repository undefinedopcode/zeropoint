package web

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// The console object: its methods, and what of the page's code a call
// runs. V8 makes a message's text as it's logged (V8ValueStringBuilder)
// and applies the format specifiers, which convert their arguments:
// those run toString, Symbol.toStringTag's getter and so on, just so.
// What our console shows is made apart from that, from data properties
// alone.

// consoleMethods are the console's, in Chrome's order.
var consoleMethods = strings.Fields(`debug error info log warn dir dirxml table trace group groupCollapsed groupEnd
	clear count countReset assert profile profileEnd time timeLog timeEnd timeStamp context createTask`)

// newConsole is a window's (or a worker's) console.
func (e *scriptEnv) newConsole() *js.Object {
	vm, z := e.vm, e.z
	con := vm.NewObject()
	e.consoleTools()
	con.SetProto(vm.NewObject()) // (an empty prototype of its own)
	con.DefineKey(e.conTools.tag, js.Str("console"), js.Configurable)
	group := 0
	// say logs a console call's arguments at level: the log file's line
	// (values as JSON), the console's with values summarised.
	say := func(lv string, args []js.Value) {
		args = append([]js.Value(nil), args...)
		took := e.consoleConvert(args)
		for _, a := range args {
			e.messageText(a, 0, nil)
		}
		parts, texts := make([]string, len(args)), make([]string, len(args))
		for i, a := range args {
			parts[i] = consoleString(a)
			if a.IsString() || took[i] {
				texts[i] = plain(a)
			} else {
				texts[i] = e.inspect(a, 0, true)
			}
		}
		// A first argument that's a string formats those after it.
		if len(args) > 0 {
			first := args[0].IsString()
			num := func(i int) float64 { return args[i].ToNumber() } // (converted: a number)
			parts = consoleFormatted(first, parts, num)
			texts = consoleFormatted(first, texts, num)
		}
		short, full := e.callerSource()
		e.logEntry(lv, strings.Join(parts, " "), ConsoleEntry{
			Text: strings.Repeat("  ", group) + strings.Join(texts, " "), Source: short, SourceURL: full})
	}
	counts, timers := map[string]int{}, map[string]float64{}
	label := func(c js.Call) string {
		if c.Arg(0).IsUndefined() {
			return "default"
		}
		return c.Arg(0).String()
	}
	open := func(c js.Call) {
		if len(c.Args) > 0 {
			say("log", c.Args)
		}
		group = min(group+1, 8)
	}
	elapsed := func(c js.Call, end bool) {
		l := label(c)
		if t0, ok := timers[l]; ok {
			text := vm.ToValue(l + ": " + strconv.FormatFloat(e.now()-t0, 'f', 3, 64) + " ms")
			say("info", append([]js.Value{js.Str("%s"), text}, rest(c, 1)...))
			if end {
				delete(timers, l)
			}
		}
	}
	do := map[string]func(c js.Call){
		"assert": func(c js.Call) {
			if !c.Arg(0).Truthy() {
				if a := rest(c, 1); len(a) > 0 && a[0].IsString() {
					say("error", append([]js.Value{js.Str("Assertion failed: " + a[0].String())}, a[1:]...))
				} else {
					say("error", append([]js.Value{js.Str("Assertion failed:")}, a...))
				}
			}
		},
		"group": open, "groupCollapsed": open,
		"groupEnd": func(js.Call) { group = max(group-1, 0) },
		// (the lines stay, as with Chrome's "Preserve log": they stay over
		// a navigation too)
		"clear": func(js.Call) {
			group = 0
			z.addConsole(ConsoleEntry{Level: "info", Text: "console.clear() was called: the lines are kept (Clear clears them)"})
		},
		"count": func(c js.Call) {
			l := label(c)
			counts[l]++
			// (the label is no format)
			say("info", []js.Value{js.Str("%s"), vm.ToValue(l + ": " + strconv.Itoa(counts[l]))})
		},
		"countReset": func(c js.Call) { delete(counts, label(c)) },
		"time":       func(c js.Call) { timers[label(c)] = e.now() },
		"timeLog":    func(c js.Call) { elapsed(c, false) },
		"timeEnd":    func(c js.Call) { elapsed(c, true) },
		// (for a profiler, which there isn't)
		"profile": func(js.Call) {}, "profileEnd": func(js.Call) {}, "timeStamp": func(js.Call) {},
	}
	for _, lv := range []string{"log", "info", "warn", "error", "debug", "trace"} {
		do[lv] = func(c js.Call) { say(lv, c.Args) }
	}
	for _, k := range []string{"dir", "dirxml", "table"} {
		do[k] = func(c js.Call) { say("log", c.Args[:min(1, len(c.Args))]) }
	}
	for _, k := range consoleMethods {
		f := do[k]
		switch k {
		case "context": // another console, whose messages say they're of a context
			con.SetOperation(k, 1, func(js.Call) js.Value { return e.newConsole().Value() })
		case "createTask":
			con.SetOperation(k, 0, func(c js.Call) js.Value {
				if !c.Arg(0).IsString() || c.Arg(0).String() == "" {
					panic(vm.Error("Error", "First argument must be a non-empty string."))
				}
				t := vm.NewObject()
				t.SetOperation("run", 0, func(c js.Call) js.Value {
					fn := c.Arg(0).Object()
					if fn == nil || !fn.IsFunction() {
						panic(vm.Error("Error", "First argument must be a function."))
					}
					v, err := fn.Call(js.Undefined)
					if err != nil {
						panic(err)
					}
					return v
				})
				return t.Value()
			})
		default:
			con.SetOperation(k, 0, func(c js.Call) js.Value { f(c); return js.Undefined })
		}
	}
	return con
}

// consoleIntrinsics are functions kept from before the page could change
// them, to show values with.
type consoleIntrinsics struct {
	fn, date, re, parseInt, parseFloat *js.Object
	tag                                js.Key // Symbol.toStringTag
}

// consoleTools takes the intrinsics, once.
func (e *scriptEnv) consoleTools() {
	if e.conTools != nil {
		return
	}
	v, err := e.vm.RunScript("console", `(() => {
  var R = Reflect.apply, P = Object.getOwnPropertyDescriptor, X = RegExp.prototype, D = Date.prototype.toString,
    F = Function.prototype.toString, src = P(X, "source").get, flags = [];
  for (var [k, c] of [["hasIndices", "d"], ["global", "g"], ["ignoreCase", "i"], ["multiline", "m"], ["dotAll", "s"], ["unicode", "u"], ["unicodeSets", "v"], ["sticky", "y"]])
    { var p = P(X, k); if (p) flags[flags.length] = { get: p.get, c: c }; }
  return {
    fn: f => R(F, f, []), date: d => R(D, d, []),
    re: r => { var s = "/" + R(src, r, []) + "/"; for (var i = 0; i < flags.length; i++) if (R(flags[i].get, r, [])) s += flags[i].c; return s; },
    parseInt: parseInt, parseFloat: parseFloat,
  };
})()`)
	if err != nil {
		panic(err)
	}
	o := v.Object()
	get := func(k string) *js.Object { return o.Get(k).Object() }
	e.conTools = &consoleIntrinsics{get("fn"), get("date"), get("re"), get("parseInt"), get("parseFloat"), e.vm.WellKnownSymbol("toStringTag").Key()}
}

// via is intrinsic f of o, as text ("" if it throws).
func via(f *js.Object, o *js.Object) string {
	v, err := f.Call(js.Undefined, o.Value())
	if err != nil || !v.IsString() {
		return ""
	}
	return v.String()
}

// intrinsicText is a Date or a RegExp as its own toString has it,
// whatever the page made of that.
func (e *scriptEnv) intrinsicText(o *js.Object) string {
	if o.Class() == "Date" {
		return via(e.conTools.date, o)
	}
	return via(e.conTools.re, o)
}

// isClass says whether function o is a class.
func (e *scriptEnv) isClass(o *js.Object) bool {
	return !o.IsProxy() && strings.HasPrefix(via(e.conTools.fn, o), "class ")
}

// peek is o[name] if that's a data property, its own or inherited;
// undefined if it's an accessor: none of the page's code is run.
func peek(o *js.Object, name string) js.Value {
	for n := 0; o != nil && !o.IsProxy() && n < 1000; n++ {
		if v, ok := o.OwnData(name); ok {
			return v
		}
		if o.HasOwn(name) {
			break
		}
		o = o.Proto()
	}
	return js.Undefined
}

// plain is a primitive as text, or an object's class: no code is run.
func plain(v js.Value) string {
	if o := v.Object(); o != nil {
		return "[object " + o.Class() + "]"
	}
	return v.String()
}

// consoleConvert applies a console call's format specifiers' conversions
// to args, in place, if its first is a string: %s to a string, %d and %i
// as parseInt has it, %f as parseFloat has it. What a conversion throws,
// the call does. It says which it converted.
func (e *scriptEnv) consoleConvert(args []js.Value) map[int]bool {
	if len(args) < 2 || !args[0].IsString() {
		return nil
	}
	took := map[int]bool{}
	f, next := args[0].String(), 1
	for i := 0; i+1 < len(f) && next < len(args); i++ {
		if f[i] != '%' {
			continue
		}
		i++
		a := args[next]
		switch verb := f[i]; verb {
		case 's':
			args[next] = js.Str(a.String())
			took[next] = true
		case 'd', 'i', 'f':
			took[next] = true
			if a.IsSymbol() {
				args[next] = js.Float(math.NaN())
				break
			}
			to := e.conTools.parseInt
			if verb == 'f' {
				to = e.conTools.parseFloat
			}
			v, err := to.Call(js.Undefined, js.Str(a.String()))
			if err != nil {
				panic(err)
			}
			args[next] = v
		case 'o', 'O', 'c':
		case '%':
			continue
		default:
			i--
			continue
		}
		next++
	}
	return took
}

// messageText runs what of the page's code V8 does to make a logged
// value's text (which we don't show): an array's items' getters, an
// object's Symbol.toStringTag, the toString of errors, functions, dates
// and regular expressions. What it throws is dropped.
func (e *scriptEnv) messageText(v js.Value, depth int, in []*js.Object) {
	o := v.Object()
	if o == nil || o.IsProxy() || depth > 32 {
		return
	}
	class := o.Class()
	switch {
	case o.IsArray():
		for _, x := range in {
			if x == o {
				return
			}
		}
		in = append(in, o)
		for i, n := 0, min(o.Len(), 1000); i < n; i++ {
			var x js.Value
			if e.vm.Try(func() { x = o.GetIndex(i) }) != nil {
				return
			}
			e.messageText(x, depth+1, in)
		}
	case o.IsFunction(), o.IsError(), class == "Date", class == "RegExp":
		_ = e.vm.Try(func() { _ = v.String() })
	default:
		_ = e.vm.Try(func() { o.GetKey(e.conTools.tag) })
	}
}

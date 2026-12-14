//go:build !sobek

package web

// IndexedDB's host calls (idbstore.go has the databases): host.idb(op,
// …), the hooks its events come to the scripts' side by, and firing an
// event along a request's path (to its transaction, then its
// connection).

import (
	_ "embed"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

//go:embed zscript_idb.js
var scriptIDB string

// idbArgs makes JS arguments Go's: strings, numbers, booleans, nil and
// arrays of them.
func idbArgs(vs []js.Value) []any {
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = idbArg(v)
	}
	return out
}

func idbArg(v js.Value) any {
	switch {
	case v.IsString():
		return v.String()
	case v.IsNumber():
		return v.ToNumber()
	case v.IsBool():
		return v.Truthy()
	}
	if o := v.Object(); o != nil && o.IsArray() {
		n := o.Len()
		l := make([]any, n)
		for i := range n {
			l[i] = idbArg(o.GetIndex(i))
		}
		return l
	}
	return nil
}

// idbValue is what idbCall gave, as a JS value in e's runtime.
func (e *scriptEnv) idbValue(x any) js.Value {
	vm := e.vm
	switch x := x.(type) {
	case nil:
		return js.Null
	case *packet:
		if x == nil {
			return js.Undefined
		}
		v, _, err := e.unpack(x)
		if err != nil {
			return js.Undefined
		}
		return v
	case []idbHit:
		l := make([]js.Value, len(x))
		for i, h := range x {
			v := js.Undefined
			if h.val != nil {
				v = e.idbValue(h.val)
			}
			l[i] = vm.NewArray(js.Str(h.key), js.Str(h.pk), v).Value()
		}
		return vm.NewArray(l...).Value()
	case []any:
		l := make([]js.Value, len(x))
		for i, y := range x {
			l[i] = e.idbValue(y)
		}
		return vm.NewArray(l...).Value()
	}
	return vm.ToValue(x)
}

// idbNotify gives the scripts' side an event (a task in e's runtime),
// then runs after (if any) there.
func (e *scriptEnv) idbNotify(after func(), kind string, args ...any) {
	e.post(func() {
		if !e.idbHookFn.IsUndefined() {
			vs := []js.Value{js.Str(kind)}
			for _, a := range args {
				vs = append(vs, e.idbValue(a))
			}
			e.call(e.idbHookFn, js.Undefined, vs...)
		}
		if after != nil {
			after()
		}
	})
}

// idbCheckpoint deactivates the transactions a task made active, once
// it and its promise jobs are done (no script running in the agent).
func (e *scriptEnv) idbCheckpoint() {
	if e.depth != 0 || e.agent.depth != 0 || !e.agent.idbArmed || e.agent.idbCleaning {
		return
	}
	e.agent.idbCleaning = true
	defer func() { e.agent.idbCleaning = false }()
	e.agent.idbArmed = false
	for _, x := range e.agent.envs {
		if x.idbArmed {
			x.idbArmed = false
			x.call(x.idbCleanupFn, js.Undefined)
		}
	}
	if e.idbArmed { // (a worker's, not among an agent's windows)
		e.idbArmed = false
		e.call(e.idbCleanupFn, js.Undefined)
	}
}

// setupIDB gives the prelude's IndexedDB its host calls, then runs it.
func (e *scriptEnv) setupIDB() {
	vm := e.vm
	host := e.hostObj
	host.SetOperation("idb", 0, func(c js.Call) js.Value {
		if len(c.Args) == 0 {
			return js.Undefined
		}
		op := c.Arg(0).String()
		rest := c.Args[1:]
		if op == "put" && len(rest) > 5 {
			rest = rest[:5] // (not the value: it's packed)
		}
		args := idbArgs(rest)
		var val *packet
		if op == "put" {
			pk, err := e.pack(nil, c.Arg(6), &transfer{})
			if err != nil {
				panic(e.domErr("DataCloneError", err.Error()))
			}
			val = pk
		}
		out, name, msg := idbCall(e, op, args, val)
		if name != "" {
			panic(e.domErr(name, msg))
		}
		return e.idbValue(out)
	})
	// idbHooks(events, cleanup): what the databases tell the scripts,
	// and the transactions' deactivation after a task.
	host.SetOperation("idbHooks", 0, func(c js.Call) js.Value {
		e.idbHookFn, e.idbCleanupFn = c.Arg(0), c.Arg(1)
		return js.Undefined
	})
	host.SetOperation("idbArm", 0, func(c js.Call) js.Value {
		e.idbArmed, e.agent.idbArmed = true, true
		return js.Undefined
	})
	// idbFire(target, event, parents): dispatches a trusted event along
	// target and its parents; 1 if no listener canceled it, plus 2 if
	// a listener threw.
	host.SetOperation("idbFire", 0, func(c js.Call) js.Value {
		return vm.ToValue(e.idbFire(c.Arg(0), c.Arg(1), c.Arg(2)))
	})
	// idbTask(f): f as a task; if it gives [target, event, parents,
	// after], the event's dispatched from the task (no script under it,
	// so promise jobs run after each listener), then after(result).
	host.SetOperation("idbTask", 0, func(c js.Call) js.Value {
		f := c.Arg(0)
		e.post(func() {
			o := e.call(f, js.Undefined).Object()
			if o == nil || !o.IsArray() {
				return
			}
			r := e.idbFire(o.GetIndex(0), o.GetIndex(1), o.GetIndex(2))
			e.call(o.GetIndex(3), js.Undefined, vm.ToValue(r))
		})
		return js.Undefined
	})
	// idbArray(v): whether v is an array (not a proxy for one).
	host.SetOperation("idbArray", 1, func(c js.Call) js.Value {
		o := c.Arg(0).Object()
		return vm.ToValue(o != nil && !o.IsProxy() && o.IsArray())
	})
	vm.Global().Set("__host", host.Value())
	e.vm.MarkBuiltin("idb")
	e.builtin("idb", scriptIDB)
}

// idbFire dispatches a trusted event along target and its parents: 1 if
// no listener canceled it, plus 2 if a listener threw.
func (e *scriptEnv) idbFire(target, event, parentList js.Value) int {
	x := eventOf(event)
	t := e.targetOf(target)
	if x == nil || t == nil || x.dispatching {
		return 0
	}
	var parents []any
	if o := parentList.Object(); o != nil {
		for i := range o.Len() {
			if p := o.GetIndex(i).Object(); p != nil {
				parents = append(parents, p)
			}
		}
	}
	x.prevented, x.trusted, x.parents = false, true, parents
	n := e.errors
	r := 0
	if e.fire(t, x) {
		r = 1
	}
	x.parents = nil
	if e.errors != n {
		r |= 2
	}
	return r
}

//go:build sobek

package web

// IndexedDB's host calls (idbstore.go has the databases): host.idb(op,
// …), the hooks its events come to the scripts' side by, and firing an
// event along a request's path (to its transaction, then its
// connection).

import (
	_ "embed"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

//go:embed zscript_idb.js
var scriptIDB string

// idbArgs makes JS arguments Go's: strings, numbers, booleans, nil and
// arrays of them.
func idbArgs(vs []sobek.Value) []any {
	out := make([]any, len(vs))
	for i, v := range vs {
		out[i] = idbArg(v)
	}
	return out
}

func idbArg(v sobek.Value) any {
	if v == nil || sobek.IsUndefined(v) || sobek.IsNull(v) {
		return nil
	}
	if o, ok := v.(*sobek.Object); ok {
		if o.ClassName() != "Array" {
			return nil
		}
		n := int(o.Get("length").ToInteger())
		l := make([]any, n)
		for i := range n {
			l[i] = idbArg(o.Get(itoa(i)))
		}
		return l
	}
	switch x := v.Export().(type) {
	case string:
		return x
	case int64:
		return float64(x)
	case float64:
		return x
	case bool:
		return x
	}
	return nil
}

// idbValue is what idbCall gave, as a JS value in e's runtime.
func (e *scriptEnv) idbValue(x any) sobek.Value {
	vm := e.vm
	switch x := x.(type) {
	case nil:
		return sobek.Null()
	case *packet:
		if x == nil {
			return sobek.Undefined()
		}
		v, _, err := e.unpack(x)
		if err != nil {
			return sobek.Undefined()
		}
		return v
	case []idbHit:
		l := make([]any, len(x))
		for i, h := range x {
			var v sobek.Value = sobek.Undefined()
			if h.val != nil {
				v = e.idbValue(h.val)
			}
			l[i] = vm.NewArray(h.key, h.pk, v)
		}
		return vm.NewArray(l...)
	case []any:
		l := make([]any, len(x))
		for i, y := range x {
			l[i] = e.idbValue(y)
		}
		return vm.NewArray(l...)
	}
	return vm.ToValue(x)
}

// idbNotify gives the scripts' side an event (a task in e's runtime),
// then runs after (if any) there.
func (e *scriptEnv) idbNotify(after func(), kind string, args ...any) {
	e.post(func() {
		if e.idbHookFn != nil {
			vs := []sobek.Value{e.vm.ToValue(kind)}
			for _, a := range args {
				vs = append(vs, e.idbValue(a))
			}
			e.call(e.idbHookFn, sobek.Undefined(), vs...)
		}
		if after != nil {
			after()
		}
	})
}

// idbCheckpoint deactivates the transactions a task made active, once
// it and its promise jobs are done (no script running).
func (e *scriptEnv) idbCheckpoint() {
	if e.depth != 0 || !e.idbArmed || e.idbCleaning {
		return
	}
	e.idbCleaning = true
	defer func() { e.idbCleaning = false }()
	e.idbArmed = false
	e.call(e.idbCleanupFn, sobek.Undefined())
}

// setupIDB gives the prelude's IndexedDB its host calls, then runs it.
func (e *scriptEnv) setupIDB() {
	vm := e.vm
	host := e.hostObj
	host.Set("idb", func(c sobek.FunctionCall) sobek.Value {
		if len(c.Arguments) == 0 {
			return sobek.Undefined()
		}
		op := c.Argument(0).String()
		var val *packet
		if op == "put" {
			pk, err := e.pack(nil, c.Argument(6), &transfer{})
			if err != nil {
				panic(e.domErr("DataCloneError", err.Error()))
			}
			val = pk
		}
		args := c.Arguments[1:]
		if op == "put" && len(args) > 5 {
			args = args[:5]
		}
		out, name, msg := idbCall(e, op, idbArgs(args), val)
		if name != "" {
			panic(e.domErr(name, msg))
		}
		return e.idbValue(out)
	})
	// idbHooks(events, cleanup): what the databases tell the scripts,
	// and the transactions' deactivation after a task.
	host.Set("idbHooks", func(c sobek.FunctionCall) sobek.Value {
		e.idbHookFn, e.idbCleanupFn = c.Argument(0), c.Argument(1)
		return sobek.Undefined()
	})
	host.Set("idbArm", func(c sobek.FunctionCall) sobek.Value {
		e.idbArmed = true
		return sobek.Undefined()
	})
	// idbFire(target, event, parents): dispatches a trusted event along
	// target and its parents; 1 if no listener canceled it, plus 2 if
	// a listener threw.
	host.Set("idbFire", func(c sobek.FunctionCall) sobek.Value {
		return vm.ToValue(e.idbFire(c.Argument(0), c.Argument(1), c.Argument(2)))
	})
	// idbTask(f): f as a task; if it gives [target, event, parents,
	// after], the event's dispatched from the task (no script under it,
	// so promise jobs run after each listener), then after(result).
	host.Set("idbTask", func(c sobek.FunctionCall) sobek.Value {
		f := c.Argument(0)
		e.post(func() {
			o, ok := e.call(f, sobek.Undefined()).(*sobek.Object)
			if !ok || o.ClassName() != "Array" {
				return
			}
			r := e.idbFire(o.Get("0"), o.Get("1"), o.Get("2"))
			e.call(o.Get("3"), sobek.Undefined(), vm.ToValue(r))
		})
		return sobek.Undefined()
	})
	// idbArray(v): whether v is an array (not a proxy for one).
	host.Set("idbArray", func(c sobek.FunctionCall) sobek.Value {
		o, ok := c.Argument(0).(*sobek.Object)
		if !ok {
			return vm.ToValue(false)
		}
		if _, p := o.Export().(sobek.Proxy); p {
			return vm.ToValue(false)
		}
		return vm.ToValue(o.ClassName() == "Array")
	})
	vm.GlobalObject().Set("__host", host)
	e.vm.MarkBuiltin("idb")
	e.builtin("idb", scriptIDB)
}

// idbFire dispatches a trusted event along target and its parents: 1 if
// no listener canceled it, plus 2 if a listener threw.
func (e *scriptEnv) idbFire(target, event, parentList sobek.Value) int {
	x := eventOf(event)
	t := e.targetOf(target)
	if x == nil || t == nil || x.dispatching {
		return 0
	}
	var parents []any
	if o, ok := parentList.(*sobek.Object); ok {
		n := int(o.Get("length").ToInteger())
		for i := range n {
			if p, ok := o.Get(itoa(i)).(*sobek.Object); ok {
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

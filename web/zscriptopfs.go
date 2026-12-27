package web

import (
	_ "embed"
	"errors"
	"mime"
	"path"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// The origin private file system's host calls (opfs.go does the work,
// zscript_opfs.js has the interfaces).

//go:embed zscript_opfs.js
var scriptOPFS string

// fsRef is a file handle on its way in a message: one of origin's (its
// storage's key).
type fsRef struct {
	origin string
	parts  []string // its kind, then its path
}

// opfs is the store of e's origin; false if it has none (it's opaque).
func (e *scriptEnv) opfs() (*opfsStore, bool) {
	key, opaque := e.idbOrigin()
	if opaque {
		return nil, false
	}
	dir, k, _ := strings.Cut(key, "\x00")
	return opfsOf(dir, k), true
}

func (e *scriptEnv) setupOPFS() {
	if e.hostObj == nil || !e.secureContext() {
		return
	}
	host, vm := e.hostObj, e.vm
	open, seq := map[int]*opfsOpen{}, 0
	host.SetOperation("opfs", 0, func(c js.Call) js.Value {
		v, err := func() (js.Value, error) {
			own, ok := e.opfs()
			if !ok {
				return js.Undefined, &opfsErr{"SecurityError", "Storage directory access is denied."}
			}
			names := func(i int) []string {
				l, _ := idbArg(c.Arg(i)).([]any)
				out := make([]string, len(l))
				for i, x := range l {
					out[i], _ = x.(string)
				}
				return out
			}
			keep := func(o *opfsOpen, err error) (js.Value, error) {
				if err != nil {
					return js.Undefined, err
				}
				seq++
				open[seq] = o
				return js.Float(float64(seq)), nil
			}
			// (a path of the user's is their files' store's to deal with)
			s, mine := own, false
			for _, i := range []int{1, 2} {
				if l := names(i); len(l) > 0 && l[0] == localMark {
					s, mine = e.local().opfsStore, true
				}
			}
			num := func(i int) int64 { return int64(min(c.Arg(i).ToNumber(), 1<<53)) }
			switch op := c.Arg(0).String(); op {
			case "root":
				return js.Undefined, nil
			case "get":
				p, dir, create := names(1), c.Arg(2).Truthy(), c.Arg(3).Truthy()
				if mine {
					if err := e.localMay(p, false); err != nil {
						return js.Undefined, err
					}
				}
				return js.Undefined, s.get(p, dir, create)
			case "remove":
				if mine {
					if err := e.localMay(names(1), true); err != nil {
						return js.Undefined, err
					}
				}
				return js.Undefined, s.remove(names(1), c.Arg(2).Truthy())
			case "move":
				if mine {
					if err := errors.Join(e.localMay(names(1), true), e.localMay(names(2), true)); err != nil {
						return js.Undefined, errLocalDenied
					}
				}
				return js.Undefined, s.move(names(1), names(2))
			case "list":
				if mine {
					if err := e.localMay(names(1), false); err != nil {
						return js.Undefined, err
					}
				}
				l, err := s.list(names(1))
				out := make([]any, len(l))
				for i, x := range l {
					out[i] = []any{x.name, x.dir}
				}
				return vm.ToValue(out), err
			case "read":
				p := names(1)
				b, mod, err := s.read(p)
				if err != nil {
					return js.Undefined, err
				}
				o := vm.NewObject()
				o.Set("data", vm.NewArrayBuffer(b).Value())
				o.Set("modified", js.Float(float64(mod.UnixMilli())))
				t, _ := mediaType(mime.TypeByExtension(strings.ToLower(path.Ext(p[len(p)-1]))))
				o.Set("type", js.Str(t))
				return o.Value(), nil
			case "stream":
				if mine {
					if err := e.localMay(names(1), true); err != nil {
						return js.Undefined, err
					}
				}
				return keep(s.open(e.ctx, names(1), true, c.Arg(2).Truthy(), c.Arg(3).String()))
			case "hold":
				return keep(s.hold(e.ctx, names(1)))
			case "sync":
				if mine {
					return js.Undefined, &opfsErr{"InvalidStateError", "Access Handles may only be created on temporary file systems"}
				}
				return keep(s.open(e.ctx, names(1), false, true, c.Arg(2).String()))
			default:
				id := int(c.Arg(1).ToNumber())
				o := open[id]
				if o == nil {
					if op == "close" {
						return js.Undefined, nil
					}
					return js.Undefined, &opfsErr{"InvalidStateError", "The file is closed."}
				}
				switch op {
				case "close":
					delete(open, id)
					o.close()
				case "commit":
					delete(open, id)
					return js.Undefined, o.commit()
				case "flush":
					return js.Undefined, o.file.Sync()
				case "size":
					return js.Float(float64(o.size())), nil
				case "truncate":
					return js.Undefined, o.truncate(num(2))
				case "write":
					return js.Undefined, o.write(bufferBytes(c.Arg(2)), num(3))
				case "readAt":
					at := num(3)
					b := make([]byte, max(0, min(num(2), o.size()-at)))
					n, _ := o.file.ReadAt(b, at)
					return vm.NewArrayBuffer(b[:n]).Value(), nil
				}
			}
			return js.Undefined, nil
		}()
		if err == nil {
			return v
		}
		var oe *opfsErr
		if !errors.As(err, &oe) {
			oe = &opfsErr{"UnknownError", "The file system failed."} // (not how: it'd tell where)
		}
		o := vm.NewObject()
		o.Set("failed", js.Str(oe.name))
		o.Set("message", js.Str(oe.msg))
		return o.Value()
	})
	if e.worker != nil && !e.worker.shared && !e.worker.service {
		host.Set("opfsSync", js.Bool(true))
	}
	host.SetOperation("opfsClone", 2, func(c js.Call) js.Value {
		e.fsOutFn, e.fsInFn = c.Arg(0), c.Arg(1)
		return js.Undefined
	})
	e.setupPickers(host)
	e.hostBuiltin("opfs", scriptOPFS)
}

// fsOut is o, if it's a file handle, as a packet holds it; fsIn makes it
// here, if here is its origin.
func (e *scriptEnv) fsOut(o *js.Object) (fsRef, bool) {
	if e.fsOutFn.IsUndefined() {
		return fsRef{}, false
	}
	l, ok := idbArg(e.call(e.fsOutFn, js.Undefined, o.Value())).([]any)
	if !ok {
		return fsRef{}, false
	}
	r := fsRef{}
	r.origin, _ = e.idbOrigin()
	for _, x := range l {
		s, _ := x.(string)
		r.parts = append(r.parts, s)
	}
	return r, true
}

func (e *scriptEnv) fsIn(r fsRef) (js.Value, error) {
	if k, opaque := e.idbOrigin(); opaque || k != r.origin || e.fsInFn.IsUndefined() {
		return js.Undefined, &js.CloneError{What: "A FileSystemHandle"}
	}
	path := make([]any, len(r.parts)-1)
	for i, p := range r.parts[1:] {
		path[i] = p
	}
	return e.call(e.fsInFn, js.Undefined, js.Str(r.parts[0]), e.vm.ToValue(path)), nil
}

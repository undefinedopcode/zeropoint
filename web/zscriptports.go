package web

// MessagePorts and BroadcastChannels across runtimes (each window has
// its own). A port is an endpoint here, owned by the runtime its object
// is in; transferring it in a message makes a new object for it in the
// receiving runtime, and the old one is dead. Messages are cloned into
// the runtime of the port they're for when they're sent, and delivered
// there as tasks. A BroadcastChannel reaches the others of its name in
// every window of its origin.

import (
	"strconv"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

// msgPort is one end of a MessageChannel.
type msgPort struct {
	id     uint64
	other  *msgPort
	env    *scriptEnv
	obj    *sobek.Object
	closed bool
}

// bcast is a BroadcastChannel object, in env.
type bcast struct {
	key string // origin and name
	env *scriptEnv
	obj *sobek.Object
}

var msgReg struct {
	sync.Mutex
	ports    map[uint64]*msgPort
	next     uint64
	channels map[string][]*bcast
}

func portByID(id uint64) *msgPort {
	msgReg.Lock()
	defer msgReg.Unlock()
	return msgReg.ports[id]
}

// newPort registers port object o, in e.
func (e *scriptEnv) newPort(o *sobek.Object) *msgPort {
	msgReg.Lock()
	defer msgReg.Unlock()
	if msgReg.ports == nil {
		msgReg.ports = map[uint64]*msgPort{}
	}
	msgReg.next++
	p := &msgPort{id: msgReg.next, env: e, obj: o}
	msgReg.ports[p.id] = p
	return p
}

// transfer is a message's transfer list: its ports (by their objects
// in the sending runtime) and array buffers.
type transfer struct {
	ports map[*sobek.Object]*msgPort
	order []*msgPort
}

// transferOf reads a transfer list (the ids the prelude found for its
// ports, beside the objects).
func (e *scriptEnv) transferOf(objs, ids sobek.Value) *transfer {
	t := &transfer{ports: map[*sobek.Object]*msgPort{}}
	o, _ := objs.(*sobek.Object)
	io, _ := ids.(*sobek.Object)
	if o == nil || io == nil {
		return t
	}
	n := int(o.Get("length").ToInteger())
	for i := range n {
		po, _ := o.Get(itoa(i)).(*sobek.Object)
		p := portByID(uint64(io.Get(itoa(i)).ToInteger()))
		if po == nil || p == nil || p.env != e {
			continue
		}
		t.ports[po] = p
		t.order = append(t.order, p)
	}
	return t
}

// cloneFor clones data from e's runtime into dst's, carrying the ports
// t transfers: each becomes a new port object in dst (with the messages
// waiting at it), wherever it is in the data, and the list of them is
// the event's ports. A port not in the list can't be cloned.
func (e *scriptEnv) cloneFor(dst *scriptEnv, data sobek.Value, t *transfer) (sobek.Value, sobek.Value, error) {
	made := map[*msgPort]sobek.Value{}
	move := func(p *msgPort) sobek.Value {
		if v, ok := made[p]; ok {
			return v
		}
		var waiting sobek.Value = sobek.Undefined()
		if e.portTakeFn != nil {
			if q := e.call(e.portTakeFn, sobek.Undefined(), p.obj); q != nil {
				if c, err := e.vm.StructuredCloneTo(dst.vm, q, func(o *sobek.Object) (sobek.Value, bool, error) {
					if dst == e {
						return e.cloneHost(o)
					}
					return e.crossCloneHost(dst, o)
				}); err == nil {
					waiting = c
				}
			}
		}
		var obj sobek.Value = sobek.Undefined()
		if dst.portMakeFn != nil {
			obj = dst.call(dst.portMakeFn, sobek.Undefined(), dst.vm.ToValue(p.id), waiting)
		}
		msgReg.Lock()
		p.env = dst
		p.obj, _ = obj.(*sobek.Object)
		msgReg.Unlock()
		made[p] = obj
		return obj
	}
	host := func(o *sobek.Object) (sobek.Value, bool, error) {
		if p := t.ports[o]; p != nil {
			return move(p), true, nil
		}
		if port, _ := e.vm.Get("MessagePort").(*sobek.Object); port != nil && e.vm.InstanceOf(o, port) {
			return nil, false, &sobek.CloneError{What: "A MessagePort not in the transfer list"}
		}
		if dst == e {
			return e.cloneHost(o)
		}
		return e.crossCloneHost(dst, o)
	}
	copy, err := e.vm.StructuredCloneTo(dst.vm, data, host)
	if err != nil {
		return nil, nil, err
	}
	var ports []any
	for _, p := range t.order {
		ports = append(ports, move(p))
	}
	return copy, dst.vm.NewArray(ports...), nil
}

// portDeliver queues data at port p, in p's runtime, as a task.
func portDeliver(p *msgPort, data, ports sobek.Value) {
	pe := p.env
	pe.post(func() {
		msgReg.Lock()
		here := p.env == pe && !p.closed
		obj := p.obj
		msgReg.Unlock()
		if here && obj != nil && pe.portMsgFn != nil {
			pe.call(pe.portMsgFn, sobek.Undefined(), obj, data, ports)
		}
	})
}

// setupPorts gives the prelude ports and channels.
func (e *scriptEnv) setupPorts(host *sobek.Object) {
	vm := e.vm
	host.Set("portPair", func(c sobek.FunctionCall) sobek.Value {
		a, b := e.newPort(c.Argument(0).ToObject(vm)), e.newPort(c.Argument(1).ToObject(vm))
		a.other, b.other = b, a
		return vm.ToValue([]any{a.id, b.id})
	})
	host.Set("portHooks", func(c sobek.FunctionCall) sobek.Value {
		e.portMsgFn, e.portMakeFn, e.portTakeFn, e.portCloseFn = c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
		return sobek.Undefined()
	})
	// portPost(id, data, transferObjs, transferPortIds)
	host.Set("portPost", func(c sobek.FunctionCall) sobek.Value {
		p := portByID(uint64(c.Argument(0).ToInteger()))
		if p == nil || p.env != e {
			return sobek.Undefined()
		}
		t := e.transferOf(c.Argument(2), c.Argument(3))
		msgReg.Lock()
		to := p.other
		msgReg.Unlock()
		if to == nil || p.closed || to.closed {
			// Nowhere to go: the ports in it are lost with it.
			for _, x := range t.order {
				e.closePort(x)
			}
			return sobek.Undefined()
		}
		data, ports, err := e.cloneFor(to.env, c.Argument(1), t)
		if err != nil {
			panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'MessagePort': "+err.Error()))
		}
		portDeliver(to, data, ports)
		return sobek.Undefined()
	})
	host.Set("portClose", func(c sobek.FunctionCall) sobek.Value {
		if p := portByID(uint64(c.Argument(0).ToInteger())); p != nil && p.env == e {
			e.closePort(p)
		}
		return sobek.Undefined()
	})

	host.Set("bcOpen", func(c sobek.FunctionCall) sobek.Value {
		b := &bcast{key: e.bcKey(c.Argument(1).String()), env: e, obj: c.Argument(0).ToObject(vm)}
		msgReg.Lock()
		if msgReg.channels == nil {
			msgReg.channels = map[string][]*bcast{}
		}
		msgReg.channels[b.key] = append(msgReg.channels[b.key], b)
		msgReg.Unlock()
		return sobek.Undefined()
	})
	host.Set("bcClose", func(c sobek.FunctionCall) sobek.Value {
		o := c.Argument(0).ToObject(vm)
		msgReg.Lock()
		for k, l := range msgReg.channels {
			for i, b := range l {
				if b.obj == o && b.env == e {
					msgReg.channels[k] = append(l[:i:i], l[i+1:]...)
					break
				}
			}
		}
		msgReg.Unlock()
		return sobek.Undefined()
	})
	host.Set("bcHook", func(c sobek.FunctionCall) sobek.Value {
		e.bcMsgFn = c.Argument(0)
		return sobek.Undefined()
	})
	// bcPost(obj, name, data): to the others of the name and origin.
	host.Set("bcPost", func(c sobek.FunctionCall) sobek.Value {
		o := c.Argument(0).ToObject(vm)
		key := e.bcKey(c.Argument(1).String())
		msgReg.Lock()
		to := append([]*bcast(nil), msgReg.channels[key]...)
		msgReg.Unlock()
		from := e.z.docOrigin()
		for _, b := range to {
			if b.obj == o && b.env == e {
				continue
			}
			data, err := e.vm.StructuredCloneTo(b.env.vm, c.Argument(2), func(x *sobek.Object) (sobek.Value, bool, error) {
				if b.env == e {
					return e.cloneHost(x)
				}
				return e.crossCloneHost(b.env, x)
			})
			if err != nil {
				panic(e.domErr("DataCloneError", "Failed to execute 'postMessage' on 'BroadcastChannel': "+err.Error()))
			}
			b := b
			b.env.post(func() {
				if b.env.bcMsgFn != nil {
					b.env.call(b.env.bcMsgFn, sobek.Undefined(), b.obj, data, b.env.vm.ToValue(from))
				}
			})
		}
		return sobek.Undefined()
	})
}

// closePort closes p: its other end hears close, and both are done.
func (e *scriptEnv) closePort(p *msgPort) {
	msgReg.Lock()
	if p.closed {
		msgReg.Unlock()
		return
	}
	p.closed = true
	o := p.other
	p.other = nil
	delete(msgReg.ports, p.id)
	if o != nil {
		o.other = nil
	}
	msgReg.Unlock()
	if o != nil && !o.closed {
		oe := o.env
		oe.post(func() {
			if oe.portCloseFn != nil && o.obj != nil && o.env == oe {
				oe.call(oe.portCloseFn, sobek.Undefined(), o.obj)
			}
		})
	}
}

// dropMessaging forgets e's ports and channels (its document's gone):
// the other ends of its ports hear close.
func (e *scriptEnv) dropMessaging() {
	msgReg.Lock()
	var mine []*msgPort
	for _, p := range msgReg.ports {
		if p.env == e {
			mine = append(mine, p)
		}
	}
	for k, l := range msgReg.channels {
		kept := l[:0]
		for _, b := range l {
			if b.env != e {
				kept = append(kept, b)
			}
		}
		if len(kept) == 0 {
			delete(msgReg.channels, k)
		} else {
			msgReg.channels[k] = kept
		}
	}
	msgReg.Unlock()
	for _, p := range mine {
		e.closePort(p)
	}
}

// bcKey is the channel a BroadcastChannel of this name in e is on: its
// origin's (an opaque origin is its window's alone).
func (e *scriptEnv) bcKey(name string) string {
	o := e.z.docOrigin()
	if o == "null" {
		o = "null:" + strconv.FormatUint(e.z.winHandle(), 10)
	}
	return o + "\x00" + name
}

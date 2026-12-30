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

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// msgPort is one end of a MessageChannel.
type msgPort struct {
	id     uint64
	other  *msgPort
	env    *scriptEnv
	obj    *js.Object
	closed bool
	// held are messages for it that came with it, or while it was on its
	// way to env (in a message not yet arrived), till its object's made.
	held []*packet
}

// bcast is a BroadcastChannel object, in env.
type bcast struct {
	key string // origin and name
	env *scriptEnv
	obj *js.Object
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
func (e *scriptEnv) newPort(o *js.Object) *msgPort {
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
	ports map[*js.Object]*msgPort
	order []*msgPort
	// streams: the streams it transfers, each going as its ports (the
	// prelude piped them there); moving, those ports.
	streams map[*js.Object]streamRef
	moving  []*msgPort
	// canvases: the OffscreenCanvases it transfers.
	canvases map[*js.Object]canvasRef
}

// A streamRef stands for a stream in a packet's data: its kind ("r"
// readable, "w" writable, "t" transform) and the port (two for a
// transform stream) it's made again from where it arrives.
type streamRef struct {
	kind   string
	p1, p2 *msgPort
}

// transferOf reads a transfer list (the ids the prelude found for its
// ports, beside the objects).
func (e *scriptEnv) transferOf(objs, ids js.Value) *transfer {
	t := &transfer{ports: map[*js.Object]*msgPort{}, streams: map[*js.Object]streamRef{}, canvases: map[*js.Object]canvasRef{}}
	o := objs.Object()
	io := ids.Object()
	if o == nil || io == nil {
		return t
	}
	n := int(o.Get("length").ToInteger())
	for i := range n {
		po := o.Get(itoa(i)).Object()
		if sr := io.Get(itoa(i)).Object(); sr != nil && po != nil && sr.Get("0").String() == "c" {
			t.canvases[po] = e.canvasOut(uint64(sr.Get("1").ToInteger()), int(sr.Get("2").ToInteger()), int(sr.Get("3").ToInteger()))
			continue
		}
		if sr := io.Get(itoa(i)).Object(); sr != nil && po != nil {
			r := streamRef{kind: sr.Get("0").String(), p1: portByID(uint64(sr.Get("1").ToInteger())), p2: portByID(uint64(sr.Get("2").ToInteger()))}
			if r.p1 == nil || r.p1.env != e || r.kind == "t" && (r.p2 == nil || r.p2.env != e) {
				continue
			}
			t.streams[po] = r
			t.moving = append(t.moving, r.p1)
			if r.kind == "t" {
				t.moving = append(t.moving, r.p2)
			}
			continue
		}
		p := portByID(uint64(io.Get(itoa(i)).ToInteger()))
		if po == nil || p == nil || p.env != e {
			continue
		}
		t.ports[po] = p
		t.order = append(t.order, p)
	}
	return t
}

// A packet is a message on its way to another runtime, which may be on
// another thread (a worker's): its data serialized in the sender's
// runtime, to be made in the receiver's, there. Ports it transfers are
// the receiver's from when it's sent, and made as objects there when it
// arrives.
type packet struct {
	data  *js.Serialized
	ports []*msgPort // the transfer list's, in order (the event's ports)
}

// portRef and blobRef stand for a port and a Blob in a packet's data.
type portRef struct{ p *msgPort }

type blobRef struct {
	data         []byte
	ctype, name  string
	file         bool
	lastModified int64
}

// pack serializes data for dst, moving the ports t transfers there (with
// the messages waiting at them): wherever a port is in the data, it's the
// new one there. A port not in the list can't be sent; nor can a node.
// e's thread.
func (e *scriptEnv) pack(dst *scriptEnv, data js.Value, t *transfer) (*packet, error) {
	moved := map[*msgPort]bool{}
	movedObj := map[*js.Object]*msgPort{} // their objects here, by which the data has them
	var host func(o *js.Object) (any, bool, error)
	var move func(p *msgPort)
	move = func(p *msgPort) {
		if moved[p] {
			return
		}
		moved[p] = true
		// The messages waiting at it (not yet dispatched here) go with it,
		// ports and all.
		var held []*packet
		if !e.portTakeFn.IsUndefined() && p.obj != nil {
			if q := e.call(e.portTakeFn, js.Undefined, p.obj.Value()).Object(); q != nil {
				n := int(q.Get("length").ToInteger())
				for i := range n {
					m := q.Get(itoa(i)).Object()
					if m == nil {
						continue
					}
					pk := &packet{}
					if ps := m.Get("1").Object(); ps != nil {
						for j := range int(ps.Get("length").ToInteger()) {
							if po := ps.Get(itoa(j)).Object(); po != nil {
								if x := e.portOf(po); x != nil {
									move(x) // its ports go too
									pk.ports = append(pk.ports, x)
								}
							}
						}
					}
					if s, err := e.vm.Serialize(m.Get("0"), host); err == nil {
						pk.data = s
					}
					held = append(held, pk)
				}
			}
		}
		if p.obj != nil {
			movedObj[p.obj] = p
		}
		msgReg.Lock()
		p.held = append(held, p.held...)
		p.env, p.obj = dst, nil // made there when the message arrives
		msgReg.Unlock()
	}
	host = func(o *js.Object) (any, bool, error) {
		if r, ok := t.streams[o]; ok {
			return r, true, nil
		}
		if r, ok := t.canvases[o]; ok {
			return r, true, nil
		}
		if p := t.ports[o]; p != nil {
			return portRef{p}, true, nil
		}
		if port := e.vm.Global().Get("MessagePort").Object(); port != nil && e.vm.InstanceOf(o.Value(), port) {
			if p := movedObj[o]; p != nil {
				return portRef{p}, true, nil // a waiting message's, moving with it
			}
			return nil, false, &js.CloneError{What: "A MessagePort not in the transfer list"}
		}
		if name := e.unclonable(o); name != "" {
			return nil, false, uncloned(name)
		}
		return e.blobOut(o)
	}
	s, err := e.vm.Serialize(data, host)
	if err != nil {
		return nil, err
	}
	pk := &packet{data: s, ports: t.order}
	for _, p := range t.order {
		move(p)
	}
	for _, p := range t.moving {
		move(p)
	}
	return pk, nil
}

// portOf is the port whose object in e's runtime o is.
func (e *scriptEnv) portOf(o *js.Object) *msgPort {
	msgReg.Lock()
	defer msgReg.Unlock()
	for _, p := range msgReg.ports {
		if p.obj == o && p.env == e {
			return p
		}
	}
	return nil
}

// blobOut is a Blob or File in a message, as a packet holds it; nodes
// can't go.
func (e *scriptEnv) blobOut(o *js.Object) (any, bool, error) {
	if e.nodeOf(o.Value()) != nil {
		return nil, false, nodeUncloned(o)
	}
	if r, ok := e.kitOut(o); ok {
		return r, true, nil
	}
	if r, ok := e.excOut(o); ok {
		return r, true, nil
	}
	if r, ok := e.fsOut(o); ok {
		return r, true, nil
	}
	blob := e.vm.Global().Get("Blob").Object()
	if blob == nil || !e.vm.InstanceOf(o.Value(), blob) {
		return nil, false, nil
	}
	if e.blobBytesFn.IsUndefined() {
		return nil, false, &js.CloneError{What: "A Blob"}
	}
	r := blobRef{data: bufferBytes(e.call(e.blobBytesFn, js.Undefined, o.Value())), ctype: o.Get("type").String()}
	if file := e.vm.Global().Get("File").Object(); file != nil && e.vm.InstanceOf(o.Value(), file) {
		r.file, r.name, r.lastModified = true, o.Get("name").String(), o.Get("lastModified").ToInteger()
	}
	return r, true, nil
}

// excRef is a DOMException on its way.
type excRef struct{ name, msg, stack string }

// excOut is o, if it's a DOMException, as a packet holds it; excIn makes
// it here.
func (e *scriptEnv) excOut(o *js.Object) (excRef, bool) {
	c := e.vm.Global().Get("DOMException").Object()
	if e.excFn.IsUndefined() || c == nil || !e.vm.InstanceOf(o.Value(), c) {
		return excRef{}, false
	}
	return excRef{o.Get("name").String(), o.Get("message").String(), o.Get("stack").String()}, true
}

func (e *scriptEnv) excIn(r excRef) js.Value {
	return e.call(e.excFn, js.Undefined, e.vm.ToValue(r.msg), e.vm.ToValue(r.name), e.vm.ToValue(r.stack))
}

// unpack makes a packet's data in e's runtime (its thread), and the
// event's ports: each transferred port's object here, made now.
func (e *scriptEnv) unpack(pk *packet) (js.Value, js.Value, error) {
	vm := e.vm
	var data js.Value = js.Undefined
	if pk.data != nil {
		v, err := vm.Deserialize(pk.data, e.hostIn)
		if err != nil {
			return js.Undefined, js.Undefined, err
		}
		data = v
	}
	var ports []any
	for _, p := range pk.ports {
		ports = append(ports, e.portHere(p))
	}
	return data, vm.ToValue(ports), nil
}

// hostIn makes a platform object serialized elsewhere here.
func (e *scriptEnv) hostIn(x any) (js.Value, error) {
	vm := e.vm
	switch r := x.(type) {
	case portRef:
		return e.portHere(r.p), nil
	case streamRef:
		if e.streamInFn.IsUndefined() {
			return js.Undefined, &js.CloneError{What: "A stream"}
		}
		p2 := js.Undefined
		if r.p2 != nil {
			p2 = e.portHere(r.p2)
		}
		return e.call(e.streamInFn, js.Undefined, vm.ToValue(r.kind), e.portHere(r.p1), p2), nil
	case canvasRef:
		return e.canvasIn(r)
	case excRef:
		return e.excIn(r), nil
	case kitRef:
		return e.kitIn(r)
	case fsRef:
		return e.fsIn(r)
	case blobRef:
		opts := vm.NewObject()
		opts.Set("type", js.Str(r.ctype))
		parts := vm.NewArray(vm.NewArrayBuffer(append([]byte(nil), r.data...)).Value())
		if r.file {
			f := vm.Global().Get("File").Object()
			if f == nil {
				return js.Undefined, &js.CloneError{What: "A File"}
			}
			opts.Set("lastModified", js.Float(float64(r.lastModified)))
			o, err := vm.Construct(f.Value(), parts.Value(), vm.ToValue(r.name), opts.Value())
			return o.Value(), err
		}
		b := vm.Global().Get("Blob").Object()
		if b == nil {
			return js.Undefined, &js.CloneError{What: "A Blob"}
		}
		o, err := vm.Construct(b.Value(), parts.Value(), opts.Value())
		return o.Value(), err
	}
	return js.Undefined, &js.CloneError{What: "A platform object"}
}

// portHere is p's object in e's runtime, made if it's just arrived (with
// the messages that came with it, or while it was on its way).
func (e *scriptEnv) portHere(p *msgPort) js.Value {
	msgReg.Lock()
	obj, held := p.obj, p.held
	if obj == nil && p.env == e {
		p.held = nil
	}
	msgReg.Unlock()
	if obj != nil || e.portMakeFn.IsUndefined() {
		if obj == nil {
			return js.Undefined
		}
		return obj.Value()
	}
	var waiting []any
	for _, pk := range held {
		if d, ps, err := e.unpack(pk); err == nil {
			waiting = append(waiting, e.vm.NewArray(d, ps))
		}
	}
	v := e.call(e.portMakeFn, js.Undefined, e.vm.ToValue(p.id), e.vm.ToValue(waiting))
	o := v.Object()
	msgReg.Lock()
	if p.env == e {
		p.obj = o
	}
	msgReg.Unlock()
	return v
}

// portDeliver queues a message at port p, in p's runtime, as a task
// (sent on, if the port's moved on since).
func portDeliver(p *msgPort, pk *packet) {
	msgReg.Lock()
	pe := p.env
	msgReg.Unlock()
	if pe == nil {
		return
	}
	pe.post(func() {
		msgReg.Lock()
		env, closed, obj := p.env, p.closed, p.obj
		if env == pe && !closed && obj == nil {
			p.held = append(p.held, pk) // it's on its way here: with it when it comes
		}
		msgReg.Unlock()
		switch {
		case env != pe:
			portDeliver(p, pk)
		case closed || obj == nil:
		case !pe.portMsgFn.IsUndefined():
			data, ports, err := pe.unpack(pk)
			if err != nil {
				pe.log("error", "a message couldn't be read: "+err.Error())
				return
			}
			pe.call(pe.portMsgFn, js.Undefined, obj.Value(), data, ports)
		}
	})
}

// setupPorts gives the prelude ports and channels.
func (e *scriptEnv) setupPorts(host *js.Object) {
	vm := e.vm
	host.SetOperation("portPair", 0, func(c js.Call) js.Value {
		a, b := e.newPort(vm.ToObject(c.Arg(0))), e.newPort(vm.ToObject(c.Arg(1)))
		a.other, b.other = b, a
		return vm.ToValue([]any{a.id, b.id})
	})
	// streamHooks(streamIn): makes a stream that came in a message.
	host.SetOperation("streamHooks", 0, func(c js.Call) js.Value {
		e.streamInFn = c.Arg(0)
		return js.Undefined
	})
	// cloneTransfer(data, transferObjs, transferIds): structuredClone with
	// a transfer list, as a message to here.
	host.SetOperation("cloneTransfer", 0, func(c js.Call) js.Value {
		pk, err := e.pack(e, c.Arg(0), e.transferOf(c.Arg(1), c.Arg(2)))
		if err == nil {
			var v js.Value
			if v, _, err = e.unpack(pk); err == nil {
				return v
			}
		}
		if ex, ok := err.(*js.Exception); ok {
			panic(ex.Value()) // (a getter's throwing: thrown as it is)
		}
		panic(e.domErr("DataCloneError", err.Error()))
	})
	host.SetOperation("portHooks", 0, func(c js.Call) js.Value {
		e.portMsgFn, e.portMakeFn, e.portTakeFn, e.portCloseFn = c.Arg(0), c.Arg(1), c.Arg(2), c.Arg(3)
		return js.Undefined
	})
	// portPost(id, data, transferObjs, transferPortIds)
	host.SetOperation("portPost", 0, func(c js.Call) js.Value {
		p := portByID(uint64(c.Arg(0).ToInteger()))
		if p == nil || p.env != e {
			return js.Undefined
		}
		t := e.transferOf(c.Arg(2), c.Arg(3))
		msgReg.Lock()
		to := p.other
		msgReg.Unlock()
		if to == nil || p.closed || to.closed {
			// Nowhere to go: the ports in it are lost with it.
			for _, x := range append(t.order, t.moving...) {
				e.closePort(x)
			}
			return js.Undefined
		}
		pk, err := e.pack(to.env, c.Arg(1), t)
		if err != nil {
			panic(e.domErr("DataCloneError", err.Error()))
		}
		portDeliver(to, pk)
		return js.Undefined
	})
	host.SetOperation("portClose", 0, func(c js.Call) js.Value {
		if p := portByID(uint64(c.Arg(0).ToInteger())); p != nil && p.env == e {
			e.closePort(p)
		}
		return js.Undefined
	})

	host.SetOperation("bcOpen", 0, func(c js.Call) js.Value {
		b := &bcast{key: e.bcKey(c.Arg(1).String()), env: e, obj: vm.ToObject(c.Arg(0))}
		msgReg.Lock()
		if msgReg.channels == nil {
			msgReg.channels = map[string][]*bcast{}
		}
		msgReg.channels[b.key] = append(msgReg.channels[b.key], b)
		msgReg.Unlock()
		return js.Undefined
	})
	host.SetOperation("bcClose", 0, func(c js.Call) js.Value {
		o := vm.ToObject(c.Arg(0))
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
		return js.Undefined
	})
	host.SetOperation("bcHook", 0, func(c js.Call) js.Value {
		e.bcMsgFn = c.Arg(0)
		return js.Undefined
	})
	// bcPost(obj, name, data): to the others of the name and origin.
	host.SetOperation("bcPost", 0, func(c js.Call) js.Value {
		o := vm.ToObject(c.Arg(0))
		key := e.bcKey(c.Arg(1).String())
		msgReg.Lock()
		to := append([]*bcast(nil), msgReg.channels[key]...)
		msgReg.Unlock()
		from := e.z.docOrigin()
		pk, err := e.pack(nil, c.Arg(2), &transfer{})
		if err != nil {
			panic(e.domErr("DataCloneError", err.Error()))
		}
		for _, b := range to {
			if b.obj == o && b.env == e {
				continue
			}
			b.env.post(func() {
				if b.env.bcMsgFn.IsUndefined() {
					return
				}
				data, _, err := b.env.unpack(pk)
				if err != nil {
					b.env.log("error", "a message couldn't be read: "+err.Error())
					return
				}
				b.env.call(b.env.bcMsgFn, js.Undefined, b.obj.Value(), data, b.env.vm.ToValue(from))
			})
		}
		return js.Undefined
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
		msgReg.Lock()
		oe := o.env
		msgReg.Unlock()
		if oe != nil {
			oe.post(func() {
				msgReg.Lock()
				obj, here := o.obj, o.env == oe
				msgReg.Unlock()
				if !oe.portCloseFn.IsUndefined() && obj != nil && here {
					oe.call(oe.portCloseFn, js.Undefined, obj.Value())
				}
			})
		}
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
	} else {
		o = e.z.storageKey(e.z.pageURL()) // partitioned, as storage is
	}
	return e.z.storageDir + "\x00" + o + "\x00" + name
}

// unclonable names the platform interface o is one of that a message
// can't carry ("" when it isn't).
func (e *scriptEnv) unclonable(o *js.Object) string {
	for _, name := range unserializable {
		if c := e.vm.Global().Get(name).Object(); c != nil && e.vm.InstanceOf(o.Value(), c) {
			return name
		}
	}
	return ""
}

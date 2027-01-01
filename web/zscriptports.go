package web

// MessagePorts and BroadcastChannels across runtimes (each window has
// its own). A port is an endpoint here, owned by the runtime its object
// is in; transferring it in a message makes a new object for it in the
// receiving runtime, and the old one is dead. Messages are cloned into
// the runtime of the port they're for when they're sent, and delivered
// there as tasks. A BroadcastChannel reaches the others of its name in
// every window of its origin.

import (
	"errors"
	"strconv"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/wasm"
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

// transfer is a message's transfer list. What it lists is looked at again
// once the message's data has been read (whose getters may do anything),
// and moves then: settle.
type transfer struct {
	// refs are what stands for its objects in the data, but for its array
	// buffers.
	refs    map[*js.Object]*movedRef
	objs    []*js.Object
	buffers []*js.Object
	// ids is the prelude's: checks them all, and says how each goes.
	ids js.Value
	// ports, in order; moving, the ports its streams go as.
	order, moving []*msgPort
	store         bool // it's not a message: what's to be kept
}

// A movedRef is a transferred object in a packet's data: what makes it
// again, once that's known.
type movedRef struct{ val any }

// A streamRef stands for a stream in a packet's data: its kind ("r"
// readable, "w" writable, "t" transform) and the port (two for a
// transform stream) it's made again from where it arrives.
type streamRef struct {
	kind   string
	p1, p2 *msgPort
}

// transferOf reads a transfer list the prelude made: its objects, and what
// settles them.
func (e *scriptEnv) transferOf(objs, ids js.Value) *transfer {
	t := &transfer{refs: map[*js.Object]*movedRef{}, ids: ids}
	l := objs.Object()
	if l == nil {
		return t
	}
	for i := range l.Len() {
		o := l.GetIndex(i).Object()
		if o == nil {
			continue
		}
		t.objs = append(t.objs, o)
		if o.BufferState() != js.NoBuffer {
			t.buffers = append(t.buffers, o)
		} else {
			t.refs[o] = &movedRef{}
		}
	}
	return t
}

// settle has t's objects checked, the data read, and finds how each goes.
// (An error's the prelude's.)
func (e *scriptEnv) settle(t *transfer) error {
	if len(t.objs) == 0 {
		return nil
	}
	f, ok := assertFunction(t.ids)
	if !ok {
		return nil
	}
	v, err := f(js.Undefined)
	if err != nil {
		return err
	}
	ids := v.Object()
	port := func(v js.Value) *msgPort {
		if p := portByID(uint64(v.ToInteger())); p != nil && e.near(p.env) {
			return p
		}
		return nil
	}
	for i, o := range t.objs {
		r := t.refs[o]
		if r == nil {
			continue // (a buffer)
		}
		id := ids.GetIndex(i)
		l := id.Object()
		if l == nil {
			if p := port(id); p != nil {
				r.val = portRef{p}
				t.order = append(t.order, p)
			}
			continue
		}
		switch kind := l.GetIndex(0).String(); kind {
		case "c":
			r.val = e.canvasOut(uint64(l.GetIndex(1).ToInteger()), int(l.GetIndex(2).ToInteger()), int(l.GetIndex(3).ToInteger()))
		case "k": // an object of a kit's, or a bitmap
			if k, ok := e.kitMove(o); ok {
				r.val = k
			}
		default:
			s := streamRef{kind: kind, p1: port(l.GetIndex(1)), p2: port(l.GetIndex(2))}
			if s.p1 == nil || kind == "t" && s.p2 == nil {
				continue
			}
			r.val = s
			t.moving = append(t.moving, s.p1)
			if kind == "t" {
				t.moving = append(t.moving, s.p2)
			}
		}
	}
	return nil
}

// A packet is a message on its way to another runtime, which may be on
// another thread (a worker's): its data serialized in the sender's
// runtime, to be made in the receiver's, there. Ports it transfers are
// the receiver's from when it's sent, and made as objects there when it
// arrives.
type packet struct {
	data  *js.Serialized
	ports []*msgPort // the transfer list's, in order (the event's ports)
	moved []*msgPort // all it takes along
	// cluster is whose it is, if there's something in it that only the
	// agents of one cluster share (a video frame, a compiled module):
	// elsewhere the message can't be read.
	cluster any
}

// clusterOnly are the kits' kinds that don't leave their agent cluster.
var clusterOnly = map[string]string{"VideoFrame": "A VideoFrame", "AudioData": "AudioData",
	"EncodedVideoChunk": "Encoded chunks", "EncodedAudioChunk": "Encoded chunks"}

// cluster is e's agent cluster: its page's windows of one origin, with the
// dedicated workers those have. A shared or service worker's its own.
func (e *scriptEnv) cluster() any {
	for w := e.worker; w != nil; w = e.worker {
		if w.shared || w.service || w.owner == nil {
			return w
		}
		e = w.owner
	}
	return e.agent
}

// bound has pk's ports be dst's, for one packed before it was known.
func (pk *packet) bound(dst *scriptEnv) {
	msgReg.Lock()
	defer msgReg.Unlock()
	for _, p := range pk.moved {
		if p.env == nil {
			p.env = dst
		}
	}
}

// lost is for a message with nowhere to go: its ports are closed.
func (e *scriptEnv) lost(pk *packet) {
	for _, p := range pk.moved {
		e.closePort(p)
	}
}

var errCluster = errors.New("it has something of another agent cluster's")

// clusters says whether v, as hostOut gives it, stays in its cluster.
func clusters(v any) bool {
	switch v := v.(type) {
	case *wasm.Module:
		return true
	case kitRef:
		return clusterOnly[v.kind] != ""
	}
	return false
}

// packed is pack, its errors thrown by the binding running.
func (e *scriptEnv) packed(dst *scriptEnv, data js.Value, t *transfer) *packet {
	pk, err := e.pack(dst, data, t)
	if err != nil {
		panic(e.cloneErr(err))
	}
	return pk
}

// cloneErr is what a binding throws for a clone that failed: a getter's
// own error as it is, a DataCloneError for the rest.
func (e *scriptEnv) cloneErr(err error) any {
	if ex, ok := err.(*js.Exception); ok {
		return ex
	}
	return e.domErr("DataCloneError", err.Error())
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
	pk := &packet{}
	in := pk // (what's being serialized: it, or one waiting at a port)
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
					was := in
					in = pk
					if s, err := e.vm.Serialize(m.Get("0"), host); err == nil {
						pk.data = s
					}
					in = was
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
		if r := t.refs[o]; r != nil {
			// (a locked stream's refused as it's met, one locked since when
			// they're moved)
			if ids, ok := assertFunction(t.ids); ok {
				if v, err := ids(js.Undefined, o.Value()); err != nil {
					return nil, false, err
				} else if v.IsString() {
					return nil, false, &js.CloneError{What: v.String(), Why: "could not be cloned because it was locked"}
				}
			}
			return r, true, nil
		}
		if p := movedObj[o]; p != nil {
			return portRef{p}, true, nil // a waiting message's, moving with it
		}
		v, ok, err := e.hostOut(o, t.store)
		if ok && clusters(v) {
			in.cluster = e.cluster()
		}
		return v, ok, err
	}
	s, err := e.vm.Serialize(data, host, t.buffers...)
	if err != nil {
		return nil, err
	}
	if err := e.settle(t); err != nil {
		return nil, err
	}
	s.Take()
	for _, r := range t.refs {
		if clusters(r.val) {
			pk.cluster = e.cluster()
		}
	}
	pk.data, pk.ports = s, t.order
	for _, p := range t.order {
		move(p)
	}
	for _, p := range t.moving {
		move(p)
	}
	for p := range moved {
		pk.moved = append(pk.moved, p)
	}
	return pk, nil
}

// near says whether o's scripts may have e's objects, and e's o's: they're
// of windows of one agent (a page's port may be sent by its frame).
func (e *scriptEnv) near(o *scriptEnv) bool { return o == e || o != nil && o.agent == e.agent }

// portOf is the port whose object in e's runtime, or one near it, o is.
func (e *scriptEnv) portOf(o *js.Object) *msgPort {
	msgReg.Lock()
	defer msgReg.Unlock()
	for _, p := range msgReg.ports {
		if p.obj == o && e.near(p.env) {
			return p
		}
	}
	return nil
}

// hostOut is what stands for platform object o, wherever it goes: ok
// false for one that can't (the engine says so). store: it's to be kept.
func (e *scriptEnv) hostOut(o *js.Object, store bool) (any, bool, error) {
	if len(e.agent.envs) > 1 {
		e = e.homeOf(o) // (what its interfaces are is that window's to say)
	}
	if o.Slot(wasmSlot) != nil {
		if m, ok := o.Slot(wasmSlot).(*wasm.Module); ok {
			if store {
				return nil, false, &js.CloneError{What: "A WebAssembly.Module", Why: "can not be serialized for storage."}
			}
			return m, true, nil
		}
		return nil, false, nil
	}
	if b := bitmapOf(o.Value()); b != nil {
		if b.closed {
			return nil, false, &js.CloneError{What: "An ImageBitmap", Why: "is detached and could not be cloned."}
		}
		return bitmapRef{img: b.img, foreign: b.foreign}, true, nil
	}
	if r, ok, err := e.kitOut(o); ok || err != nil {
		if what := clusterOnly[r.kind]; ok && store && what != "" {
			return nil, false, &js.CloneError{What: what, Why: "cannot be serialized for storage."}
		}
		return r, ok, err
	}
	if e.nodeOf(o.Value()) != nil {
		return nil, false, nil
	}
	if r, ok := e.excOut(o); ok {
		if r.name == "WebSocketError" && !o.Get("closeCode").IsUndefined() {
			return nil, false, nil // (not one that goes)
		}
		return r, true, nil
	}
	if r, ok := e.fsOut(o); ok {
		return r, true, nil
	}
	if r, ok := e.blobOut(o); ok {
		return r, true, nil
	}
	return e.filesOut(o)
}

// bitmapRef is an ImageBitmap on its way.
type bitmapRef struct {
	img     canvas2d.Image
	foreign bool
}

// kitMove is how a transferred o goes: a bitmap or an object of a kit's,
// closed or not.
func (e *scriptEnv) kitMove(o *js.Object) (any, bool) {
	if b := bitmapOf(o.Value()); b != nil {
		return bitmapRef{img: b.img, foreign: b.foreign}, true
	}
	r, ok, err := e.homeOf(o).kitGoes(o, true)
	return r, ok && err == nil
}

// is says whether o is an object of the interface whose prototype is p.
func (e *scriptEnv) is(o, p *js.Object) bool {
	for x := o.Proto(); x != nil && p != nil; x = x.Proto() {
		if x == p {
			return true
		}
	}
	return false
}

// blobOut is o, if it's a Blob or File, as a packet holds it.
func (e *scriptEnv) blobOut(o *js.Object) (blobRef, bool) {
	h := &e.blobs
	if h.blob == nil || !e.is(o, h.blob) {
		return blobRef{}, false
	}
	r := blobRef{data: bufferBytes(e.call(e.blobBytesFn, js.Undefined, o.Value())), ctype: o.Get("type").String()}
	if e.is(o, h.file) {
		r.file, r.name, r.lastModified = true, o.Get("name").String(), o.Get("lastModified").ToInteger()
	}
	return r, true
}

// blobHooks are the prelude's Blob, File and FileList: their prototypes,
// and what makes and reads them, whatever the page's globals are now.
type blobHooks struct {
	blob, file, list *js.Object
	newBlob, newFile js.Value
	files, newList   js.Value
}

// filesRef is a FileList on its way.
type filesRef []blobRef

func (e *scriptEnv) filesOut(o *js.Object) (any, bool, error) {
	h := &e.blobs
	if h.list == nil || !e.is(o, h.list) {
		return nil, false, nil
	}
	r := filesRef{}
	if l := e.call(h.files, js.Undefined, o.Value()).Object(); l != nil {
		for i := range l.Len() {
			if f := l.GetIndex(i).Object(); f != nil {
				if b, ok := e.blobOut(f); ok {
					r = append(r, b)
				}
			}
		}
	}
	return r, true, nil
}

// blobIn makes a Blob or File that's come.
func (e *scriptEnv) blobIn(r blobRef) (js.Value, error) {
	vm := e.vm
	if e.blobs.blob == nil {
		return js.Undefined, &js.CloneError{What: "A Blob"}
	}
	opts := vm.NewObject()
	opts.Set("type", js.Str(r.ctype))
	parts := vm.NewArray(vm.NewArrayBuffer(append([]byte(nil), r.data...)).Value())
	if r.file {
		opts.Set("lastModified", js.Float(float64(r.lastModified)))
		o, err := vm.Construct(e.blobs.newFile, parts.Value(), vm.ToValue(r.name), opts.Value())
		return o.Value(), err
	}
	o, err := vm.Construct(e.blobs.newBlob, parts.Value(), opts.Value())
	return o.Value(), err
}

// excRef is a DOMException on its way.
type excRef struct{ name, msg, stack string }

// excOut is o, if it's a DOMException, as a packet holds it; excIn makes
// it here.
func (e *scriptEnv) excOut(o *js.Object) (excRef, bool) {
	if e.excCtor == nil || !e.is(o, e.excCtor.Get("prototype").Object()) {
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
	if pk.cluster != nil && pk.cluster != e.cluster() {
		return js.Undefined, js.Undefined, errCluster
	}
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
		return e.blobIn(r)
	case filesRef:
		var l []any
		for _, f := range r {
			v, err := e.blobIn(f)
			if err != nil {
				return js.Undefined, err
			}
			l = append(l, v)
		}
		if e.blobs.list == nil {
			return js.Undefined, &js.CloneError{What: "A FileList"}
		}
		return e.call(e.blobs.newList, js.Undefined, vm.ToValue(l)), nil
	case *movedRef:
		return e.hostIn(r.val)
	case bitmapRef:
		return e.newBitmap(&imageBitmap{img: r.img, foreign: r.foreign}).Value(), nil
	case *wasm.Module:
		return e.moduleIn(r)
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
		d, ps, err := e.unpack(pk)
		waiting = append(waiting, e.vm.NewArray(d, ps, js.Bool(err != nil)))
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
	if pe == nil && !p.closed {
		p.held = append(p.held, pk) // (on its way somewhere: with it when it comes)
	}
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
			}
			pe.call(pe.portMsgFn, js.Undefined, obj.Value(), data, ports, js.Bool(err != nil))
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
	// cloneTransfer(data, transferObjs, transferIds, store): structuredClone
	// with a transfer list, as a message to here (store: it's to be kept).
	host.SetOperation("cloneTransfer", 0, func(c js.Call) js.Value {
		t := e.transferOf(c.Arg(1), c.Arg(2))
		t.store = c.Arg(3).Truthy()
		v, _, err := e.unpack(e.packed(e, c.Arg(0), t))
		if err != nil {
			panic(e.cloneErr(err))
		}
		return v
	})
	// bufferState(x): 0 it's no ArrayBuffer, 1 one that can move, 2 a
	// detached one, 3 one that can't.
	host.SetOperation("bufferState", 0, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			return js.Int(o.BufferState())
		}
		return js.Int(js.NoBuffer)
	})
	host.SetOperation("bufferDetach", 0, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil && o.BufferState() == js.BufferOK {
			o.DetachArrayBuffer()
		}
		return js.Undefined
	})
	// bitmapState(x): 0 it's no ImageBitmap, 1 one, 2 a detached one;
	// bitmapClose detaches one.
	host.SetOperation("bitmapState", 0, func(c js.Call) js.Value {
		switch b := bitmapOf(c.Arg(0)); {
		case b == nil:
			return js.Int(0)
		case b.closed:
			return js.Int(2)
		}
		return js.Int(1)
	})
	host.SetOperation("bitmapClose", 0, func(c js.Call) js.Value {
		if b := bitmapOf(c.Arg(0)); b != nil {
			b.closed, b.img = true, canvas2d.Image{}
		}
		return js.Undefined
	})
	host.SetOperation("portHooks", 0, func(c js.Call) js.Value {
		e.portMsgFn, e.portMakeFn, e.portTakeFn = c.Arg(0), c.Arg(1), c.Arg(2)
		return js.Undefined
	})
	// portPost(id, data, transferObjs, transferPortIds)
	host.SetOperation("portPost", 0, func(c js.Call) js.Value {
		p := portByID(uint64(c.Arg(0).ToInteger()))
		if p == nil || !e.near(p.env) {
			return js.Undefined
		}
		t := e.transferOf(c.Arg(2), c.Arg(3))
		msgReg.Lock()
		to := p.other
		msgReg.Unlock()
		if to == nil || p.closed || to.closed {
			e.lost(e.packed(e, c.Arg(1), t)) // nowhere to go
			return js.Undefined
		}
		pk := e.packed(to.env, c.Arg(1), t)
		portDeliver(to, pk)
		return js.Undefined
	})
	host.SetOperation("portClose", 0, func(c js.Call) js.Value {
		if p := portByID(uint64(c.Arg(0).ToInteger())); p != nil && e.near(p.env) {
			e.closePort(p)
		}
		return js.Undefined
	})

	host.SetOperation("bcOpen", 0, func(c js.Call) js.Value {
		if e.gone() {
			return js.Undefined // (a removed frame's hears nothing, and isn't heard)
		}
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
		if e.gone() {
			return js.Undefined
		}
		o := vm.ToObject(c.Arg(0))
		key := e.bcKey(c.Arg(1).String())
		msgReg.Lock()
		to := append([]*bcast(nil), msgReg.channels[key]...)
		msgReg.Unlock()
		from := e.z.docOrigin()
		pk := e.packed(nil, c.Arg(2), &transfer{})
		for _, b := range to {
			if b.obj == o && b.env == e {
				continue
			}
			b.env.post(func() {
				if b.env.bcMsgFn.IsUndefined() || b.env.gone() {
					return
				}
				data := js.Null // (what stays in its cluster, as Chrome has it: even here)
				if pk.cluster == nil {
					var err error
					if data, _, err = b.env.unpack(pk); err != nil {
						b.env.log("error", "a message couldn't be read: "+err.Error())
						return
					}
				}
				b.env.call(b.env.bcMsgFn, js.Undefined, b.obj.Value(), data, b.env.vm.ToValue(from))
			})
		}
		return js.Undefined
	})
}

// closePort closes p: it and its other end are done (which isn't told, as
// in Chrome).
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
}

// dropMessaging forgets e's ports and channels (its document's gone):
// its ports are closed.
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

// opaqueID tells e's opaque origin from others: its window's, or the
// window's that made the blob: URL a worker is of.
func (e *scriptEnv) opaqueID() uint64 {
	if e.worker != nil && e.worker.opaque != 0 {
		return e.worker.opaque
	}
	return e.z.winHandle()
}

// bcKey is the channel a BroadcastChannel of this name in e is on: its
// origin's (an opaque origin is its window's alone).
func (e *scriptEnv) bcKey(name string) string {
	o := e.z.docOrigin()
	if o == "null" {
		o = "null:" + strconv.FormatUint(e.opaqueID(), 10)
	} else {
		o = e.z.storageKey(e.z.pageURL()) // partitioned, as storage is
	}
	return e.z.storageDir + "\x00" + o + "\x00" + name
}

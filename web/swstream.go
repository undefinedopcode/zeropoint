package web

import (
	"context"
	"errors"
	"io"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// swStreamRoom is how much of an answer a service worker gives ahead of
// its page's reading it.
const swStreamRoom = 512 << 10

// swStream is the body of a service worker's answer, as its script's
// stream gives it: the page reads what there is while the rest is coming.
type swStream struct {
	id  uint64
	env *scriptEnv
	// over, once, says it's ended (either way)
	over func()

	mu    sync.Mutex
	cond  *sync.Cond
	parts [][]byte
	held  int
	err   error  // how it ended (io.EOF: well)
	shut  bool   // its reader wants no more
	room  func() // its worker's waiting for room
}

// swStreams are a service worker's answers on their way, by id (its
// runtime's own).
type swStreams struct {
	seq uint64
	by  map[uint64]*swStream
}

func (e *scriptEnv) swStreamNew() *swStream {
	e.swOut.seq++
	s := &swStream{id: e.swOut.seq, env: e}
	s.cond = sync.NewCond(&s.mu)
	if e.swOut.by == nil {
		e.swOut.by = map[uint64]*swStream{}
	}
	e.swOut.by[s.id] = s
	// (its worker goes on while it's being given, and it ends with it)
	swState.Lock()
	v, run := e.swVer, e.worker
	v.inflight++
	run.streams++
	swState.Unlock()
	stop := context.AfterFunc(e.ctx, func() { s.end(errors.New("the service worker stopped")) })
	s.over = sync.OnceFunc(func() {
		stop()
		swState.Lock()
		v.inflight--
		run.streams--
		if run.streams == 0 && run.leaving {
			run.terminate()
		} else if v.run == run {
			v.idleLater()
		}
		v.rested()
		swState.Unlock()
	})
	return s
}

// give adds b: room is called when there's room for more (never, if no more
// is wanted).
func (s *swStream) give(b []byte, room func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shut || s.err != nil {
		return
	}
	s.parts = append(s.parts, b)
	s.held += len(b)
	s.cond.Broadcast()
	if s.held < swStreamRoom {
		room() // (it only queues)
		return
	}
	s.room = room
}

func (s *swStream) end(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	s.cond.Broadcast()
	s.mu.Unlock()
	s.over()
}

func (s *swStream) Read(p []byte) (int, error) {
	s.mu.Lock()
	for len(s.parts) == 0 && s.err == nil && !s.shut {
		s.cond.Wait()
	}
	if s.shut {
		s.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	if len(s.parts) == 0 {
		defer s.mu.Unlock()
		return 0, s.err
	}
	n := copy(p, s.parts[0])
	if s.parts[0] = s.parts[0][n:]; len(s.parts[0]) == 0 {
		s.parts[0] = nil
		s.parts = s.parts[1:]
	}
	s.held -= n
	var room func()
	if s.held < swStreamRoom/2 {
		room, s.room = s.room, nil
	}
	s.mu.Unlock()
	if room != nil {
		room()
	}
	return n, nil
}

// Close has its worker's stream canceled, if it hasn't ended.
func (s *swStream) Close() error {
	s.mu.Lock()
	was := s.shut || s.err != nil
	s.shut, s.parts, s.held, s.room = true, nil, 0, nil
	s.cond.Broadcast()
	s.mu.Unlock()
	if !was {
		s.env.swEmit("unwanted", map[string]any{"stream": s.id}, nil, nil)
	}
	s.over()
	return nil
}

// until has s closed when ctx ends.
func (s *swStream) until(ctx context.Context) io.ReadCloser {
	stop := context.AfterFunc(ctx, func() { s.Close() })
	return &swReader{s, stop}
}

type swReader struct {
	*swStream
	stop func() bool
}

func (r *swReader) Close() error {
	r.stop()
	return r.swStream.Close()
}

// setupSWStreams gives a service worker's script the operations it sends
// an answer's body with: streamOpen() begins one (its id), streamGive(id,
// bytes, more) adds to it, more called when there's room for the next,
// streamEnd(id, error) ends it.
func (e *scriptEnv) setupSWStreams(host *js.Object) {
	vm := e.vm
	host.SetOperation("streamOpen", 0, func(c js.Call) js.Value { return vm.ToValue(int64(e.swStreamNew().id)) })
	host.SetOperation("streamGive", 0, func(c js.Call) js.Value {
		s, more := e.swOut.by[uint64(c.Arg(0).ToInteger())], c.Arg(2)
		b, ok := c.Arg(1).Export().([]byte)
		if s != nil && ok {
			// (a task each: a stream that always has more leaves others a turn)
			s.give(append([]byte(nil), b...), func() { e.post(func() { e.call(more, js.Undefined) }) })
		}
		return js.Undefined
	})
	host.SetOperation("streamEnd", 0, func(c js.Call) js.Value {
		id := uint64(c.Arg(0).ToInteger())
		if s := e.swOut.by[id]; s != nil {
			delete(e.swOut.by, id)
			err := io.EOF
			if why := c.Arg(1).String(); why != "" {
				err = errors.New(why)
			}
			s.end(err)
		}
		return js.Undefined
	})
}

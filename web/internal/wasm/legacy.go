package wasm

import "errors"

// The first form of exception handling (try, catch, rethrow, delegate),
// which browsers run and compilers still make, as the one there is now
// (try_table, throw_ref), which is what wazero runs.
//
// A try is a block that ends where it does, with a block in it for each of
// its catches, the first innermost, and a try_table in those with its body:
//
//	try                        block                 ;; the try's label
//	  body                       block (→ the tag's values)
//	catch $t                       try_table (catch $t 0)
//	  handler                        body
//	end                            end
//	                               br 1
//	                             end
//	                             handler
//	                           end
//
// A catch that's rethrown from takes the exception (an exnref) too, and
// keeps it in a local. A delegate's exceptions are caught to a block around
// the body of the try they go to (or around the function's), and thrown
// again at its end, there.

// legacyError is in what wazero says of a module that has the first form.
const legacyError = "legacy exception handling instruction"

const (
	exnRef    = byte(ExnRef)
	voidBlock = 0x40
)

// rawType is a function type, its values' types as they're written.
type rawType struct {
	params, results []byte
	nparams, nres   int
}

type legacy struct {
	types []rawType
	added []rawType // (after those)
	tags  []uint32  // the tags' types
	funcs []uint32  // the module's own functions'
}

// fromLegacy is module b with the first form's instructions translated
// (and without its custom sections).
func fromLegacy(b []byte) (out []byte, err error) {
	l := &legacy{}
	type section struct {
		id   byte
		body []byte
	}
	var secs []section
	r := &reader{b: b, pos: 8}
	for r.pos < len(b) && r.err == nil {
		id := r.byte()
		body := r.bytes(int(r.u32()))
		if r.err != nil {
			return nil, r.err
		}
		s := &reader{b: body}
		switch id {
		case 0:
			continue
		case 1:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				form := s.byte()
				if form != 0x4e {
					l.types = append(l.types, s.rawType(form))
					continue
				}
				for m := s.u32(); m > 0 && s.err == nil; m-- { // (a group)
					l.types = append(l.types, s.rawType(s.byte()))
				}
			}
		case 2:
			l.importedTags(s)
		case 3:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				l.funcs = append(l.funcs, s.u32())
			}
		case 13:
			for n := s.u32(); n > 0 && s.err == nil; n-- {
				s.byte()
				l.tags = append(l.tags, s.u32())
			}
		}
		if s.err != nil {
			return nil, s.err
		}
		secs = append(secs, section{id, body})
	}
	for i := range secs {
		if secs[i].id == 10 {
			if secs[i].body, err = l.code(secs[i].body); err != nil {
				return nil, err
			}
		}
	}
	e := &enc{b: append([]byte(nil), b[:8]...)}
	for _, s := range secs {
		if s.id == 1 && len(l.added) > 0 {
			s.body = l.typeSection(s.body)
		}
		e.b = append(e.b, s.id)
		e.u32(uint32(len(s.body)))
		e.b = append(e.b, s.body...)
	}
	return e.b, nil
}

func (r *reader) rawType(form byte) rawType {
	if form == 0x50 || form == 0x4f { // sub (final) T
		for n := r.u32(); n > 0 && r.err == nil; n-- {
			r.u32()
		}
		form = r.byte()
	}
	if form != 0x60 {
		r.fail("unsupported type form 0x%x", form)
		return rawType{}
	}
	var t rawType
	vals := func() ([]byte, int) {
		n := int(r.u32())
		at := r.pos
		for i := 0; i < n && r.err == nil; i++ {
			r.valType()
		}
		return r.b[min(at, len(r.b)):r.pos], n
	}
	t.params, t.nparams = vals()
	t.results, t.nres = vals()
	return t
}

func (l *legacy) importedTags(s *reader) {
	for n := s.u32(); n > 0 && s.err == nil; n-- {
		s.name()
		s.name()
		switch Kind(s.byte()) {
		case KindFunc:
			s.u32()
		case KindTable:
			s.tableType()
		case KindMemory:
			s.limits()
		case KindGlobal:
			s.valType()
			s.byte()
		case KindTag:
			s.byte()
			l.tags = append(l.tags, s.u32())
		default:
			s.fail("invalid import kind")
		}
	}
}

// typeSection is the type section with the types added.
func (l *legacy) typeSection(body []byte) []byte {
	r := &reader{b: body}
	n := r.u32()
	e := &enc{}
	e.u32(n + uint32(len(l.added)))
	e.b = append(e.b, body[r.pos:]...)
	for _, t := range l.added {
		e.b = append(e.b, 0x60)
		e.u32(uint32(t.nparams))
		e.b = append(e.b, t.params...)
		e.u32(uint32(t.nres))
		e.b = append(e.b, t.results...)
	}
	return e.b
}

// blockType writes the block type of params → results.
func (l *legacy) blockType(e *enc, t rawType) {
	if t.nparams == 0 && t.nres == 0 {
		e.b = append(e.b, voidBlock)
		return
	}
	if t.nparams == 0 && t.nres == 1 {
		e.b = append(e.b, t.results...)
		return
	}
	for i, u := range l.added {
		if string(u.params) == string(t.params) && string(u.results) == string(t.results) {
			e.s64(int64(len(l.types) + i))
			return
		}
	}
	l.added = append(l.added, t)
	e.s64(int64(len(l.types) + len(l.added) - 1))
}

func (l *legacy) code(body []byte) ([]byte, error) {
	r := &reader{b: body}
	n := r.u32()
	e := &enc{b: make([]byte, 0, len(body)+len(body)/8)}
	e.u32(n)
	for i := 0; i < int(n) && r.err == nil; i++ {
		f := r.bytes(int(r.u32()))
		if r.err != nil {
			break
		}
		if i >= len(l.funcs) || int(l.funcs[i]) >= len(l.types) {
			return nil, errors.New("function and code section have inconsistent lengths")
		}
		g, err := l.function(f, l.types[l.funcs[i]])
		if err != nil {
			return nil, err
		}
		e.u32(uint32(len(g)))
		e.b = append(e.b, g...)
	}
	return e.b, r.err
}

// try is a try instruction, from a first look at its function.
type try struct {
	catches   []uint32 // the tags
	all       bool     // and a catch_all
	delegate  bool
	to        *try // delegate: whose handlers its exceptions go to (nil: the caller's)
	direct    bool // delegate: they'd go there anyway
	rethrown  bool // an exception it caught is thrown again: it's kept
	delegated bool // exceptions are delegated to it
}

// legacyFrame is a block a function is in, as they are in the original.
type legacyFrame struct {
	t        *try // a try's
	catching bool // it's past its body
	pos      int  // its label, among the blocks of the translation
}

var errRethrow = errors.New("rethrow not targeting catch or catch-all")

// scan finds a function's trys, in order (toCaller: exceptions are
// delegated past them all).
func (l *legacy) scan(r *reader) (trys []*try, toCaller bool, err error) {
	frames := []legacyFrame{{}}
	label := func(d uint32) *legacyFrame {
		if int(d) >= len(frames) {
			r.fail("invalid branch depth: %d", d)
			return &frames[0]
		}
		return &frames[len(frames)-1-int(d)]
	}
	for len(frames) > 0 && r.err == nil {
		top := &frames[len(frames)-1]
		switch op := r.byte(); op {
		case 0x02, 0x03, 0x04: // block, loop, if
			r.skipImmediates(op)
			frames = append(frames, legacyFrame{})
		case 0x1f:
			r.skipImmediates(op)
			frames = append(frames, legacyFrame{})
		case 0x06: // try
			r.blockTypeSkip()
			t := &try{}
			trys = append(trys, t)
			frames = append(frames, legacyFrame{t: t})
		case 0x07, 0x19: // catch, catch_all
			if top.t == nil || top.t.all {
				return nil, false, errors.New("catch does not match a try")
			}
			top.catching = true
			if op == 0x19 {
				top.t.all = true
				break
			}
			tag := r.u32()
			if int(tag) >= len(l.tags) || int(l.tags[tag]) >= len(l.types) {
				return nil, false, errors.New("invalid tag index")
			}
			top.t.catches = append(top.t.catches, tag)
		case 0x09: // rethrow
			f := label(r.u32())
			if f.t == nil || !f.catching {
				return nil, false, errRethrow
			}
			f.t.rethrown = true
		case 0x18: // delegate
			d := r.u32()
			if top.t == nil || top.catching {
				return nil, false, errors.New("delegate does not match a try")
			}
			t := top.t
			t.delegate = true
			frames = frames[:len(frames)-1]
			if int(d) >= len(frames) {
				return nil, false, errors.New("invalid branch depth")
			}
			t.direct = true
			for i := len(frames) - 1; i >= 0; i-- {
				f := &frames[i]
				if f.t == nil || f.catching {
					continue
				}
				if i <= len(frames)-1-int(d) {
					t.to = f.t
					break
				}
				t.direct = false // (one between, which would catch them)
			}
			if t.direct {
				break
			}
			if t.to != nil {
				t.to.delegated = true
			} else {
				toCaller = true
			}
		case 0x0b:
			frames = frames[:len(frames)-1]
		default:
			r.skipImmediates(op)
		}
	}
	if r.err == nil && r.pos != len(r.b) {
		r.fail("operators remaining after end of function")
	}
	return trys, toCaller, r.err
}

// function is a function's code f translated: f itself if there's nothing
// to.
func (l *legacy) function(f []byte, t rawType) ([]byte, error) {
	r := &reader{b: f}
	nlocals := uint64(t.nparams)
	groups := r.u32()
	groupsAt := r.pos
	for n := groups; n > 0 && r.err == nil; n-- {
		nlocals += uint64(r.u32())
		r.valType()
	}
	if r.err != nil {
		return nil, r.err
	}
	start := r.pos
	trys, toCaller, err := l.scan(r)
	if err != nil {
		return nil, err
	}
	if len(trys) == 0 {
		return f, nil
	}

	r = &reader{b: f, pos: start}
	e := &enc{b: make([]byte, 0, len(f)+len(f)/4)}
	from := start // what's been written of f
	op := func(b ...byte) { e.b = append(e.b, b...) }
	height := 1                       // the translation's blocks, the function's own first
	frames := []legacyFrame{{pos: 0}} // the original's
	delegates := map[*try]int{}       // the blocks whose end throws again
	depth := func(pos int) uint32 { return uint32(height - 1 - pos) }
	if toCaller {
		op(0x02, exnRef)
		delegates[nil] = height
		height++
	}
	throwAgain := func() { op(0x0b, 0x0a); height-- } // end, throw_ref
	keeping, locals := 0, 0                           // the exceptions kept here, and at most
	local := func(d int) int {                        // the local of the try frames[d]'s exception
		n := 0
		for _, f := range frames[:d] {
			if f.catching && f.t.rethrown {
				n++
			}
		}
		return n
	}
	// bodyEnd ends a try's body: its values are the try's.
	bodyEnd := func(fr *legacyFrame) {
		if fr.t.delegated {
			op(0x0c)
			e.u32(depth(fr.pos))
			throwAgain()
		}
		op(0x0b)
		height--
	}
	next := 0
	for len(frames) > 0 && r.err == nil {
		at := r.pos
		c := r.byte()
		flush := func() { e.b = append(e.b, f[from:at]...) }
		switch c {
		default:
			r.skipImmediates(c)
			continue
		case 0x02, 0x03, 0x04:
			r.skipImmediates(c)
			frames = append(frames, legacyFrame{pos: height})
			height++
			continue
		case 0x1f:
			flush()
			op(c)
			at = r.pos
			r.blockTypeSkip()
			e.b = append(e.b, f[at:r.pos]...)
			n := r.u32()
			e.u32(n)
			for ; n > 0 && r.err == nil; n-- {
				kind := r.byte()
				op(kind)
				if kind < 2 {
					e.u32(r.u32())
				}
				d := r.u32()
				if int(d) >= len(frames) {
					r.fail("invalid branch depth: %d", d)
					break
				}
				e.u32(depth(frames[len(frames)-1-int(d)].pos))
			}
			frames = append(frames, legacyFrame{pos: height})
			height++
		case 0x0c, 0x0d, 0xd5, 0xd6, 0x0e: // br, br_if, br_on_(non_)null, br_table
			flush()
			op(c)
			n := uint32(1)
			if c == 0x0e {
				n = r.u32()
				e.u32(n)
				n++
			}
			for ; n > 0 && r.err == nil; n-- {
				d := r.u32()
				if int(d) >= len(frames) {
					r.fail("invalid branch depth: %d", d)
					break
				}
				e.u32(depth(frames[len(frames)-1-int(d)].pos))
			}
		case 0x06: // try
			flush()
			typeAt := r.pos
			bt := l.readBlockType(r)
			raw := f[typeAt:r.pos]
			t := trys[next]
			next++
			fr := legacyFrame{t: t}
			switch {
			case t.delegate && !t.direct:
				op(0x1f)
				op(raw...)
				op(1, 3) // catch_all_ref
				e.u32(depth(delegates[t.to]))
				fr.pos = height
				height++
			case t.delegate || len(t.catches) == 0 && !t.all:
				op(0x02)
				op(raw...)
				fr.pos = height
				height++
			default:
				op(0x02)
				op(raw...)
				fr.pos = height
				height++
				caught := func(params []byte, n int) {
					if t.rethrown {
						params, n = append(append([]byte(nil), params...), exnRef), n+1
					}
					op(0x02)
					l.blockType(e, rawType{params: bt.params, nparams: bt.nparams, results: params, nres: n})
					height++
				}
				if t.all {
					caught(nil, 0)
				}
				for i := len(t.catches) - 1; i >= 0; i-- {
					tt := l.types[l.tags[t.catches[i]]]
					caught(tt.params, tt.nparams)
				}
				op(0x1f)
				op(raw...)
				n := len(t.catches)
				ref := byte(0)
				if t.rethrown {
					ref = 1
				}
				if t.all {
					e.u32(uint32(n + 1))
				} else {
					e.u32(uint32(n))
				}
				for i, tag := range t.catches {
					op(ref)
					e.u32(tag)
					e.u32(uint32(i))
				}
				if t.all {
					op(2 + ref)
					e.u32(uint32(n))
				}
				height++
			}
			if t.delegated {
				op(0x02)
				l.blockType(e, rawType{params: bt.params, nparams: bt.nparams, results: []byte{exnRef}, nres: 1})
				delegates[t] = height
				height++
			}
			frames = append(frames, fr)
		case 0x07, 0x19: // catch, catch_all
			if c == 0x07 {
				r.u32()
			}
			flush()
			fr := &frames[len(frames)-1]
			if !fr.catching {
				bodyEnd(fr)
			} else if fr.t.rethrown {
				keeping--
			}
			op(0x0c) // br to the try's end
			e.u32(depth(fr.pos))
			op(0x0b)
			height--
			fr.catching = true
			if fr.t.rethrown {
				op(0x21)
				e.u32(uint32(nlocals) + uint32(local(len(frames)-1)))
				keeping++
				locals = max(locals, keeping)
			}
		case 0x09: // rethrow
			i := len(frames) - 1 - int(r.u32())
			flush()
			op(0x20)
			e.u32(uint32(nlocals) + uint32(local(i)))
			op(0x0a)
		case 0x18: // delegate
			r.u32()
			flush()
			fr := &frames[len(frames)-1]
			if fr.t.delegated {
				bodyEnd(fr)
			} else {
				op(0x0b)
				height--
			}
			frames = frames[:len(frames)-1]
		case 0x0b:
			flush()
			fr := &frames[len(frames)-1]
			switch {
			case len(frames) == 1 && toCaller:
				op(0x0f) // return
				throwAgain()
			case fr.t != nil && fr.catching && fr.t.rethrown:
				keeping--
			case fr.t != nil && !fr.catching && fr.t.delegated:
				// (a try with no catches: what's delegated to it goes on out)
				bodyEnd(fr)
				frames = frames[:len(frames)-1]
				from = r.pos
				continue
			}
			op(0x0b)
			height--
			frames = frames[:len(frames)-1]
		}
		from = r.pos
	}
	if r.err != nil {
		return nil, r.err
	}
	head := &enc{}
	if locals > 0 {
		head.u32(groups + 1)
		head.b = append(head.b, f[groupsAt:start]...)
		head.u32(uint32(locals))
		head.b = append(head.b, exnRef)
	} else {
		head.b = append(head.b, f[:start]...)
	}
	return append(head.b, e.b...), nil
}

// readBlockType reads a block's type, as what it takes and gives.
func (l *legacy) readBlockType(r *reader) rawType {
	c := r.byte()
	switch {
	case c == voidBlock:
		return rawType{}
	case c&0xc0 == 0x40: // (a value type)
		at := r.pos - 1
		if c == 0x63 || c == 0x64 {
			r.sleb()
		}
		return rawType{results: r.b[at:r.pos], nres: 1}
	}
	r.pos--
	i := r.u32()
	if int(i) >= len(l.types) {
		r.fail("block type index %d is not a signature definition", i)
		return rawType{}
	}
	return l.types[i]
}

// skipImmediates reads past what follows the opcode op.
func (r *reader) skipImmediates(op byte) {
	memarg := func() {
		if r.u32()&0x40 != 0 { // (a memory's index)
			r.u32()
		}
		r.u64()
	}
	switch {
	case op == 0x1f:
		r.blockTypeSkip()
		for n := r.u32(); n > 0 && r.err == nil; n-- {
			if r.byte() < 2 {
				r.u32()
			}
			r.u32()
		}
	case op == 0x02 || op == 0x03 || op == 0x04:
		r.blockTypeSkip()
	case op == 0x0e:
		for n := r.u32(); n > 0 && r.err == nil; n-- {
			r.u32()
		}
		r.u32()
	case op == 0x11 || op == 0x13: // call_indirect, return_call_indirect
		r.u32()
		r.u32()
	case op == 0x1c: // select t
		for n := r.u32(); n > 0 && r.err == nil; n-- {
			r.valType()
		}
	case op >= 0x20 && op <= 0x26, // locals, globals, tables
		op == 0x08, op == 0x0c, op == 0x0d, op == 0x10, op == 0x12, op == 0x14, op == 0x15,
		op == 0xd2, op == 0xd5, op == 0xd6, op == 0x3f, op == 0x40:
		r.u32()
	case op >= 0x28 && op <= 0x3e:
		memarg()
	case op == 0x41 || op == 0x42 || op == 0xd0:
		r.sleb()
	case op == 0x43:
		r.bytes(4)
	case op == 0x44:
		r.bytes(8)
	case op <= 0x01, op == 0x05, op == 0x0a, op == 0x0b, op == 0x0f, op == 0x1a, op == 0x1b,
		op >= 0x45 && op <= 0xc4, op == 0xd1, op == 0xd3, op == 0xd4:
	case op == 0xfc:
		switch sub := r.u32(); {
		case sub <= 7:
		case sub == 8, sub == 10, sub == 12, sub == 14:
			r.u32()
			r.u32()
		case sub == 9, sub == 11, sub == 13, sub >= 15 && sub <= 17:
			r.u32()
		default:
			r.fail("invalid numeric opcode 0xfc%02x", sub)
		}
	case op == 0xfd:
		switch sub := r.u32(); {
		case sub <= 11, sub == 92, sub == 93:
			memarg()
		case sub == 12, sub == 13:
			r.bytes(16)
		case sub >= 21 && sub <= 34:
			r.byte()
		case sub >= 84 && sub <= 91:
			memarg()
			r.byte()
		}
	case op == 0xfe:
		if r.u32() == 3 { // atomic.fence
			r.byte()
			break
		}
		memarg()
	default:
		r.fail("invalid opcode 0x%x", op)
	}
}

func (r *reader) blockTypeSkip() {
	if r.pos < len(r.b) && (r.b[r.pos] == 0x63 || r.b[r.pos] == 0x64) { // (ref null ht), (ref ht)
		r.pos++
	}
	r.sleb()
}

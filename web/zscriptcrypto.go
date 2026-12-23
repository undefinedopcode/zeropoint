//go:build !sobek

package web

// Web Crypto's glue: host.subtle, which does zscript_crypto.js's
// operations (webcrypto.go), and the codecs of CompressionStream.

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

func bytesOf(v any) ([]byte, bool) {
	switch b := v.(type) {
	case []byte:
		return append([]byte(nil), b...), true
	}
	return nil, false
}

func (e *scriptEnv) setupCrypto(host *js.Object) {
	vm := e.vm
	// codec("new", format, compress): an id, or -1 for no such format;
	// codec("push", id, bytes) and codec("end", id): [ArrayBuffer, error].
	codecs := map[int]codec{}
	codecSeq := 0
	host.Set("codec", vm.ToValue(func(c js.Call) js.Value {
		id := int(c.Arg(1).ToInteger())
		answer := func(b []byte, err error) js.Value {
			if err != nil {
				delete(codecs, id)
				return vm.ToValue([]any{vm.NewArrayBuffer(b), err.Error()})
			}
			return vm.ToValue([]any{vm.NewArrayBuffer(b), nil})
		}
		switch c.Arg(0).String() {
		case "new":
			k := newCodec(c.Arg(1).String(), c.Arg(2).Truthy())
			if k == nil {
				return vm.ToValue(-1)
			}
			codecSeq++
			codecs[codecSeq] = k
			return vm.ToValue(codecSeq)
		case "push":
			k := codecs[id]
			if k == nil {
				return answer(nil, errors.New("closed"))
			}
			b, _ := c.Arg(2).Export().([]byte)
			return answer(k.push(b))
		case "stop":
			if k := codecs[id]; k != nil {
				k.stop()
				delete(codecs, id)
			}
		case "end":
			k := codecs[id]
			delete(codecs, id)
			if k == nil {
				return answer(nil, errors.New("closed"))
			}
			return answer(k.end())
		}
		return js.Undefined
	}))
	// site(host): its registrable domain, or itself (Origin.isSameSite).
	host.Set("site", vm.ToValue(func(h string) string { return originSite(h) }))
	host.Set("random", vm.ToValue(func(n int) js.Value {
		b := make([]byte, max(0, n))
		rand.Read(b)
		return vm.ToValue(vm.NewArrayBuffer(b))
	}))
	e.setupCloneKits(host)
	host.Set("cryptoKey", vm.ToValue(func(c js.Call) js.Value {
		k, _ := c.Arg(0).Export().(*cryptoKey)
		if k == nil {
			return js.Null
		}
		return e.keyObject(k).Value()
	}))
	// subtle(done, op, args...): op (cryptoOp's), and then done(error's
	// name or null, its message, result), always in a later task.
	host.Set("subtle", vm.ToValue(func(c js.Call) js.Value {
		done, op := c.Arg(0), c.Arg(1).String()
		args := make([]any, 0, 4)
		for i := 2; i < c.Len(); i++ {
			args = append(args, c.Arg(i).Export())
		}
		run := func() {
			v, fail := cryptoOp(op, args)
			e.post(func() {
				if fail != nil {
					e.call(done, js.Undefined, js.Str(fail.name), js.Str(fail.msg))
					return
				}
				e.call(done, js.Undefined, js.Null, js.Null, e.cryptoValue(v))
			})
		}
		if cryptoSlow(op, args) {
			e.encoding.Add(1) // (the page isn't settled yet)
			go func() {
				defer e.encoding.Add(-1)
				run()
			}()
		} else {
			run()
		}
		return js.Undefined
	}))
}

// cryptoValue is an operation's result, for the script.
func (e *scriptEnv) cryptoValue(v any) js.Value {
	vm := e.vm
	switch v := v.(type) {
	case []byte:
		return vm.NewArrayBuffer(v).Value()
	case [][]byte:
		return vm.NewArray(vm.NewArrayBuffer(v[0]).Value(), vm.NewArrayBuffer(v[1]).Value()).Value()
	case *cryptoKey:
		return e.keyObject(v).Value()
	case []*cryptoKey:
		if len(v) == 1 {
			return e.keyObject(v[0]).Value()
		}
		return vm.NewArray(e.keyObject(v[0]).Value(), e.keyObject(v[1]).Value()).Value()
	}
	return vm.ToValue(v)
}

// keyObject is what the prelude makes a CryptoKey of: its handle, type
// and algorithm.
func (e *scriptEnv) keyObject(k *cryptoKey) *js.Object {
	vm := e.vm
	a := vm.NewObject()
	a.Set("name", js.Str(k.name))
	switch {
	case k.name == "HMAC":
		a.Set("hash", js.Str(k.hash))
		a.Set("length", js.Int(k.bits))
	case strings.HasPrefix(k.name, "AES"):
		a.Set("length", js.Int(len(k.secret)*8))
	case strings.HasPrefix(k.name, "RSA"):
		pub := k.rsaPub
		a.Set("hash", js.Str(k.hash))
		a.Set("modulusLength", js.Int(pub.N.BitLen()))
		a.Set("publicExponent", vm.NewArrayBuffer(big.NewInt(int64(pub.E)).Bytes()).Value())
	case k.name == "ECDSA" || k.name == "ECDH":
		a.Set("namedCurve", js.Str(k.curve))
	}
	o := vm.NewObject()
	o.Set("h", vm.ToValue(k))
	o.Set("type", js.Str(k.typ))
	o.Set("algorithm", a.Value())
	return o
}

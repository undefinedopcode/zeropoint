//go:build sobek

package web

// Web Crypto's glue: host.subtle, which does zscript_crypto.js's
// operations (webcrypto.go), and the codecs of CompressionStream.

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
)

func bytesOf(v any) ([]byte, bool) {
	switch b := v.(type) {
	case sobek.ArrayBuffer:
		return append([]byte(nil), b.Bytes()...), true
	case []byte:
		return append([]byte(nil), b...), true
	}
	return nil, false
}

func (e *scriptEnv) setupCrypto(host *sobek.Object) {
	vm := e.vm
	// codec("new", format, compress): an id, or -1 for no such format;
	// codec("push", id, bytes) and codec("end", id): [ArrayBuffer, error].
	codecs := map[int]codec{}
	codecSeq := 0
	host.Set("codec", func(c sobek.FunctionCall) sobek.Value {
		id := int(c.Argument(1).ToInteger())
		answer := func(b []byte, err error) sobek.Value {
			if err != nil {
				delete(codecs, id)
				return vm.ToValue([]any{vm.NewArrayBuffer(b), err.Error()})
			}
			return vm.ToValue([]any{vm.NewArrayBuffer(b), nil})
		}
		switch c.Argument(0).String() {
		case "new":
			k := newCodec(c.Argument(1).String(), c.Argument(2).ToBoolean())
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
			var b []byte
			if ab, ok := c.Argument(2).Export().(sobek.ArrayBuffer); ok {
				b = ab.Bytes()
			}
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
		return sobek.Undefined()
	})
	// site(host): its registrable domain, or itself (Origin.isSameSite).
	host.Set("site", func(h string) string { return originSite(h) })
	host.Set("random", func(n int) sobek.Value {
		b := make([]byte, max(0, n))
		rand.Read(b)
		return vm.ToValue(vm.NewArrayBuffer(b))
	})
	host.Set("cryptoKey", func(c sobek.FunctionCall) sobek.Value {
		k, _ := c.Argument(0).Export().(*cryptoKey)
		if k == nil {
			return sobek.Null()
		}
		return e.keyObject(k)
	})
	// subtle(done, op, args...): op (cryptoOp's), and then done(error's
	// name or null, its message, result), always in a later task.
	host.Set("subtle", func(c sobek.FunctionCall) sobek.Value {
		done, _ := sobek.AssertFunction(c.Argument(0))
		op := c.Argument(1).String()
		args := make([]any, 0, 4)
		for _, a := range c.Arguments[2:] {
			args = append(args, a.Export())
		}
		run := func() {
			v, fail := cryptoOp(op, args)
			e.post(func() {
				if fail != nil {
					done(sobek.Undefined(), vm.ToValue(fail.name), vm.ToValue(fail.msg))
					return
				}
				done(sobek.Undefined(), sobek.Null(), sobek.Null(), e.cryptoValue(v))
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
		return sobek.Undefined()
	})
}

// cryptoValue is an operation's result, for the script.
func (e *scriptEnv) cryptoValue(v any) sobek.Value {
	vm := e.vm
	switch v := v.(type) {
	case []byte:
		return vm.ToValue(vm.NewArrayBuffer(v))
	case [][]byte:
		return vm.NewArray(vm.NewArrayBuffer(v[0]), vm.NewArrayBuffer(v[1]))
	case *cryptoKey:
		return e.keyObject(v)
	case []*cryptoKey:
		if len(v) == 1 {
			return e.keyObject(v[0])
		}
		return vm.NewArray(e.keyObject(v[0]), e.keyObject(v[1]))
	}
	return vm.ToValue(v)
}

// keyObject is what the prelude makes a CryptoKey of: its handle, type
// and algorithm.
func (e *scriptEnv) keyObject(k *cryptoKey) *sobek.Object {
	vm := e.vm
	a := vm.NewObject()
	a.Set("name", k.name)
	switch {
	case k.name == "HMAC":
		a.Set("hash", k.hash)
		a.Set("length", k.bits)
	case strings.HasPrefix(k.name, "AES"):
		a.Set("length", len(k.secret)*8)
	case strings.HasPrefix(k.name, "RSA"):
		pub := k.rsaPub
		a.Set("hash", k.hash)
		a.Set("modulusLength", pub.N.BitLen())
		a.Set("publicExponent", vm.NewArrayBuffer(big.NewInt(int64(pub.E)).Bytes()))
	case k.name == "ECDSA" || k.name == "ECDH":
		a.Set("namedCurve", k.curve)
	}
	o := vm.NewObject()
	o.Set("h", k)
	o.Set("type", k.typ)
	o.Set("algorithm", a)
	return o
}

package style

// random(): a number between two, the same each time an element is
// styled. What it's a function of is its name (random-name, or one of
// the property it's in and where), the element unless it's shared, and
// the document: nothing is kept.

import (
	"encoding/binary"
	"hash/maphash"
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

var randomSeed = maphash.MakeSeed()

// hasRandom says whether v has a random().
func hasRandom(v []css.Token) bool {
	for _, t := range v {
		if t.Kind == css.Function && strings.EqualFold(t.Value, "random") {
			return true
		}
	}
	return false
}

// nameRandom is v with each random() told what property it's in and the
// how manieth it is there (as its token's Unit: "width-1").
func nameRandom(prop string, v []css.Token) []css.Token {
	if !hasRandom(v) {
		return v
	}
	out := append([]css.Token(nil), v...)
	n := 0
	for i := range out {
		if t := &out[i]; t.Kind == css.Function && strings.EqualFold(t.Value, "random") {
			n++
			t.Unit = prop + "-" + strconv.Itoa(n)
		}
	}
	return out
}

// randomKey is what a random() is named by.
type randomKey struct {
	name    string // --foo
	scope   string // ua-width, ua-width-1
	element bool   // each element has its own
	// fixed is the fraction given instead.
	fixed []css.Token
}

// text is k as it's written in full.
func (k randomKey) text() string {
	var out []string
	if k.name != "" {
		out = append(out, css.Token{Kind: css.Ident, Value: k.name}.String())
	}
	if k.element {
		out = append(out, "element-scoped")
	}
	if k.scope != "" {
		out = append(out, css.Token{Kind: css.Ident, Value: k.scope}.String())
	}
	return strings.Join(out, " ")
}

// randomArgs reads random()'s arguments: its key and the two or three
// calculations after it. where is its token's Unit.
func randomArgs(inner []css.Token, where string) (k randomKey, args [][]css.Token, ok bool) {
	args = css.SplitTop(inner, css.Comma)
	ws := words(css.TrimWS(args[0]))
	def := func() {
		if where == "" {
			where = "-1"
		}
		k = randomKey{scope: "ua-" + where, element: true}
	}
	first := ""
	if len(ws) > 0 && len(ws[0]) == 1 && ws[0][0].Kind == css.Ident {
		first = ws[0][0].Value
	}
	switch f := strings.ToLower(first); {
	case f == "auto":
		def()
		args, ok = args[1:], len(ws) == 1
	case f == "fixed":
		k.fixed = css.TrimWS(css.TrimWS(args[0])[1:])
		args, ok = args[1:], len(ws) == 2
	case f == "element-scoped", f == "property-scoped", f == "property-index-scoped", strings.HasPrefix(first, "--"), strings.HasPrefix(first, "ua-"):
		ok = true
		for _, w := range ws {
			if len(w) != 1 || w[0].Kind != css.Ident {
				return k, nil, false
			}
			v, scope := w[0].Value, ""
			switch f := strings.ToLower(v); {
			case strings.HasPrefix(v, "--"):
				ok = ok && k.name == ""
				k.name = v
			case strings.HasPrefix(v, "ua-"):
				scope = v
			case f == "element-scoped":
				ok = ok && !k.element
				k.element = true
			case f == "property-scoped":
				scope = "ua-" + where
				if i := strings.LastIndexByte(scope, '-'); i > 2 {
					scope = scope[:i]
				}
			case f == "property-index-scoped":
				scope = "ua-" + where
			default:
				ok = false
			}
			if scope != "" {
				ok = ok && k.scope == ""
				k.scope = scope
			}
		}
		args = args[1:]
	default:
		def()
		ok = true
	}
	return k, args, ok && (len(args) == 2 || len(args) == 3)
}

// base is the fraction (0 to 1, not 1) k is for element n.
func (k randomKey) base(n *dom.Node) float64 {
	var h maphash.Hash
	h.SetSeed(randomSeed)
	ptr := func(p unsafe.Pointer) {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], uint64(uintptr(p)))
		h.Write(b[:])
	}
	if n != nil {
		ptr(unsafe.Pointer(n.Doc()))
		if k.element {
			ptr(unsafe.Pointer(n))
		}
	}
	h.WriteString(k.name)
	h.WriteByte(0)
	h.WriteString(k.scope)
	return float64(h.Sum64()>>11) / (1 << 53)
}

// random parses a random()'s arguments.
func (p *mathParser) random(inner []css.Token, where string) (*expr, bool) {
	if p.depth > 32 {
		return nil, false
	}
	k, args, ok := randomArgs(inner, where)
	if !ok {
		return nil, false
	}
	var base *expr
	if k.fixed != nil {
		if len(k.fixed) == 1 && (k.fixed[0].Kind != css.Number || k.fixed[0].Num < 0 || k.fixed[0].Num > 1) {
			return nil, false
		}
		if base, ok = p.sum(k.fixed); !ok || base.kind() != kNumber {
			return nil, false
		}
	} else {
		base = &expr{op: 'v', v: val{kind: kNumber, n: k.base(p.u.el)}}
		p.u.random = true
	}
	es := []*expr{base}
	for _, a := range args {
		e, ok := p.sum(a)
		if !ok {
			return nil, false
		}
		es = append(es, e)
	}
	e := &expr{op: 'f', args: es, step: "random"}
	return e, e.kind() != kBad
}

// workRandom is the number r of the way from lo to hi, of those by step
// from lo if there's one.
func workRandom(x []float64) float64 {
	r, lo, hi := min(max(x[0], 0), math.Nextafter(1, 0)), x[1], x[2]
	switch {
	case math.IsInf(lo, 0):
		return lo
	case math.IsInf(hi, 0) && hi > lo:
		return math.NaN()
	case hi <= lo:
		return lo
	}
	if len(x) > 3 && x[3] > 0 {
		if math.IsInf(x[3], 0) {
			return lo
		}
		// (a step that comes out at hi, but for rounding, is one)
		n := math.Floor((hi-lo)/x[3] + 1e-9)
		return min(hi, lo+x[3]*math.Floor(r*(n+1)))
	}
	return lo + r*(hi-lo)
}

// randomText is a specified random() simplified.
func (p *mparser) random(inner []css.Token, where string) *mnode {
	k, args, ok := randomArgs(inner, where)
	if !ok {
		return nil
	}
	e := &mnode{op: 'f', name: "random"}
	var fixed *mnode
	if k.fixed != nil {
		sub := mparser{ts: k.fixed}
		if fixed = sub.sum(); fixed == nil || sub.i != len(sub.ts) {
			return nil
		}
		t := fixed.inner()
		if len(k.fixed) > 1 && fixed.op == 'n' {
			t = "calc(" + t + ")"
		}
		e.args = append(e.args, &mnode{op: 'x', name: "fixed " + t})
	} else {
		e.args = append(e.args, &mnode{op: 'x', name: k.text()})
	}
	known := fixed != nil && fixed.op == 'n' && fixed.unit == ""
	var v []float64
	if known {
		v = append(v, fixed.n)
	}
	for i, a := range args {
		sub := mparser{ts: css.TrimWS(a)}
		m := sub.sum()
		if m == nil || sub.i != len(sub.ts) {
			return nil
		}
		e.args = append(e.args, m)
		if known = known && m.op == 'n' && settled(m.unit) && (i == 0 || m.unit == e.args[1].unit); known {
			v = append(v, m.n)
		}
	}
	if known {
		return &mnode{op: 'n', n: workOut("random", v), unit: e.args[1].unit}
	}
	return e
}

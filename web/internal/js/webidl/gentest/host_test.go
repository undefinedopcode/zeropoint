package gentest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// host is what every Impl embeds.
type host interface {
	wrap(t *thing) js.Value
}

type thing struct {
	name, label, shade string
	size               int32
	note               js.Opt[string]
	parent             *thing
	kids               []*thing
	special            bool
	opts               ThingOptions
	obj                *js.Object
}

// impl implements all the sample's interfaces.
type impl struct {
	r                *js.Runtime
	things, specials *js.Interface
	list             *js.Interface
	visited          []string
}

func (h *impl) wrap(t *thing) js.Value {
	if t == nil {
		return js.Null
	}
	if t.obj == nil {
		if t.special {
			t.obj = h.specials.New(t)
		} else {
			t.obj = h.things.New(t)
		}
	}
	return t.obj.Value()
}

func (h *impl) NewThing(c js.Call, name string, o ThingOptions) *thing {
	t := &thing{name: name, label: o.Label, shade: o.Shade, opts: o, obj: c.This.Object()}
	return t
}
func (h *impl) ThingName(t *thing) string                 { return t.name }
func (h *impl) ThingSize(t *thing) int32                  { return t.size }
func (h *impl) SetThingSize(t *thing, v int32)            { t.size = v }
func (h *impl) ThingShade(t *thing) string                { return t.shade }
func (h *impl) SetThingShade(t *thing, v string)          { t.shade = v }
func (h *impl) ThingParent(t *thing) *thing               { return t.parent }
func (h *impl) SetThingParent(t *thing, v *thing)         { t.parent = v }
func (h *impl) ThingNote(t *thing) js.Opt[string]         { return t.note }
func (h *impl) SetThingNote(t *thing, v js.Opt[string])   { t.note = v }
func (h *impl) ThingLenient(t *thing) bool                { return true }
func (h *impl) ThingLabel(t *thing) string                { return "<" + t.label + ">" }
func (h *impl) ThingChildren(t *thing) []*thing           { return t.kids }
func (h *impl) ThingOptions(t *thing) ThingOptions        { return t.opts }
func (h *impl) ThingBig(t *thing, x uint64) uint64        { return x }
func (h *impl) ThingRatio(t *thing, x, y float64) float64 { return x / y }
func (h *impl) ThingClampIt(t *thing, x uint8) uint8      { return x }
func (h *impl) ThingMake(name string) *thing              { return &thing{name: name} }
func (h *impl) ThingJoin(t *thing, sep string, p ...string) string {
	return strings.Join(p, sep)
}
func (h *impl) ThingAdd(t *thing, k *thing, deep bool, times js.Opt[uint32]) *thing {
	n := uint32(1)
	if times.OK {
		n = times.V
	}
	for range n {
		t.kids = append(t.kids, k)
	}
	k.parent = t
	if deep {
		k.label = "deep"
	}
	return k
}
func (h *impl) ThingVisit(t *thing, f *js.Object) {
	for i, k := range t.kids {
		v, err := h.r.Call(f.Value(), js.Undefined, h.wrap(k), js.Int(i))
		if err != nil {
			panic(err)
		}
		if !v.Truthy() {
			break
		}
		h.visited = append(h.visited, k.name)
	}
}
func (h *impl) ThingPick(t *thing, c js.Call) js.Value {
	if c.Len() >= 2 {
		return js.Str("two")
	}
	return js.Str("one")
}
func (h *impl) ThingCounts(t *thing) []js.Entry[int32] {
	return []js.Entry[int32]{{"a", 1}, {"b", 2}}
}
func (h *impl) SpecialSpecial(t *thing) bool { return true }

func (h *impl) ThingListItem(o *thing, i uint32) *thing {
	if int(i) < len(o.kids) {
		return o.kids[i]
	}
	return nil
}
func (h *impl) ThingListLength(o *thing) uint32 { return uint32(len(o.kids)) }

func (h *impl) BagPairs(o *js.Object) []js.Entry[js.Value] {
	n, _ := o.Get("n").AsFloat()
	var out []js.Entry[js.Value]
	for i := range int(n) {
		out = append(out, js.Entry[js.Value]{Key: fmt.Sprint("k", i), Value: js.Int(i)})
	}
	return out
}

func (h *impl) ToolsTwice(x float64) float64 { return 2 * x }

func setup(t *testing.T) (*js.Runtime, *impl) {
	r := js.New()
	h := &impl{r: r}
	h.things = InstallThing(r, nil, h)
	h.specials = InstallSpecial(r, h.things, h)
	h.list = InstallThingList(r, nil, h)
	bag := InstallBag(r, nil, h)
	g := r.Global()
	g.Set("Thing", h.things.Ctor.Value())
	g.Set("Special", h.specials.Ctor.Value())
	g.Set("ThingList", h.list.Ctor.Value())
	g.Set("Bag", bag.Ctor.Value())
	g.Set("Tools", InstallTools(r, h).Value())
	g.SetMethod("special", 1, func(c js.Call) js.Value {
		return h.wrap(&thing{name: r.ToString(c.Arg(0)), special: true})
	})
	g.SetMethod("listOf", 1, func(c js.Call) js.Value {
		return NewThingListObject(r, h.list, h, c.Arg(0).Object().Embedded().(*thing)).Value()
	})
	g.SetMethod("bag", 1, func(c js.Call) js.Value {
		o := bag.New(nil)
		o.Set("n", c.Arg(0))
		return o.Value()
	})
	return r, h
}

func run(t *testing.T, r *js.Runtime, src string) string {
	t.Helper()
	v, err := r.RunScript("t.js", src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return r.ToString(v)
}

func TestBindings(t *testing.T) {
	r, h := setup(t)
	for _, c := range []struct{ src, want string }{
		{`var t = new Thing("a", {label: "L", tags: ["x"]}); [t.name, t.shade, t.size, String(t), t.toString === Thing.prototype.toString].join()`, "a,light,0,<L>,true"},
		{`Thing.length + "," + Thing.RED + "," + t.GREEN + "," + Object.getOwnPropertyDescriptor(Thing, "RED").writable`, "1,1,2,false"},
		{`t.size = 2**32 + 7; t.size = t.size + 0.9; t.size`, "7"},
		{`t.size = -1.5; t.size`, "-1"},
		{`try { t.shade = "blue"; } catch (e) { e.constructor.name + ": " + e.message }`, "TypeError: The provided value 'blue' is not a valid enum value of type Shade."},
		{`t.shade = "dark"; t.shade`, "dark"},
		{`t.note === null && (t.note = 5, t.note === "5") && (t.note = null, t.note === null)`, "true"},
		{`try { new Thing(); } catch (e) { e.message }`, "Failed to execute 'constructor' on 'Thing': 1 argument required, but only 0 present."},
		{`try { Thing("x"); } catch (e) { e.constructor.name }`, "TypeError"},
		{`try { new Thing("x", {}); } catch (e) { e.message }`, "Failed to read the 'label' property from 'ThingOptions': Required member is undefined."},
		{`var o = new Thing("b", {label: "M", count: 3.7, weight: 2}).options(); JSON.stringify(o)`, `{"bubbles":false,"count":3,"label":"M","shade":"light","tags":[],"weight":2}`},
		{`var k = new Thing("k", {label: "K"}); t.add(k) === k && k.parent === t && t.children().length`, "1"},
		{`try { t.add({}); } catch (e) { e.message }`, "Failed to execute 'add' on 'Thing': parameter 1 is not of type 'Thing'."},
		{`try { t.add(k, false, -1); } catch (e) { e.message }`, "Value is outside the 'unsigned long' value range"},
		{`t.add(k, true, 2); [t.children().length, k.label].join()`, "3,<deep>"},
		{`try { Thing.prototype.name } catch (e) { e.message }`, "Illegal invocation"},
		{`Object.getOwnPropertyDescriptor(Thing.prototype, "lenient").get.call(5)`, "undefined"},
		{`var seen = []; t.visit((x, i) => { seen.push(i); return i < 1; }); seen.join()`, "0,1"},
		{`try { t.visit(5) } catch (e) { e.message }`, "The provided value is not a function."},
		{`t.big(-1) + "," + t.ratio(1, 4) + "," + t.ratio(1, 0)`, "18446744073709552000,0.25,Infinity"},
		{`try { t.ratio(NaN, 1) } catch (e) { e.message }`, "The provided double value is non-finite."},
		{`t.join("-", 1, 2, 3) + t.join("+")`, "1-2-3"},
		{`t.pick(1) + t.pick(1, 2) + Thing.prototype.pick.length`, "onetwo1"},
		{`Thing.make().name + Thing.make("q").name`, "madeq"},
		{`JSON.stringify(t.counts())`, `{"a":1,"b":2}`},
		{`t.clampIt(300)`, "44"},
		{`t.parent = k; t.parent === k && (t.parent = null, t.parent === null)`, "true"},
		{`try { t.parent = 1 } catch (e) { e.message }`, "Failed to set 'Thing.parent': the value is not of type 'Thing?'."},
		{`var s = special("s"); [s instanceof Thing, s.special, s.name, Object.getPrototypeOf(Special.prototype) === Thing.prototype].join()`, "true,true,s,true"},
		{`try { Object.getOwnPropertyDescriptor(Special.prototype, "special").get.call(t) } catch (e) { e.message }`, "Illegal invocation"},
		{`try { new Special() } catch (e) { e.message }`, "Illegal constructor"},
		{`var l = listOf(t); [l.length, l[0] === k, l[3], l.item(9), [...l].length, Array.from(l.keys()).join("")].join()`, "3,true,,,3,012"},
		{`t.add(new Thing("z", {label: ""})); l.length + "," + l[3].name + "," + Object.keys(l).join("")`, "4,z,0123"},
		{`var n = 0; l.forEach(() => n++); n`, "4"},
		{`var b = bag(2); JSON.stringify([...b]) + [...b.keys()] + [...b.values()]`, `[["k0",0],["k1",1]]k0,k10,1`},
		{`var e = []; bag(3).forEach((v, k, o) => e.push(k + "=" + v)); e.join()`, "k0=0,k1=1,k2=2"},
		{`Object.prototype.toString.call(bag(0)[Symbol.iterator]())`, "[object Bag Iterator]"},
		{`Tools.ANSWER + Tools.twice(4)`, "50"},
	} {
		if got := run(t, r, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
	if fmt.Sprint(h.visited) != "[k]" {
		t.Errorf("visited %v", h.visited)
	}
}

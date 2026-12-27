package object

import (
	"fmt"
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

type env struct {
	r   *Realm
	tab *atom.Table
}

func newEnv() env {
	t := atom.NewTable()
	return env{NewRealm(t), t}
}

func (e env) k(s string) atom.Atom { return e.tab.InternString(s) }

func (e env) set(t *testing.T, o *Object, key string, v value.Value) {
	t.Helper()
	if r, _ := o.Set(e.k(key), v); r != SetDone {
		t.Fatalf("set %s: %d", key, r)
	}
}

func (e env) get(o *Object, key string) value.Value {
	v, _ := o.Get(e.k(key))
	return v
}

func (e env) keys(o *Object) []string {
	var ks []string
	for _, a := range o.OwnKeys() {
		if s := e.tab.Symbol(a); s != nil {
			ks = append(ks, "@"+s.Description.String())
		} else {
			ks = append(ks, e.tab.Name(a).String())
		}
	}
	return ks
}

func TestShapeTransitions(t *testing.T) {
	e := newEnv()
	a, b, c := New(e.r, nil), New(e.r, nil), New(e.r, nil)
	for _, o := range []*Object{a, b} {
		e.set(t, o, "x", value.Int(1))
		e.set(t, o, "y", value.Int(2))
	}
	e.set(t, c, "y", value.Int(2))
	e.set(t, c, "x", value.Int(1))
	if a.shape != b.shape {
		t.Error("same properties in the same order, different shapes")
	}
	if a.shape == c.shape {
		t.Error("different orders, same shape")
	}
	p := New(e.r, nil)
	d := New(e.r, p)
	e.set(t, d, "x", value.Int(1))
	e.set(t, d, "y", value.Int(2))
	if d.shape == a.shape || d.Proto() != p {
		t.Error("different prototypes, same shape")
	}
	// Past the inline slots, and past the point where lookups use a map.
	for i := 0; i < 20; i++ {
		e.set(t, a, fmt.Sprint("p", i), value.Int(int32(i)))
	}
	for i := 0; i < 20; i++ {
		if v := e.get(a, fmt.Sprint("p", i)); v.AsInt() != int32(i) {
			t.Errorf("p%d = %v", i, v.Float64())
		}
	}
	if e.get(a, "x").AsInt() != 1 || a.shape.IsDictionary() || a.shape.Count() != 22 {
		t.Error("a 22-property object")
	}
	// Overwriting keeps the shape.
	s := a.shape
	e.set(t, a, "p3", value.Int(99))
	if a.shape != s || e.get(a, "p3").AsInt() != 99 {
		t.Error("overwrite")
	}
}

func TestDictionaryMode(t *testing.T) {
	e := newEnv()
	o := New(e.r, nil)
	for i := 0; i < maxFastProps+10; i++ {
		e.set(t, o, fmt.Sprint("k", i), value.Int(int32(i)))
	}
	if !o.shape.IsDictionary() {
		t.Fatal("too many properties, still a shared shape")
	}
	for i := 0; i < maxFastProps+10; i++ {
		if v := e.get(o, fmt.Sprint("k", i)); v.AsInt() != int32(i) {
			t.Fatalf("k%d = %v", i, v.Float64())
		}
	}

	// Deleting the last property added goes back to the shared shape.
	a := New(e.r, nil)
	e.set(t, a, "x", value.Int(1))
	before := a.shape
	e.set(t, a, "y", value.Int(2))
	if !a.Delete(e.k("y")) || a.shape != before || a.shape.IsDictionary() {
		t.Error("deleting the last property")
	}
	// Deleting another moves to a dictionary.
	e.set(t, a, "y", value.Int(2))
	e.set(t, a, "z", value.Int(3))
	if !a.Delete(e.k("x")) || !a.shape.IsDictionary() {
		t.Fatal("deleting the first property")
	}
	if _, ok := a.Get(e.k("x")); ok || e.get(a, "y").AsInt() != 2 || e.get(a, "z").AsInt() != 3 {
		t.Error("values after the delete")
	}
	e.set(t, a, "w", value.Int(4)) // (reuses x's slot)
	if got := e.keys(a); !slices.Equal(got, []string{"y", "z", "w"}) {
		t.Errorf("keys %v", got)
	}
	if e.get(a, "w").AsInt() != 4 || a.shape.n != 3 {
		t.Errorf("w = %v, %d slots", e.get(a, "w").Float64(), a.shape.n)
	}
	// Non-configurable properties stay.
	a.DefineOwnProperty(e.k("fixed"), Property{Value: value.Int(5), Flags: Writable})
	if a.Delete(e.k("fixed")) || e.get(a, "fixed").AsInt() != 5 {
		t.Error("deleted a non-configurable property")
	}
	// Many deletes compact the dictionary.
	for i := 0; i < 100; i++ {
		e.set(t, a, fmt.Sprint("t", i), value.Int(int32(i)))
	}
	for i := 0; i < 90; i++ {
		a.Delete(e.k(fmt.Sprint("t", i)))
	}
	if a.shape.dict.dead > 16 && a.shape.dict.dead > len(a.shape.dict.props)/2 {
		t.Error("not compacted")
	}
	if e.get(a, "t95").AsInt() != 95 || len(e.keys(a)) != 4+10 {
		t.Errorf("after compacting: %v", e.keys(a))
	}
}

func TestPrototypes(t *testing.T) {
	e := newEnv()
	base := New(e.r, nil)
	e.set(t, base, "greet", value.Int(1))
	mid := New(e.r, base)
	o := New(e.r, mid)
	if v, ok := o.Get(e.k("greet")); !ok || v.AsInt() != 1 {
		t.Error("inherited property")
	}
	// Assigning an inherited name makes an own property.
	e.set(t, o, "greet", value.Int(2))
	if e.get(o, "greet").AsInt() != 2 || e.get(base, "greet").AsInt() != 1 {
		t.Error("shadowing")
	}
	// A read-only inherited property can't be assigned.
	base.DefineOwnProperty(e.k("ro"), Property{Value: value.Int(1)})
	if r, _ := o.Set(e.k("ro"), value.Int(2)); r != SetFailed {
		t.Error("assigned over a read-only inherited property")
	}

	other := New(e.r, nil)
	e.set(t, other, "only", value.Int(7))
	e.set(t, o, "mine", value.Int(3))
	if !o.SetProto(other) || o.Proto() != other || e.get(o, "only").AsInt() != 7 || e.get(o, "mine").AsInt() != 3 {
		t.Error("SetProto")
	}
	if _, ok := o.Get(e.k("ro")); ok {
		t.Error("still inherits from the old prototype")
	}
	if other.SetProto(o) {
		t.Error("made a prototype cycle")
	}
	// Dictionary objects change prototype too.
	o.Delete(e.k("greet"))
	if !o.shape.IsDictionary() || !o.SetProto(base) || e.get(o, "greet").AsInt() != 1 {
		t.Error("SetProto on a dictionary object")
	}
	// Non-extensible objects keep theirs, and take no new properties.
	n := New(e.r, nil)
	e.set(t, n, "a", value.Int(1))
	n.PreventExtensions()
	if n.Extensible() || n.SetProto(base) || n.DefineOwnProperty(e.k("b"), Property{Value: value.Int(1), Flags: Default}) {
		t.Error("changed a non-extensible object")
	}
	if r, _ := n.Set(e.k("a"), value.Int(2)); r != SetDone || e.get(n, "a").AsInt() != 2 {
		t.Error("existing properties of a non-extensible object are still writable")
	}
	m := New(e.r, nil)
	e.set(t, m, "a", value.Int(1))
	m.PreventExtensions()
	if m.shape != n.shape {
		t.Error("non-extensible objects of one layout don't share a shape")
	}
}

func TestAttributes(t *testing.T) {
	e := newEnv()
	a, b := New(e.r, nil), New(e.r, nil)
	for _, o := range []*Object{a, b} {
		e.set(t, o, "x", value.Int(1))
		e.set(t, o, "y", value.Int(2))
	}
	// Making x read-only keeps its value and slot, on a shape of its own.
	a.DefineOwnProperty(e.k("x"), Property{Value: value.Int(1), Flags: Enumerable})
	if a.shape == b.shape || a.shape.IsDictionary() {
		t.Error("changing an attribute")
	}
	if r, _ := a.Set(e.k("x"), value.Int(5)); r != SetFailed || e.get(a, "x").AsInt() != 1 || e.get(a, "y").AsInt() != 2 {
		t.Error("read-only x")
	}
	p, _ := a.GetOwnProperty(e.k("x"))
	if p.Flags != Enumerable {
		t.Errorf("flags %b", p.Flags)
	}

	// Accessors.
	getter := New(e.r, nil).Value()
	a.DefineOwnProperty(e.k("acc"), Property{Getter: getter, Flags: IsAccessor | Configurable})
	v, ok := a.Get(e.k("acc"))
	if acc := AccessorOf(v); !ok || acc == nil || !acc.Get.Identical(getter) || !acc.Set.IsUndefined() {
		t.Error("an accessor's Get")
	}
	child := New(e.r, a)
	if r, acc := child.Set(e.k("acc"), value.Int(1)); r != SetCallSetter || acc == nil {
		t.Error("an inherited accessor's Set")
	}
	if p, _ := a.GetOwnProperty(e.k("acc")); !p.IsAccessor() || !p.Getter.Identical(getter) || p.Flags&Writable != 0 {
		t.Error("an accessor's descriptor")
	}
}

func TestElementKinds(t *testing.T) {
	e := newEnv()
	o := New(e.r, nil)
	for i := uint32(0); i < 5; i++ {
		o.SetIndex(i, value.Int(int32(i)))
	}
	if o.ElemKind() != PackedInt {
		t.Fatalf("ints: kind %d", o.ElemKind())
	}
	o.SetIndex(2, value.Float(2.5))
	if o.ElemKind() != PackedFloat {
		t.Fatalf("a float: kind %d", o.ElemKind())
	}
	o.SetIndex(5, value.Int(5)) // (stays float)
	if v, _ := o.GetIndex(5); o.ElemKind() != PackedFloat || v.Float64() != 5 {
		t.Error("an int added to floats")
	}
	str := atom.New("s").Value()
	o.SetIndex(1, str)
	if o.ElemKind() != PackedAny || atom.StringOf(func() value.Value { v, _ := o.GetIndex(1); return v }()) == nil {
		t.Fatalf("a string: kind %d", o.ElemKind())
	}
	if !o.Delete(e.tab.IndexAtom(3)) || o.ElemKind() != Holey {
		t.Fatalf("a delete: kind %d", o.ElemKind())
	}
	if _, ok := o.GetIndex(3); ok {
		t.Error("the deleted element")
	}
	o.SetIndex(3, value.Int(3)) // (fills the hole)
	o.SetIndex(10, value.Int(10))
	if v, _ := o.GetIndex(10); o.ElemKind() != Holey || v.AsInt() != 10 {
		t.Error("a short gap")
	}
	if _, ok := o.GetIndex(8); ok {
		t.Error("a hole read as present")
	}
	o.SetIndex(1_000_000, value.Int(1))
	if o.ElemKind() != Sparse {
		t.Fatalf("a far index: kind %d", o.ElemKind())
	}
	for i, want := range map[uint32]float64{0: 0, 2: 2.5, 3: 3, 5: 5, 10: 10, 1_000_000: 1} {
		if v, ok := o.GetIndex(i); !ok || v.Float64() != want {
			t.Errorf("[%d] = %v after the moves", i, v.Float64())
		}
	}
	e.set(t, o, "name", value.Int(1))
	sym := e.tab.NewSymbol(atom.New("tag"))
	o.Set(sym.Atom(), value.Int(1))
	e.set(t, o, "after", value.Int(1))
	if got := e.keys(o); !slices.Equal(got, []string{"0", "1", "2", "3", "4", "5", "10", "1000000", "name", "after", "@tag"}) {
		t.Errorf("keys %v", got)
	}

	// Attributes other than Default make the elements sparse.
	f := New(e.r, nil)
	f.SetIndex(0, value.Int(1))
	f.DefineOwnProperty(e.tab.IndexAtom(1), Property{Value: value.Int(2), Flags: Enumerable})
	if f.ElemKind() != Sparse || f.SetIndex(1, value.Int(9)) {
		t.Error("a read-only element")
	}
	if r, _ := f.Set(e.tab.IndexAtom(1), value.Int(9)); r != SetFailed {
		t.Error("assigned a read-only element")
	}
	// Indexes past the tagged range work as keys too.
	big := e.tab.InternString("4294967294")
	if r, _ := f.Set(big, value.Int(3)); r != SetDone {
		t.Error("set the largest index")
	}
	if v, ok := f.GetIndex(4294967294); !ok || v.AsInt() != 3 {
		t.Error("the largest index")
	}
	n := New(e.r, nil)
	n.SetIndex(0, value.Int(1))
	n.PreventExtensions()
	if n.SetIndex(1, value.Int(1)) || !n.SetIndex(0, value.Int(2)) {
		t.Error("elements of a non-extensible object")
	}
}

func TestClassHooks(t *testing.T) {
	e := newEnv()
	length := e.k("length")
	cls := &Class{
		Name: "Str",
		GetOwnProperty: func(o *Object, key atom.Atom) (Property, bool) {
			if key == length {
				return Property{Value: value.Int(3)}, true
			}
			return o.OrdinaryGetOwnProperty(key)
		},
		DefineOwnProperty: func(o *Object, key atom.Atom, p Property) bool {
			if key == length {
				return false
			}
			return o.OrdinaryDefineOwnProperty(key, p)
		},
	}
	o := NewWithClass(e.r, nil, cls)
	if e.get(o, "length").AsInt() != 3 {
		t.Error("the hook's property")
	}
	if r, _ := o.Set(length, value.Int(9)); r != SetFailed {
		t.Error("set the hook's read-only property")
	}
	e.set(t, o, "other", value.Int(4))
	var ic IC
	for i := 0; i < 3; i++ {
		if v, _ := ic.Get(o, length); v.AsInt() != 3 {
			t.Error("IC through a hook")
		}
	}
	if ic.n != 0 {
		t.Error("cached an exotic object")
	}
}

func TestInlineCaches(t *testing.T) {
	e := newEnv()
	x, y := e.k("x"), e.k("y")
	proto := New(e.r, nil)
	proto.Set(y, value.Int(10))
	a, b := New(e.r, proto), New(e.r, proto)
	a.Set(x, value.Int(1))
	b.Set(x, value.Int(2))

	var getX, getY IC
	for _, o := range []*Object{a, b, a} {
		v, _ := getX.Get(o, x)
		w, _ := getY.Get(o, y)
		if v.AsInt() != e.get(o, "x").AsInt() || w.AsInt() != 10 {
			t.Error("IC gets")
		}
	}
	if getX.n != 1 || getY.n != 1 || getY.e[0].holder != proto {
		t.Errorf("entries: %d own, %d proto", getX.n, getY.n)
	}
	// Changing the prototype's value is seen without a miss.
	proto.Set(y, value.Int(11))
	if w, _ := getY.Get(a, y); w.AsInt() != 11 {
		t.Error("a prototype's new value")
	}
	// A property added between the object and the cached holder is seen.
	mid := New(e.r, proto)
	c := New(e.r, mid)
	getY.Get(c, y)
	mid.Set(y, value.Int(20))
	if w, _ := getY.Get(c, y); w.AsInt() != 20 {
		t.Errorf("shadowed in the middle: %v", w.Float64())
	}

	// Sets: an own store, then cached additions.
	var setX, addZ IC
	z := e.k("z")
	setX.Set(a, x, value.Int(5))
	setX.Set(a, x, value.Int(6))
	if e.get(a, "x").AsInt() != 6 || setX.n != 1 {
		t.Error("an own store")
	}
	objs := []*Object{New(e.r, proto), New(e.r, proto), New(e.r, proto)}
	for i, o := range objs {
		o.Set(x, value.Int(1))
		if r, _ := addZ.Set(o, z, value.Int(int32(i))); r != SetDone {
			t.Fatal("an add")
		}
	}
	if addZ.n != 1 || addZ.e[0].added == nil || objs[2].shape != objs[0].shape || e.get(objs[2], "z").AsInt() != 2 {
		t.Error("cached additions")
	}
	// A setter on the prototype afterwards stops the cached addition.
	proto.DefineOwnProperty(z, Property{Setter: New(e.r, nil).Value(), Flags: IsAccessor | Configurable})
	o := New(e.r, proto)
	o.Set(x, value.Int(1))
	if r, _ := addZ.Set(o, z, value.Int(1)); r != SetCallSetter {
		t.Errorf("added past a new setter: %d", r)
	}
	// A read-only property shadows too.
	proto.Delete(z)
	proto.DefineOwnProperty(z, Property{Value: value.Int(0)})
	if r, _ := addZ.Set(o, z, value.Int(1)); r != SetFailed {
		t.Errorf("added past a read-only property: %d", r)
	}

	// Polymorphic sites keep four shapes, then replace.
	var poly IC
	for i := 0; i < 6; i++ {
		p := New(e.r, nil)
		p.Set(e.k(fmt.Sprint("pad", i)), value.Int(0))
		p.Set(x, value.Int(int32(i)))
		if v, _ := poly.Get(p, x); v.AsInt() != int32(i) {
			t.Error("a polymorphic get")
		}
	}
	if poly.n != 4 {
		t.Errorf("%d entries", poly.n)
	}
}

// The hot paths must not allocate: gets and sets that hit a warm
// cache, and packed element access.
func TestHotPathAllocs(t *testing.T) {
	e := newEnv()
	x, y, z := e.k("x"), e.k("y"), e.k("z")
	proto := New(e.r, nil)
	proto.Set(y, value.Int(10))
	o := New(e.r, proto)
	o.Set(x, value.Int(1))
	root := o.shape

	var getX, getY, setX, addZ IC
	add := New(e.r, proto)
	add.Set(x, value.Int(1))
	addZ.Set(add, z, value.Int(1))
	getX.Get(o, x)
	getY.Get(o, y)
	setX.Set(o, x, value.Int(2))

	arr := New(e.r, nil)
	floats := New(e.r, nil)
	for i := uint32(0); i < 8; i++ {
		arr.SetIndex(i, value.Int(int32(i)))
		floats.SetIndex(i, value.Float(float64(i)+0.5))
	}
	var sink value.Value
	n := testing.AllocsPerRun(100, func() {
		sink, _ = getX.Get(o, x)
		sink, _ = getY.Get(o, y)
		setX.Set(o, x, sink)
		add.shape = root // (undo the add, to add again)
		addZ.Set(add, z, sink)
		for i := uint32(0); i < 8; i++ {
			sink, _ = arr.GetIndex(i)
			arr.SetIndex(i, value.Add(sink, value.Int(1)))
			sink, _ = floats.GetIndex(i)
			floats.SetIndex(i, value.Mul(sink, value.Float(1.0)))
		}
	})
	if n != 0 {
		t.Errorf("%v allocations per run, want 0", n)
	}
	if addZ.n != 1 || arr.ElemKind() != PackedInt || floats.ElemKind() != PackedFloat {
		t.Error("left the fast paths")
	}
	_ = sink
}

func TestElementEdges(t *testing.T) {
	e := newEnv()
	o := New(e.r, nil)
	o.SetIndex(0, value.Int(0))
	o.SetIndex(5, value.Int(5)) // holey
	o.SetIndex(2, value.Int(2))
	if got := e.keys(o); !slices.Equal(got, []string{"0", "2", "5"}) {
		t.Errorf("holey keys %v", got)
	}
	o.SetIndex(100000, value.Int(1))
	o.Delete(e.tab.IndexAtom(2))
	if _, ok := o.GetIndex(2); ok || o.elems.Len() != 100001 {
		t.Error("a sparse delete")
	}
	if got := e.keys(o); !slices.Equal(got, []string{"0", "5", "100000"}) {
		t.Errorf("sparse keys %v", got)
	}
	// Non-configurable elements stay.
	o.DefineOwnProperty(e.tab.IndexAtom(7), Property{Value: value.Int(7), Flags: Writable})
	if o.Delete(e.tab.IndexAtom(7)) {
		t.Error("deleted a non-configurable element")
	}
	// An accessor element.
	getter := New(e.r, nil).Value()
	o.DefineOwnProperty(e.tab.IndexAtom(8), Property{Getter: getter, Flags: IsAccessor | Configurable})
	if r, a := o.Set(e.tab.IndexAtom(8), value.Int(1)); r != SetCallSetter || a == nil {
		t.Error("set an accessor element")
	}
	// A float array taking a string, and an int array a hole.
	f := New(e.r, nil)
	f.SetIndex(0, value.Float(0.5))
	f.SetIndex(1, value.Null)
	if f.ElemKind() != PackedAny {
		t.Error("floats to values")
	}
	g := New(e.r, nil)
	g.SetIndex(0, value.Int(1))
	g.SetIndex(3, value.Int(4))
	if g.ElemKind() != Holey {
		t.Error("ints to holey")
	}
	// Dictionary objects can be made non-extensible.
	d := New(e.r, nil)
	e.set(t, d, "a", value.Int(1))
	e.set(t, d, "b", value.Int(1))
	d.Delete(e.k("a"))
	d.PreventExtensions()
	if d.Extensible() || d.DefineOwnProperty(e.k("c"), Property{Value: value.Int(1), Flags: Default}) {
		t.Error("a non-extensible dictionary object")
	}
	if Of(d.Value()) != d || Of(value.Int(1)) != nil || d.Realm() != e.r {
		t.Error("Of")
	}
	d.SetHost("node")
	if d.Host() != "node" {
		t.Error("host value")
	}
}

func TestArrays(t *testing.T) {
	e := newEnv()
	proto := New(e.r, nil)
	a := NewArray(e.r, proto)
	length := e.r.Length
	for i := uint32(0); i < 3; i++ {
		a.SetIndex(i, value.Int(int32(i)))
	}
	if v, _ := a.Get(length); a.Length() != 3 || v.AsInt() != 3 {
		t.Errorf("length %d", a.Length())
	}
	a.SetIndex(9, value.Int(9))
	if a.Length() != 10 {
		t.Error("a store past the end")
	}
	if r, _ := a.Set(length, value.Int(2)); r != SetDone || a.Length() != 2 {
		t.Error("shortening")
	}
	if _, ok := a.GetIndex(2); ok {
		t.Error("an element past the new length")
	}
	if r, _ := a.Set(length, value.Float(1.5)); r != SetFailed {
		t.Error("a fractional length")
	}
	a.Set(length, value.Int(5))
	if a.Length() != 5 || a.ElemKind() != Holey { // (holey since the store at 9: kinds never go back)
		t.Errorf("lengthening: %d, kind %d", a.Length(), a.ElemKind())
	}
	if got := e.keys(a); !slices.Equal(got, []string{"0", "1", "length"}) {
		t.Errorf("keys %v", got)
	}
	if a.Delete(length) {
		t.Error("deleted length")
	}
	p, _ := a.GetOwnProperty(length)
	if p.Flags != Writable || p.Value.AsInt() != 5 {
		t.Error("length's descriptor")
	}
	// A non-configurable element stops a shortening.
	b := NewArray(e.r, proto)
	b.SetIndex(0, value.Int(0))
	b.DefineOwnProperty(e.tab.IndexAtom(3), Property{Value: value.Int(3), Flags: Writable})
	if b.SetLength(1) || b.Length() != 4 {
		t.Errorf("shortened past a fixed element: %d", b.Length())
	}
	// A read-only length.
	b.DefineOwnProperty(length, Property{Value: value.Int(4)})
	if b.SetIndex(10, value.Int(1)) || b.SetLength(2) {
		t.Error("grew or shrank a read-only length")
	}
	// Arrays and plain objects never share a shape, so a cached length
	// is only an array's.
	plain := New(e.r, proto)
	var ic IC
	if v, _ := ic.Get(a, length); v.AsInt() != 5 {
		t.Error("IC length")
	}
	if v, ok := ic.Get(plain, length); ok || !v.IsUndefined() || plain.shape == a.shape {
		t.Error("a plain object's length came from the cache")
	}
	a.SetIndex(7, value.Int(1))
	if v, _ := ic.Get(a, length); v.AsInt() != 8 {
		t.Error("a cached length after a store")
	}
	c := NewArrayOf(e.r, proto, []value.Value{value.Int(1), value.Null})
	if c.Length() != 2 || c.ElemKind() != PackedAny {
		t.Error("NewArrayOf")
	}
}

func TestInitWithShape(t *testing.T) {
	e := newEnv()
	proto := New(e.r, nil)
	s := e.r.RootShape(proto)
	var keys []atom.Atom
	var vals []value.Value
	for i, k := range []string{"a", "b", "c", "d", "e", "f"} {
		a := e.tab.InternString(k)
		keys = append(keys, a)
		s = s.WithProperty(a, Default)
		vals = append(vals, value.Int(int32(i)))
	}
	var o Object
	o.InitWithShape(s, vals)
	vals[5] = value.Int(99) // (o has its own copy)
	for i, k := range keys {
		if v, ok := o.Get(k); !ok || v.AsInt() != int32(i) {
			t.Errorf("%d: %v", i, v)
		}
	}
	// Made by assignment, the same layout gives the same shape.
	p := New(e.r, proto)
	for i, k := range keys {
		p.Set(k, value.Int(int32(i)))
	}
	if p.Shape() != o.Shape() || o.Proto() != proto {
		t.Error("shapes differ")
	}
}

// TestOwnHit checks the cache's inlined own-property check never hands
// out an accessor, and misses once the property is redefined as one.
func TestOwnHit(t *testing.T) {
	e := newEnv()
	o := New(e.r, nil)
	e.set(t, o, "a", value.Int(1))
	e.set(t, o, "x", value.Int(2))
	var ic IC
	if _, ok := ic.OwnHit(o); ok {
		t.Fatal("hit on an empty cache")
	}
	if v, ok := ic.Get(o, e.k("x")); !ok || v.AsInt() != 2 {
		t.Fatalf("get: %v %v", v, ok)
	}
	if v, ok := ic.OwnHit(o); !ok || v.AsInt() != 2 {
		t.Fatalf("own hit: %v %v", v, ok)
	}
	o.DefineOwnProperty(e.k("x"), Property{Getter: value.Undefined, Setter: value.Undefined, Flags: IsAccessor | Configurable})
	if _, ok := ic.OwnHit(o); ok {
		t.Fatal("own hit after x became an accessor")
	}
	var ic2 IC
	ic2.Get(o, e.k("x"))
	if _, ok := ic2.OwnHit(o); ok {
		t.Fatal("own hit on an accessor")
	}
}

// Shapes down one path share a table of properties; one that grew
// another way has its own.
func TestShapeTables(t *testing.T) {
	tab := atom.NewTable()
	r := NewRealm(tab)
	key := func(i int) atom.Atom { return tab.InternString(fmt.Sprintf("k%d", i)) }
	s := r.nullRoot
	path := []*Shape{s}
	for i := range 40 {
		s.lookup(key(100)) // (a miss: its table's made)
		s = s.child(key(i), Default)
		path = append(path, s)
	}
	side := path[20].child(key(30), Writable) // (a key the other path has later)
	fixed := path[20].nonExtensible()
	more := fixed.child(key(50), Default)
	check := func(s *Shape, n int) {
		t.Helper()
		if s.Count() != n {
			t.Errorf("%d properties, not %d", s.Count(), n)
		}
		for i := range 40 {
			p, ok := s.lookup(key(i))
			if want := i < min(n, 20) || i < n && s != side && s != more; ok != want && !(s == side && i == 30) {
				t.Errorf("k%d of %d: %v", i, n, ok)
			} else if ok && (p.key != key(i) || s != side && p.slot != int32(i)) {
				t.Errorf("k%d of %d is %+v", i, n, p)
			}
		}
	}
	for i, s := range path {
		check(s, i)
	}
	check(side, 21)
	check(fixed, 20)
	check(more, 21)
	if p, ok := side.lookup(key(30)); !ok || p.flags != Writable || p.slot != 20 {
		t.Errorf("the other way's: %+v %v", p, ok)
	}
	if path[5].table != path[39].table || side.table == path[39].table {
		t.Error("tables: one path's shared, the other's its own")
	}
	if path[20].child(key(30), Writable) != side || path[20].child(key(20), Default) != path[21] || path[20].nonExtensible() != fixed {
		t.Error("transitions are kept")
	}
}

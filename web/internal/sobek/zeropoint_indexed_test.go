package sobek

import "testing"

func TestIndexed(t *testing.T) {
	r := New()
	made := 0
	proto := r.NewObject()
	proto.Set("named", "p")
	arr := r.Get("Array").(*Object).Get("prototype").(*Object)
	proto.DefineDataPropertySymbol(SymIterator, arr.Get("values"), FLAG_TRUE, FLAG_FALSE, FLAG_TRUE)
	proto.DefineAccessorProperty("length", r.ToValue(func(c FunctionCall) Value {
		n, _ := IndexedLen(c.This.(*Object))
		return r.ToValue(n)
	}), nil, FLAG_TRUE, FLAG_TRUE)
	l := r.NewIndexed(proto, 3, func(i int) Value { made++; return r.ToValue(i * 10) })
	l.Set("extra", 7)
	r.Set("l", l)
	v, err := r.RunString(`
		"use strict";
		var out = [];
		out.push(l.length, l[1], l["2"], l[3], l.named, l.extra);
		out.push(Object.keys(l).join(","));
		var fi = []; for (var k in l) fi.push(k); out.push(fi.join(","));
		out.push([...l].join(","), Array.from(l).join(","));
		out.push(l.hasOwnProperty(0), l.hasOwnProperty(3), 1 in l, 5 in l);
		var d = Object.getOwnPropertyDescriptor(l, 0); out.push(d.writable, d.enumerable, d.configurable, d.value);
		var threw = 0;
		try { l[0] = 5 } catch (e) { threw++ }
		try { delete l[0] } catch (e) { threw++ }
		try { Object.defineProperty(l, 1, {value: 1}) } catch (e) { threw++ }
		l[7] = "seven"; out.push(threw, l[0], l[7]);
		out.join("|")`)
	if err != nil {
		t.Fatal(err)
	}
	want := "3|10|20||p|7|0,1,2,extra|0,1,2,extra,named,length|0,10,20|0,10,20|true|false|true|false|false|true|true|0|3|0|seven"
	if v.String() != want {
		t.Fatalf("got  %s\nwant %s", v, want)
	}
	if made != 3 {
		t.Fatalf("items made %d times, want 3 (once each)", made)
	}
	// Unread items aren't made.
	made = 0
	r.Set("m", r.NewIndexed(proto, 1000, func(i int) Value { made++; return r.ToValue(i) }))
	if _, err := r.RunString(`m.length + m[999]`); err != nil || made != 1 {
		t.Fatalf("made %d, err %v", made, err)
	}
}

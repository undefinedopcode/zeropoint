package sobek

import "testing"

// A value serialized in one runtime and made in another, on another
// goroutine: the shapes structured clone keeps, shared references and
// cycles among them.
func TestStructuredSerialize(t *testing.T) {
	a, b := New(), New()
	v, err := a.RunString(`
		var o = {n: 1, s: "é", big: 10n, d: new Date(5), re: /x/gi, m: new Map([[1, "a"]]), st: new Set(["q"]),
			u8: new Uint8Array([1, 2, 3]).subarray(1), dv: new DataView(new ArrayBuffer(4), 1, 2),
			err: new RangeError("bad", {cause: 7}), arr: [1, , 3], boxed: new String("b")};
		o.self = o; o.twice = [o.m, o.m];
		o`)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.StructuredSerialize(v, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan string)
	go func() {
		w, err := b.StructuredDeserialize(s, nil)
		if err != nil {
			done <- err.Error()
			return
		}
		b.Set("o", w)
		r, err := b.RunString(`[o.n, o.s, typeof o.big, o.d.getTime(), o.re.flags, o.m.get(1), o.st.has("q"),
			o.u8 instanceof Uint8Array, o.u8.join(), o.u8.byteOffset, o.dv.byteLength,
			o.err instanceof RangeError, o.err.message, o.err.cause, o.arr.length, 1 in o.arr, typeof o.boxed,
			o.self === o, o.twice[0] === o.twice[1] && o.twice[0] === o.m].join("|")`)
		if err != nil {
			done <- err.Error()
			return
		}
		done <- r.String()
	}()
	want := "1|é|bigint|5|gi|a|true|true|2,3|1|2|true|bad|7|3|false|object|true|true"
	if got := <-done; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if _, err := a.RunString(`function f() {}`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.StructuredSerialize(a.Get("f"), nil); err == nil {
		t.Error("a function serialized")
	}
}

package interp

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
)

// TestRealms runs code across two realms of one runtime: each has its
// own globals and intrinsics, and a function runs in its own realm.
func TestRealms(t *testing.T) {
	rt := New()
	other := rt.NewRealm()
	var otherGlobal *object.Object
	rt.WithRealm(other, func() {
		otherGlobal = rt.Global
		if _, err := rt.RunScript("other.js", `var where = "other"; function mk() { return [] } function g() { return where }`); err != nil {
			t.Fatal(err)
		}
	})
	rt.Global.DefineOwnProperty(rt.Atoms.InternString("other"), object.Property{Value: otherGlobal.Value(), Flags: object.Writable | object.Configurable})
	for _, c := range []struct{ src, want string }{
		{`var where = "main"; other.g()`, "other"},
		{`other.mk() instanceof Array`, "false"},
		{`Array.isArray(other.mk())`, "true"},
		{`Object.getPrototypeOf(other.mk()) === other.Array.prototype`, "true"},
		{`other.Array === Array`, "false"},
		{`Symbol.iterator === other.Symbol.iterator`, "true"},
		{`Symbol.for("k") === other.Symbol.for("k")`, "true"},
		{`try { other.eval("null.x") } catch (e) { (e instanceof other.TypeError) + "," + (e instanceof TypeError) }`, "true,false"},
		{`Object.getPrototypeOf(Reflect.construct(Array, [], other.Object.bind())) === other.Array.prototype`, "true"},
		{`var C = new other.Function(); C.prototype = null; Object.getPrototypeOf(Reflect.construct(Array, [], C)) === other.Array.prototype`, "true"},
		{`var a = []; a.constructor = other.Array; Object.getPrototypeOf(a.map(x => x)) === Array.prototype`, "true"},
	} {
		v, err := rt.RunScript("main.js", c.src)
		got := "throw: "
		if err != nil {
			got += err.Error()
		} else {
			got = show(rt, v)
		}
		if got != c.want {
			t.Errorf("%s = %s, want %s", c.src, got, c.want)
		}
	}
}

// TestLateLexical: a function compiled before a later script declared a
// global lexical reads and writes the lexical.
func TestLateLexical(t *testing.T) {
	rt := New()
	for _, c := range []struct{ src, want string }{
		{`function get() { return config } function set(v) { config = v } function kind() { return typeof config } kind()`, "undefined"},
		{`let config = 1; get()`, "1"},
		{`set(2); config + "," + kind() + "," + globalThis.hasOwnProperty("config")`, "2,number,false"},
		{`function sset(v) { "use strict"; konst = v } const konst = 3; try { sset(4) } catch (e) { e.name }`, "TypeError"},
		{`try { var x; var config } catch (e) { e.name }`, "throw: SyntaxError: Identifier 'config' has already been declared"},
	} {
		v, err := rt.RunScript("main.js", c.src)
		got := ""
		if err != nil {
			got = "throw: " + err.Error()
		} else {
			got = show(rt, v)
		}
		if got != c.want {
			t.Errorf("%s = %s, want %s", c.src, got, c.want)
		}
	}
}

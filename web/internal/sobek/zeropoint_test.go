package sobek

import "testing"

// Tests for zeropoint's changes to sobek (PATCHES.md).

func runJS(t *testing.T, src string) string {
	t.Helper()
	vm := New()
	v, err := vm.RunString(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	return v.String()
}

// Extra arguments don't land in a function's own variables when its
// parameters and variables are captured (stashed).
func TestExtraArgsNotInVars(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function f(k) { var v; return function () { if (v === undefined) v = k * 10; return v; }; } f(1, 99)()`, "10"},
		{`var out = []; [1, 2, 3].forEach(function (k) { var v; out.push(function () { if (v === undefined) v = k * 10; return v; }); }); out.map(function (f) { return f(); }).join(" ")`, "10 20 30"},
		{`function g(a) { var b, c; return function () { return [a, b, c, arguments.length].join(); }; } g(1, 2, 3, 4)()`, "1,,,0"},
		{`function h(a) { var b; return function () { return [a, b].join() + "|" + h2(); }; function h2() { return arguments.length; } } h(1, 2, 3)()`, "1,|0"},
		{`function k(a) { var b; var r = function () { return b; }; return String(r()) + " " + arguments.length + " " + arguments[2]; } k(1, 2, 3)`, "undefined 3 3"},
	} {
		if got := runJS(t, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

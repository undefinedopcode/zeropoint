package sobek

import "testing"

// Arguments objects only read aren't made, and read the same.
func TestArgsUnmade(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var out = [];
function sum() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }
function mapped(a, b) { a = 10; var r = [arguments[0], arguments[1], arguments[2], arguments.length]; b = 20; r.push(arguments[1]); return r.join("/"); }
function past(a) { var i = 3, k = "callee", l = "length"; return [arguments[i], typeof arguments[k], arguments[l], arguments[-1]].join("/"); }
function strict0() { "use strict"; var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }
function strict1(a) { "use strict"; a = 9; var z = 0; return [arguments[z], arguments.length].join("/"); }
function tdz() { var r; try { r = arguments[q]; } catch (e) { r = e.name } let q = 0; return r + arguments[q]; }
out.push(sum(1, 2, 3), sum(), mapped(1), mapped(1, 2, 3), past(1), past(1, 2, 3, 4), strict0(4, 5), strict1(1, 2), tdz(7));
Object.prototype[5] = "proto";
var n = 0;
Object.defineProperty(Object.prototype, 6, {get() { n++; return "g" }, configurable: true});
function far() { var i = 5, j = 6; return arguments[i] + arguments[j] + arguments.length; }
out.push(far(1), n);
delete Object.prototype[5]; delete Object.prototype[6];
out.join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "6 0 10///1/ 10/2/3/3/20 /function/1/ 4/function/4/ 9 1/2 ReferenceError7 protog1 1"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// They're not made.
	p, _ := Compile("", `function sum() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }`, false)
	for _, ins := range p.code {
		if nf, ok := ins.(*newFunc); ok {
			for _, c := range nf.prg.code {
				if _, ok := c.(createArgsMapped); ok {
					t.Errorf("sum's arguments are made")
				}
			}
		}
	}
}
